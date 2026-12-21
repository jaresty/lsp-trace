package inventory

import (
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

// Guard direct production imports, not the entire inventory dependency graph:
// other acquisition contracts still have their own lifecycle dependencies.
func TestProductionDoesNotImportDescribeWorker(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, spec := range file.Imports {
			path, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			if path == "lsp-trace/internal/describeworker" || path == "lsp-trace/internal/provisionalfeaturecatalog" {
				t.Errorf("%s imports catalog/worker lifecycle package %s", name, path)
			}
		}
	}
}

// The shared group/description contract excludes catalog and worker packages.
// It is not lifecycle-free: targetpacket/sourceprojection and runtime edges
// remain. This guard also makes no claim about other acquisition paths.
func TestGroupContractDependencyClosure(t *testing.T) {
	cmd := exec.Command("go", "list", "-deps", "-f", "{{.ImportPath}}", "lsp-trace/internal/describerequest")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("contract dependency listing: %v\n%s", err, out)
	}
	for _, path := range strings.Fields(string(out)) {
		if path == "lsp-trace/internal/provisionalfeaturecatalog" || path == "lsp-trace/internal/describeworker" || path == "lsp-trace/inventory" {
			t.Errorf("neutral contract transitively imports lifecycle/consumer package %s", path)
		}
	}
}
