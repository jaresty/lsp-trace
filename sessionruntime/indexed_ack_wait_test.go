package sessionruntime

import (
	"context"
	"lsp-trace/internal/lspwire"
	"testing"
	"time"
)

func TestIndexedOrdinaryAckCallerCancellation(t *testing.T) {
	for _, external := range []bool{false, true} {
		name := "cancel"
		if external {
			name = "external-deadline"
		}
		t.Run(name, func(t *testing.T) {
			w := refusal53Window()
			ctx, cancel := context.WithCancel(context.Background())
			if external {
				cancel()
				ctx, cancel = context.WithTimeout(context.Background(), 50*time.Millisecond)
			}
			defer cancel()
			w.ctx = ctx
			w.indexedOrdinaryAckWait = true
			peer := newShutdownLoopChild("timeout")
			child := &privateDiscoveryChild{wireChild: peer, window: w}
			w.child = child
			m := &Manager{limits: Limits{MaxObservations: 4}, wire: lspwire.DefaultLimits()}
			returned := make(chan shutdownObservation, 1)
			go func() {
				returned <- m.gracefulShutdownWithResponsePrivateV2(child, lspwire.NewPendingObserved(2, nil), 1, nil)
			}()
			if !external {
				select {
				case <-returned:
					t.Fatal("missing deadline became immediate timeout")
				case <-time.After(30 * time.Millisecond):
				}
				cancel()
			}
			var observed shutdownObservation
			select {
			case observed = <-returned:
			case <-time.After(2 * time.Second):
				t.Fatal("caller cancellation lost")
			}
			if ctx.Err() == nil || observed.acknowledged || observed.exitNotified || observed.readJoin == nil || observed.facts.ResponseBudgetSource != "CALLER_CONTEXT" || observed.facts.DeclaredResponseBudget != 0 {
				t.Fatalf("wrong caller-owned stop: %+v", observed.facts)
			}
			peer.Teardown(context.Background())
			peer.Close()
			select {
			case <-observed.readJoin:
			case <-time.After(time.Second):
				t.Fatal("reader not joined")
			}
		})
	}
}
