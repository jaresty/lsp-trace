package sessionruntime

import (
	"context"
	"encoding/json"
	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/lsp"
	"testing"
	"unsafe"
)

func TestNonemptyGrowthAndFreezePrepayment(t *testing.T) {
	base, _ := suppliedDigestConstruction(t, 1)
	var debit uint64
	for _, mode := range []string{"measure", "short", "exact"} {
		short := mode == "short"
		var saved []folderSliceExchange
		c := base
		f := c.Members[0]
		p := newSlicePeer(f.URI)
		c.NewStarter = func() (Starter, error) { return oneChildStarter{p}, nil }
		c.CaptureOwnedMethods = true
		c.IndexedOrdinaryAckWait = true
		c.PartitionOnlyRecovery = true
		c.FrozenCensusTraffic = true
		checked := false
		obs, err := RunPrivateDiscovery(context.Background(), c, func(ctx context.Context, s *PrivateDiscoverySession) error {
			if e := s.Supply(ctx, f.URI, f.LanguageID); e != nil {
				return e
			}
			w := s.client.w
			raw, _ := json.Marshal(lsp.PrepareCallHierarchyParams{TextDocument: lsp.TextDocumentIdentifier{URI: f.URI}})
			q := acquisition.WireRequest{Context: s.FolderAcquisitionContext(), Method: "textDocument/prepareCallHierarchy", Params: raw, MaxBytes: 65536, MaxMessages: 4}
			a, e := s.folderSliceExchange(ctx, directSelector, q)
			if e != nil {
				return e
			}
			q.Params = append(raw, ' ')
			w.mu.Lock()
			old := w.ownedMethods.sliceExchanges
			if len(old) != 1 || cap(old) != 1 {
				t.Fatal("not a nonempty growth boundary")
			}
			before := w.acquisition.Partition.LastSliceMember
			stamp := w.lastSliceAt
			const escrow = uint64(1 << 20)
			if mode != "measure" {
				if debit+escrow > w.remaining.RetainedBytes {
					t.Fatal("would widen")
				}
				w.remaining.RetainedBytes = debit
				if short {
					w.remaining.RetainedBytes--
				}
			}
			initial := w.remaining.RetainedBytes
			w.mu.Unlock()
			start, _ := p.mark()
			b, e := s.folderSliceExchange(ctx, directSelector, q)
			end, _ := p.mark()
			w.mu.Lock()
			defer w.mu.Unlock()
			checked = true
			if mode != "measure" {
				defer func() { w.remaining.RetainedBytes += escrow }()
			}
			step := uint64(unsafe.Sizeof(folderSliceExchange{}))
			cost := uint64(len(q.Params)+len(a)) + 3*step
			t.Logf("short=%v append retained quote=%d end=%d wrote=%d", short, cost, w.remaining.RetainedBytes, end-start)
			if mode == "measure" {
				debit = initial - w.remaining.RetainedBytes
			}
			if short {
				if e == nil || len(b) != 0 || len(w.ownedMethods.sliceExchanges) != 1 || &old[0] != &w.ownedMethods.sliceExchanges[0] || w.lastSliceAt != stamp || before != w.acquisition.Partition.LastSliceMember || w.refusal.Requested != cost || w.refusal.Remaining+1 != cost || end == start {
					t.Errorf("unexpected short result refusal=%+v err=%v", w.refusal, e)
				}
				return e
			}
			if mode == "exact" && w.remaining.RetainedBytes != 0 {
				t.Error("not exact")
			}
			saved = w.ownedMethods.sliceExchanges
			if e != nil || len(b) == 0 || len(w.ownedMethods.sliceExchanges) != 2 || cap(w.ownedMethods.sliceExchanges) != 2 {
				t.Error("nonempty growth failed")
			}
			return e
		})
		p.Close()
		<-p.done
		if short {
			if !checked || err == nil || !obs.CleanupJoined || obs.OwnedMethods.state != nil {
				t.Fatal("unexpected short owner")
			}
			continue
		}
		if !checked || err != nil || obs.OwnedMethods.state == nil || len(obs.OwnedMethods.state.sliceExchanges) != 2 || &saved[0] == &obs.OwnedMethods.state.sliceExchanges[0] {
			t.Fatalf("setup/freeze: checked=%v err=%v obs=%+v", checked, err, obs)
		}
	}
}
