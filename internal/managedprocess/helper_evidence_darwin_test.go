package managedprocess

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

// The unavailable result alone would still pass if a failed helper launch
// were discarded. Guard the Darwin adapter against reintroducing that probe.
func TestDarwinSupervisionNoCommandConstruction(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "supervision_darwin.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok && (sel.Sel.Name == "CommandContext" || sel.Sel.Name == "Command" || sel.Sel.Name == "StartProcess" || sel.Sel.Name == "ForkExec") {
			t.Errorf("unexpected process construction in Darwin supervision: %s", sel.Sel.Name)
		}
		return true
	})
}

func TestDarwinCensusExplicitlyUnavailable(t *testing.T) {
	for _, observation := range []GroupCensusObservation{censusLocalDarwinGroup(23, 64), censusLocalDarwinGroupPrivateWindow(23, nil)} {
		if !observation.NotChecked || !errors.Is(observation.Err, errDarwinCensusUnavailable) || observation.ProcessGroupID != 23 || observation.Bounded {
			t.Fatalf("unavailable observation represented as evidence: %+v", observation)
		}
	}
}
