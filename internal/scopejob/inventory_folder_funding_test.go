package scopejob

import "testing"

func TestFolderFundingSeparatesWindowAndCumulativePackets(t *testing.T) {
	b := DefaultBudget()
	b.Packets = 66
	b.Steps = 31*BatchSteps + 1
	if !InventoryClaimsFit(InventoryFolderFunding, b, 32) || InventoryClaimsFit(InventoryFolderFunding, b, 33) || InventoryClaimsFit(InventorySplitFunding, b, 32) {
		t.Fatal("wrong cumulative claim bound")
	}
	if !InventoryEnumerationPacketAdmission(InventoryFolderFunding, b, 64, 2) || InventoryEnumerationPacketAdmission(InventoryFolderFunding, b, 0, 65) || InventoryEnumerationPacketAdmission(InventoryFolderFunding, b, ^uint64(0), 2) {
		t.Fatal("window or overflow admitted incorrectly")
	}
	b.Packets--
	if InventoryClaimsFit(InventoryFolderFunding, b, 32) || InventoryEnumerationPacketAdmission(InventoryFolderFunding, b, 64, 2) {
		t.Fatal("one-short claim funded")
	}
	b.Packets++
	b.Steps--
	if InventoryClaimsFit(InventoryFolderFunding, b, 32) {
		t.Fatal("claim without a traversal step")
	}
	for n := uint64(63); n < 70; n++ {
		if InventoryFolderPacketAvailable(InventoryFolderFunding, 32, n, false) != (n == 66) || InventoryFolderPacketAvailable(InventoryFolderFunding, 32, n, true) != (n == 67) {
			t.Fatal("folder transition got another packet pool", n)
		}
	}
}
