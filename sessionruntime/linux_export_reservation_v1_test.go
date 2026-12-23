package sessionruntime

import (
	"context"
	"errors"
	"lsp-trace/internal/managedprocess"
	"lsp-trace/internal/session"
	"sync/atomic"
	"testing"
	"time"
)

type exportReapChildV1 struct {
	state                  *reapReconciliation
	deny                   bool
	reserve, child, public atomic.Int32
	earlyEffects           atomic.Bool
	entered                chan struct{}
	release                chan struct{}
}

func (*exportReapChildV1) Teardown(context.Context) managedprocess.TeardownObservation {
	return managedprocess.TeardownObservation{}
}
func (*exportReapChildV1) Close() managedprocess.ResourceObservation {
	return managedprocess.ResourceObservation{}
}
func (*exportReapChildV1) LinuxExportReservationV1() bool { return true }
func (c *exportReapChildV1) ReserveReapExportV1(uint64) (managedprocess.ReapExportGrantV1, error) {
	c.reserve.Add(1)
	// Called under manager lock; these are the actual coordinator fields.
	if c.state.running || c.state.done != nil {
		c.earlyEffects.Store(true)
	}
	if c.deny {
		return managedprocess.ReapExportGrantV1{}, errors.New("fixture refusal")
	}
	return managedprocess.ReapExportGrantV1{}, nil
}
func (c *exportReapChildV1) ReconcileReap(context.Context) managedprocess.TeardownObservation {
	c.public.Add(1)
	return managedprocess.TeardownObservation{}
}
func (c *exportReapChildV1) ReconcileReapGrantedV1(ctx context.Context, _ uint64, _ managedprocess.ReapExportGrantV1) managedprocess.TeardownObservation {
	c.child.Add(1)
	close(c.entered)
	select {
	case <-ctx.Done():
	case <-c.release:
	}
	return managedprocess.TeardownObservation{NoOSProcessJoined: true, Death: managedprocess.DeathObservation{Kind: managedprocess.DeathUnknown, Reap: managedprocess.ReapObservation{Kind: managedprocess.ReapFailed}}}
}
func runtimeExportFixtureV1() (*Manager, *exportReapChildV1) {
	c := &exportReapChildV1{entered: make(chan struct{}), release: make(chan struct{})}
	state := &reapReconciliation{generation: 1, child: c}
	c.state = state
	r := &runtimeSession{record: Record{Generation: 1}, process: c, reap: state}
	return &Manager{sessions: map[string]*runtimeSession{"fixture": r}}, c
}
func TestLinuxExportRuntimeV1ReserveBeforeEffects(t *testing.T) {
	m, c := runtimeExportFixtureV1()
	c.deny = true
	if m.reconcileFailedReap(context.Background(), "fixture") != session.SessionReapIncomplete {
		t.Fatal("DENIAL_RESULT")
	}
	if c.earlyEffects.Load() || c.state.running || c.state.done != nil || c.child.Load() != 0 || c.public.Load() != 0 || c.reserve.Load() != 1 {
		t.Fatal("RESERVATION_AFTER_EFFECTS")
	}
}
func TestLinuxExportRuntimeV1WaiterNoDebitAndSettles(t *testing.T) {
	for _, cancelAttempt := range []bool{false, true} {
		t.Run(map[bool]string{false: "failure", true: "cancel"}[cancelAttempt], func(t *testing.T) {
			m, c := runtimeExportFixtureV1()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			result := make(chan session.Failure, 1)
			go func() { result <- m.reconcileFailedReap(ctx, "fixture") }()
			select {
			case <-c.entered:
			case <-time.After(time.Second):
				t.Fatal("CHILD_NOT_ENTERED")
			}
			waiter, stop := context.WithCancel(context.Background())
			stop()
			if m.reconcileFailedReap(waiter, "fixture") != session.SessionReapIncomplete {
				t.Fatal("WAITER_RESULT")
			}
			if c.reserve.Load() != 1 || c.child.Load() != 1 || c.public.Load() != 0 || c.earlyEffects.Load() {
				t.Fatal("WAITER_DEBIT_OR_PUBLIC_BYPASS")
			}
			if cancelAttempt {
				cancel()
			} else {
				close(c.release)
			}
			select {
			case <-result:
			case <-time.After(time.Second):
				t.Fatal("STRANDED_ATTEMPT")
			}
			m.mu.Lock()
			running, done := c.state.running, c.state.done
			m.mu.Unlock()
			if running {
				t.Fatal("STRANDED_RUNNING")
			}
			select {
			case <-done:
			default:
				t.Fatal("STRANDED_DONE")
			}
		})
	}
}
