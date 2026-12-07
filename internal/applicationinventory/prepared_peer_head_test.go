package applicationinventory

import (
	is "lsp-trace/internal/inventorysuccessor"
	"testing"
	"time"
)

func TestPreparedRangeAdmissionNeedsExactFreshGrant(t *testing.T) {
	const source = 590484
	h := durableInventoryHead{Limit: 64 << 20, NativePrep: &nativePrepHead{Plan: is.StagedNativePlan{Ranges: 513, SourceDebit: source, PrepPageBound: 67328}, Stage: "PREPARED", Options: []byte("{}"), Deadline: time.Now().Add(time.Second).UnixNano()}}
	h.Used = h.Limit - is.PreparedPeerCost(0, source)
	if !h.preparedOrdinalReady() {
		t.Fatal("exact grant refused")
	}
	h.Used++
	if h.preparedOrdinalReady() {
		t.Fatal("underfunded grant")
	}
	h.Used--
	h.NativePrep.Stage = "READY"
	if h.preparedOrdinalReady() {
		t.Fatal("prefix authority")
	}
	h.NativePrep.Stage = "PREPARED"
	h.NativePrep.Deadline = time.Now().Add(-time.Second).UnixNano()
	if h.preparedOrdinalReady() {
		t.Fatal("expired grant")
	}
}
