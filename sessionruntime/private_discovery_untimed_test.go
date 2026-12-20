package sessionruntime

import (
	"bytes"
	"context"
	"fmt"
	"testing"
	"time"

	"lsp-trace/internal/lsp"
	"lsp-trace/internal/managedprocess"
)

// Exercises the real discovery runner, readiness, source supply and pipe-backed
// exchange. No live process or alternative admission path is used.
func TestPrivateDiscoveryUntimedPeer(t *testing.T) {
	for _, external := range []bool{false, true} {
		t.Run(fmt.Sprint(external), func(t *testing.T) {
			c, _ := suppliedDigestConstruction(t, 1)
			c.Deadline = time.Time{}
			f := c.Members[0]
			p := newSlicePeer(f.URI)
			defer func() { p.Close(); <-p.done }()
			c.NewStarter = func() (Starter, error) { return oneChildStarter{p}, nil }
			c.CaptureOwnedMethods = true
			parent := context.Background()
			if external {
				var cancel context.CancelFunc
				parent, cancel = context.WithTimeout(parent, time.Hour)
				defer cancel()
			}
			entered := false
			var serviceErr error
			o, err := RunPrivateDiscovery(parent, c, func(ctx context.Context, s *PrivateDiscoverySession) (err error) {
				defer func() { serviceErr = err }()
				entered = true
				if !s.client.deadline.IsZero() {
					return fmt.Errorf("copied deadline into client metadata")
				}
				if _, ok := ctx.Deadline(); ok != external {
					return fmt.Errorf("manufactured operation deadline")
				}
				if err := s.Supply(ctx, f.URI, f.LanguageID); err != nil {
					return fmt.Errorf("supply: %w", err)
				}
				items, err := s.FolderDiscoveryPrepare(ctx, lsp.PrepareCallHierarchyParams{TextDocument: lsp.TextDocumentIdentifier{URI: f.URI}})
				if err != nil || len(items) != 1 {
					return fmt.Errorf("prepare: items=%d err=%v", len(items), err)
				}
				return nil
			})
			if err != nil || !entered || o.Failed || !o.CleanupJoined {
				t.Fatalf("UNTIMED_PEER: entered=%v failed=%v joined=%v err=%v service=%v", entered, o.Failed, o.CleanupJoined, err, serviceErr)
			}
		})
	}
}

func TestPrivateDiscoveryUntimedDuringWire(t *testing.T) {
	c, _ := suppliedDigestConstruction(t, 1)
	c.Deadline = time.Time{}
	c.CaptureOwnedMethods = true
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := c.Members[0]
	p := newSlicePeerWithReplyGate(f.URI, func(method string) {
		if method == "textDocument/prepareCallHierarchy" {
			cancel()
		}
	})
	defer func() { p.Close(); <-p.done }()
	c.NewStarter = func() (Starter, error) { return oneChildStarter{p}, nil }
	var surface *PrivateDiscoverySession
	o, err := RunPrivateDiscovery(ctx, c, func(bound context.Context, s *PrivateDiscoverySession) error {
		surface = s
		if err := s.Supply(bound, f.URI, f.LanguageID); err != nil {
			return err
		}
		_, err := s.FolderDiscoveryPrepare(bound, lsp.PrepareCallHierarchyParams{TextDocument: lsp.TextDocumentIdentifier{URI: f.URI}})
		return err
	})
	if err == nil || !o.Failed || o.OwnedMethods.state != nil || surface == nil {
		t.Fatalf("WIRE_CANCEL: %v %+v", err, o)
	}
	before, _ := p.mark()
	if _, err := surface.FolderDiscoveryPrepare(context.Background(), lsp.PrepareCallHierarchyParams{TextDocument: lsp.TextDocumentIdentifier{URI: f.URI}}); err == nil {
		t.Fatal("closed owner replayed")
	}
	after, _ := p.mark()
	if after != before {
		t.Fatal("replay wrote peer bytes")
	}
}

func TestPrivateDiscoveryUntimedManagedBinding(t *testing.T) {
	backend, err := managedprocess.NewLocalDarwinSupervisor(managedprocess.Options{StderrLimit: 4096})
	if err != nil {
		t.Skip("Darwin backend unavailable")
	}
	parent, cancel := context.WithCancel(context.Background())
	defer cancel()
	limits := discoveryLimitsTest()
	w := &privateDiscoveryWindow{ctx: parent, limits: limits, remaining: limits}
	w.ctx = context.WithValue(parent, privateDiscoveryContextKey{}, w)
	if !w.prepayBackend() {
		t.Fatal("prepayment")
	}
	bound, err := w.bindManaged(w.ctx, backend, managedprocess.Spec{})
	if err != nil {
		t.Fatal("untimed managed binding", err)
	}
	profile := backend.PrivateProviderWindowProfile()
	reader := &discoveryCountReader{Reader: bytes.NewReader([]byte("fixture stderr"))}
	if _, err := backend.PrivateProviderWindowReadStderr(bound, profile, time.Time{}, reader, make([]byte, 32)); err != nil {
		t.Fatal("untimed stderr", err)
	}
	calls := reader.calls
	if _, err := backend.PrivateProviderWindowReadStderr(bound, profile, time.Now().Add(time.Hour), reader, make([]byte, 32)); err == nil || reader.calls != calls {
		t.Fatal("foreign lifetime accepted")
	}
	cancel()
	if _, err := backend.PrivateProviderWindowReadStderr(bound, profile, time.Time{}, reader, make([]byte, 32)); err == nil || reader.calls != calls {
		t.Fatal("canceled backend read")
	}
}

func TestPrivateDiscoveryUntimedPrecancel(t *testing.T) {
	c, _ := suppliedDigestConstruction(t, 1)
	c.Deadline = time.Time{}
	started := false
	c.NewStarter = func() (Starter, error) { started = true; return nil, fmt.Errorf("unexpected start") }
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	o, err := RunPrivateDiscovery(ctx, c, func(context.Context, *PrivateDiscoverySession) error { t.Error("consumer entered"); return nil })
	if err == nil || !o.Failed || started {
		t.Fatalf("PRE_CANCEL: started=%v err=%v", started, err)
	}
}
