package sessionruntime

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"lsp-trace/internal/acquisition"
	"strings"
	"testing"
)

func TestCensusDeliveryReasons(t *testing.T) {
	s := acquisition.Supply{Observation: []byte("PRIVATE")}
	b := censusDiskBinding{sha256.Sum256(s.Observation), len(s.Observation)}
	wrong := b
	wrong.Digest = [32]byte{}
	short := wrong
	short.Bytes++
	for _, c := range []struct {
		name     string
		bindings []censusDiskBinding
		supplies []acquisition.Supply
		want     censusDelivery
	}{
		{"empty_before_count", []censusDiskBinding{b}, nil, censusDelivery{Reason: "empty_supply"}}, {"count_before_compare", nil, []acquisition.Supply{s}, censusDelivery{Reason: "count_mismatch"}}, {"length_before_digest", []censusDiskBinding{short}, []acquisition.Supply{s}, censusDelivery{Reason: "ordinal_length", Index: 1}}, {"second_digest", []censusDiskBinding{b, wrong}, []acquisition.Supply{s, s}, censusDelivery{Reason: "ordinal_digest", Index: 2}}, {"healthy", []censusDiskBinding{b}, []acquisition.Supply{s}, censusDelivery{}}} {
		t.Run(c.name, func(t *testing.T) {
			d := censusDocumentWriter{bindings: c.bindings}
			r := acquisition.Result{Supplies: c.supplies}
			if got := d.delivery(&r); got != c.want {
				t.Fatalf("got %+v", got)
			}
			if (d.checkDelivery(&r) == nil) != (c.want.Reason == "") {
				t.Fatal("acceptance changed")
			}
		})
	}
	d := censusDocumentWriter{}
	d.fail(context.Background(), "compact_digest")
	d.fail(nil, "capture_supply")
	got := d.delivery(&acquisition.Result{})
	if got != (censusDelivery{Reason: "already_failed", First: censusFailure{Stage: "compact_digest"}}) {
		t.Fatalf("first failure: %+v", got)
	}
	v := PrivateDiscoveryRefusal{Stage: PrivateDiscoveryConsume, ConsumeCheck: "document_delivery_validation", Delivery: got}
	j, e := json.Marshal(v)
	if e != nil || !strings.Contains(string(j), `"request_ordinal":0`) {
		t.Fatalf("projection: %s %v", j, e)
	}
	v.Delivery.First.Stage = "PRIVATE"
	if _, e = json.Marshal(v); e == nil {
		t.Fatal("free text accepted")
	}
	v.Delivery = censusDelivery{}
	j, e = json.Marshal(v)
	if e != nil || strings.Contains(string(j), `"document_delivery":`) {
		t.Fatal("empty detail projected")
	}
}
