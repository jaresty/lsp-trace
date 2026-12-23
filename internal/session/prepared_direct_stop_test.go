package session

import "testing"

func TestPreparedDirectStopIsNotGroupVerification(t *testing.T) {
	o := LifecycleCompletion{ShutdownComplete: true, UnsafeIOAbsent: true, TerminateSucceeded: true, DeathObserved: true, StderrDrainComplete: true, Reaped: true, PreparedDirectStop: true}
	if firstTeardownFailure(o, true) != SessionReapIncomplete {
		t.Fatal("legacy hint replaced owned join")
	}
	o.RetirementScope = RetirementForeground
	o.ForegroundOwnedRetired = true
	for _, stop := range []bool{true, false} {
		if got := firstTeardownFailure(o, stop); got != "" {
			t.Fatal("foreground retirement refused", got)
		}
	}
	o.RetirementScope = RetirementContained
	if firstTeardownFailure(o, false) != SessionReapIncomplete {
		t.Fatal("foreground flag promoted to containment")
	}
	o.ForegroundOwnedRetired = false
	o.NoContainedSurvivors = true
	if firstTeardownFailure(o, false) != "" {
		t.Fatal("contained predicate lost")
	}
}
