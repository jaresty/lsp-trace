package scopejob

import "testing"

// Independent prices, not totals derived from the implementation under test.
// At each cut, the exact last byte funds that lane, not its successor. Only
// the final exact cut may return any executable allocation.
func TestDisjointFolderBatchFunding(t *testing.T) {
	const S = uint64(4 << 20)
	lanes := []struct {
		name string
		n    uint64
	}{{"claim-head", S - 1}, {"progress-head", S - 1}, {"encode", S}, {"stage-write", S}, {"stage-read", S + 1}, {"installed-read", S + 1}, {"integrity-read", S}}
	var cut uint64
	for i, l := range lanes {
		cut += l.n
		for _, short := range []uint64{0, 1} {
			var j int
			q, ok := reserveFolderBatch(cut-short, func(name string, n uint64) {
				if j >= len(lanes) || name != lanes[j].name || n != lanes[j].n {
					t.Fatalf("lane %d: %s %d", j, name, n)
				}
				j++
			})
			if j != i+1-int(short) || ok != (i == len(lanes)-1 && short == 0) || !ok && q != (FolderBatchAllocation{}) {
				t.Fatalf("%s short=%d emitted=%d executable=%t", l.name, short, j, ok)
			}
		}
	}
	if BatchBytes != 24<<20 || cut != 28<<20 {
		t.Fatal("unexpected funding source", BatchBytes, cut)
	}
	if ReadbackReserveValid("lsp-trace.inventory-enumeration-resource.v7", 1, S) {
		t.Fatal("underfunded old reservation accepted")
	}
}
