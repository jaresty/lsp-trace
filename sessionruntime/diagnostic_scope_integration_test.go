package sessionruntime

import (
	"context"
	"lsp-trace/internal/manageddiagnostic"
	"lsp-trace/internal/managedprocess"
	"testing"
	"time"
)

func diagnosticScopeFixture(t *testing.T) (*Manager, DiagnosticGenerationHandle) {
	t.Helper()
	m := &Manager{limits: Limits{MaxOperations: 1, MaxObservations: 1}, now: time.Now, diagnosticOwner: newDiagnosticOperationOwner(), sessions: make(map[string]*runtimeSession), workerDone: make(chan struct{}, 1)}
	g, activationErr := m.newDiagnosticGeneration("attempt", "session", 1)
	if activationErr != nil {
		t.Fatal(activationErr)
	}
	m.sessions["session"] = &runtimeSession{attemptID: "attempt", diagnosticGeneration: g}
	return m, g
}
func diagnosticTestScope(t *testing.T, m *Manager, g DiagnosticGenerationHandle) (context.Context, *DiagnosticScope) {
	t.Helper()
	ctx, s, err := m.WithDiagnosticScope(context.Background(), g, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Abandon)
	return ctx, s
}
func diagnosticTestSnapshot(t *testing.T, m *Manager, attempt string, g DiagnosticGenerationHandle, h DiagnosticOperationHandle) DiagnosticSnapshotSet {
	t.Helper()
	set, ok := m.DiagnosticSnapshotSetFor(manageddiagnostic.StartupAttemptID(attempt), g, []DiagnosticOperationHandle{h}, 64)
	if !ok {
		t.Fatal("closed quiesced source unavailable", attempt)
	}
	return set
}

func TestDiagnosticScopeIsolationAndConsumingCopy(t *testing.T) {
	m, g := diagnosticScopeFixture(t)
	ctx, a := diagnosticTestScope(t, m, g)
	ctxB, b := diagnosticTestScope(t, m, g)
	h, r := m.newDiagnosticOperation(ctx, g, managedprocess.Identity{})
	hb, rb := m.newDiagnosticOperation(ctxB, g, managedprocess.Identity{})
	method := []byte("method")
	m.describeDiagnosticOperation(h, string(method), "file:///scope", SessionMetadata{ProviderName: "provider"})
	method[0] = 'x'
	ownerFinish(t, r)
	ownerFinish(t, rb)
	if _, ok := m.DiagnosticSnapshotSetFor("foreign-attempt", g, []DiagnosticOperationHandle{h}, 64); ok {
		t.Fatal("foreign attempt certified otherwise valid source")
	}
	if _, ok := m.DiagnosticSnapshotSetFor("attempt", g, []DiagnosticOperationHandle{h, hb}, 64); ok {
		t.Fatal("cross-scope source certified")
	}
	if _, err := a.scope.release(hb.ref); err == nil {
		t.Fatal("foreign release")
	}
	set := diagnosticTestSnapshot(t, m, "attempt", g, h)
	ownerRequireCleared(t, m.diagnosticOwner, h.ref, diagnosticControlReleased)
	view := set.Operations()
	view[0].Method = "changed"
	view[0].Events.Events[0].Code = 65535
	if got := set.Operations()[0]; got.Method != "method" || got.Initialize.ProviderName != "provider" || got.Events.Events[0].Code == 65535 {
		t.Fatal("copied metadata/event alias")
	}
	if _, ok := m.DiagnosticSnapshotSetFor("attempt", g, []DiagnosticOperationHandle{h}, 64); ok {
		t.Fatal("consumed source resurrected")
	}
	a.Abandon()
	if hb.ref.control.state != diagnosticControlClosed {
		t.Fatal("other scope released")
	}
	b.Abandon()
	ownerRequireCleared(t, m.diagnosticOwner, hb.ref, diagnosticControlReleased)
}

func TestDiagnosticScopeShutdownRetainsLateProducer(t *testing.T) {
	m, g := diagnosticScopeFixture(t)
	ctx, _ := diagnosticTestScope(t, m, g)
	h, r := m.newDiagnosticOperation(ctx, g, managedprocess.Identity{})
	m.describeDiagnosticOperation(h, "active", "file:///active", SessionMetadata{})
	if err := r.Terminal(diagnosticEventTerminalFailure); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.DiagnosticSnapshotSetFor("attempt", g, []DiagnosticOperationHandle{h}, 64); ok {
		t.Fatal("terminal mistaken for quiescence")
	}
	if err := m.Shutdown(context.Background()); err == nil {
		t.Fatal("shutdown fabricated producer completion")
	}
	if h.ref.control.metadata.Method != "active" || len(m.diagnosticOwner.owned) != 1 {
		t.Fatal("active producer backing freed")
	}
	if !r.FinishProducer() || r.FinishProducer() {
		t.Fatal("producer completion not exact once")
	}
	ownerRequireCleared(t, m.diagnosticOwner, h.ref, diagnosticControlReleased)
	if err := m.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestDiagnosticScopeDoesNotInheritRuntimeLimits(t *testing.T) {
	m, g := diagnosticScopeFixture(t)
	if h, r := m.newDiagnosticOperation(context.Background(), g, managedprocess.Identity{}); h != (DiagnosticOperationHandle{}) || r.owner != nil || len(m.diagnosticOwner.owned) != 0 || m.diagnosticOwner.next != 0 {
		t.Fatal("no-scope allocated event or metadata control")
	}
	ctx, s := diagnosticTestScope(t, m, g)
	for i := 0; i < 2; i++ {
		h, r := m.newDiagnosticOperation(ctx, g, managedprocess.Identity{})
		ownerFinish(t, r)
		if len(h.ref.control.events) != 2 || h.ref.control.omitted != 0 {
			t.Fatal("normalized observation limit inherited")
		}
	}
	if len(m.diagnosticOwner.owned) != 2 {
		t.Fatal("normalized operation limit inherited")
	}
	s.Abandon()
	if len(m.diagnosticOwner.owned) != 0 {
		t.Fatal("scope cleanup")
	}
}

func TestDiagnosticScopeB4LeaseIndependence(t *testing.T) {
	for _, mode := range []string{"no-scope", "diagnostic-first", "b4-first"} {
		t.Run(mode, func(t *testing.T) {
			f := newFullP1Fixture(t)
			g := f.m.sessions[f.req.SessionID].diagnosticGeneration
			ctx := context.Background()
			var scope *DiagnosticScope
			if mode != "no-scope" {
				ctx, scope = diagnosticTestScope(t, f.m, g)
			}
			result, lease := f.m.RoundTripPrivateB4(ctx, f.req, f.owner)
			if result.Failure != "" || lease == (B4DefinitionLease{}) {
				t.Fatal("B4 request", result.Failure)
			}
			account := f.m.privateB4ReservationLockedForTest(lease.token).explicitBytes
			before := account.snapshot()
			if before.Live == 0 {
				t.Fatal("unrelated B4 leases missing")
			}
			if mode == "no-scope" {
				if result.DiagnosticOperation != (DiagnosticOperationHandle{}) || len(f.m.diagnosticOwner.owned) != 0 {
					t.Fatal("B4 default-off captured")
				}
			}
			if mode == "diagnostic-first" {
				scope.Abandon()
				ownerRequireCleared(t, f.m.diagnosticOwner, result.DiagnosticOperation.ref, diagnosticControlReleased)
				if account.snapshot() != before {
					t.Fatal("scope changed unrelated B4 leases")
				}
			}
			selection := f.selectionBase
			selection.Key = result.Key
			if _, status := consumePrivateB4SnapshotForTest(f.m, lease, selection); status != PrivateB4Selected {
				t.Fatal("capture consume", status)
			}
			request, _ := result.PrivateB4RequestFrameLease()
			response, _ := result.PrivateB4ResponseFrameLease()
			token, _ := result.PrivateB4ResultLease()
			request.Release()
			response.Release()
			token.Release()
			if account.snapshot().Live != 0 {
				t.Fatal("B4 terminal retained unrelated leases", account.snapshot())
			}
			if mode == "b4-first" {
				if result.DiagnosticOperation.ref.control.state != diagnosticControlClosed {
					t.Fatal("B4 terminal discarded diagnostic source")
				}
				set := diagnosticTestSnapshot(t, f.m, string(g.session.attemptID), g, result.DiagnosticOperation)
				if len(set.Operations()) != 1 {
					t.Fatal("diagnostic unavailable after B4 terminal")
				}
				ownerRequireCleared(t, f.m.diagnosticOwner, result.DiagnosticOperation.ref, diagnosticControlReleased)
			}
		})
	}
}

func TestDiagnosticScopeManagerCopyLinearizesGeneration(t *testing.T) {
	first := &blockingChild{release: make(chan struct{})}
	starter := &sequenceStarter{children: []Child{first, referenceChild{}}}
	m, err := New(Config{Limits: Limits{MaxSessions: 1, MaxRequests: 1, MaxChildren: 1, MaxCancels: 1, MaxTombstones: 1, MaxObservations: 16, MaxOperations: 2}, Starter: starter})
	if err != nil {
		t.Fatal(err)
	}
	started := m.Start(context.Background(), StartRequest{Profile: profile(t)})
	if started.Failure != "" {
		t.Fatal(started.Failure)
	}
	g := started.DiagnosticGeneration
	ctx, s := diagnosticTestScope(t, m, g)
	h, r := m.newDiagnosticOperation(ctx, g, managedprocess.Identity{})
	ownerFinish(t, r)
	stale, late := m.newDiagnosticOperation(ctx, g, managedprocess.Identity{})
	ownerFinish(t, late)
	entered, release := make(chan struct{}), make(chan struct{})
	m.diagnosticOwner.beforeSnapshotCopy = func() { close(entered); <-release }
	done := make(chan DiagnosticSnapshotSet, 1)
	go func() {
		set, _ := m.DiagnosticSnapshotSetFor(started.AttemptID, g, []DiagnosticOperationHandle{h}, 64)
		done <- set
	}()
	<-entered
	if m.mu.TryLock() {
		m.mu.Unlock()
		close(release)
		<-done
		close(first.release)
		t.Fatal("actual Manager generation transition not excluded")
	}
	restartID := make(chan string, 1)
	go func() {
		accepted := m.Restart(context.Background(), started.SessionID, "diagnostic-copy")
		restartID <- accepted.IntentID
	}()
	close(release)
	set := <-done
	if !set.Certified() {
		t.Fatal("copy failed")
	}
	id := <-restartID
	if id == "" {
		close(first.release)
		t.Fatal("actual restart not accepted")
	}
	close(first.release)
	waitOperation(t, m, id, OperationComplete)
	records := m.Records()
	if len(records) != 1 || records[0].Generation != 2 || starter.Starts() != 2 {
		t.Fatal("actual successor not installed", records)
	}
	if _, ok := m.DiagnosticSnapshotSetFor(started.AttemptID, g, []DiagnosticOperationHandle{stale}, 64); ok {
		t.Fatal("restart-first certified otherwise valid source")
	}
	if stale.ref.control.state != diagnosticControlClosed {
		t.Fatal("refusal destroyed unconsumed source")
	}
	if _, _, err := m.WithDiagnosticScope(context.Background(), g, nil); err == nil {
		t.Fatal("old generation admitted")
	}
	if !set.Certified() || len(set.Operations()) != 1 {
		t.Fatal("restart changed immutable copied evidence")
	}
	s.Abandon()
	ownerRequireCleared(t, m.diagnosticOwner, stale.ref, diagnosticControlReleased)
	if err := m.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
}
