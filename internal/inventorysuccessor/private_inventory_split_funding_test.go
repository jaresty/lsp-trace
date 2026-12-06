//go:build darwin || linux

package inventorysuccessor

import (
	"encoding/json"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/scopejob"
	"strings"
	"testing"
)

// Evaluate absolute retained admission arithmetic only; never create or consume a permit.
func TestRetainedSplitAbsoluteAccounting(t *testing.T) {
	const size = 2000
	ref := publication.StoredObject{ID: strings.Repeat("a", 64), Bytes: size}
	en := retainedEnumerationV1{Policy: scopejob.InventorySplitFunding, Claims: 3, Batches: 3, Closed: true, Config: ref}
	e := uint64(32*(65536+16384)+32768+8*size) + 4*(scopejob.HeadBytes+scopejob.StopBytes) + 3*scopejob.BatchBytes
	var c retainedConfigV1
	if err := json.Unmarshal([]byte(`{"AcquisitionLimits":{"MaxOperations":1,"MaxQueriesPerOperation":16}}`), &c); err != nil {
		t.Fatal(err)
	}
	c.Schema = InventoryRetainedConfigVersionV1
	c.ResourcePolicy = en.Policy
	c.Enumeration = &scopejob.Config{Selection: &scopejob.SelectionPolicy{}, Budget: scopejob.DefaultBudget()}
	q, v, ok := InventoryRetainedBatchQuoteV1(16)
	if !ok {
		t.Fatal("quote")
	}
	c.BudgetBytes = q
	c.AcquisitionLimits.Vector = v
	a := retainedProgressV1{Batches: 1, Retained: 1, BatchQueries: 16, Charged: v, Prefix: ref}
	p := inventoryParentViewV1{Schema: InventoryRetainedHeadVersionV1, State: ref, scopePolicy: en.Policy, scopeClaims: 3, Used: e + q, Work: 32 * (e + q), Limit: q, Packets: 9}
	check := func(want bool) {
		t.Helper()
		if got := retainedAbsolutePredecessorV1(p, a, en, c, size); got != want {
			t.Fatalf("absolute got %v want %v", got, want)
		}
	}
	check(true)
	p.Limit--
	c.BudgetBytes--
	check(false)
	p.Limit++
	c.BudgetBytes++
	p.Used--
	p.Work = 32 * p.Used
	check(false)
	p.Used++
	p.Work = 32 * p.Used
	p.scopeClaims--
	check(false)
	p.scopeClaims++
	p.Used = ^uint64(0)/32 + 1
	p.Work = p.Used * 32
	check(false)
}
