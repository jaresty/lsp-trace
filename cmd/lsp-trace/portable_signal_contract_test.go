package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

// This guards registration, not OS signal delivery. Context cancellation and
// protocol shutdown are exercised by the real process tests on every platform.
func TestPortableSignalRegistration(t *testing.T) {
	calls := 0
	for _, name := range []string{"main.go", "execution_command.go", "context_command.go", "acquisition_v2.go", "slice_command.go"} {
		f, e := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if e != nil {
			t.Fatal(e)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			s, ok := c.Fun.(*ast.SelectorExpr)
			if !ok || s.Sel.Name != "NotifyContext" {
				return true
			}
			calls++
			if len(c.Args) != 2 {
				t.Errorf("%s: requires one explicit signal", name)
				return true
			}
			sig, ok := c.Args[1].(*ast.SelectorExpr)
			if !ok {
				t.Errorf("%s: signal alias or emulation", name)
				return true
			}
			pkg, ok := sig.X.(*ast.Ident)
			if !ok || pkg.Name != "os" || sig.Sel.Name != "Interrupt" {
				t.Errorf("%s: nonportable signal registration", name)
			}
			return true
		})
	}
	if calls == 0 {
		t.Fatal("no signal entrypoints inspected")
	}
}
