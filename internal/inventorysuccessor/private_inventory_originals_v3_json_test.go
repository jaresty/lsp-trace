//go:build darwin || linux

package inventorysuccessor

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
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
