package sessionruntime

import (
	"testing"

	"lsp-trace/internal/managedprocess"
)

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
