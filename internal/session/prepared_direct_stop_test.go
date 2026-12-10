package session

import "testing"

func TestPreparedDirectStopIsNotGroupVerification(t *testing.T) {
	observed := LifecycleCompletion{ShutdownComplete: true, UnsafeIOAbsent: true, TerminateSucceeded: true, DeathObserved: true, StderrDrainComplete: true, Reaped: true, PreparedDirectStop: true}
	if got := firstTeardownFailure(observed, true); got != "" {
		t.Fatalf("prepared STOP rejected: %s", got)
	}
	if got := firstTeardownFailure(observed, false); got != SessionReapIncomplete {
		t.Fatalf("restart accepted unverified group: %s", got)
	}
	observed.PreparedDirectStop = false
	if got := firstTeardownFailure(observed, true); got != SessionReapIncomplete {
		t.Fatalf("legacy STOP accepted unverified group: %s", got)
	}
}
