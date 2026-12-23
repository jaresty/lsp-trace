package acquisition

import (
	"context"
	"fmt"
	"testing"

	"lsp-trace/internal/lsp"
)

// A two-operation final-resolution branch harness, not a fabricated full
// acquisition history: initialize the cumulative prepare counter at its boundary
// and observe one document-symbol query and one exact-reference empty prepare.
// No source serialization costs are synthesized or replayed.
func TestSemanticScopedEmptyReferenceResolution(t *testing.T) {
	for _, scoped := range []bool{true, false} {
		for _, before := range []int{MaxPrepareProbes - 1, MaxPrepareProbes} {
			t.Run(fmt.Sprintf("scoped=%v/before=%d", scoped, before), func(t *testing.T) {
				a := item("a", 0)
				q := request(a)
				q.folderGroupWidth = 1
				scope, err := NewFrozenQueryDeclarationPrivateV2([]string{a.URI})
				if err != nil {
					t.Fatal(err)
				}
				q.frozenQueryDeclarationPrivateV2 = &scope
				q.frozenFolderOwner = scoped
				f := fixture()
				f.symbols[a.URI] = []lsp.DocumentSymbol{{Name: a.Name, Kind: a.Kind, Range: a.Range, SelectionRange: a.SelectionRange}}
				target := q.Root
				target.definitionLocation = true
				target.referenceSelection = &a.SelectionRange
				live := newRunner(context.Background(), f, q)
				live.result.Policy = MixedRelationPolicy
				live.result.Usage.PrepareProbes = before
				live.result.Usage.Requests = before
				want := live.resolve(target)
				expected := "MAX_PREPARE_PROBES"
				if scoped {
					expected = "PREPARE_RETURNED_NO_ITEM"
				}
				if want.Reason != expected {
					t.Fatalf("live branch fixture: %s", want.Reason)
				}
				plain := cloneNativeRequest(q)
				plain.folderGroupWidth = 0
				plain.frozenFolderOwner = false
				plain.frozenQueryDeclarationPrivateV2 = nil
				ledger := SemanticLedger{Intent: SemanticIntent{Request: plain, Policy: MixedRelationPolicy, ResolutionGroupWidth: 1, QueryScope: []string{a.URI}, ScopedPrepare: scoped}, CacheStops: []CacheQueryStop{}}
				for _, r := range live.result.Requests {
					o := SemanticObservation{ID: r.ID, TargetID: r.TargetID, NodeID: r.NodeID, Method: r.Method, Params: r.Params, Attempted: r.Attempted, Outcome: r.Outcome, Reason: r.Reason, CaptureComplete: r.CaptureComplete}
					if len(r.Response) > 0 {
						o.ProtocolKind = "NORMALIZED_OPERATION_RESULT"
						o.Protocol = r.Response
					}
					ledger.Observations = append(ledger.Observations, o)
				}
				request, err := semanticRequest(ledger.Intent)
				if err != nil {
					t.Fatal(err)
				}
				replay := newRunner(context.Background(), nil, request)
				replay.result.Policy = MixedRelationPolicy
				replay.result.Usage.PrepareProbes = before
				replay.result.Usage.Requests = before
				replay.semantic = &semanticReplay{ledger: ledger, ctx: &replayContext{Context: context.Background()}}
				got := replay.resolve(target)
				if replay.semantic.err != nil {
					t.Fatal(replay.semantic.err)
				}
				if !sameJSON(got, want) || replay.semantic.next != len(ledger.Observations) {
					t.Fatalf("ASSERT_SCOPED_EMPTY_EQUIVALENCE: got=%s want=%s", got.Reason, want.Reason)
				}
				if replay.result.Request.frozenFolderOwner {
					t.Fatal("replay granted live frozen authority")
				}
				if replay.result.Usage.PrepareProbes != live.result.Usage.PrepareProbes {
					t.Fatal("prepare accounting differs")
				}
			})
		}
	}
}
