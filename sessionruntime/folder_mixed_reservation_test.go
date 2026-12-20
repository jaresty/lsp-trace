package sessionruntime

import (
	"context"
	"fmt"
	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/lsp"
	"testing"
	"time"
)

// Calibrate the remaining retention after the real discovery supply. Shorten
// the construction budget, never the live balance; setup is otherwise identical.
func TestFolderMixedRetentionBeforeRequests(t *testing.T) {
	var spent uint64
	const evidence = 1 << 20
	for _, short := range []bool{false, true} {
		t.Run(fmt.Sprint(short), func(t *testing.T) {
			c, _ := suppliedDigestConstruction(t, 1)
			f := c.Members[0]
			p := newSlicePeer(f.URI)
			defer func() { p.Close(); <-p.done }()
			c.NewStarter = func() (Starter, error) { return oneChildStarter{p}, nil }
			c.CaptureOwnedMethods = true
			c.FolderDepths = FolderMixedDepths{Enabled: true}
			if short {
				c.Limits.RetainedBytes = spent + evidence - 1
			}
			attempted := false
			o, e := RunPrivateDiscovery(context.Background(), c, func(ctx context.Context, s *PrivateDiscoverySession) error {
				if e := s.Supply(ctx, f.URI, "go"); e != nil {
					return e
				}
				w := s.client.w
				w.mu.Lock()
				left := w.remaining.RetainedBytes
				w.mu.Unlock()
				if !short {
					spent = c.Limits.RetainedBytes - left
				} else if left != evidence-1 {
					return fmt.Errorf("bad calibration %d", left)
				}
				z := uint32(0)
				q := acquisition.Request{Context: s.FolderAcquisitionContext(), Mode: acquisition.Slice, Root: acquisition.Target{ID: "root", Locator: acquisition.Locator{URI: f.URI, LanguageID: "go", Line: &z, Character: &z}}, Limits: acquisition.Limits{MaxRequests: new(16), MaxNodes: 16, MaxEvidenceBytes: evidence, MaxPathWork: 10000, Timeout: time.Second, RequestTimeout: time.Second, MaxResponseBytes: 65536, MaxMessages: 4}}
				before, _ := p.mark()
				attempted = true
				e := s.RunFolderMixed(ctx, q, func(context.Context, acquisition.AcquisitionContext, acquisition.Supply, string, lsp.Position, int, int) (acquisition.DefinitionObservation, error) {
					t.Error("depth-zero location request")
					return acquisition.DefinitionObservation{}, nil
				})
				after, _ := p.mark()
				if short {
					if e == nil || before != after {
						t.Errorf("unfunded attempt: err=%v bytes=%d", e, after-before)
					}
					return nil
				}
				if after <= before {
					return fmt.Errorf("no funded wire request")
				}
				return e
			})
			if !attempted {
				t.Fatalf("not attempted %v", e)
			}
			r, ok := o.OwnedMethods.TakeFolderMixed()
			if short {
				if ok || !o.Failed {
					t.Fatal("short owner released result or did not fail")
				}
				return
			}
			if e != nil || !ok || r.Policy != acquisition.MixedRelationPolicy || acquisition.ValidateResult(r) != nil || len(r.Targets) != 1 || len(r.Supplies) != 1 {
				t.Fatalf("funded result missing or invalid: %v", e)
			}
			if _, ok = o.OwnedMethods.TakeFolderMixed(); ok {
				t.Fatal("released twice")
			}
		})
	}
}
