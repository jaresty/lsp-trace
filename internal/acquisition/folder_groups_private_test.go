package acquisition

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	syntax "lsp-trace/internal/adr0011methodsyntax"
	"lsp-trace/internal/lsp"
)

func TestFolderGroupedDistinctTargets(t *testing.T) {
	for _, count := range []int{17, 65, 100} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			f := &supplyClient{fakeClient: fixture()}
			items := make([]lsp.CallHierarchyItem, count)
			for i := range items {
				items[i] = item(fmt.Sprintf("f%03d", i), uint32(i))
				f.add(items[i])
			}
			f.edge(items[15], items[16])
			q := request(items[0], items[1:]...)
			q.Limits.MaxRequests = new(1000)
			q.Limits.Timeout = 10 * time.Second
			if count > 64 && ValidateRequest(q) == nil {
				t.Fatal("public request limit lost")
			}
			q, err := q.WithFolderGroupsPrivate(16)
			if err != nil {
				t.Fatal(err)
			}
			q, err = q.WithFrozenQueryDeclarationPrivateV2(declarationPrivateV2(t, []string{items[0].URI}))
			if err != nil {
				t.Fatal(err)
			}
			r, err := AcquireFrozenFolderPrivate(context.Background(), f, q, func(_ context.Context, _ AcquisitionContext, _ Supply, method string, _ lsp.Position, _, _ int) (DefinitionObservation, error) {
				raw := []byte(`[]`)
				locations, fail := syntax.ParseRaw(method, raw, 1000)
				if fail != nil {
					t.Fatal(fail)
				}
				pair, e := json.Marshal(struct{ ResultBase64 []byte }{raw})
				return DefinitionObservation{Pair: pair, Locations: locations}, e
			})
			if err != nil {
				t.Fatalf("ordered target delivery: %v", err)
			}
			if len(r.Targets) != count {
				t.Fatalf("target count %d", len(r.Targets))
			}
			if count == 100 {
				var widths []int
				for group := range q.resolutionGroups(r.Targets) {
					widths = append(widths, len(group))
				}
				if !slices.Equal(widths, []int{16, 16, 16, 16, 16, 16, 4}) {
					t.Fatalf("group widths: %v", widths)
				}
			}
			for i, v := range r.Targets {
				if v.Requested.ID != append([]Target{q.Root}, q.RequiredTargets...)[i].ID {
					t.Fatalf("lost target order at %d", i)
				}
				if v.Admission != Admitted || v.Resolution.Identity == nil || v.Resolution.Identity.ID != node(items[i]).ID {
					t.Fatalf("target %d: admission=%s resolution=%s prepare probes=%d", i, v.Admission, v.Resolution.Status, r.Usage.PrepareProbes)
				}
			}
			if err := r.CheckFolderDeliveryPrivate(); err != nil || r.Usage.PrepareProbes != count {
				t.Fatalf("group delivery: %v, probes=%d", err, r.Usage.PrepareProbes)
			}
			if count > MaxPrepareProbes {
				unscoped := r
				unscoped.Request.frozenFolderOwner = false
				if ValidateResult(unscoped) == nil {
					t.Fatal("detached owner accepted excess probes")
				}
			}
			if len(r.Graph.Edges) != 1 || len(r.EdgeObservations) == 0 || r.Graph.Edges[0].CallerNodeID != node(items[15]).ID || r.Graph.Edges[0].CalleeNodeID != node(items[16]).ID || r.EdgeObservations[0].RelationID != r.Graph.Edges[0].RelationID || r.EdgeObservations[0].RequestID == "" {
				t.Fatalf("cross-boundary evidence: %d edges, %d observations", len(r.Graph.Edges), len(r.EdgeObservations))
			}
			for _, obs := range r.EdgeObservations {
				i := slices.IndexFunc(r.Requests, func(rec RequestRecord) bool { return rec.ID == obs.RequestID })
				if i < 0 {
					t.Fatal("missing original", obs.RequestID)
				}
				rec := r.Requests[i]
				if !rec.Attempted || !rec.CaptureComplete || rec.Outcome != "SUCCESS" || len(rec.Response) == 0 {
					t.Fatalf("unbound edge observation %+v", obs)
				}
			}
		})
	}
}
