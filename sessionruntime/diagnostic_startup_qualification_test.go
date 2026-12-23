package sessionruntime

import (
	"context"
	"lsp-trace/internal/manageddiagnostic"
	"lsp-trace/internal/managedprocess"
	"testing"
)

func diagnosticStartupTestConfig(diagnostics *manageddiagnostic.Store) Config {
	return Config{Limits: Limits{MaxSessions: 1, MaxRequests: 1, MaxChildren: 1, MaxCancels: 1, MaxTombstones: 1, MaxObservations: 8, MaxOperations: 2}, Starter: oneChildStarter{referenceChild{}}, Diagnostics: diagnostics}
}

func TestManagerStartupWithoutScopeDoesNotAllocateOperationStorage(t *testing.T) {
	for _, store := range []*manageddiagnostic.Store{nil, manageddiagnostic.NewStore(manageddiagnostic.Bounds{MaxRecords: 8, MaxBytes: 16 << 10})} {
		m, err := New(diagnosticStartupTestConfig(store))
		if err != nil {
			t.Fatal(err)
		}
		g, activationErr := m.newDiagnosticGeneration("attempt", "session", 1)
		if activationErr != nil {
			t.Fatal(activationErr)
		}
		h, r := m.newDiagnosticOperation(context.Background(), g, managedprocess.Identity{})
		if h != (DiagnosticOperationHandle{}) || r.owner != nil || m.diagnosticOwner.next != 0 || len(m.diagnosticOwner.owned) != 0 {
			t.Fatal("aggregate opt-in allocated operation events/metadata")
		}
		// The small identity registry exists independently of operation backing.
		if m.diagnostics != store {
			t.Fatal("aggregate store changed")
		}
		if store != nil {
			if !m.RecordCapabilityCheck(manageddiagnostic.CapabilityObservation{SessionID: "portable", Generation: 1, Sequence: 1, Supported: true}) {
				t.Fatal("portable record")
			}
			if got := m.Diagnostics("portable", 1); got.Status != manageddiagnostic.QueryAvailable || len(got.Records) != 1 {
				t.Fatal(got)
			}
		}
		if err := m.Shutdown(context.Background()); err != nil {
			t.Fatal(err)
		}
		if err := m.Shutdown(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
}
