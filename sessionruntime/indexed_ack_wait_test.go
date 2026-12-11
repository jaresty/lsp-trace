package sessionruntime

import (
	"context"
	"lsp-trace/internal/lspwire"
	"testing"
	"time"
)

func TestIndexedOrdinaryAckLeavesTeardownWindow(t *testing.T) {
	w := refusal53Window()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	w.ctx = ctx
	w.indexedOrdinaryAckWait = true
	peer := newShutdownLoopChild("timeout")
	child := &privateDiscoveryChild{wireChild: peer, window: w}
	w.child = child
	m := &Manager{limits: Limits{MaxObservations: 4}, wire: lspwire.DefaultLimits()}
	observed := m.gracefulShutdownWithResponsePrivateV2(child, lspwire.NewPendingObserved(2, nil), 1, nil)
	defer peer.Close()
	defer peer.Teardown(ctx)
	if observed.acknowledged || observed.exitNotified || observed.facts.ShutdownRead != ShutdownTimeoutPrivateV2 || observed.readJoin == nil {
		t.Fatalf("withheld reply must retain failed read and join: %+v", observed.facts)
	}
	end, _ := ctx.Deadline()
	if time.Until(end) < time.Second {
		t.Fatal("ACK wait consumed teardown reserve")
	}
}
