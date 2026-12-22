package adr0011acquisition

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"

	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
)

// This is a retirement guard, not a claim of semantic equivalence to the
// historical private-final experiment. Parse tests too: a frozen selector must
// not silently become a current-checkout qualification again.
func TestPrivateFinalExperimentRetired(t *testing.T) {
	retired := map[string]bool{
		"PrivateFinalReceipt":                     true,
		"acquirePrivateFinal":                     true,
		"finalImplementationPin":                  true,
		"canonicalFinalRecord":                    true,
		"publishFinalRecord":                      true,
		"replayFinalRecord":                       true,
		"reviewedSyntheticSourcePin":              true,
		"reviewedSyntheticSourceDigest":           true,
		"TestSyntheticSourcePinProducerCandidate": true,
	}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), entry.Name(), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			var names []*ast.Ident
			switch n := node.(type) {
			case *ast.FuncDecl:
				names = []*ast.Ident{n.Name}
			case *ast.TypeSpec:
				names = []*ast.Ident{n.Name}
			case *ast.ValueSpec:
				names = n.Names
			case *ast.Field:
				names = n.Names
			}
			for _, name := range names {
				if retired[name.Name] {
					found = append(found, entry.Name()+":"+name.Name)
				}
			}
			return true
		})
	}
	if len(found) != 0 {
		t.Fatalf("ASSERT_PRIVATE_FINAL_RETIRED: surviving declarations %v", found)
	}
}

func TestDisabledOwnerCannotDispatchAfterPrivateFinalRetirement(t *testing.T) {
	// A non-nil inert manager/root removes the nil checks as the reason for
	// refusal. No server is configured or started. Even residual private fixture
	// fields must not enable the production constructor.
	owner := NewDisabled(&sessionruntime.Manager{})
	owner.root = &publication.Root{}
	owner.captureFrames = true
	calls := 0
	owner.beforeMethodRequestTestHook = func() { calls++ }
	query := Query{SessionID: "synthetic", Generation: 1, URI: "file:///a.go", OccurrenceID: "q", Revision: "r"}
	receipt, err := owner.Acquire(context.Background(), query)
	if receipt != nil || !errors.Is(err, ErrDisabled) || calls != 0 || owner.testEnabled {
		t.Fatalf("ASSERT_DISABLED_NO_DISPATCH: receipt=%+v err=%v calls=%d enabled=%t", receipt, err, calls, owner.testEnabled)
	}
}
