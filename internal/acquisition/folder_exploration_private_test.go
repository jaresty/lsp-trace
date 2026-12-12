package acquisition

import (
	"context"
	"lsp-trace/internal/lsp"
	"testing"
)

// A wide unresolved symbol and its alias consume one finite search. The next
// exact root needs one more real prepare; only a frozen grouped owner may send it.
func TestFolderScopedExploration(t *testing.T) {
	for _, frozen := range []bool{false, true} {
		f := fixture()
		a, b := item("wide", 0), item("exact", 1)
		a.Range.End.Character = 1000
		f.add(a)
		f.add(b)
		delete(f.items, prepareKey(lsp.PrepareCallHierarchyParams{TextDocument: lsp.TextDocumentIdentifier{URI: a.URI}, Position: a.SelectionRange.Start}))
		q := request(a)
		q.Root.DownDepth = 0
		q.Root.UpDepth = 0
		q.Root.Locator = Locator{URI: a.URI, Symbol: a.Name}
		alias := q.Root
		alias.ID = "alias"
		exact := target("exact", b)
		exact.DownDepth = 0
		exact.UpDepth = 0
		q.RequiredTargets = []Target{alias, exact}
		q, err := q.WithFolderGroupsPrivate(2)
		if err != nil {
			t.Fatal(err)
		}
		q, err = q.WithFrozenQueryDeclarationPrivateV2(declarationPrivateV2(t, []string{a.URI}))
		if err != nil {
			t.Fatal(err)
		}
		acquire := AcquireDefinitionProbePrivate
		if frozen {
			acquire = AcquireFrozenFolderPrivate
		}
		r, err := acquire(context.Background(), f, q, func(context.Context, AcquisitionContext, Supply, string, lsp.Position, int, int) (DefinitionObservation, error) {
			panic("unexpected definition")
		})
		if err != nil {
			t.Fatal(err)
		}
		seen := map[string]bool{}
		for _, rec := range r.Requests {
			if rec.Attempted && rec.Method == "textDocument/prepareCallHierarchy" {
				k := string(rec.Params)
				if seen[k] {
					t.Fatal("duplicate exploratory prepare", k)
				}
				seen[k] = true
			}
		}
		want := MaxPrepareProbes
		status := ResolutionBlocked
		if frozen {
			want++
			status = Resolved
		}
		if len(seen) != want || r.Usage.PrepareProbes != want || r.Targets[0].Resolution.Reason != "MAX_PREPARE_PROBES" || r.Targets[1].Resolution.Reason != "MAX_PREPARE_PROBES" || r.Targets[2].Resolution.Status != status {
			t.Fatalf("frozen=%t attempts=%d usage=%+v resolutions=%+v", frozen, len(seen), r.Usage, r.Targets)
		}
	}
}
