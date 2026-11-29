//go:build darwin

package main

import (
	"os"
	"path/filepath"
	"testing"

	ai "lsp-trace/internal/applicationinventory"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/scopejob"
)

// Shared by the compile-only hosted fixture and the non-provider regression.
func hostedRetainedFixtureOptions(t *testing.T, workspace string) censusCLIOptions {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Frozen explicit test allowance, checked below against production quotes.
	// H includes 64MiB creation/enumeration, two batches, one prefix check and
	// two inspections. 72 is the least whole batch-vector multiplier covering
	// that complete sum (work is the limiting coordinate), not 72 acquisitions.
	return censusCLIOptions{Workspace: workspace, Profile: "gopls", Sources: []string{"."}, StorageBytes: 4 << 30, AcquisitionBytes: 374426828800, AcquisitionBatches: 72, AcquisitionQueries: 16, InventoryInterpreter: "unused", InventoryReviewer: "unused-reviewer", PublicationRoot: root}
}

// Upper bounds, not measured gopls output sizes or new production grants.
// Two flat functions/file: 1 SYMBOLS + 2*(D,R,INCOMING,OUTGOING) = 9
// families, each with at most three 16MiB objects, plus an 8MiB record.
// Repeated references are counted again, as required by the history contract.
func hostedRetainedFixtureFunding(t *testing.T, queries uint64) (uint64, [14]uint64, uint64) {
	t.Helper()
	const recordBytes = uint64(8<<20) + 9*3*(16<<20)
	const recordObjects = uint64(1 + 9*3)
	h := uint64(64 << 20) // entire unchanged enumeration/creation allowance
	var total [14]uint64
	add := func(q uint64, v [14]uint64, ok bool) {
		t.Helper()
		if !ok || q > ^uint64(0)-h {
			t.Fatal("fixture quote overflow")
		}
		h += q
		for i, n := range v {
			if n > ^uint64(0)-total[i] {
				t.Fatal("fixture vector overflow", i)
			}
			total[i] += n
		}
	}
	q, batch, ok := is.InventoryRetainedBatchQuoteV1(queries)
	add(q, batch, ok)
	add(q, batch, ok)
	add(is.InventoryRetainedHistoryQuoteV1(1, recordBytes, recordObjects))
	add(is.InventoryRetainedInspectionQuoteV1(2, 2*recordBytes, 2*recordObjects))
	add(is.InventoryRetainedInspectionQuoteV1(3, 2*recordBytes+is.InventoryInspectionReceiptBytesV1, 2*recordObjects+1))
	// CLI units multiply the batch vector; find the smallest integer dominating
	// the complete componentwise sum. Units are capacity, not executed batches.
	units := uint64(2)
	for i, n := range total {
		if batch[i] == 0 {
			if n != 0 {
				t.Fatal("fixture cannot fund currency", i)
			}
			continue
		}
		needed := n / batch[i]
		if n%batch[i] != 0 {
			needed++
		}
		units = max(units, needed)
	}
	if h > 1<<40 || units > 1<<20 {
		t.Fatal("fixture exceeds explicit CLI bounds")
	}
	return h, total, units
}

// No owner start, store creation, provider construction, acquisition or replay.
// Only test temporary-directory setup, metadata checks and pure constructors.
func TestHostedRetainedFixtureConfigEligibility(t *testing.T) {
	workspace, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	o := hostedRetainedFixtureOptions(t, workspace)
	t.Run("existing-canonical-private-root", func(t *testing.T) {
		canonical, err := filepath.EvalSymlinks(o.PublicationRoot)
		if err != nil {
			t.Fatalf("fixture publication root eligible: %v", err)
		}
		info, err := os.Stat(o.PublicationRoot)
		if err != nil || canonical != o.PublicationRoot || !info.IsDir() || info.Mode().Perm() != 0700 || censusPathWithin(workspace, canonical) {
			t.Fatal("fixture publication root eligible", err)
		}
		entries, err := os.ReadDir(o.PublicationRoot)
		if err != nil || len(entries) != 0 {
			t.Fatal("pure fixture has store effects", err)
		}
	})
	t.Run("constructor-and-full-funding", func(t *testing.T) {
		// The same option-to-vector mapping as runCensusOwnerStart; all fixture
		// constants live in hostedRetainedFixtureOptions, not another option literal.
		_, vector, ok := is.InventoryRetainedBatchQuoteV1(o.AcquisitionQueries)
		if !ok {
			t.Fatal("batch quote rejected")
		}
		for i, n := range vector {
			if n != 0 && o.AcquisitionBatches > ^uint64(0)/n {
				t.Fatal("allocation overflow")
			}
			vector[i] *= o.AcquisitionBatches
		}
		selection, err := scopejob.FreezeSelection([]string{"go"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		c, err := scopejob.Canonical(scopejob.Config{Workspace: workspace, Roots: o.Sources, Profile: o.Profile, Language: selection.DefaultLanguage, Selection: selection, Budget: scopejob.DefaultBudget()})
		if err != nil {
			t.Fatal(err)
		}
		config, err := ai.RetainedAcquisitionConfig(c, o.AcquisitionBytes, ai.InventoryAcquisitionLimits{MaxQueriesPerOperation: o.AcquisitionQueries, MaxOperations: o.AcquisitionBatches, Vector: vector})
		if err != nil {
			t.Fatal("exact fixture retained constructor rejected", err)
		}
		h, required, units := hostedRetainedFixtureFunding(t, o.AcquisitionQueries)
		t.Logf("H required=%d configured=%d; vector units required=%d configured=%d; vector required=%v allocation=%v", h, config.BudgetBytes, units, o.AcquisitionBatches, required, vector)
		if config.BudgetBytes < h {
			t.Error("fixture full H funding")
		}
		for i, n := range required {
			if vector[i] < n {
				t.Error("fixture full vector funding", i)
			}
		}
		// 1 documentSymbol + two symbols*(D + R + prepare + incoming + outgoing).
		if o.AcquisitionQueries < 1+2*(1+1+3) || o.AcquisitionBatches < 2 {
			t.Error("fixture fixed workload coverage")
		}
	})
}
