package sessionruntime

import (
	"context"
	"lsp-trace/internal/acquisition"
	"testing"
	"time"
)

func TestFolderSummaryFunding(t *testing.T) {
	const fee = 512 + 2*1024 + 32 // two targets, one source
	for _, tc := range []struct {
		name        string
		work, bytes uint64
		ok          bool
	}{{"exact", fee, fee, true}, {"work short", fee - 1, fee, false}, {"bytes short", fee, fee - 1, false}} {
		t.Run(tc.name, func(t *testing.T) {
			targets := []acquisition.TargetResult{{Requested: acquisition.Target{ID: "second"}}, {Requested: acquisition.Target{ID: "first"}}}
			state := &privateDiscoveryOwnedMethods{mixedStarted: true, mixed: &acquisition.Result{Targets: targets}, deadline: time.Now().Add(time.Minute)}
			// A short reservation must refuse based on counts alone. The nil
			// sentinel makes even a discarded pre-debit source traversal observable.
			state.sources = map[string]*DocumentSupply{"source": nil}
			if tc.ok {
				state.sources["source"] = &DocumentSupply{}
			}
			w := privateDiscoveryWindow{ctx: context.Background(), remaining: PrivateDiscoveryLimits{Work: tc.work, RetainedBytes: tc.bytes}, ownedMethods: state}
			owner := w.takeOwnedMethods(false)
			s, ok := owner.FolderSummary()
			if ok != tc.ok {
				t.Fatalf("summary admitted=%t, want %t", ok, tc.ok)
			}
			if !ok {
				if !w.failed || owner.state != nil || state.mixed == nil || w.remaining.Work != tc.work || w.remaining.RetainedBytes != tc.bytes {
					t.Fatal("partial release or debit")
				}
				return
			}
			if w.remaining.Work != 0 || w.remaining.RetainedBytes != 0 || s.Count() != 2 || s.Bytes() != 65536 || s.ID(0) != "second" || s.ID(1) != "first" {
				t.Fatal("wrong funded summary", s, w.remaining)
			}
			targets[0].Requested.ID = "changed"
			if s.ID(0) != "second" {
				t.Fatal("summary aliases target list")
			}
			if _, ok := owner.TakeFolderMixed(); !ok {
				t.Fatal("summary spent owner")
			}
			if _, ok := owner.FolderSummary(); ok {
				t.Fatal("spent owner quoted")
			}
		})
	}
}
