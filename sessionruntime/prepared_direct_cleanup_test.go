package sessionruntime

import (
	"context"
	"testing"

	"lsp-trace/internal/managedprocess"
)

// An absent direct-cleanup opt-in is the legacy strict contract. No next
// starter is installed: reaching it would fail this test rather than launch.
func TestStrictDarwinDiscoveryRefusedBeforeStart(t *testing.T) {
	w := &privateDiscoveryWindow{ctx: context.Background(), backendOwner: new(managedprocess.Manager), backendProfile: managedprocess.PrivateProviderWindowProfile{LocalDarwin: true}}
	child, o := (privateDiscoveryStarter{window: w}).Start(w.ctx, managedprocess.Spec{})
	if child != nil || o.Kind != managedprocess.StartUnavailable || o.Reason != "Darwin process group census unavailable" {
		t.Fatalf("strict start was not refused for missing evidence: %+v", o)
	}
}

func TestPreparedDirectCleanupRejectsKnownSurvivor(t *testing.T) {
	c := &privateDiscoveryChild{
		preparedDirect: new(managedprocess.Process),
		teardown:       managedprocess.TeardownObservation{Census: managedprocess.GroupCensusObservation{NotChecked: true}, Death: managedprocess.DeathObservation{Kind: managedprocess.DeathExited, Reap: managedprocess.ReapObservation{Kind: managedprocess.ReapComplete}}},
		resources:      managedprocess.ResourceObservation{Kind: managedprocess.ResourcesClosed},
	}
	if !c.cleanupJoined() {
		t.Fatal("direct cleanup refused without a positive survivor observation")
	}
	c.teardown.Death.Reap.Kind = ""
	if c.cleanupJoined() {
		t.Fatal("direct cleanup accepted missing reap completion")
	}
	c.teardown.Death.Reap.Kind = managedprocess.ReapComplete
	c.resources.Kind = ""
	if c.cleanupJoined() {
		t.Fatal("direct cleanup accepted missing resource closure")
	}
	c.resources.Kind = managedprocess.ResourcesClosed
	c.teardown.Census.Members = 1
	if c.cleanupJoined() {
		t.Fatal("known positive group-survivor evidence was masked by not-checked result")
	}
	c.teardown.Census.Members = 0
	c.preparedDirect = nil
	if c.cleanupJoined() {
		t.Fatal("not-checked result satisfied verification-required caller")
	}
}
