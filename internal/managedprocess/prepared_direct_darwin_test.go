package managedprocess

import (
	"context"
	"testing"
	"time"
)

func TestPreparedDirectDarwinDoesNotSpendCensus(t *testing.T) {
	for _, force := range []bool{false, true} {
		m := newHermeticManager(Options{StderrLimit: 1024, GracePeriod: 100 * time.Millisecond})
		deadline := time.Now().Add(5 * time.Second)
		ctx, cancel := context.WithDeadline(context.Background(), deadline)
		defer cancel()
		ctx, err := m.PrivateProviderWindowContext(ctx, m.PrivateProviderWindowProfile(), deadline)
		if err != nil {
			t.Fatal(err)
		}
		p, start := m.Start(ctx, Spec{Path: "__managedprocess_helper__", Args: []string{"-test.run=^TestPrivateProviderWindowSelf$"}, Env: []string{"PRIVATE_WINDOW_CONTROLLED_SELF=1"}})
		if start.Kind != StartStarted {
			t.Fatalf("start: %+v", start)
		}
		before := p.privateWindow.censusInvocations
		if !force {
			// Keep the real owned child alive past the former cleanup cutoff.
			go func() {
				time.Sleep(200 * time.Millisecond)
				_ = p.Stdin().Close()
			}()
		} else {
			cancel()
		}
		out := p.TeardownPreparedDirect(ctx)
		if force && (out.PreparedDirectTrigger != "context_done" || !out.PrivateStderrCloseInitiated || out.Death.Kind != DeathSignaled) {
			t.Fatalf("canceled owned child not truthfully killed/reaped: %+v", out)
		}
		if !force && (out.PreparedDirectTrigger != "" || out.PrivateStderrCloseInitiated || out.Death.Kind != DeathExited) {
			t.Fatalf("normal delayed child was forced: %+v", out)
		}
		if out.Census != (GroupCensusObservation{NotChecked: true}) || before != 2 || p.privateWindow.censusInvocations != before {
			t.Fatalf("group observation or /bin/ps launch allowance changed: %+v before=%d after=%d", out.Census, before, p.privateWindow.censusInvocations)
		}
		if out.Death.Reap.Kind != ReapComplete || (out.Death.StderrDelivery.Err != nil) != force || p.Close().Kind != ResourcesClosed {
			t.Fatalf("direct cleanup force=%t: %+v", force, out)
		}
		t.Logf("force=%t: direct reap complete, resources closed, census not checked, /bin/ps permits unchanged (%d)", force, before)
	}
}
