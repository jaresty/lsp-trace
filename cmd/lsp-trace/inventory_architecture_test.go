package main

import (
	"bytes"
	"context"
	"encoding/json"
	"go/parser"
	"go/token"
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
		for _, forbidden := range []string{"lsp-trace/internal/inventorysuccessor", "lsp-trace/internal/applicationinventory", "lsp-trace/internal/describeworker", "lsp-trace/internal/provisionalfeaturecatalog"} {
			if p.ImportPath == forbidden || strings.HasPrefix(p.ImportPath, forbidden+"/") {
				t.Errorf("new inventory route imports displaced owner %s", p.ImportPath)
			}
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
