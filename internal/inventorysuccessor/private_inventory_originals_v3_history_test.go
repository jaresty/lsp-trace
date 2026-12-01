//go:build darwin || linux

package inventorysuccessor

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
	"strings"
	"testing"
)

// Exercise the stored-family verifier, not only the envelope decoder. The claim
// and config below are independent expectations: mutations never rewrite them.
// These test-local meters do not buy or extend a durable acquisition/inspection.
func retainedOriginalV3FamilyTamperingForTest(t *testing.T, ctx context.Context, result InventoryRetainedResultV1) {
	t.Helper()
	ev := result.state.evidence
	h, fields, err := inventoryParentDecodeV1(bytes.Clone(ev.ReservationClaim))
	if err != nil || h.Native == nil {
		t.Fatal("tamper fixture reservation", err)
	}
	progress, err := retainedProgressFromV1(fields)
	if err != nil {
		t.Fatal("tamper fixture progress", err)
	}
	configRaw, err := publication.ReadObject(result.state.root, "inventory-owned-config-", h.State)
	var config retainedConfigV1
	if err != nil || json.Unmarshal(configRaw, &config) != nil || config.LinuxPolicy == nil || config.LinuxPolicy.OriginalRetention != InventoryOriginalRetentionPolicyV3 {
		t.Fatal("tamper fixture independent V3 config", err)
	}
	policy := *config.LinuxPolicy
	cursor, deadline, workspace, queries, configID := progress.Next, h.Native.Binding.Deadline, h.Native.Binding.Workspace, progress.BatchQueries, h.State.ID
	if ev.Schema != retainedBatchSchemaOriginalsV3 || ev.RunID != h.RunID || ev.ParentHead != hashLabelV2(string(ev.ReservationClaim)) || ev.BatchOrdinal != h.Native.Ordinal {
		t.Fatal("tamper fixture independent batch attribution")
	}
	verify := func(t *testing.T, candidate InventoryRetainedBatchEvidenceV1) error {
		t.Helper()
		n, objects, ok := InventoryRetainedRecordFootprintV1(1, candidate)
		if !ok {
			t.Fatal("tamper fixture footprint")
		}
		_, vector, ok := InventoryRetainedHistoryQuoteForPolicyV3(1, n, objects, &policy)
		if !ok {
			t.Fatal("tamper fixture V3 quote")
		}
		// Only family objects are read here; the synthetic one-byte record and
		// its object are excluded, exactly as in the legacy stored-object test.
		meter := retainedHistoryMeterV1{bytes: n - 1, objects: objects - 1, parser: vector[4]}
		return validateRetainedFamiliesV1(ctx, result.state.root, candidate, cursor, deadline, workspace, queries, &meter, configID)
	}
	if err := verify(t, ev); err != nil {
		t.Fatal("V3 family baseline rejected", err)
	}
	var original publication.StoredObject
	for _, f := range ev.Families {
		if f.Family == "INCOMING" && f.RetentionDisposition == OriginalRetainedUnconvertedV2 {
			original = f.Original
			break
		}
	}
	if !original.Valid() {
		t.Fatal("tamper fixture missing directional original")
	}
	raw, err := publication.ReadObject(result.state.root, "inventory-retained-original-", original)
	if err != nil {
		t.Fatal(err)
	}
	// Each case decodes this private preimage afresh, including nested frames,
	// source bytes and observations. No case can contaminate another or ev.
	raw = bytes.Clone(raw)
	clone := func() InventoryRetainedBatchEvidenceV1 {
		candidate := ev
		candidate.Families = append([]InventoryRetainedFamilyV1(nil), ev.Families...)
		return candidate
	}
	replace := func(t *testing.T, candidate *InventoryRetainedBatchEvidenceV1, changed []byte) {
		t.Helper()
		ref, err := publication.StoreObject(result.state.root, "inventory-retained-original-", changed)
		if err != nil {
			t.Fatal(err)
		}
		matched := 0
		for i := range candidate.Families {
			if candidate.Families[i].Original == original {
				candidate.Families[i].Original = ref
				matched++
			}
		}
		if matched != 2 {
			t.Fatalf("tamper fixture paired references: %d", matched)
		}
	}
	marshal := func(t *testing.T, e retainedOriginalEnvelopeV3) []byte {
		t.Helper()
		b, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	var baseline retainedOriginalEnvelopeV3
	if json.Unmarshal(raw, &baseline) != nil {
		t.Fatal("tamper fixture envelope")
	}
	control := clone()
	replace(t, &control, marshal(t, baseline))
	if err := verify(t, control); err != nil {
		t.Fatal("V3 reserialized family baseline rejected", err)
	}
	// A coherent reframe changes the corresponding observation too. Thus these
	// cases cannot pass merely because a stale hash detects the changed bytes.
	reframe := func(t *testing.T, r *sessionruntime.PrivateDirectionalOriginalRequestV3, response bool, old, next []byte) {
		t.Helper()
		frame, observation := &r.RequestFrame, 0
		if response {
			last := len(r.ResponseFrames) - 1
			frame, observation = &r.ResponseFrames[last], last+1
		}
		*frame = retainedReframeForTest(t, *frame, old, next)
		r.Observations[observation].Length = uint64(len(*frame))
		r.Observations[observation].SHA256 = sha256.Sum256(*frame)
	}
	cases := []struct {
		name   string
		change func(*testing.T, *retainedOriginalEnvelopeV3)
	}{
		{"request-generation", func(_ *testing.T, e *retainedOriginalEnvelopeV3) { e.Frames.Requests[1].Generation++ }},
		{"request-ID", func(_ *testing.T, e *retainedOriginalEnvelopeV3) { e.Frames.Requests[1].RequestID++ }},
		{"observation-generation", func(_ *testing.T, e *retainedOriginalEnvelopeV3) { e.Frames.Requests[1].Observations[0].Generation++ }},
		{"document-version", func(_ *testing.T, e *retainedOriginalEnvelopeV3) { e.Frames.Supply.DocumentVersion++ }},
		{"source-content", func(_ *testing.T, e *retainedOriginalEnvelopeV3) {
			e.Frames.Supply.Content = append(e.Frames.Supply.Content, 'x')
		}},
		{"batch-ordinal", func(_ *testing.T, e *retainedOriginalEnvelopeV3) { e.Binding.BatchOrdinal++ }},
		{"claim-head", func(_ *testing.T, e *retainedOriginalEnvelopeV3) {
			e.Binding.ParentHead = hashLabelV2("other actual claim")
		}},
		{"run", func(_ *testing.T, e *retainedOriginalEnvelopeV3) { e.Binding.RunID += "-other" }},
		{"config", func(_ *testing.T, e *retainedOriginalEnvelopeV3) { e.Binding.ConfigID = strings.Repeat("0", 64) }},
		{"policy", func(_ *testing.T, e *retainedOriginalEnvelopeV3) { e.Binding.Policy = "unknown" }},
		{"request-wire-unchanged-observation", func(_ *testing.T, e *retainedOriginalEnvelopeV3) { e.Frames.Requests[1].RequestFrame[0] ^= 1 }},
		{"response-wire-unchanged-observation", func(_ *testing.T, e *retainedOriginalEnvelopeV3) { e.Frames.Requests[1].ResponseFrames[0][0] ^= 1 }},
		{"wrong-method-coherent-frame", func(t *testing.T, e *retainedOriginalEnvelopeV3) {
			r := &e.Frames.Requests[1]
			reframe(t, r, false, []byte("callHierarchy/incomingCalls"), []byte("callHierarchy/outgoingCalls"))
			for i := range r.Observations {
				r.Observations[i].Method = "callHierarchy/outgoingCalls"
			}
		}},
		{"wrong-response-ID-coherent-frame", func(t *testing.T, e *retainedOriginalEnvelopeV3) {
			r := &e.Frames.Requests[1]
			reframe(t, r, true, []byte(fmt.Sprintf(`"id":%d`, r.RequestID)), []byte(fmt.Sprintf(`"id":%d`, r.RequestID+1000)))
		}},
		{"incoming-selected-item-coherent-frame", func(t *testing.T, e *retainedOriginalEnvelopeV3) {
			reframe(t, &e.Frames.Requests[1], false, []byte(`"name":"`), []byte(`"name":"other-`))
		}},
		{"outgoing-selected-item-coherent-frame", func(t *testing.T, e *retainedOriginalEnvelopeV3) {
			reframe(t, &e.Frames.Requests[2], false, []byte(`"name":"`), []byte(`"name":"other-`))
		}},
		{"forged-completeness", func(_ *testing.T, e *retainedOriginalEnvelopeV3) { e.Completeness = "COMPLETE" }},
		{"v3-envelope-relabeled-v1", func(_ *testing.T, e *retainedOriginalEnvelopeV3) {
			e.Schema = "lsp-trace.retained-directional-original.v1"
		}},
	}
	t.Run("family-tamper", func(t *testing.T) {
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var envelope retainedOriginalEnvelopeV3
				if json.Unmarshal(raw, &envelope) != nil {
					t.Fatal("tamper fixture fresh envelope")
				}
				tc.change(t, &envelope)
				candidate := clone()
				replace(t, &candidate, marshal(t, envelope))
				if err := verify(t, candidate); !errors.Is(err, ErrPrivateDiscoveryOperationV2) {
					t.Fatalf("V3 family tamper accepted or wrong error: %v", err)
				}
			})
		}
		// Authority and acceptance are forbidden fields, not V3 Go fields.
		for _, field := range []string{"Authority", "Accepted"} {
			t.Run("forged-"+field, func(t *testing.T) {
				var envelope map[string]json.RawMessage
				if json.Unmarshal(raw, &envelope) != nil {
					t.Fatal("tamper fixture outer object")
				}
				value := json.RawMessage(`1`)
				if field == "Accepted" {
					value = json.RawMessage(`true`)
				}
				envelope[field] = value
				changed, err := json.Marshal(envelope)
				if err != nil {
					t.Fatal(err)
				}
				candidate := clone()
				replace(t, &candidate, changed)
				if err := verify(t, candidate); !errors.Is(err, ErrPrivateDiscoveryOperationV2) {
					t.Fatalf("V3 family authority accepted or wrong error: %v", err)
				}
			})
		}
		t.Run("v3-batch-relabeled-v1", func(t *testing.T) {
			candidate := clone()
			candidate.Schema = "lsp-trace.inventory-retained-batch.v1"
			if err := verify(t, candidate); !errors.Is(err, ErrPrivateDiscoveryOperationV2) {
				t.Fatalf("V3 family relabel accepted or wrong error: %v", err)
			}
		})
		for _, composite := range []bool{false, true} {
			name := "paired-proof-forgery"
			if composite {
				name = "paired-composite-forgery"
			}
			t.Run(name, func(t *testing.T) {
				candidate := clone()
				matched := 0
				for i := range candidate.Families {
					f := &candidate.Families[i]
					if f.Original == original {
						if composite {
							f.Composite = original
						} else {
							f.Proof = original
						}
						matched++
					}
				}
				if matched != 2 {
					t.Fatal("tamper fixture paired forgery", matched)
				}
				if err := verify(t, candidate); !errors.Is(err, ErrPrivateDiscoveryOperationV2) {
					t.Fatalf("V3 paired authority accepted or wrong error: %v", err)
				}
			})
		}
	})
	if err := verify(t, ev); err != nil {
		t.Fatal("V3 family baseline contaminated", err)
	}
}
