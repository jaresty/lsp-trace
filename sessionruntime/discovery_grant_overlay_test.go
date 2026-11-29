//go:build discovery_grant_overlay

package sessionruntime

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"sync"
	"testing"
	"time"

	"lsp-trace/internal/managedprocess"
	"lsp-trace/internal/session"
)

func discoveryOverlaySetup(t *testing.T, attempts uint64) (*Manager, *privateDiscoveryWindow, *managedprocess.DiscoveryGrantOverlayFixture, string, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	f := managedprocess.NewDiscoveryGrantOverlayFixture(ctx, attempts)
	w := refusal53Window()
	w.ctx = ctx
	next := &sequenceStarter{children: []Child{f.Process}}
	m, err := New(Config{Limits: Limits{MaxSessions: 1, MaxRequests: 2, MaxChildren: 2, MaxCancels: 2, MaxTombstones: 2, MaxObservations: 64, MaxOperations: 16}, Starter: privateDiscoveryStarter{next: next, window: w}})
	if err != nil {
		t.Fatal(err)
	}
	w.manager = m
	started := m.Start(context.Background(), StartRequest{Profile: profile(t)})
	if started.Failure != "" {
		t.Fatalf("START: %+v", started)
	}
	m.mu.Lock()
	child := m.sessions[started.SessionID].process
	m.mu.Unlock()
	if _, ok := child.(linuxReapExportReserverV1); !ok {
		t.Fatal("ASSERT_BOUND_DISCOVERY_V1_SELECTED")
	}
	n, _, _ := f.Snapshot()
	if n != 0 {
		t.Fatal("ASSERT_SELECTION_NO_DEBIT")
	}
	stop := m.Stop(context.Background(), started.SessionID, "overlay-initial-stop")
	if stop.Failure != "" {
		t.Fatalf("STOP: %+v", stop)
	}
	failed := waitOperation(t, m, stop.IntentID, OperationFailed)
	if failed.Failure != session.SessionReapIncomplete {
		t.Fatalf("FAILED_STOP: %+v", failed)
	}
	if f.Stops.Load() != 1 || f.Closes.Load() != 1 || w.child.cleanupJoined() {
		t.Fatal("ASSERT_FAILED_STOP_BASE_CACHE")
	}
	return m, w, f, started.SessionID, cancel
}
func overlayAwait(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(3 * time.Second):
		t.Fatal("ASSERT_BARRIER_TIMEOUT")
	}
}
func overlayResult(t *testing.T, ch <-chan session.Failure) session.Failure {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(3 * time.Second):
		t.Fatal("ASSERT_RESULT_TIMEOUT")
		return ""
	}
}
func overlayBegin(m *Manager, id string) <-chan session.Failure {
	result := make(chan session.Failure, 1)
	go func() { result <- m.reconcileFailedReap(context.Background(), id) }()
	return result
}

func TestDiscoveryGrantOverlaySuccess(t *testing.T) {
	m, w, f, id, _ := discoveryOverlaySetup(t, 2)
	close(f.Release)
	if result := m.reconcileFailedReap(context.Background(), id); result != "" {
		t.Fatalf("ASSERT_REAL_GRANT_SUCCESS: %s", result)
	}
	n, stage, _ := f.Snapshot()
	if n != 1 || stage != 3 || f.Calls.Load() != 1 {
		t.Fatalf("ASSERT_IDENTICAL_SINGLE_GRANT: n=%d stage=%d calls=%d", n, stage, f.Calls.Load())
	}
	if !w.child.cleanupJoined() {
		t.Fatal("ASSERT_BASE_CACHE_RECONCILED")
	}
	m.mu.Lock()
	r := m.sessions[id]
	retired, reap := r.retired, r.reap
	m.mu.Unlock()
	if retired == nil || reap != nil || retired.child != r.process {
		t.Fatal("ASSERT_RETIRED_PUBLICATION")
	}
	stop := m.Stop(context.Background(), id, "overlay-final-stop")
	if stop.Failure != "" {
		t.Fatalf("FINAL_STOP: %+v", stop)
	}
	if !stop.Noop || stop.State != session.Poisoned || f.Stops.Load() != 1 || f.Closes.Load() != 1 {
		t.Fatalf("ASSERT_LIFECYCLE_NO_EXTRA_CLEANUP: %+v stops=%d closes=%d", stop, f.Stops.Load(), f.Closes.Load())
	}
	// The successor is an inert existing reference child: exercise actual
	// runLifecycle retired-observation reuse without starting readiness or OS I/O.
	m.mu.Lock()
	m.starter = &sequenceStarter{children: []Child{referenceChild{}}}
	m.mu.Unlock()
	restart := m.Restart(context.Background(), id, "overlay-restart")
	if restart.Failure != "" || restart.IntentID == "" {
		t.Fatalf("ASSERT_RESTART_ACCEPTED: %+v", restart)
	}
	terminal := waitOperation(t, m, restart.IntentID, OperationComplete)
	if terminal.Failure != "" || !terminal.cleanupPrivateV2.RetiredTransportReused || f.Stops.Load() != 1 || f.Closes.Load() != 1 {
		t.Fatal("ASSERT_RETIRED_LIFECYCLE_REUSED")
	}
}
func TestDiscoveryGrantOverlayWaiterAndExpiry(t *testing.T) {
	for _, expire := range []bool{false, true} {
		t.Run(map[bool]string{false: "cancel", true: "expire"}[expire], func(t *testing.T) {
			m, w, f, id, cancel := discoveryOverlaySetup(t, 2)
			result := overlayBegin(m, id)
			overlayAwait(t, f.Entered)
			n, stage, deadline := f.Snapshot()
			if n != 1 || stage != 1 {
				t.Fatal("ASSERT_PARENT_ONLY_STAGE")
			}
			ctx, stop := context.WithCancel(context.Background())
			stop()
			if m.reconcileFailedReap(ctx, id) != session.SessionReapIncomplete {
				t.Fatal("ASSERT_WAITER_RESULT")
			}
			n, _, _ = f.Snapshot()
			if n != 1 {
				t.Fatal("ASSERT_WAITER_ZERO_DEBIT")
			}
			if expire {
				f.Expire()
			} else {
				cancel()
			}
			close(f.Release)
			if overlayResult(t, result) != "" || !w.child.cleanupJoined() {
				t.Fatal("ASSERT_RESERVED_CONSUMPTION_AFTER_WINDOW_END")
			}
			n, stage, after := f.Snapshot()
			if n != 1 || stage != 3 || (!expire && !deadline.Equal(after)) || (expire && !after.Before(deadline)) {
				t.Fatal("ASSERT_NO_DEADLINE_RENEWAL")
			}
			if _, err := f.Process.ReserveReapExportV1(1); err == nil {
				t.Fatal("ASSERT_NEW_RESERVATION_REFUSED")
			}
		})
	}
}
func TestDiscoveryGrantOverlayWrongOwner(t *testing.T) {
	for _, kind := range []string{"manager", "session", "record", "unbound-record", "generation", "outer", "underlying"} {
		t.Run(kind, func(t *testing.T) {
			m, w, f, id, _ := discoveryOverlaySetup(t, 2)
			m.mu.Lock()
			r := m.sessions[id]
			originalProcess := r.process
			originalID := r.record.SessionID
			originalGeneration := r.record.Generation
			originalReapGeneration := r.reap.generation
			originalBase := w.child.wireChild
			target := m
			targetID := id
			switch kind {
			case "manager":
				target = &Manager{sessions: map[string]*runtimeSession{id: r}}
			case "session":
				targetID = "foreign"
				m.sessions[targetID] = r
			case "record":
				copy := *r
				m.sessions[id] = &copy
			case "unbound-record":
				copy := *r
				copy.discoveryGrant = nil
				m.sessions[id] = &copy
			case "generation":
				r.record.Generation++
				r.reap.generation++
			case "outer":
				r.process = w.child
				r.reap.child = w.child
			case "underlying":
				w.child.wireChild = &managedprocess.Process{}
			}
			m.mu.Unlock()
			if target.reconcileFailedReap(context.Background(), targetID) != session.SessionReapIncomplete {
				t.Fatal("ASSERT_WRONG_OWNER_REFUSED")
			}
			n, _, _ := f.Snapshot()
			if n != 0 || f.Calls.Load() != 0 {
				t.Fatal("ASSERT_WRONG_OWNER_ZERO_DEBIT")
			}
			m.mu.Lock()
			delete(m.sessions, "foreign")
			m.sessions[id] = r
			r.process = originalProcess
			r.reap.child = originalProcess
			r.record.SessionID = originalID
			r.record.Generation = originalGeneration
			r.reap.generation = originalReapGeneration
			w.child.wireChild = originalBase
			m.mu.Unlock()
			close(f.Release)
			if m.reconcileFailedReap(context.Background(), id) != "" {
				t.Fatal("ASSERT_LEGITIMATE_OWNER_NOT_BURNED")
			}
		})
	}
}

type overlayWaitContext struct {
	context.Context
	once    sync.Once
	entered chan struct{}
}

func (c *overlayWaitContext) Done() <-chan struct{} {
	c.once.Do(func() { close(c.entered) })
	return c.Context.Done()
}
func TestDiscoveryGrantOverlayConcurrentWaiter(t *testing.T) {
	m, _, f, id, _ := discoveryOverlaySetup(t, 2)
	owner := overlayBegin(m, id)
	overlayAwait(t, f.Entered)
	ctx := &overlayWaitContext{Context: context.Background(), entered: make(chan struct{})}
	waiter := make(chan session.Failure, 1)
	go func() { waiter <- m.reconcileFailedReap(ctx, id) }()
	overlayAwait(t, ctx.entered)
	n, _, _ := f.Snapshot()
	if n != 1 || f.Calls.Load() != 1 {
		t.Fatal("ASSERT_CONCURRENT_WAITER_ZERO_DEBIT")
	}
	close(f.Release)
	if overlayResult(t, owner) != "" || overlayResult(t, waiter) != "" {
		t.Fatal("ASSERT_CONCURRENT_WAITER_SETTLES")
	}
}
func TestDiscoveryGrantOverlayReplacementBeforeDispatch(t *testing.T) {
	m, _, f, id, _ := discoveryOverlaySetup(t, 2)
	m.mu.Lock()
	old := m.sessions[id]
	replacement := *old
	started := make(chan struct{})
	result := make(chan session.Failure, 1)
	go func() { close(started); result <- m.reconcileFailedReap(context.Background(), id) }()
	overlayAwait(t, started)
	m.sessions[id] = &replacement
	m.mu.Unlock()
	if overlayResult(t, result) != session.SessionReapIncomplete {
		t.Fatal("ASSERT_PRE_DISPATCH_REPLACEMENT_REFUSED")
	}
	n, _, _ := f.Snapshot()
	if n != 0 || f.Calls.Load() != 0 {
		t.Fatal("ASSERT_PRE_DISPATCH_ZERO_DEBIT")
	}
	m.mu.Lock()
	m.sessions[id] = old
	m.mu.Unlock()
	close(f.Release)
	if m.reconcileFailedReap(context.Background(), id) != "" {
		t.Fatal("ASSERT_PRE_DISPATCH_LEGITIMATE_OWNER")
	}
}

func TestDiscoveryGrantOverlayReplacementAfterDispatch(t *testing.T) {
	m, w, f, id, _ := discoveryOverlaySetup(t, 2)
	result := overlayBegin(m, id)
	overlayAwait(t, f.Entered)
	m.mu.Lock()
	old := m.sessions[id]
	state := old.reap
	replacement := &runtimeSession{record: old.record, process: old.process}
	m.sessions[id] = replacement
	m.mu.Unlock()
	close(f.Release)
	if overlayResult(t, result) != session.SessionReapIncomplete {
		t.Fatal("ASSERT_STALE_COMPLETION_REFUSED")
	}
	if replacement.retired != nil || replacement.reap != nil || state.running {
		t.Fatal("ASSERT_NO_REPLACEMENT_PUBLICATION")
	}
	overlayAwait(t, state.done)
	n, stage, _ := f.Snapshot()
	if n != 1 || stage != 3 || !w.child.cleanupJoined() {
		t.Fatal("ASSERT_OLD_CLEANUP_FINISHES")
	}
}
func TestDiscoveryGrantOverlayDenials(t *testing.T) {
	for _, childDenial := range []bool{false, true} {
		t.Run(map[bool]string{false: "reserve", true: "child"}[childDenial], func(t *testing.T) {
			m, _, f, id, _ := discoveryOverlaySetup(t, 1)
			if childDenial {
				f.Deny.Store(true)
			} else {
				f.Expire()
			}
			close(f.Release)
			if m.reconcileFailedReap(context.Background(), id) != session.SessionReapIncomplete {
				t.Fatal("ASSERT_DENIAL_RESULT")
			}
			m.mu.Lock()
			s := m.sessions[id].reap
			running, done := s.running, s.done
			m.mu.Unlock()
			if running {
				t.Fatal("ASSERT_DENIAL_SETTLES")
			}
			n, _, _ := f.Snapshot()
			if childDenial {
				overlayAwait(t, done)
				if n != 1 || f.Calls.Load() != 1 {
					t.Fatal("ASSERT_CHILD_DENIAL_ONCE")
				}
			} else if done != nil || n != 0 || f.Calls.Load() != 0 {
				t.Fatal("ASSERT_RESERVE_DENIAL_NO_EFFECTS")
			}
		})
	}
}
func TestDiscoveryGrantOverlayMethodSets(t *testing.T) {
	for _, child := range []wireChild{&managedprocess.Process{}} {
		w := refusal53Window()
		s := privateDiscoveryStarter{next: &sequenceStarter{children: []Child{child}}, window: w}
		got, _ := s.Start(context.Background(), managedprocess.Spec{})
		if _, ok := got.(*privateDiscoveryChild); !ok {
			t.Fatal("ASSERT_PLAIN_BASE_TYPE")
		}
		if _, ok := got.(linuxReapExportReserverV1); ok {
			t.Fatal("ASSERT_PLAIN_NO_V1_METHODS")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	f := managedprocess.NewDiscoveryGrantOverlayFixture(ctx, 1)
	f.Unbind()
	w := refusal53Window()
	s := privateDiscoveryStarter{next: &sequenceStarter{children: []Child{f.Process}}, window: w}
	got, _ := s.Start(context.Background(), managedprocess.Spec{})
	if _, ok := got.(linuxReapExportReserverV1); ok {
		t.Fatal("ASSERT_UNBOUND_NO_V1_METHODS")
	}
	n, _, _ := f.Snapshot()
	if n != 0 {
		t.Fatal("ASSERT_UNBOUND_SELECTION_NO_DEBIT")
	}
}

func TestDiscoveryGrantOverlayBoundQuery(t *testing.T) {
	for _, kind := range []string{"configured", "process", "profile", "issuer-profile", "manager", "generation", "policy"} {
		t.Run(kind, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			f := managedprocess.NewDiscoveryGrantOverlayFixture(ctx, 1)
			if !f.Process.LinuxExportReservationBoundV1() {
				t.Fatal("ASSERT_BOUND_QUERY_TRUE")
			}
			restore := f.CorruptBinding(kind)
			if f.Process.LinuxExportReservationBoundV1() {
				t.Fatal("ASSERT_BOUND_QUERY_IDENTITY")
			}
			restore()
			n, stage, _ := f.Snapshot()
			if !f.Process.LinuxExportReservationBoundV1() || n != 0 || stage != 0 {
				t.Fatal("ASSERT_BOUND_QUERY_NO_DEBIT")
			}
		})
	}
}

type overlayLegacyWire struct{ *reapJoinChild }

func (*overlayLegacyWire) Stdin() io.WriteCloser { return nil }
func (*overlayLegacyWire) Stdout() io.ReadCloser { return nil }
func TestDiscoveryGrantOverlayLegacyFallback(t *testing.T) {
	legacy := &overlayLegacyWire{newReapJoinChild()}
	legacy.join <- completedReapObservation()
	w := refusal53Window()
	s := privateDiscoveryStarter{next: &sequenceStarter{children: []Child{legacy}}, window: w}
	c, _ := s.Start(context.Background(), managedprocess.Spec{})
	if _, ok := c.(linuxReapExportReserverV1); ok {
		t.Fatal("ASSERT_LEGACY_NO_V1")
	}
	if c.(reapReconciler).ReconcileReap(context.Background()).Death.Reap.Kind != managedprocess.ReapComplete || legacy.joins.Load() != 1 {
		t.Fatal("ASSERT_LEGACY_FALLBACK")
	}
}

func TestDiscoveryGrantOverlayFailedStartBinding(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	f := managedprocess.NewDiscoveryGrantOverlayFixture(ctx, 1)
	w := refusal53Window()
	w.ctx = ctx
	m, err := New(Config{Limits: Limits{MaxSessions: 1, MaxRequests: 2, MaxChildren: 2, MaxCancels: 2, MaxTombstones: 2, MaxObservations: 64, MaxOperations: 16}, Starter: privateDiscoveryStarter{next: &sequenceStarter{children: []Child{f.Process}}, window: w}, transientIdentityRandom: bytes.NewReader(nil)})
	if err != nil {
		t.Fatal(err)
	}
	w.manager = m
	started := m.Start(context.Background(), StartRequest{Profile: profile(t)})
	if started.Failure == "" {
		t.Fatal("ASSERT_ENTROPY_REFUSED")
	}
	m.mu.Lock()
	r := m.sessions[started.SessionID]
	bound := r != nil && r.discoveryGrant != nil && r.discoveryGrant.exactOwnerLocked(m, r, started.SessionID)
	m.mu.Unlock()
	if !bound || f.Stops.Load() != 1 || f.Closes.Load() != 1 {
		t.Fatal("ASSERT_FAILED_START_BOUND_BEFORE_PUBLICATION")
	}
	n, _, _ := f.Snapshot()
	if n != 0 {
		t.Fatal("ASSERT_FAILED_START_NO_GRANT_DEBIT")
	}
}

func TestDiscoveryGrantOverlayAccounting(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	f := managedprocess.NewDiscoveryGrantOverlayFixture(ctx, 1)
	frame := func(body string) string { return fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(body), body) }
	f.SetStdout([]byte(frame(`{"jsonrpc":"2.0","id":1,"result":{"capabilities":{"documentSymbolProvider":true}}}`) + frame(`{"jsonrpc":"2.0","id":1,"result":[]}`)))
	w := refusal53Window()
	w.ctx = ctx
	if !w.prepayResponseFacts() {
		t.Fatal("FACTS_PREPAY")
	}
	m, err := New(Config{Limits: Limits{MaxSessions: 1, MaxRequests: 2, MaxChildren: 2, MaxCancels: 2, MaxTombstones: 2, MaxObservations: 64, MaxOperations: 16}, Starter: privateDiscoveryStarter{next: &sequenceStarter{children: []Child{f.Process}}, window: w}})
	if err != nil {
		t.Fatal(err)
	}
	w.manager = m
	started := m.Start(context.Background(), StartRequest{Profile: profile(t)})
	if started.Failure != "" {
		t.Fatal(started.Failure)
	}
	w.mu.Lock()
	before := w.remaining
	w.mu.Unlock()
	r := m.BeginReadiness(ctx, started.SessionID, 1, time.Now().Add(time.Second))
	ready, _ := m.WaitReadiness(ctx, r.ID)
	if ready.State != ReadinessReady {
		t.Fatalf("ASSERT_VARIANT_READINESS: %+v", ready)
	}
	result := m.RoundTrip(ctx, RoundTripRequest{SessionID: started.SessionID, Generation: 1, Method: "textDocument/documentSymbol", Params: []byte(`{"textDocument":{"uri":"file:///workspace/x.go"}}`), Deadline: time.Now().Add(time.Second), MaxBytes: 4096, MaxMessages: 4})
	if result.Failure != "" || string(result.Result) != "[]" {
		t.Fatalf("ASSERT_VARIANT_ROUNDTRIP: %+v", result)
	}
	w.mu.Lock()
	after := w.remaining
	count := w.responseFacts.Count
	w.mu.Unlock()
	if after.Requests >= before.Requests || after.ResponseBytes >= before.ResponseBytes || after.Work >= before.Work || count != 1 {
		t.Fatal("ASSERT_VARIANT_ACCOUNTING")
	}
	// No native resource exists. Finish the original once-only inert cleanup.
	w.child.Teardown(ctx)
	w.child.Close()
}
