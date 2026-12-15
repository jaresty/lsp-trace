package applicationinventory

import (
	dw "lsp-trace/internal/describeworker"
	"lsp-trace/internal/publication"
	"strings"
	"testing"
	"time"
)

func TestLastStagedDescribeFundsCatalog(t *testing.T) {
	ref := publication.StoredObject{ID: strings.Repeat("a", 64), Bytes: 2000}
	limits := dw.SuppliedResponseLimits{MaxAdapterBytes: 4096, MaxSemanticBytes: 2048}
	p, e := firstDescribePlan([]publication.StoredObject{ref}, 0, ref, 4096, limits)
	if e != nil {
		t.Fatal(e)
	}
	p.DurableWait = true
	p.Payloads = []uint64{6000}
	p.Adapters = []int{4096}
	h := durableInventoryHead{Schema: discoveryInventoryHeadVersion, StepByteLimit: durableRunLimit, Status: "READY", Phase: "Describe", Role: "interpreter", Sequence: 1, Completion: p, Input: ref, Window: int64(time.Second)}
	next, d, pk, e := submitPlan(h, 500)
	if e != nil {
		t.Fatal(e)
	}
	if len(next.Stages) != 4 || next.Stages[0] <= p.Stages[0] || next.BaseUpper < ref.Bytes || d == 0 || pk == 0 || next.Adapters[0] != 500 || !next.DurableWait || next.StagedDescribe {
		t.Fatal("invalid handoff", next, d, pk)
	}
}
