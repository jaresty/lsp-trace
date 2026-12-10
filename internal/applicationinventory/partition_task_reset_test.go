//go:build darwin || linux

package applicationinventory

import (
	"strings"
	"testing"
)

func TestPreparedResetIdentity(t *testing.T) {
	id := strings.Repeat("1", 64)
	first := durableInventoryHead{PreparedPartitionOwner: strings.Repeat("2", 64), RunID: strings.Repeat("3", 64), DiscoveryCompletion: "producer", TaskID: id, Sequence: 1, Phase: "PrepareInputs", Role: "controller", FolderPrep: &folderPreparation{Origin: id, Slots: make([]preparationSlot, 1)}}
	reset := first
	reset.Phase = "Describe"
	reset.Role = "interpreter"
	reset.FolderPrep = nil
	reset.PreviousTaskID = resetTaskID(id, "PrepareInputs")
	reset.TaskID = resetTaskID(id, "Describe")
	reset.Acceptance = "inventory-accepted-" + reset.RunID + "-" + reset.TaskID
	if !first.activatesPreparedChild(first) || !first.activatesPreparedChild(reset) {
		t.Fatal("linked identity rejected")
	}
	for name, change := range map[string]func(*durableInventoryHead){"wrong owner": func(c *durableInventoryHead) { c.PreparedPartitionOwner = c.RunID }, "different producer": func(c *durableInventoryHead) { c.DiscoveryCompletion = "another" }, "wrong predecessor": func(c *durableInventoryHead) { c.PreviousTaskID = id }, "unrelated same run": func(c *durableInventoryHead) {
		c.TaskID = strings.Repeat("4", 64)
		c.Acceptance = "inventory-accepted-" + c.RunID + "-" + c.TaskID
	}, "wrong sequence": func(c *durableInventoryHead) { c.Sequence++ }, "substituted acceptance": func(c *durableInventoryHead) { c.Acceptance = "inventory-accepted-" + c.RunID + "-" + id }} {
		t.Run(name, func(t *testing.T) {
			c := reset
			change(&c)
			if first.activatesPreparedChild(c) {
				t.Fatal("substituted identity activated")
			}
		})
	}
	old := first
	old.FolderPrep = &folderPreparation{Slots: first.FolderPrep.Slots}
	if !old.activatesPreparedChild(old) || old.activatesPreparedChild(reset) {
		t.Fatal("unbound first acceptance must authorize only the original seq1 ID")
	}
	other := first
	other.TaskID = strings.Repeat("5", 64)
	if first.activatesPreparedChild(other) {
		t.Fatal("unlinked initial ID accepted")
	}
}
