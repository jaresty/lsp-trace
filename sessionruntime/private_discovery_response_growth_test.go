package sessionruntime

import (
	"context"
	"encoding/json"
	"testing"
	"unsafe"
)

func TestResponseFactsIncrementalGrowth(t *testing.T) {
	cost := 8 * (uint64(unsafe.Sizeof(PrivateDiscoveryResponseRecord{})) + uint64(unsafe.Sizeof([]PrivateDiscoveryResponseRecord{})))
	for _, tc := range []struct {
		name                       string
		indexed, partition, census bool
		bytes, work                uint64
		ok                         bool
	}{
		{"funded", true, true, true, cost, cost, true}, {"storage-short", true, true, true, cost - 1, cost, false}, {"work-short", true, true, true, cost, cost - 1, false}, {"strict", false, true, true, cost, cost, true}, {"configured", true, false, true, cost, cost, true}, {"non_census", true, true, false, cost, cost, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := &privateDiscoveryWindow{ctx: context.Background(), indexedOrdinaryAckWait: tc.indexed, partitionOnlyRecovery: tc.partition, frozenCensusTraffic: tc.census, responseFacts: &PrivateDiscoveryResponseFacts{Available: true}, remaining: PrivateDiscoveryLimits{RetainedBytes: tc.bytes, Work: tc.work}}
			for i := 0; i < 128; i++ {
				if n, ok := w.beginResponseFacts(); !ok || n != i {
					t.Fatalf("fixed slot %d", i)
				}
			}
			before := w.responseFactsSnapshot()
			n, ok := w.beginResponseFacts()
			if ok != tc.ok {
				t.Fatalf("slot 129 admitted=%t", ok)
			}
			if !ok {
				if n != -1 || w.responseFacts.extra != nil || w.responseFacts.Count != 128 || w.remaining.Work != tc.work || w.remaining.RetainedBytes != tc.bytes || w.responseFacts.Records != before.Records {
					t.Fatal("partial growth on refusal")
				}
				return
			}
			snap := w.responseFactsSnapshot()
			if n != 128 || snap.Count != 129 || snap.record(n).Ordinal != 129 || !snap.Valid() || w.remaining.Work != 0 || w.remaining.RetainedBytes != 0 {
				t.Fatal("funded boundary")
			}
			summary, e := PrivateDiscoverySummarize(snap)
			if e != nil || !summary.Valid() || summary.Total != 129 || summary.Omitted != 127 || summary.RetentionTruncated {
				t.Fatal("summary lost growth", e)
			}
			var view struct {
				Records []PrivateDiscoveryResponseRecord
			}
			raw, e := json.Marshal(snap)
			if e != nil || json.Unmarshal(raw, &view) != nil || len(view.Records) != 129 {
				t.Fatal("serialized archive lost growth", e)
			}
			snap.record(n).Ordinal = 0
			if w.responseFacts.record(n).Ordinal != 129 {
				t.Fatal("snapshot aliases live suffix")
			}
		})
	}
}
