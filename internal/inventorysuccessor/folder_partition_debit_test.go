package inventorysuccessor

import (
	"lsp-trace/internal/scopejob"
	"testing"
)

func TestFolderPartitionDebit(t *testing.T) {
	l := newFolderControlBudget().segment
	for _, tc := range []struct {
		history, want uint64
		ok            bool
	}{{l / 2, InventoryNativeControlBytesV1, true}, {l/2 + 1, InventoryNativeControlBytesV1 + 2, true}, {l, InventoryNativeControlBytesV1 + l, true}, {l + 1, 0, false}, {^uint64(0), 0, false}} {
		got, ok := FolderPartitionDebit(scopejob.InventoryExtensionFunding, tc.history)
		if ok != tc.ok || got != tc.want {
			t.Fatal(tc, got, ok)
		}
	}
	if got, ok := FolderPartitionDebit(scopejob.InventoryFolderFunding, l); !ok || got != InventoryNativeControlBytesV1 {
		t.Fatal("repriced old owner")
	}
}
