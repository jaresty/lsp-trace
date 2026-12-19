package censusacquisition

import (
	"context"
	"reflect"
	"testing"

	"lsp-trace/internal/lsp"
)

func TestWorkspacePlanDeterministicAndLegacyEnumeration(t *testing.T) {
	d := workspaceDiscoveryFixture(t, 5)
	c := workspaceTestCore(t, d, "empty")
	expected, err := c.PlanDiscovery(d.Session, d)
	if err != nil {
		t.Fatal(err)
	}
	d.Targets[0], d.Targets[4] = d.Targets[4], d.Targets[0]
	got, err := c.PlanDiscovery(d.Session, d)
	if err != nil || !reflect.DeepEqual(expected, got) {
		t.Fatal("input order changed canonical plan", err)
	}
	for i := range d.EnumerationSymbols {
		d.EnumerationSymbols[i].DeclarationRange = lsp.Range{}
		d.EnumerationSymbols[i].SelectionRange = lsp.Range{}
	}
	got, err = c.PlanDiscovery(d.Session, d)
	if err != nil || !reflect.DeepEqual(expected, got) {
		t.Fatal("legacy enumeration changed exact plan", err)
	}
	// A supplied range is not treated as absent or repaired.
	d.EnumerationSymbols[0].SelectionRange.End.Character = 9
	if _, err = c.PlanDiscovery(d.Session, d); err == nil {
		t.Fatal("range substitution admitted")
	}
}

func TestWorkspaceCoreDetachesAcquirerBuffers(t *testing.T) {
	d := workspaceDiscoveryFixture(t, 3)
	c := workspaceTestCore(t, d, "empty")
	base := c.Acquirer
	var retained []BatchRequest
	var raws [][]byte
	c.Acquirer = workspaceAcquireFunc(func(ctx context.Context, b BatchRequest) (AcquiredWorkspace, error) {
		if len(raws) > 0 {
			raws[0][0] = '!'
			retained[0].CanonicalSeedsV2[0] = '!'
			retained[0].Targets[0].CanonicalSeedV2[0] = '!'
		}
		got, err := base.AcquireWorkspace(ctx, b)
		retained = append(retained, b)
		raws = append(raws, got.Raw)
		return got, err
	})
	p, err := c.Run(context.Background(), d.Session)
	if err != nil {
		t.Fatal("previous producer buffer alias", err)
	}
	raws[len(raws)-1][0] = '!'
	if err := ValidateWorkspaceProjection(p); err != nil {
		t.Fatal("returned producer buffer alias", err)
	}
}
