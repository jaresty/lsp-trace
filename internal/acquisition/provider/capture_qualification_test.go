package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// Each check is independently selectable. Missing fields are a failed value
// assertion, never a panic that prevents a later governing check from running.
func captureCheck(t *testing.T, id string, predicate func() bool) {
	t.Helper()
	t.Run(id, func(t *testing.T) {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("%s: FAIL missing observation (%v)", id, r)
			}
		}()
		if !predicate() {
			t.Fatalf("%s: FAIL", id)
		}
		t.Log(id + ": PASS")
	})
}

func TestCaptureQualification(t *testing.T) {
	t.Run("P1-unavailable-initialization-support", func(t *testing.T) {
		if CaptureSupport(nil, "definitionProvider") != "unknown" {
			t.Fatal("P1-unavailable-initialization: absence collapsed into unsupported")
		}
	})
	for _, part := range []string{"scope", "plan"} {
		t.Run("P2-detached-"+part, func(t *testing.T) {
			scope, plan, _ := captureFixture(t)
			s, err := PrepareCapture(context.Background(), scope, plan, repairPublisher)
			if err != nil {
				t.Fatal(err)
			}
			if part == "scope" {
				scope.Roots[0] = "changed"
				if s.invocation.Scope.Roots[0] != "." {
					t.Fatal("P2-detached: caller changed retained scope")
				}
			} else {
				plan.Queries[0].Path = "changed"
				if s.invocation.Plan.Queries[0].Path != "x.go" {
					t.Fatal("P2-detached: caller changed retained plan")
				}
			}
		})
	}
	t.Run("no-plan", func(t *testing.T) {
		scope, _, _ := captureFixture(t)
		f := &captureFake{caps: `{"documentSymbolProvider":true,"definitionProvider":true,"referencesProvider":true,"callHierarchyProvider":true}`}
		_, st := runCaptureFixture(t, scope, nil, f)
		for _, method := range []string{"textDocument/definition", "textDocument/references", "textDocument/prepareCallHierarchy", "callHierarchy/incomingCalls", "callHierarchy/outgoingCalls"} {
			var a *CaptureAttempt
			for i := range st.Attempts {
				if st.Attempts[i].Method == method {
					a = &st.Attempts[i]
				}
			}
			captureCheck(t, "P1-"+method+"/reason", func() bool { return a.Reason == "no-query-plan" })
			captureCheck(t, "P1-"+method+"/outcome", func() bool { return a.Outcome == "unqueried" })
			captureCheck(t, "P1-"+method+"/attempt", func() bool { return !a.Attempted })
			captureCheck(t, "P3-"+method+"/wire", func() bool {
				f.mu.Lock()
				defer f.mu.Unlock()
				for _, m := range f.methods {
					if m == method {
						return false
					}
				}
				return true
			})
		}
	})
	for _, include := range []bool{false, true} {
		name := "false"
		if include {
			name = "true"
		}
		t.Run("P1-reference-declaration-"+name, func(t *testing.T) {
			scope, plan, _ := captureFixture(t)
			plan.Queries[0].IncludeDeclaration = &include
			_, st := runCaptureFixture(t, scope, plan, &captureFake{caps: `{"referencesProvider":true}`})
			var params map[string]json.RawMessage
			for _, a := range st.Attempts {
				if a.Method == "textDocument/references" {
					_ = json.Unmarshal(a.Params, &params)
				}
			}
			var c map[string]json.RawMessage
			_ = json.Unmarshal(params["context"], &c)
			captureCheck(t, "P1-exact-declaration", func() bool { return string(c["includeDeclaration"]) == name })
		})
	}
	for _, part := range []string{"invocation", "state"} {
		t.Run("P2-immutable-"+part, func(t *testing.T) {
			scope, _, _ := captureFixture(t)
			s, err := PrepareCapture(context.Background(), scope, nil, repairPublisher)
			if err != nil {
				t.Fatal(err)
			}
			r := s.Finish(errors.New("prelaunch fixture"))
			a, b := r.Bytes()
			originalA, originalB := append([]byte(nil), a...), append([]byte(nil), b...)
			if part == "invocation" {
				a[0] = '!'
			} else {
				b[0] = '!'
			}
			freshA, freshB := r.Bytes()
			if part == "invocation" && !bytes.Equal(freshA, originalA) || part == "state" && !bytes.Equal(freshB, originalB) {
				t.Fatal("P2-immutable: returned bytes alias private record")
			}
		})
	}
	for _, forbidden := range []string{"MixedExecutionResult"} {
		t.Run("P2-no-legacy-"+forbidden, func(t *testing.T) {
			files, err := filepath.Glob("capture*.go")
			if err != nil || len(files) == 0 {
				t.Fatal("fixture source paths unavailable", err)
			}
			for _, path := range files {
				if strings.HasSuffix(path, "_test.go") {
					continue
				}
				f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
				if err != nil {
					t.Fatal(err)
				}
				ast.Inspect(f, func(n ast.Node) bool {
					var typ ast.Expr
					switch n := n.(type) {
					case *ast.CompositeLit:
						typ = n.Type
					case *ast.CallExpr:
						if id, ok := n.Fun.(*ast.Ident); ok && id.Name == "new" && len(n.Args) == 1 {
							typ = n.Args[0]
						}
					}
					name := ""
					switch typ := typ.(type) {
					case *ast.Ident:
						name = typ.Name
					case *ast.SelectorExpr:
						name = typ.Sel.Name
					}
					if name == forbidden {
						t.Errorf("P2-no-legacy: forbidden construction %s in %s", forbidden, path)
					}
					return true
				})
			}
		})
	}
}
