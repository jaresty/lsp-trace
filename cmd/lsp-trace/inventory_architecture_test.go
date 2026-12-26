package main

import (
	"bytes"
	"context"
	"encoding/json"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Check the complete package closure of the new route's production imports,
// not the unrelated legacy commands sharing package main. Publication and
// sessionruntime remain explicit extraction debt; this guard must not claim
// whole-core portability until those edges have actually been removed.
func TestInventoryProductionDependencyBoundary(t *testing.T) {
	files, err := filepath.Glob("inventory*.go")
	if err != nil {
		t.Fatal(err)
	}
	// Question-oriented inspect is a direct consumer of the same admitted owner.
	files = append(files, "inspect_relationships.go")
	roots := map[string]bool{}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, spec := range f.Imports {
			p, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			if strings.HasPrefix(p, "lsp-trace/") {
				roots[p] = true
			}
		}
	}
	args := []string{"list", "-deps", "-json"}
	for p := range roots {
		args = append(args, p)
	}
	cmd := exec.Command("go", args...)
	cmd.Env = append(cmd.Environ(), "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local", "GOWORK=off", "GOTELEMETRY=off")
	raw, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	for d.More() {
		var p struct{ ImportPath string }
		if err := d.Decode(&p); err != nil {
			t.Fatal(err)
		}
		for _, forbidden := range []string{"lsp-trace/internal/inventorysuccessor", "lsp-trace/internal/applicationinventory", "lsp-trace/internal/privatehostproductv3", "lsp-trace/internal/inventoryworkflow", "lsp-trace/internal/describeworker", "lsp-trace/internal/provisionalfeaturecatalog"} {
			if p.ImportPath == forbidden || strings.HasPrefix(p.ImportPath, forbidden+"/") {
				t.Errorf("new inventory route imports displaced owner %s", p.ImportPath)
			}
		}
	}
}

// This is an explicit retirement manifest, not a ban on private-named primitives.
func TestRetiredInventoryOwnersAbsent(t *testing.T) {
	for _, path := range []string{
		"internal/privatehostproductv3",
		"internal/applicationinventory",
		"internal/inventorysuccessor",
		"internal/inventoryworkflow",
		"internal/adr0011methodresult/private_managed_grouping_input.go",
		"internal/adr0011methodresult/private_managed_grouping_input_controls_test.go",
		"internal/adr0011methodresult/private_managed_grouping_input_external_test.go",
		"internal/adr0011methodresult/private_managed_grouping_input_mixed_test.go",
		"internal/adr0011methodresult/private_managed_grouping_input_test.go",
		"internal/adr0011methodresult/private_managed_grouping_reservation_test.go",
		"internal/programc/typed_bundle_owner_integration_test.go",
		"internal/programcrepresentative/multiseed_three_cas_external_v2_test.go",
		"internal/provisionalfeaturecatalog/native_v3_test.go",
	} {
		if _, err := os.Lstat(filepath.Join("../..", path)); !os.IsNotExist(err) {
			t.Errorf("retired inventory owner remains: %s (stat: %v)", path, err)
		}
	}
}

func TestInventoryRejectsDisplacedNativeStart(t *testing.T) {
	var out, diagnostic bytes.Buffer
	path := filepath.Join(t.TempDir(), "snapshot.json")
	if code := runInventory(context.Background(), []string{"start", path, "testdata/inventory-grouped-native.json"}, nil, &out, &diagnostic); code == 0 {
		t.Fatal("displaced native startup remains public")
	}
	if out.Len() != 0 {
		t.Fatal("rejected native startup emitted a view")
	}
}
