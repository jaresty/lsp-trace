package sessionruntime

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"testing"

	"lsp-trace/internal/acquisition"
)

// Supplies controlled ID values to the scheduled-supply reader in fail. This
// tests attribution, not authentication of the context by the scheduler.
type deliveryIDContext struct {
	context.Context
	id string
}

func (c deliveryIDContext) Value(any) any { return c.id }

func TestDeliveryDiagnosticContract(t *testing.T) {
	raw := []byte("file:///private/CANARY")
	s := acquisition.Supply{Observation: raw}
	b := censusDiskBinding{sha256.Sum256(raw), len(raw)}
	bad := b
	bad.Digest[0] ^= 1
	r := acquisition.Result{Supplies: []acquisition.Supply{s, s}}
	t.Run("verdict", func(t *testing.T) {
		for _, c := range []struct {
			bs         []censusDiskBinding
			failed, ok bool
		}{{[]censusDiskBinding{b, b}, false, true}, {[]censusDiskBinding{b, b}, true, false}, {[]censusDiskBinding{b, bad}, false, false}, {nil, false, false}} {
			d := censusDocumentWriter{bindings: c.bs, failed: c.failed}
			if (d.checkDelivery(&r) == nil) != c.ok {
				t.Fatal("delivery verdict changed")
			}
		}
	})
	t.Run("first_origin", func(t *testing.T) {
		stages := []string{"compact_digest", "capture_supply"}
		ids := []string{"request-000003", "request-000014"}
		ord := []int{3, 14}
		for i := range stages {
			d := censusDocumentWriter{bindings: []censusDiskBinding{b, bad}}
			for _, j := range []int{i, 1 - i} {
				d.fail(deliveryIDContext{context.Background(), ids[j]}, stages[j])
			}
			got := d.delivery(&r)
			if got.Reason != "already_failed" || got.First != (censusFailure{Stage: stages[i], RequestOrdinal: ord[i]}) || got.Index != 0 {
				t.Fatal("first writer identity lost")
			}
		}
	})
	t.Run("direct_index", func(t *testing.T) {
		d := censusDocumentWriter{bindings: []censusDiskBinding{b, bad}}
		got := d.delivery(&r)
		if got.Reason != "ordinal_digest" || got.Index != 2 {
			t.Fatal("first direct comparison misidentified")
		}
		d.bindings[1].Bytes++
		if got = d.delivery(&r); got.Reason != "ordinal_length" || got.Index != 2 {
			t.Fatal("length must precede digest")
		}
	})
	t.Run("strict_detail", func(t *testing.T) {
		v := PrivateDiscoveryRefusal{Stage: PrivateDiscoveryConsume, ConsumeCheck: "document_delivery_validation", Delivery: censusDelivery{Reason: "already_failed", First: censusFailure{Stage: string(raw), RequestOrdinal: 3}}}
		if _, err := json.Marshal(v); err == nil {
			t.Fatal("input-derived failure stage admitted")
		}
		v.Delivery.First.Stage = "compact_digest"
		j, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var out struct {
			Detail json.RawMessage `json:"document_delivery"`
		}
		if json.Unmarshal(j, &out) != nil {
			t.Fatal("invalid refusal JSON")
		}
		var fields map[string]json.RawMessage
		if json.Unmarshal(out.Detail, &fields) != nil || len(fields) != 2 || fields["reason"] == nil {
			t.Fatal("unexpected delivery fields")
		}
		var first map[string]json.RawMessage
		if json.Unmarshal(fields["first_failure"], &first) != nil || len(first) != 2 || first["stage"] == nil || first["request_ordinal"] == nil {
			t.Fatal("unexpected origin fields")
		}
	})
	t.Run("omit_detail", func(t *testing.T) {
		d := censusDocumentWriter{bindings: []censusDiskBinding{b, b}}
		if d.delivery(&r) != (censusDelivery{}) {
			t.Fatal("healthy delivery carries detail")
		}
		v := PrivateDiscoveryRefusal{Stage: PrivateDiscoveryConsume, ConsumeCheck: "mixed_acquisition"}
		j, err := json.Marshal(v)
		var fields map[string]json.RawMessage
		if err != nil || json.Unmarshal(j, &fields) != nil || fields["document_delivery"] != nil {
			t.Fatal("unrelated refusal carries delivery detail")
		}
	})
}
