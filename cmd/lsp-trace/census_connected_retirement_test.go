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

func TestRetiredConnectedInventoryFlags(t *testing.T) {
	for _, flag := range []string{"caller-host", "caller-host-attempt-config", "save-caller-host-settings", "private-inventory-bridge-config", "private-inventory-config", "private-inventory-qualified-prepare-config", "private-inventory-scope-preview"} {
		t.Run(flag, func(t *testing.T) {
			args := []string{"--" + flag + "=/retired/config", "--machine"}
			if flag == "caller-host" || flag == "private-inventory-scope-preview" {
				args[0] = "--" + flag
			}
			// Help would bypass ordinary required-field checks in the former parser.
			if _, err := parseCensusCLIOptions(append(append([]string{}, args...), "--help")); err == nil {
				t.Error("retired flag still registered")
			}
			var out, diag bytes.Buffer
			// Every effectful dependency is nil: falling through to an owner is a failure.
			if code := runCensusWithDependencies(args, &out, &diag, censusRunnerDependencies{}); code == 0 || out.Len() != 0 || !strings.Contains(diag.String(), "INVALID_SYNTAX") {
				t.Errorf("retired route did not reject at syntax: code=%d out=%s diagnostic=%s", code, &out, &diag)
			}
		})
	}
}

func TestRetiredConnectedInventorySourceClosure(t *testing.T) {
	banned := []string{"runCensusInventoryBridgeConfig", "runCensusInventoryBridgePrivate", "claimCensusInventoryConnectedQ", "censusInventorySetupPermit", "runCensusCallerHost", "runCensusInventoryPrivate", "runCensusApplicationQualifiedCLIPrivate", "censusInventoryCursor", "censusInventoryConfigPrivate", "censusApplicationProgressPrivate", "runCensusPrivateInventoryPartition", "censusInventoryRelatedPathsPrivate", "censusInventoryDecode", "censusInventoryHash", "censusInventoryCheckContext"}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range f.Imports {
			for _, path := range []string{"lsp-trace/internal/censussourcecontinuation", "lsp-trace/internal/inventoryscope", "lsp-trace/internal/retainedpartialprogramc"} {
				if imp.Path.Value == "\""+path+"\"" {
					t.Errorf("retired direct dependency %s in %s", path, name)
				}
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok {
				for _, symbol := range banned {
					if id.Name == symbol {
						t.Errorf("retired symbol %s in %s", symbol, name)
					}
				}
			}
			return true
		})
	}
	for _, name := range []string{"census_inventory_bridge_private.go", "census_inventory_cursor_private.go", "census_inventory_discovery_diagnostic.go", "census_inventory_stopped_diagnostic.go", "census_inventory_private.go", "census_inventory_unavailable.go", "census_caller_host_settings.go", "census_application_qualified_cli_private.go", "census_application_fullplan_private.go", "census_application_io_private.go", "census_application_plan_private.go", "census_application_progression_private.go", "census_application_qualified_plan_private.go", "census_application_terminal_private.go", "census_application_verify_private.go", "census_inventory_cohort_private.go", "census_inventory_qualified_admission_private.go"} {
		if _, err := os.Stat(name); !os.IsNotExist(err) {
			t.Errorf("retired implementation remains: %s", name)
		}
	}
}
