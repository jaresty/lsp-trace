package sessionruntime

import (
	"errors"
	"lsp-trace/internal/managedprocess"
	"testing"
)

func TestIndexedDirectConditionOrder(t *testing.T) {
	c := &privateDiscoveryChild{preparedDirect: new(managedprocess.Process)}
	d := &c.teardown.Death
	e := errors.New("fixture")
	d.StderrDelivery.Err = e
	d.Reap.Err = e
	c.resources.Err = e
	check := func(want string) {
		t.Helper()
		if got := c.cleanupCondition(); got != want {
			t.Fatalf("condition = %q, want %q", got, want)
		}
	}
	check("reap_incomplete")
	d.Reap.Kind = managedprocess.ReapComplete
	check("resources_not_closed")
	c.resources.Kind = managedprocess.ResourcesClosed
	check("stderr_delivery_error")
	d.StderrDelivery.Err = nil
	check("reap_error")
	d.Reap.Err = nil
	check("resource_error")
	c.resources.Err = nil
	check("death_unconfirmed")
	d.Kind = managedprocess.DeathSignaled
	check("direct_census_mismatch")
	c.teardown.Census.NotChecked = true
	c.teardown.Census.Members = 1
	check("observed_survivor")
	c.teardown.Census.Members = 0
	check("")
}
