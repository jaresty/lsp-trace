package graphprovenance

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

// This guards producer retirement, not historical admission or shared projection.
func TestMixedV5ProducerRetired(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "mixed_v5.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, declaration := range f.Decls {
		if fn, ok := declaration.(*ast.FuncDecl); ok && fn.Name.Name == "CaptureMixedV5" {
			t.Fatal("obsolete embedded mixed V5 producer remains callable")
		}
	}
}
