package managedprocess

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

func TestForegroundOwnerHasNoPlatformSupervisor(t *testing.T) {
	for _, name := range []string{"supervision_darwin.go", "supervision_other.go", "supervision_linux.go", "supervision_linux_unsupported.go", "linux_census_adapter_linux.go"} {
		if _, e := os.Stat(name); !os.IsNotExist(e) {
			t.Fatalf("obsolete OS owner remains: %s", name)
		}
	}
	f, e := parser.ParseFile(token.NewFileSet(), "process.go", nil, 0)
	if e != nil {
		t.Fatal(e)
	}
	for _, imp := range f.Imports {
		if strings.Contains(imp.Path.Value, "syscall") || strings.Contains(imp.Path.Value, "x/sys") {
			t.Fatal("native process import", imp.Path.Value)
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if s, ok := n.(*ast.SelectorExpr); ok {
			switch s.Sel.Name {
			case "FindProcess", "GOOS", "GOARCH":
				t.Errorf("platform/PID dispatch: %s", s.Sel.Name)
			}
		}
		return true
	})
}
