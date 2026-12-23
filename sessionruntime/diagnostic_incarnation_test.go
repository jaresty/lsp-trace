package sessionruntime

import (
	"context"
	"encoding/json"
	"lsp-trace/internal/managedprocess"
	"lsp-trace/internal/session"
	"testing"
	"time"
)

func TestDiagnosticActivationFailureIsExplicitOptionalUnavailability(t *testing.T) {
	m, err := New(Config{Limits: Limits{MaxSessions: 1, MaxRequests: 1, MaxChildren: 1, MaxCancels: 1, MaxTombstones: 1, MaxObservations: 8, MaxOperations: 2}, Starter: oneChildStarter{newRoundTripChild("references-null")}})
	if err != nil {
		t.Fatal(err)
	}
	// Controlled owner admission failure, independent of public startup.
	m.diagnosticOwner.abandonAll()
	started := m.Start(context.Background(), StartRequest{Profile: profile(t)})
	if started.Failure != "" || started.Generation != 1 {
		t.Fatal("optional diagnostic failure changed public startup", started)
	}
	if started.DiagnosticGeneration.session.capability != nil || m.sessions[started.SessionID].diagnosticFailure == nil {
		t.Fatal("activation failure silently issued a capability")
	}
	if _, scope, err := m.WithDiagnosticScope(context.Background(), started.DiagnosticGeneration, nil); err != errDiagnosticRef || scope != nil {
		t.Fatal("scope did not report activation failure", err)
	}
	if h, r := m.newDiagnosticOperation(context.Background(), started.DiagnosticGeneration, managedprocess.Identity{}); h != (DiagnosticOperationHandle{}) || r.owner != nil || len(m.diagnosticOwner.owned) != 0 {
		t.Fatal("unavailable diagnostics allocated storage")
	}
	stop := m.Stop(context.Background(), started.SessionID, "activation-failure-cleanup")
	waitOperation(t, m, stop.IntentID, OperationComplete)
	if err := m.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestDiagnosticScopeActualStopFreshStart(t *testing.T) {
	starter := &sequenceStarter{children: []Child{newRoundTripChild("references-null"), newRoundTripChild("references-null")}}
	m, err := New(Config{Limits: Limits{MaxSessions: 1, MaxRequests: 1, MaxChildren: 2, MaxCancels: 2, MaxTombstones: 4, MaxObservations: 16, MaxOperations: 4}, Starter: starter})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := m.Shutdown(context.Background()); err != nil {
			t.Error(err)
		}
	})
	req := StartRequest{Profile: profile(t)}
	start := func() StartResult {
		s := m.Start(context.Background(), req)
		if s.Failure != "" {
			t.Fatal(s.Failure)
		}
		return s
	}
	run := func(ctx context.Context, s StartResult) DiagnosticOperationHandle {
		result := m.RoundTrip(ctx, RoundTripRequest{SessionID: s.SessionID, Generation: s.Generation, Method: "test/method", Params: json.RawMessage(`{"x":1}`), Deadline: time.Now().Add(time.Second), MaxMessages: 3, MaxBytes: 4096})
		if result.Failure != "" {
			t.Fatal(result.Failure)
		}
		return result.DiagnosticOperation
	}
	first := start()
	oldCtx, oldScope := diagnosticTestScope(t, m, first.DiagnosticGeneration)
	if ready := m.ObserveInitialization(first.SessionID, first.Generation, true); ready.State != session.Ready {
		t.Fatal(ready)
	}
	copiedHandle := run(oldCtx, first)
	copied := diagnosticTestSnapshot(t, m, string(first.AttemptID), first.DiagnosticGeneration, copiedHandle)
	before := copied.Operations()[0]
	oldHandle := run(oldCtx, first)
	// A delayed producer retains storage independently of completed transport work.
	lateHandle, late := m.newDiagnosticOperation(oldCtx, first.DiagnosticGeneration, managedprocess.Identity{})
	t.Cleanup(func() { late.FinishProducer(); oldScope.Abandon() })
	stopped := m.Stop(context.Background(), first.SessionID, "diagnostic-incarnation-stop")
	if stopped.Failure != "" || stopped.IntentID == "" {
		t.Fatal(stopped)
	}
	waitOperation(t, m, stopped.IntentID, OperationComplete)
	second := start()
	if second.SessionID != first.SessionID || second.Generation != 1 || second.AttemptID == first.AttemptID {
		t.Fatal("fixture did not create a fresh same-profile incarnation")
	}
	ctx, scope, err := m.WithDiagnosticScope(context.Background(), second.DiagnosticGeneration, nil)
	if err != nil {
		late.FinishProducer()
		t.Fatalf("fresh Start succeeded but diagnostic scope unavailable: %v", err)
	}
	defer scope.Abandon()
	if ready := m.ObserveInitialization(second.SessionID, second.Generation, true); ready.State != session.Ready {
		t.Fatal("fresh incarnation lifecycle registration", ready)
	}
	if m.diagnosticOwner.retire(first.DiagnosticGeneration) {
		t.Fatal("late old diagnostic retirement removed new incarnation")
	}
	if m.algebra.RetireStoppedLifecycle(first.SessionID, first.Generation, stopped.IntentID) {
		t.Fatal("late old lifecycle retirement removed new incarnation")
	}
	if second.DiagnosticGeneration == first.DiagnosticGeneration {
		t.Fatal("incarnation capability reused")
	}
	if _, _, err := m.WithDiagnosticScope(context.Background(), first.DiagnosticGeneration, nil); err == nil {
		t.Fatal("old generation scope admitted")
	}
	for _, g := range []DiagnosticGenerationHandle{first.DiagnosticGeneration, second.DiagnosticGeneration} {
		if h, r := m.newDiagnosticOperation(oldCtx, g, managedprocess.Identity{}); h != (DiagnosticOperationHandle{}) || r.owner != nil {
			t.Fatal("old scoped context admitted")
		}
	}
	if _, ok := m.DiagnosticSnapshotSetFor(first.AttemptID, first.DiagnosticGeneration, []DiagnosticOperationHandle{oldHandle}, 64); ok {
		t.Fatal("old source certified")
	}
	if run(context.Background(), second) != (DiagnosticOperationHandle{}) {
		t.Fatal("unscoped operation captured")
	}
	newHandle := run(ctx, second)
	if err := late.Terminal(diagnosticEventTerminalFailure); err != nil {
		t.Fatal(err)
	}
	if !late.FinishProducer() {
		t.Fatal("late producer finish")
	}
	oldScope.Abandon()
	ownerRequireCleared(t, m.diagnosticOwner, lateHandle.ref, diagnosticControlReleased)
	ownerRequireCleared(t, m.diagnosticOwner, oldHandle.ref, diagnosticControlReleased)
	_ = diagnosticTestSnapshot(t, m, string(second.AttemptID), second.DiagnosticGeneration, newHandle)
	after := copied.Operations()[0]
	if after.Method != before.Method || len(after.Events.Events) != len(before.Events.Events) || after.Events.Events[0] != before.Events.Events[0] {
		t.Fatal("fresh incarnation changed historical copy")
	}
	m.diagnosticOwner.mu.Lock()
	current := m.diagnosticOwner.current[second.SessionID]
	count := len(m.diagnosticOwner.current)
	owned := len(m.diagnosticOwner.owned)
	m.diagnosticOwner.mu.Unlock()
	if current != second.DiagnosticGeneration || count != 1 || owned != 0 {
		t.Fatal("stale cleanup changed current incarnation or retained controls", count, owned)
	}
	stop2 := m.Stop(context.Background(), second.SessionID, "diagnostic-incarnation-stop-2")
	waitOperation(t, m, stop2.IntentID, OperationComplete)
	if len(m.diagnosticOwner.current) != 0 {
		t.Fatal("completed Stop retained current incarnation")
	}
}
