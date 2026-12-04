//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

type retainedAcquireCountingCause struct {
	calls  int
	panics bool
}

func (e *retainedAcquireCountingCause) Error() string {
	e.calls++
	if e.panics {
		panic("cause Error must not be called")
	}
	return "sensitive cause"
}

type retainedAcquireTypedCause struct{}

func (*retainedAcquireTypedCause) Error() string { return "typed cause" }

func TestRetainedAcquireStageErrorPure(t *testing.T) {
	stages := []struct {
		stage censusRetainedAcquireStage
		label string
	}{
		{censusAcquireNativeBatch, "native-batch"},
		{censusAcquireJobStatus, "job-status"},
		{censusAcquireConstruction, "construction"},
		{censusAcquireReserve, "reserve"},
		{censusAcquireOpen, "open"},
		{censusAcquireExecuteRetained, "execute-retained"},
		{censusAcquireStatusAfterRetained, "status-after-retained"},
		{censusAcquireCompleteRetained, "complete-retained"},
	}
	for _, tc := range stages {
		t.Run(tc.label, func(t *testing.T) {
			t.Run("text", func(t *testing.T) {
				cause := errors.New(strings.Repeat("/private/synthetic-sensitive-path payload\n", 65536))
				err := censusRetainedAcquireFailure(tc.stage, cause)
				if err == nil || err.Error() != "retained acquire "+tc.label || len(err.Error()) > 64 {
					t.Fatal("P1 bounded stage-only text")
				}
			})
			t.Run("no-render", func(t *testing.T) {
				for _, panics := range []bool{false, true} {
					cause := &retainedAcquireCountingCause{panics: panics}
					func() {
						defer func() {
							if recover() != nil {
								t.Error("P2 cause Error invoked")
							}
						}()
						err := censusRetainedAcquireFailure(tc.stage, cause)
						if err == nil {
							t.Fatal("P2 missing wrapper")
						}
						for range 3 {
							_ = err.Error()
						}
					}()
					if cause.calls != 0 {
						t.Error("P2 cause Error invoked")
					}
				}
			})
			t.Run("chain", func(t *testing.T) {
				sentinel := errors.New("sentinel")
				typed := &retainedAcquireTypedCause{}
				for _, cause := range []error{sentinel, context.Canceled, context.DeadlineExceeded, errors.Join(sentinel, context.Canceled, context.DeadlineExceeded, typed)} {
					err := censusRetainedAcquireFailure(tc.stage, cause)
					if errors.Unwrap(err) != cause || !errors.Is(err, cause) || errors.Is(err, errors.New("unrelated")) {
						t.Error("P3 chain identity")
					}
					for _, target := range []error{sentinel, context.Canceled, context.DeadlineExceeded} {
						if errors.Is(err, target) != errors.Is(cause, target) {
							t.Error("P3 Is classification")
						}
					}
					var got *retainedAcquireTypedCause
					if errors.As(err, &got) != errors.Is(cause, typed) || (got != nil && got != typed) {
						t.Error("P3 As identity")
					}
					var absent *os.PathError
					if errors.As(err, &absent) {
						t.Error("P3 negative As")
					}
				}
				var typedNil *retainedAcquireTypedCause
				err := censusRetainedAcquireFailure(tc.stage, typedNil)
				var got *retainedAcquireTypedCause
				if err == nil || errors.Unwrap(err) != error(typedNil) || !errors.As(err, &got) || got != nil {
					t.Error("P3 typed-nil identity")
				}
			})
			t.Run("nil", func(t *testing.T) {
				if censusRetainedAcquireFailure(tc.stage, nil) != nil {
					t.Fatal("P4 nil success")
				}
			})
		})
	}
	// A private invalid enum cannot introduce caller-controlled diagnostic text.
	t.Run("invalid-stage-bounded", func(t *testing.T) {
		cause := &retainedAcquireCountingCause{panics: true}
		err := censusRetainedAcquireFailure(censusRetainedAcquireStage(255), cause)
		if err.Error() != "retained acquire unknown-stage" || cause.calls != 0 || errors.Unwrap(err) != cause {
			t.Fatal("closed static fallback")
		}
	})
}

// This is structural caller coverage, not a provider/acquisition execution.
// Match each upstream failure return to the operation and error variable.
// Preserve the historical comparison outside the explicitly identified changes;
// the finish tests exercise the delegated completion and preparation paths.
func TestRetainedAcquireStageWiringPure(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "census_owned_inventory.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var fn *ast.FuncDecl
	for _, d := range file.Decls {
		if f, ok := d.(*ast.FuncDecl); ok && f.Name.Name == "censusAcquireInventoryBatch" {
			fn = f
		}
	}
	if fn == nil {
		t.Fatal("caller missing")
	}
	text := func(n ast.Node) string {
		var b bytes.Buffer
		if err := format.Node(&b, fset, n); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	type binding struct{ operation, variable, condition string }
	observed := map[string][]binding{}
	wrappers := 0
	ast.Inspect(fn, func(n ast.Node) bool {
		block, ok := n.(*ast.BlockStmt)
		if !ok {
			return true
		}
		for i, stmt := range block.List {
			var ret *ast.ReturnStmt
			condition := ""
			switch x := stmt.(type) {
			case *ast.ReturnStmt:
				ret = x
			case *ast.IfStmt:
				if x.Init == nil && x.Else == nil && len(x.Body.List) == 1 {
					ret, _ = x.Body.List[0].(*ast.ReturnStmt)
					condition = text(x.Cond)
				}
			}
			if ret == nil || len(ret.Results) != 1 {
				continue
			}
			call, ok := ret.Results[0].(*ast.CallExpr)
			if !ok || text(call.Fun) != "censusRetainedAcquireFailure" {
				continue
			}
			// The nested block visits the same return without its preceding call.
			if i == 0 {
				continue
			}
			assign, ok := block.List[i-1].(*ast.AssignStmt)
			if !ok || len(assign.Rhs) != 1 || len(call.Args) != 2 {
				continue
			}
			operation, ok := assign.Rhs[0].(*ast.CallExpr)
			if !ok {
				continue
			}
			stage := text(call.Args[0])
			observed[stage] = append(observed[stage], binding{text(operation.Fun), text(call.Args[1]), condition})
		}
		return true
	})
	want := []struct {
		stage   string
		binding binding
	}{
		{"censusAcquireNativeBatch", binding{"s.NativeDiscoveryBatchV1", "e", "e != nil"}},
		{"censusAcquireJobStatus", binding{"s.JobStatus", "e", "e != nil"}},
		{"censusAcquireConstruction", binding{"construct", "e", "e != nil"}},
		{"censusAcquireReserve", binding{"s.ReserveNativeDiscoveryV1", "e", "e != nil"}},
		{"censusAcquireOpen", binding{"is.OpenInventoryFundedDiscoveryV1", "e", "e != nil"}},
		{"censusAcquireExecuteRetained", binding{"is.AcquireRetainedInventoryBatchV1", "err", "err != nil"}},
		{"censusAcquireStatusAfterRetained", binding{"s.JobStatus", "err", "err != nil"}},
	}
	for _, tc := range want {
		t.Run(tc.stage, func(t *testing.T) {
			rows := observed[tc.stage]
			if len(rows) != 1 || rows[0] != tc.binding {
				t.Error("P5 caller-stage mapping")
			}
		})
	}
	ast.Inspect(fn, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok && text(call.Fun) == "censusRetainedAcquireFailure" {
			wrappers++
		}
		return true
	})
	t.Run("upstream-wrappers", func(t *testing.T) {
		if wrappers != len(want) || len(observed) != len(want) {
			t.Error("unexpected upstream acquisition wrapper")
		}
	})
	ast.Inspect(fn, func(n ast.Node) bool {
		if ret, ok := n.(*ast.ReturnStmt); ok && len(ret.Results) == 1 {
			if call, ok := ret.Results[0].(*ast.CallExpr); ok && text(call.Fun) == "censusRetainedAcquireFailure" && len(call.Args) == 2 {
				ret.Results[0] = call.Args[1]
			}
		}
		return true
	})
	t.Run("unchanged-effects", func(t *testing.T) {
		// SHA256(format.Node(original caller)) at ab8e4831fe4bec21bddc58ab8a193e052a5b6ae1.
		// The exact delegation is exercised separately, including failures after
		// completion. Keep the original fingerprint for everything around it.
		const delegate = "return censusFinishRetained(ctx, finish, run, st.Head, result, result.HasMixedPreparerInput, result.HasRetainedPreparerInput)"
		caller := strings.Replace(text(fn), delegate, "_, err = s.CompleteRetainedAcquisition(ctx, run, st.Head, result)\n\t\treturn err", 1)
		// Explicit provider routes acquired a language of their own after the pin.
		// Require the current guard; project just that known change for comparison.
		const routeGuard = `if batch.Provider == nil && m.LanguageID != "go" {`
		if !strings.Contains(caller, routeGuard) || !strings.Contains(text(fn), delegate) {
			t.Fatal("missing provider language guard or retained finish delegation")
		}
		caller = strings.Replace(caller, "construct censusInventoryConstruction, finish censusRetainedFinisher)", "construct censusInventoryConstruction)", 1)
		caller = strings.Replace(caller, routeGuard, `if m.LanguageID != "go" {`, 1)
		if fmt.Sprintf("%x", sha256.Sum256([]byte(caller))) != "1a3ba711ee311e3f6f4ebcbce33b14fc9f2e7c305a2de4191d73bdb34d111707" {
			t.Error("P6 acquisition effects or exits changed")
		}
	})
}
