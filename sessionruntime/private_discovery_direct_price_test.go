package sessionruntime

import (
	"context"
	"encoding/json"
	"testing"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/lsp"
)

func TestDirectPartitionPreparePrice(t *testing.T) {
	for _, tc := range []struct {
		name               string
		indexed, partition bool
		consumer           sliceConsumer
		refuse             string
	}{
		{"ordinary", true, true, directSelector, ""},
		{"mixed", true, true, mixedAcquisition, ""},
		{"strict", false, true, directSelector, ""},
		{"configured", true, false, directSelector, ""},
		{"work", true, true, directSelector, "work"},
		{"request", true, true, directSelector, "request"},
		{"transport", true, true, directSelector, "transport"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := suppliedDigestConstruction(t, 1)
			f := c.Members[0]
			p := newSlicePeer(f.URI)
			defer func() { p.Close(); <-p.done }()
			c.NewStarter = func() (Starter, error) { return oneChildStarter{p}, nil }
			c.CaptureOwnedMethods = true
			c.IndexedOrdinaryAckWait = tc.indexed
			c.PartitionOnlyRecovery = tc.partition
			observed := false
			_, err := RunPrivateDiscovery(context.Background(), c, func(ctx context.Context, s *PrivateDiscoverySession) error {
				if e := s.Supply(ctx, f.URI, f.LanguageID); e != nil {
					return e
				}
				raw, err := json.Marshal(lsp.PrepareCallHierarchyParams{TextDocument: lsp.TextDocumentIdentifier{URI: f.URI}})
				if err != nil {
					return err
				}
				q := acquisition.WireRequest{Context: s.FolderAcquisitionContext(), Method: "textDocument/prepareCallHierarchy", Params: raw, MaxBytes: 65536, MaxMessages: 4}
				w := s.client.w
				w.mu.Lock()
				size := min(uint64(q.MaxBytes), w.limits.FrameBytes, w.remaining.ResponseBytes) + uint64(len(raw)) + 4096
				switch tc.refuse {
				case "work":
					w.remaining.Work = 128*size - 1
				case "request":
					w.remaining.Requests = 0
				case "transport":
					w.remaining.ResponseBytes = 0
				}
				w.mu.Unlock()
				before, _ := p.mark()
				_, e := s.folderSliceExchange(ctx, tc.consumer, q)
				after, _ := p.mark()
				w.mu.Lock()
				defer w.mu.Unlock()
				observed = true
				if tc.refuse != "" {
					if e == nil || after != before {
						t.Errorf("expected pre-send refusal, err=%v sends=%d", e, after-before)
					}
					return nil
				}
				if e != nil {
					return e
				}
				sp := w.retainedSpend
				want := PrivateDiscoverySliceBucket{Charges: 1, Bytes: 64 * size}
				if tc.indexed && tc.partition && tc.consumer == directSelector {
					want = PrivateDiscoverySliceBucket{}
				}
				if got := *sp.Slice.bucket(tc.consumer, q.Method); got != want || sp.SlicePreDispatch != want.Bytes || !sp.Slice.valid(sp.SlicePreDispatch) {
					t.Errorf("slice debit %+v total %d want %+v", got, sp.SlicePreDispatch, want)
				}
				return nil
			})
			if !observed {
				t.Fatalf("exchange not observed: %v", err)
			}
			if tc.refuse == "" && err != nil {
				t.Fatal(err)
			}
		})
	}
}
