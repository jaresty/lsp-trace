package sessionruntime

import (
	"context"
	"fmt"
	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/lsp"
	"testing"
	"time"
)

// Cancel only after the peer receives the request; withhold the reply until the
// operation returns. A pre-cancel check alone cannot satisfy this control.
func TestFolderLocationInflightCancel(t *testing.T) {
	for _, method := range []string{"textDocument/definition", "textDocument/references"} {
		t.Run(method, func(t *testing.T) {
			c, hashes := suppliedDigestConstruction(t, 1)
			f := c.Members[0]
			seen, release := make(chan struct{}), make(chan struct{})
			p := newSlicePeerWithReplyGate(f.URI, func(m string) {
				if m == method {
					close(seen)
					<-release
				}
			})
			defer func() { p.Close(); <-p.done }()
			c.NewStarter = func() (Starter, error) { return oneChildStarter{p}, nil }
			c.CaptureOwnedMethods = true
			attempted := false
			_, _ = RunPrivateDiscovery(context.Background(), c, func(ctx context.Context, s *PrivateDiscoverySession) error {
				if err := s.Supply(ctx, f.URI, "go"); err != nil {
					return err
				}
				a := acquisition.AcquisitionContext{SessionID: s.SessionID(), Generation: s.Generation(), PositionEncoding: "utf-16"}
				b := OwnedDocumentBinding{URI: f.URI, Version: s.client.w.ownedMethods.sources[f.URI].DocumentVersion, SHA256: fmt.Sprintf("sha256:%x", hashes[0])}
				req, cancel := context.WithCancel(ctx)
				defer cancel()
				done := make(chan error, 1)
				go func() { _, e := s.FolderLocation(req, a, b, method, lsp.Position{}, 65536, 4); done <- e }()
				select {
				case <-seen:
					attempted = true
				case <-time.After(time.Second):
					t.Error("request never reached peer")
				}
				cancel()
				select {
				case e := <-done:
					if e == nil || ctx.Err() != nil || len(s.client.w.ownedMethods.pairs) != 0 {
						t.Error("cancelled reply admitted or enclosing context cancelled")
					}
					close(release)
				case <-time.After(time.Second):
					close(release)
					<-done
					t.Error("reply needed after request cancellation")
				}
				return nil
			})
			if !attempted {
				t.Error("cancellation control did not run")
			}
		})
	}
}
