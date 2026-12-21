package main

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRetiredCensusOwnerCreationSyntax(t *testing.T) {
	cases := [][]string{{}, {"."}, {"--durable-describe", "."}}
	for _, flag := range []string{"interpreter", "reviewer", "semantic-window", "storage-bytes", "acquisition-bytes", "acquisition-batches", "acquisition-queries", "completion-packet-limit", "completion-byte-limit"} {
		value := "1"
		if flag == "semantic-window" {
			value = "1m"
		}
		cases = append(cases, []string{"--" + flag + "=" + value, "."})
	}
	for _, args := range cases {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			if _, err := parseCensusCLIOptions(append([]string{"census"}, args...)); err == nil {
				t.Fatal("retired owner creation syntax accepted")
			}
			var out, diagnostic bytes.Buffer
			if code := runCensusWithDependencies(args, &out, &diagnostic, censusRunnerDependencies{}); code == 0 || out.Len() != 0 {
				t.Fatalf("retired syntax reached a successful dispatch: code=%d out=%s", code, out.String())
			}
		})
	}
}

func TestRetiredCensusOwnerSymbols(t *testing.T) {
	// These are the exclusive direct successor-import owner sites and platform
	// siblings, not a ban on the successor imports of later cleanup families.
	for _, file := range []string{
		"census_owned_inventory.go", "census_owned_inventory_other.go",
		"census_ordinary_linux_v1.go", "census_first_folder_darwin.go", "census_first_folder_linux.go",
		"census_folder_acquisition.go", "census_folder_other.go", "census_folder_preparation.go", "census_folder_preparation_other.go",
		"census_folder_selected.go", "census_folder_controller.go", "census_partition_controller_darwin.go",
		"census_prepared_terminal_darwin.go", "census_candidate_seal_darwin.go",
		"census_capacity_diagnostic.go", "census_capacity_diagnostic_other.go", "census_durable_inventory_start.go",
		"census_scope_job.go", "census_scope_job_other.go", "census_scope_job_syntax.go", "census_source_policy.go",
	} {
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Errorf("retired direct owner import site/sibling remains: %s (%v)", file, err)
		}
	}
	retired := map[string]bool{}
	for _, name := range []string{"runCensusScopeJob", "runCensusScopeJobStatus", "validateCensusScopeJobSyntax", "freezeCensusSelection", "ScopeJobCandidate", "ScopeJobBudgetPath", "runCensusOwnerStart", "startWithConstruction", "runCensusOwnerOperation", "runCensusOwnerOperationWithFactory", "censusInventoryConstruction", "censusOwnerView", "censusAcquireInventoryBatch", "runCensusFolderAcquisition", "runCensusFolderAcquisitionTo", "runCensusFolderController", "prepareCensusFolder", "censusFolderPreparation", "firstFolderStart", "consumeAdvertisedRange", "consumePreparedOrdinal", "consumePreparedTerminal", "sealCandidateRange", "writeCensusCapacityFailure"} {
		retired[name] = true
	}
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, raw, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && retired[id.Name] {
				t.Errorf("retired owner symbol %s in %s", id.Name, path)
			}
			return true
		})
	}
}

func TestRetainedExplicitCensusSyntax(t *testing.T) {
	for _, args := range [][]string{
		{"census", "--workspace", "/workspace", "--server", "controlled-peer", "--publication-root", "/private-store"},
		{"census", "--workspace", "/workspace", "--enumeration-preflight", "--machine"},
	} {
		o, err := parseCensusCLIOptions(args)
		if err != nil {
			t.Fatal(err)
		}
		if o.FolderInvocation {
			t.Fatal("explicit workspace reinterpreted as folder inventory")
		}
	}
}
