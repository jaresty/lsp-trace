package applicationinventory

import (
	dw "lsp-trace/internal/describeworker"
	"lsp-trace/internal/publication"
	"strings"
	"testing"
)

func TestFirstDescribePlan(t *testing.T) {
	limits := dw.SuppliedResponseLimits{MaxAdapterBytes: 4096, MaxSemanticBytes: 2048}
	refs := make([]publication.StoredObject, 115)
	for i := 1; i < len(refs); i++ {
		refs[i] = publication.StoredObject{ID: strings.Repeat("a", 64), Bytes: 27029}
	}
	current := refs[1]
	quote := func(cursor int, input publication.StoredObject) (durableCompletionPlan, error) {
		return firstDescribePlan(refs, cursor, input, 119985, limits)
	}
	p, e := quote(1, current)
	if e != nil || len(p.Stages) != 1 {
		t.Fatal(p.Stages, e)
	}
	refs[114].Bytes = 8 << 20
	next, e := quote(1, current)
	if e != nil || next.Stages[0] != p.Stages[0] || next.Inputs[114] != 8<<20 {
		t.Fatal(next.Stages, e)
	}
	foreign := current
	foreign.ID = strings.Repeat("b", 64)
	short := current
	short.Bytes--
	for _, r := range []publication.StoredObject{foreign, short, {}} {
		if _, e := quote(1, r); e == nil {
			t.Fatal("unbound input accepted", r)
		}
	}
	if _, e := quote(2, current); e == nil {
		t.Fatal("skipped active predecessor")
	}
}
