package capturegit

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// This is a bounded source-surface guard, not proof of arbitrary program behavior.
func TestCaptureNoConfigSubsystem(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("fixture source path")
	}
	dir := filepath.Dir(file)
	entries, e := os.ReadDir(dir)
	if e != nil {
		t.Fatal(e)
	}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		tree, e := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, entry.Name()), nil, 0)
		if e != nil {
			t.Fatal(e)
		}
		ast.Inspect(tree, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			s, e := strconv.Unquote(lit.Value)
			if e != nil {
				t.Fatal(e)
			}
			switch s {
			case "GOENV", "GOWORK", "go.work", "go.mod", "go.sum":
				t.Fatalf("P3.no-config-subsystem: language configuration literal %q in %s", s, entry.Name())
			}
			return true
		})
	}
}
