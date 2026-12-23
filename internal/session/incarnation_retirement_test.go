package session

import "testing"

func TestRetireStoppedLifecycleRequiresExactTerminalIntent(t *testing.T) {
	m, err := NewManager(ManagerConfig{MaxSessions: 1})
	if err != nil {
		t.Fatal(err)
	}
	m.RegisterLifecycle("same", 1, Ready, false)
	if m.Admit("same", 0).Kind != AdmissionFree {
		t.Fatal("admit")
	}
	stop := m.Lifecycle(LifecycleRequest{SessionID: "same", Generation: 1, Operation: LifecycleStop, CallerID: "first", ChildRisk: true})
	if m.RetireStoppedLifecycle("same", 1, stop.IntentID) {
		t.Fatal("retired before observed completion")
	}
	completed := m.CompleteSimulatedLifecycle("same", stop.IntentID, true, true, false)
	if completed.Failure != "" || completed.State != Stopped {
		t.Fatal(completed)
	}
	for _, bad := range []struct {
		generation uint64
		intent     string
	}{{2, stop.IntentID}, {1, "foreign"}, {1, ""}} {
		if m.RetireStoppedLifecycle("same", bad.generation, bad.intent) {
			t.Fatal("inexact retirement", bad)
		}
	}
	before := len(m.LifecycleLedger())
	if !m.RetireStoppedLifecycle("same", 1, stop.IntentID) || m.RetireStoppedLifecycle("same", 1, stop.IntentID) {
		t.Fatal("retirement not exact once")
	}
	if len(m.LifecycleLedger()) != before+1 {
		t.Fatal("historical ledger lost")
	}
	m.RegisterLifecycle("same", 1, Initializing, false)
	if m.Admit("same", 0).Kind != AdmissionFree {
		t.Fatal("fresh admission")
	}
	if m.RetireStoppedLifecycle("same", 1, stop.IntentID) {
		t.Fatal("old intent retired fresh same-number generation")
	}
	if ready := m.ObserveInitialization("same", 1, true); ready.State != Ready || ready.Failure != "" {
		t.Fatal(ready)
	}
	// The old intent must also fail when the successor is itself stopped.
	next := m.Lifecycle(LifecycleRequest{SessionID: "same", Generation: 1, Operation: LifecycleStop, CallerID: "second", ChildRisk: true})
	m.CompleteSimulatedLifecycle("same", next.IntentID, true, true, false)
	if next.IntentID == stop.IntentID || m.RetireStoppedLifecycle("same", 1, stop.IntentID) {
		t.Fatal("old stop removed stopped successor")
	}
	if !m.RetireStoppedLifecycle("same", 1, next.IntentID) {
		t.Fatal("current stopped successor not retired")
	}
}
