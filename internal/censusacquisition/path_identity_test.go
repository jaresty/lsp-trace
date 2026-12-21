package censusacquisition

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"testing"
)

// Path identity may not be inferred by blanket folding from the OS name.
// Filesystem alias detection belongs to fresh acquisition, not retained replay.
func TestDiscoveryPathIdentityHasNoCaseFolding(t *testing.T) {
	for _, name := range []string{"discovery.go", "core.go"} {
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			switch fn.Name.Name {
			case "sourceFileKey", "normalizedPlatformPath", "platformPathEqual":
			default:
				continue
			}
			ast.Inspect(fn, func(n ast.Node) bool {
				if s, ok := n.(*ast.SelectorExpr); ok && (s.Sel.Name == "EqualFold" || s.Sel.Name == "ToLower") {
					t.Errorf("retained path identity folds case in %s", fn.Name.Name)
				}
				return true
			})
		}
	}
}

func TestSelectedSourceFilesDistinctCaseOnSupportingFilesystem(t *testing.T) {
	workspace := t.TempDir()
	lower, upper := filepath.Join(workspace, "foo.go"), filepath.Join(workspace, "Foo.go")
	for _, p := range []string{lower, upper} {
		if err := os.WriteFile(p, []byte(p), 0600); err != nil {
			t.Fatal(err)
		}
	}
	a, err := os.Stat(lower)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.Stat(upper)
	if err != nil {
		t.Fatal(err)
	}
	if os.SameFile(a, b) {
		t.Skip("test volume does not support distinct case-only filenames")
	}
	files := []SourceFile{testSource(workspace, "foo.go"), testSource(workspace, "Foo.go")}
	selected, err := SelectedSourceFiles(workspace, files, Filters{})
	if err != nil || len(selected) != 2 || selected[0].Path != "Foo.go" || selected[1].Path != "foo.go" {
		t.Fatalf("distinct files merged or reordered: %+v %v", selected, err)
	}
	if _, err := SelectedSourceFiles(workspace, []SourceFile{files[0], files[0]}, Filters{}); err == nil {
		t.Fatal("same canonical file admitted twice")
	}
}
