package sessionruntime

import (
	"errors"
	"lsp-trace/internal/managedprocess"
	"testing"
)

func TestForegroundCustodyRequiresExplicitOwnedJoin(t *testing.T) {
	c := privateProviderWindowChild{
		window:    &privateProviderWindow{spec: &privateProviderWindowSpec{}},
		resources: managedprocess.ResourceObservation{Kind: managedprocess.ResourcesClosed},
		teardown:  managedprocess.TeardownObservation{Death: managedprocess.DeathObservation{Kind: managedprocess.DeathExited, Reap: managedprocess.ReapObservation{Kind: managedprocess.ReapComplete}}, Census: managedprocess.GroupCensusObservation{NotChecked: true}},
	}
	if c.cleanupJoined() {
		t.Fatal("NotChecked/zero census was promoted to owned cleanup")
	}
	c.teardown.DirectChildJoined = true
	c.teardown.StderrJoined = true
	if !c.cleanupJoined() {
		t.Fatal("explicit owned join was incorrectly made dependent on process-group census")
	}
	c.teardown.Death.StderrDelivery.Err = errors.New("unjoined delivery failure")
	if c.cleanupJoined() {
		t.Fatal("stderr failure was hidden")
	}
}
