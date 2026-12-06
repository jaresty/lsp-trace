package inventorysuccessor

import "testing"

func TestFolderControlBudget(t *testing.T) {
	q := newFolderControlBudget()
	if q.segment+q.head+q.config+q.descriptor != InventoryNativeControlBytesV1 {
		t.Fatal("control currency differs from native profile")
	}
	for _, l := range []struct {
		balance     *uint64
		count, size uint64
	}{{&q.segment, 6, 4 << 20}, {&q.head, 4 * 32, 16384}, {&q.config, 4 * 8, 32768}, {&q.descriptor, 1, 32768}} {
		before := *l.balance
		if takeControl(l.balance, l.count, l.size+1) || takeControl(l.balance, ^uint64(0), ^uint64(0)) || *l.balance != before {
			t.Fatal("overspend mutated lane")
		}
		if !takeControl(l.balance, l.count, l.size) || *l.balance != 0 || takeControl(l.balance, 1, 1) {
			t.Fatal("exact fit or spent refusal")
		}
	}
}
