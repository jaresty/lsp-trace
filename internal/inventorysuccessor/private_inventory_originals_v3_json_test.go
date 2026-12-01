//go:build darwin || linux

package inventorysuccessor

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestRetainedOriginalV3JSONCompatibilityPure(t *testing.T) {
	f, binding := originalFramesV3Fixture(t)
	raw, want, err := encodeRetainedOriginalV3(f, binding)
	if err != nil {
		t.Fatal(err)
	}
	before := bytes.Clone(raw)
	// A second independently constructed fixture, not encode's derived return.
	expectedFrames, _ := originalFramesV3Fixture(t)
	got, err := decodeRetainedOriginalV3(context.Background(), raw, binding)
	if err != nil {
		t.Fatal(err)
	}
	wantWire, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	gotWire, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, before) || !bytes.Equal(wantWire, gotWire) {
		t.Fatal("HISTORICAL_FORMAT raw/view mismatch")
	}
	if len(got.Requests) != len(expectedFrames.Requests) {
		t.Fatal("HISTORICAL_FORMAT request cardinality")
	}
	for i, expected := range expectedFrames.Requests {
		if !bytes.Equal(got.Requests[i].RequestFrame, expected.RequestFrame) ||
			!reflect.DeepEqual(got.Requests[i].ResponseFrames, expected.ResponseFrames) ||
			!reflect.DeepEqual(got.Requests[i].Observations, expected.Observations) {
			t.Fatal("HISTORICAL_FORMAT all frames and observations", i)
		}
	}
	// These deterministic hashes are compared across old/new toolchain runs.
	t.Logf("HISTORICAL_FORMAT envelope=%x derived=%x bytes=%d", sha256.Sum256(raw), sha256.Sum256(gotWire), len(raw))
	for _, suffix := range []string{" null", "x", "]"} {
		if _, err := decodeRetainedOriginalV3(context.Background(), append(bytes.Clone(raw), suffix...), binding); err == nil {
			t.Fatal("HISTORICAL_FORMAT trailing input accepted")
		}
	}
	if _, err := decodeRetainedOriginalV3(nil, raw, binding); err == nil {
		t.Fatal("HISTORICAL_FORMAT nil context accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := decodeRetainedOriginalV3(ctx, raw, binding); err == nil {
		t.Fatal("HISTORICAL_FORMAT canceled context accepted")
	}
	for _, name := range []string{"missing-observations", "missing-source-binding", "missing-config-binding"} {
		t.Run(name, func(t *testing.T) {
			frames, expected := originalFramesV3Fixture(t)
			envelope := retainedOriginalEnvelopeV3{Schema: retainedOriginalEnvelopeSchemaV3, Disposition: OriginalRetainedUnconvertedV2, Completeness: "UNKNOWN", Binding: expected, Frames: frames}
			baseline, err := json.Marshal(envelope)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := decodeRetainedOriginalV3(context.Background(), baseline, expected); err != nil {
				t.Fatal("MISSING_EVIDENCE valid baseline", err)
			}
			switch name {
			case "missing-observations":
				envelope.Frames.Requests[1].Observations = nil
			case "missing-source-binding":
				envelope.Frames.Supply.URI = ""
			case "missing-config-binding":
				envelope.Binding.ConfigID = ""
			}
			corrupt, err := json.Marshal(envelope)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = decodeRetainedOriginalV3(context.Background(), corrupt, expected); err == nil {
				t.Fatalf("MISSING_EVIDENCE %s admitted", name)
			}
		})
	}
}

// The standard strict decoder exposes the exact cause that the storage wrapper
// intentionally collapses to ErrPrivateDiscoveryOperationV2. Every candidate is
// valid JSON, below the envelope limit, and differs by one forbidden field only.
func TestRetainedOriginalV3UnknownFieldsPure(t *testing.T) {
	for _, key := range []string{"View", "Bodies", "Params", "Result", "Wire", "Method", "ResultSHA256Private", "ResultLengthPrivate"} {
		t.Run(key, func(t *testing.T) {
			frames, binding := originalFramesV3Fixture(t)
			raw, _, err := encodeRetainedOriginalV3(frames, binding)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := decodeRetainedOriginalV3(context.Background(), raw, binding); err != nil {
				t.Fatal("UNKNOWN_FIELD valid baseline", err)
			}
			var envelope map[string]json.RawMessage
			if err := json.Unmarshal(raw, &envelope); err != nil {
				t.Fatal(err)
			}
			if key == "View" || key == "Bodies" {
				envelope[key] = json.RawMessage(`{}`)
			} else {
				var stored map[string]json.RawMessage
				if err := json.Unmarshal(envelope["Frames"], &stored); err != nil {
					t.Fatal(err)
				}
				var requests []map[string]json.RawMessage
				if err := json.Unmarshal(stored["Requests"], &requests); err != nil || len(requests) != 3 {
					t.Fatal("UNKNOWN_FIELD request nesting", err)
				}
				requests[1][key] = json.RawMessage(`null`)
				stored["Requests"], err = json.Marshal(requests)
				if err != nil {
					t.Fatal(err)
				}
				envelope["Frames"], err = json.Marshal(stored)
				if err != nil {
					t.Fatal(err)
				}
			}
			candidate, err := json.Marshal(envelope)
			if err != nil || !json.Valid(candidate) || len(candidate) > retainedOriginalMaxBytesV3 {
				t.Fatal("UNKNOWN_FIELD incidental invalidity", err)
			}
			var decoded retainedOriginalEnvelopeV3
			if err := json.Unmarshal(candidate, &decoded); err != nil {
				t.Fatal("UNKNOWN_FIELD permissive decode", err)
			}
			// Ignoring only the unknown field leaves a fully valid original,
			// excluding framing, observation, binding and size as rival causes.
			validAgain, _, err := encodeRetainedOriginalV3(decoded.Frames, decoded.Binding)
			if err != nil {
				t.Fatal("UNKNOWN_FIELD unchanged frames", err)
			}
			if _, err := decodeRetainedOriginalV3(context.Background(), validAgain, binding); err != nil {
				t.Fatal("UNKNOWN_FIELD stripped baseline", err)
			}
			strict := json.NewDecoder(bytes.NewReader(candidate))
			strict.DisallowUnknownFields()
			err = strict.Decode(&decoded)
			if err == nil || err.Error() != fmt.Sprintf("json: unknown field %q", key) {
				t.Fatalf("UNKNOWN_FIELD exact cause %s: %v", key, err)
			}
			if _, err := decodeRetainedOriginalV3(context.Background(), candidate, binding); !errors.Is(err, ErrPrivateDiscoveryOperationV2) {
				t.Fatalf("UNKNOWN_FIELD wrapper refusal %s: %v", key, err)
			}
		})
	}
}

func TestRetainedOriginalV3EnvelopeBoundPure(t *testing.T) {
	frames, binding := originalFramesV3Fixture(t)
	raw, _, err := encodeRetainedOriginalV3(frames, binding)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) >= retainedOriginalMaxBytesV3 {
		t.Fatal("ENVELOPE_BOUND fixture has no padding room")
	}
	// JSON whitespace changes only the whole-envelope size, not any frame,
	// observation, source bound, request budget, or binding.
	atLimit := append(bytes.Clone(raw), bytes.Repeat([]byte(" "), retainedOriginalMaxBytesV3-len(raw))...)
	if !json.Valid(atLimit) {
		t.Fatal("ENVELOPE_BOUND baseline JSON")
	}
	if _, err := decodeRetainedOriginalV3(context.Background(), atLimit, binding); err != nil {
		t.Fatal("ENVELOPE_BOUND exact limit refused", err)
	}
	overLimit := append(bytes.Clone(atLimit), ' ')
	if !json.Valid(overLimit) || len(overLimit) != retainedOriginalMaxBytesV3+1 {
		t.Fatal("ENVELOPE_BOUND candidate")
	}
	if _, err := decodeRetainedOriginalV3(context.Background(), overLimit, binding); !errors.Is(err, ErrPrivateDiscoveryOperationV2) {
		t.Fatal("ENVELOPE_BOUND oversized accepted", err)
	}
}

func BenchmarkRetainedOriginalV3JSONClassifier(b *testing.B) {
	for _, size := range []int{0, 32000} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			raw := []byte("[" + strings.Repeat(" ", size) + "]")
			b.SetBytes(int64(len(raw)))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if !retainedEmptyResultV3(raw) {
					b.Fatal("empty result refused")
				}
			}
		})
	}
}
