//go:build darwin || linux

package provisionalfeaturecatalog

import (
	"context"
	"fmt"
	"lsp-trace/internal/publication"
	"testing"
	"time"
)

// Exercise stored-catalog reopening; these synthetic wire rows are not proof
// of native acquisition. The public builder still requires bound descriptions.
func TestStoredNativeCatalogOver100Rows(t *testing.T) {
	ctx := context.Background()
	root, e := publication.OpenRoot(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	b := func(n uint64) *CallerBudgetV3 {
		v, e := NewCallerBudgetV3(time.Now().Add(30*time.Second), n)
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	c := sealerFixture(t)
	w := c.state.wire
	w.Evidence = nil
	for i := 0; i < 115; i++ {
		w.Evidence = append(w.Evidence, SelectedEvidenceV3{ID: fmt.Sprintf("e%03d", i)})
	}
	w.WithoutMembership = len(w.Evidence)
	c, e = sealNativeV3(ctx, b(64<<20), w, "interpreter", false)
	if e != nil {
		t.Fatal(e)
	}
	ref, e := publication.StoreObject(root, "inventory-catalog-", c.state.raw)
	if e != nil {
		t.Fatal(e)
	}
	charge := uint64(ref.Bytes)*8 + 16384
	got, e := ReopenStoredNativeV3(ctx, root, ref, b(charge), "interpreter", false)
	if e != nil || got.Revision() != c.Revision() || len(got.state.wire.Evidence) != 115 {
		t.Fatal("exact-funded reopen", e)
	}
	if _, e = ReopenStoredNativeV3(ctx, root, ref, b(charge-1), "interpreter", false); e == nil {
		t.Fatal("short read admitted")
	}
}
