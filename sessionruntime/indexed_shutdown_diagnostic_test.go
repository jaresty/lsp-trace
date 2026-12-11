package sessionruntime

import "testing"

func TestIndexedShutdownDiagnosticBoundary(t *testing.T) {
	good := IndexedShutdownDiagnostic{ShutdownMatchedPrivateV2, CleanupSucceededPrivateV2, CleanupFailedPrivateV2}
	for _, tc := range []struct {
		name, first, condition string
		facts                  IndexedShutdownDiagnostic
		valid                  bool
	}{
		{"legacy", "child", "", IndexedShutdownDiagnostic{}, true},
		{"local failure", "child", "stderr_delivery_error", good, true},
		{"unretired", "indexed_stop", "session_unretired", good, true},
		{"unrelated prefix", "context", "", good, false},
		{"no child", "indexed_stop", "unavailable", good, false},
		{"legacy child", "child", "", good, false},
		{"unknown read", "child", "resources_not_closed", IndexedShutdownDiagnostic{"arbitrary error", notAttempted, notAttempted}, false},
		{"exit without match", "child", "resources_not_closed", IndexedShutdownDiagnostic{ShutdownTimeoutPrivateV2, CleanupSucceededPrivateV2, notAttempted}, false},
		{"close after failed exit", "child", "resources_not_closed", IndexedShutdownDiagnostic{ShutdownMatchedPrivateV2, CleanupFailedPrivateV2, CleanupSucceededPrivateV2}, false},
		{"missing close", "child", "resources_not_closed", IndexedShutdownDiagnostic{ShutdownMatchedPrivateV2, CleanupSucceededPrivateV2, ""}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := PrivateDiscoveryRefusal{Stage: PrivateDiscoveryCleanup, CleanupUncertain: true, CleanupDiagnostic: PrivateCleanupDiagnostic{FirstFailed: tc.first, ChildCondition: tc.condition, IndexedShutdownDiagnostic: tc.facts}}
			if got := d.Valid(); got != tc.valid {
				t.Fatalf("Valid()=%v, want %v", got, tc.valid)
			}
		})
	}
}
