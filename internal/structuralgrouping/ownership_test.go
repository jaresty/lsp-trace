package structuralgrouping

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestConsumerNeutralProjectionOwnership(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range f.Imports {
			p, _ := strconv.Unquote(im.Path.Value)
			for _, forbidden := range []string{"censusacquisition", "acquisition/provider", "groupingv5", "programcpresentation", "inventory"} {
				if strings.Contains(p, forbidden) {
					t.Fatalf("consumer-neutral owner imports %s", p)
				}
			}
		}
	}
	f, err := parser.ParseFile(token.NewFileSet(), "../censusacquisition/grouping_policy.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	delegated := 0
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || (fn.Name.Name != "ProjectGroupingFactsV2" && fn.Name.Name != "projectGroupingFacts") {
			continue
		}
		delegated++
		if len(fn.Body.List) != 1 {
			t.Fatal("legacy projection wrapper owns extra policy statements")
		}
		ret, ok := fn.Body.List[0].(*ast.ReturnStmt)
		if !ok || len(ret.Results) != 1 {
			t.Fatal("legacy projection is not a direct shared-owner delegation")
		}
		call, ok := ret.Results[0].(*ast.CallExpr)
		if !ok {
			t.Fatal("missing delegation")
		}
		target, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			t.Fatal("missing shared-owner selector")
		}
		owner, ok := target.X.(*ast.Ident)
		if !ok || owner.Name != "sg" {
			t.Fatal("projection policy left shared owner")
		}
	}
	if delegated != 2 {
		t.Fatal("expected both historical DTO adapters")
	}
	f, err = parser.ParseFile(token.NewFileSet(), "../programc/folder_mixed.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range f.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && (fn.Name.Name == "ProjectFolderMixed" || fn.Name.Name == "PartitionFolderMixed") {
			t.Fatal("superseded mixed projection is still active")
		}
	}
}
