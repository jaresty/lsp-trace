package sessionruntime

import (
	"bytes"
	"context"
	"fmt"
	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/lsp"
	"reflect"
	"testing"
	"time"
)

func TestFolderLocationPeer(t *testing.T) {
	for _, method := range []string{"textDocument/definition", "textDocument/references"} {
		for _, short := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/short=%v", method, short), func(t *testing.T) {
				c, hashes := suppliedDigestConstruction(t, 1)
				f := c.Members[0]
				p := newSlicePeer(f.URI)
				defer func() { p.Close(); <-p.done }()
				c.NewStarter = func() (Starter, error) { return oneChildStarter{p}, nil }
				c.CaptureOwnedMethods = true
				if short {
					c.Limits.Requests = 1
				} // initialize is the single funded request
				attempted := false
				var got OwnedMethodPair
				o, err := RunPrivateDiscovery(context.Background(), c, func(ctx context.Context, s *PrivateDiscoverySession) error {
					if err := s.Supply(ctx, f.URI, "go"); err != nil {
						return err
					}
					a := acquisition.AcquisitionContext{SessionID: s.SessionID(), Generation: s.Generation(), PositionEncoding: "utf-16"}
					source := OwnedDocumentBinding{URI: f.URI, Version: s.client.w.ownedMethods.sources[f.URI].DocumentVersion, SHA256: fmt.Sprintf("sha256:%x", hashes[0])}
					pos := lsp.Position{Character: 1}
					req, cancel := context.WithTimeout(ctx, time.Second)
					defer cancel()
					dead, stop := context.WithCancel(req)
					stop()
					before, _ := p.mark()
					if _, e := s.FolderLocation(dead, a, source, method, pos, 65536, 4); e == nil {
						t.Error("cancelled request succeeded")
					}
					n, _ := p.mark()
					if n != before {
						t.Error("cancelled request wrote bytes")
					}
					left := s.client.w.remaining.Requests
					if short && left != 0 {
						return fmt.Errorf("not calibrated: %d requests left", left)
					}
					attempted = true
					var e error
					got, e = s.FolderLocation(req, a, source, method, pos, 65536, 4)
					after, events := p.mark()
					if short {
						if e == nil || after != before || len(events) != 0 || !s.client.w.failed || len(s.client.w.ownedMethods.pairs) != 0 {
							t.Errorf("unfunded: err=%v bytes=%d events=%v", e, after-before, events)
						}
						return nil
					}
					if e != nil {
						return e
					}
					if got.Source == nil || *got.Source != source || got.SessionID != a.SessionID || got.Generation != a.Generation || got.Key.Generation != a.Generation || after <= before || len(events) != 1 || events[0] != method {
						return fmt.Errorf("bad identity/events: %v", events)
					}
					return nil
				})
				if !attempted {
					t.Fatalf("not attempted: %v", err)
				}
				if !short {
					if err != nil || o.Failed || !o.OwnedMethods.Available() {
						t.Fatalf("no released original: %v", err)
					}
					state := o.OwnedMethods.state
					if !state.deadline.Equal(c.Deadline) || len(state.pairs) != 1 || !reflect.DeepEqual(state.pairs[0], got) {
						t.Fatal("retention mismatch")
					}
					p.mu.Lock()
					defer p.mu.Unlock()
					peer := p.originals[0]
					if got.Method != peer.q.Method || fmt.Sprint(got.Key.ID) != string(peer.q.ID) || !bytes.Equal(got.Params, peer.q.Params) || !bytes.Equal(got.Result, peer.result) {
						t.Fatal("original differs from peer")
					}
				}
			})
		}
	}
}
