package sessionruntime

import (
	"lsp-trace/internal/managedprocess"
	"lsp-trace/internal/session"
)

// retirementCompletion is the one adapter for ordinary, private and late-reap
// outcomes. It never derives containment from an owned process or zero census.
func retirementCompletion(t managedprocess.TeardownObservation, r managedprocess.ResourceObservation, readersJoined bool) session.LifecycleCompletion {
	death := t.Death.Reap.Kind == managedprocess.ReapComplete && t.Death.Reap.Err == nil && (t.Death.Kind == managedprocess.DeathExited || t.Death.Kind == managedprocess.DeathSignaled)
	resources := r.Kind == managedprocess.ResourcesClosed && r.Err == nil
	stderr := (t.StderrJoined || t.NoOSProcessJoined) && t.Death.StderrDelivery.Err == nil
	ioOK := readersJoined && resources && t.Death.StdoutDelivery.Err == nil
	o := session.LifecycleCompletion{ShutdownComplete: true, UnsafeIOAbsent: ioOK, TerminateSucceeded: death, DeathObserved: death, StderrDrainComplete: stderr, Reaped: death, InitializationPending: true}
	c := t.Census
	empty := !c.NotChecked && c.Bounded && !c.Truncated && c.Err == nil && c.Members == 0
	// An unavailable, failed or populated supplied contained census cannot be
	// bypassed by setting a foreground/no-process marker.
	noCensus := c == (managedprocess.GroupCensusObservation{}) || (c.NotChecked && !c.Bounded && !c.Truncated && c.Err == nil && c.ProcessGroupID == 0 && c.Members == 0 && c.Limit == 0)
	switch {
	case t.NoOSProcessJoined:
		o.RetirementScope = session.RetirementNoProcess
		o.NoOSProcessRetired = (noCensus || empty) && death && ioOK && stderr
	case t.DirectChildJoined || t.Death.Evidence == managedprocess.ForegroundChildOnly:
		o.RetirementScope = session.RetirementForeground
		o.ForegroundOwnedRetired = t.DirectChildJoined && noCensus && death && ioOK && stderr
	default:
		o.RetirementScope = session.RetirementContained
		o.NoContainedSurvivors = empty && death
	}
	return o
}
