package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceobject"
	inv "lsp-trace/inventory"
)

// Retained input only. No source workspace or provider executable is accessed.
func offlineRelationshipFixture(t *testing.T) *referenceFixture {
	t.Helper()
	return offlineRelationshipRecordFixture(t, "inventory-provider-record.json")
}

func offlineRelationshipRecordFixture(t *testing.T, name string) *referenceFixture {
	t.Helper()
	f := &referenceFixture{path: filepath.Join(t.TempDir(), "inventory.json"), root: t.TempDir()}
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &f.record); err != nil {
		t.Fatal(err)
	}
	root, err := publication.OpenRoot(f.root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	store, err := sourceobject.NewUnbounded(root)
	if err != nil {
		t.Fatal(err)
	}
	f.store = &referenceCountingStore{store: store, gets: map[sourceobject.Identity]int{}, publishes: map[sourceobject.Identity]int{}}
	f.deps = inv.ReferenceDependencies{Artifacts: root, Objects: f.store}
	f.batch, err = inv.ReferenceBatch(t.Context(), raw, f.deps)
	if err != nil {
		t.Fatal(err)
	}
	f.retained, _, err = provider.RetainRecord(f.record)
	if err != nil {
		t.Fatal(err)
	}
	f.owner, err = inv.NewReference(f.path, func(context.Context, inv.Scope) (inv.Batch, error) { return f.batch, nil }, f.deps)
	if err != nil {
		t.Fatal(err)
	}
	f.run, err = f.owner.Start(t.Context(), inv.Scope{Roots: f.record.Scope.Roots})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	ticks := time.NewTicker(time.Millisecond)
	defer ticks.Stop()
	for {
		v, err := f.owner.Read(f.run, inv.Selection{})
		if err != nil {
			t.Fatal(err)
		}
		if v.Status == "ready" {
			break
		}
		if v.Status != "acquiring" {
			t.Fatal("fixture failed", v.Status, v.Failure)
		}
		select {
		case <-deadline.C:
			t.Fatal("offline fixture publication did not complete")
		case <-ticks.C:
		}
	}
	// Physically remove all retained source bodies. Only exact global transcript
	// objects remain. The counter rejects a read even if a caller swallows its error.
	for _, s := range f.batch.Reference.Sources {
		if err := os.Remove(filepath.Join(f.root, strings.TrimPrefix(s.Object.Digest, "sha256:"))); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	f.store.reset()
	configureGlobalFixture(t, f.root, "[profiles.unused]\ncommand='never-execute-a-provider'\n")
	return f
}

func TestInventoryRelationshipsOfflineCLI(t *testing.T) {
	f := offlineRelationshipFixture(t)
	cli := func(selection inv.Selection) inv.View {
		t.Helper()
		raw, err := json.Marshal(selection)
		if err != nil {
			t.Fatal(err)
		}
		var out, diagnostic bytes.Buffer
		code := runInventory(t.Context(), []string{"read", filepath.Dir(f.path), string(f.run), "-"}, bytes.NewReader(raw), &out, &diagnostic)
		if code != 0 {
			t.Fatalf("offline CLI code=%d stderr=%s", code, diagnostic.String())
		}
		var v inv.View
		if err = json.Unmarshal(out.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	// The consumer obtains exact IDs only through discovery; no Structure, export,
	// SQL, provider operation or join against another view is needed.
	d := cli(inv.Selection{Discovery: &inv.DiscoveryRequest{Name: "B", Page: inv.PageRequest{Size: 10}}})
	if d.Discovery == nil || d.Discovery.Matches != 1 || d.Discovery.Ambiguous {
		t.Fatalf("P1 CLI discovery: %+v", d.Discovery)
	}
	id := d.Discovery.Candidates[0].NodeID
	q := inv.Selection{Relations: &inv.RelationsRequest{NodeIDs: []string{id}, Direction: "incoming", Kind: "graph", Page: inv.PageRequest{Size: 1}}}
	var rows []inv.RelationshipRow
	for {
		v := cli(q)
		if v.Structure != nil || v.Source != nil || v.ReferenceEvidence != nil || len(v.ReferenceContentVerified) != 0 {
			t.Fatal("P6 unrelated content returned")
		}
		rows = append(rows, v.Relations.Rows...)
		if v.Page.Next == "" {
			break
		}
		q.Relations.Page.After = v.Page.Next
	}
	if len(rows) == 0 {
		t.Fatal("P2 no caller rows")
	}
	for _, r := range rows {
		if r.Graph == nil || r.Graph.Caller.Name != "A" || r.Graph.Callee.Name != "B" || r.Graph.Caller.URI == "" || r.Graph.SiteURI != r.Graph.Caller.URI || len(r.Graph.CallSites) == 0 || r.Graph.RelationID == "" {
			t.Fatalf("P2 unreadable caller answer: %+v", r.Graph)
		}
	}
	q.Relations.Kind = "observations"
	q.Relations.Page = inv.PageRequest{Size: 100}
	observed := cli(q)
	if len(observed.Relations.Rows) == 0 {
		t.Fatal("P3 provider entries absent")
	}
	for _, r := range observed.Relations.Rows {
		if r.Observation == nil || r.Graph != nil || r.Observation.ExecutionID == "" || len(r.Observation.Consumers) != 1 || r.Observation.Consumers[0].UseID == "" || r.Observation.Endpoint.NodeID != "" || !json.Valid(r.Observation.RawEntry) {
			t.Fatal("P3 observation identity/qualification", r)
		}
	}
	t.Logf("offline discovery -> %s -> %d incoming graph rows, %d provider execution-entry rows; direction state=%s", id, len(rows), len(observed.Relations.Rows), observed.Relations.Summary.Directions[0].State)
}

func TestInventoryRelationshipsReferenceBoundary(t *testing.T) {
	f := offlineRelationshipFixture(t)
	discovery := inv.Selection{Discovery: &inv.DiscoveryRequest{Page: inv.PageRequest{Size: 100}}}
	d := f.read(t, discovery)
	if d.ReferenceValidation != "GLOBAL_SEMANTIC_CORRESPONDENCE_VALIDATED; SOURCE_CONTENT_VALIDATION_SELECTED_ONLY" || len(d.ReferenceContentVerified) != 0 {
		t.Fatal("P6 validation boundary", d.ReferenceValidation)
	}
	assertReferenceGetIdentities(t, f.store, d.ReferenceGlobalDependencies)
	ids := []string{}
	for _, n := range d.Discovery.Candidates {
		ids = append(ids, n.NodeID)
	}
	p, err := f.record.Projection()
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"graph", "observations"} {
		f.store.reset()
		v := f.read(t, inv.Selection{Relations: &inv.RelationsRequest{NodeIDs: ids, Kind: kind, Direction: "both", Page: inv.PageRequest{Size: 100}}})
		if !reflect.DeepEqual(d.Coverage, v.Coverage) || v.Structure != nil || v.Source != nil || v.Grouping != nil || v.ReferenceEvidence != nil || len(v.ReferenceContentVerified) != 0 {
			t.Fatal("P4/P6 coverage changed or unrelated content materialized")
		}
		assertReferenceGetIdentities(t, f.store, v.ReferenceGlobalDependencies)
		if kind == "graph" {
			if len(v.Relations.Rows) != len(p.Graph.Edges) {
				t.Fatal("P2 exact retained multiset count")
			}
			for _, e := range p.Graph.Edges {
				found := false
				for _, r := range v.Relations.Rows {
					g := r.Graph
					if g.RelationID == e.RelationID && g.Caller.NodeID == e.CallerNodeID && g.Callee.NodeID == e.CalleeNodeID && reflect.DeepEqual(g.CallSites, e.CallSites) {
						found = true
					}
				}
				if !found {
					t.Fatal("P2 retained relation lost", e.RelationID)
				}
			}
		}
	}
	for _, s := range []inv.Selection{{Discovery: discovery.Discovery, Structure: true}, {Discovery: discovery.Discovery, Relations: &inv.RelationsRequest{NodeIDs: ids, Kind: "graph", Direction: "both"}}, {Relations: &inv.RelationsRequest{NodeIDs: []string{"unknown"}, Kind: "graph", Direction: "both"}}} {
		if _, err := f.owner.Read(f.run, s); !errors.Is(err, inv.ErrInvalid) {
			t.Fatal("P5 mixed/unknown selection accepted", err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	f.store.reset()
	if _, err := f.owner.ReadContext(ctx, f.run, discovery); !errors.Is(err, context.Canceled) || len(f.store.gets) != 0 {
		t.Fatal("P6 canceled read", err)
	}
	// Cancellation observed during a synchronous global-object callback still
	// refuses the whole read; it must not return a partially populated View.
	midCtx, midCancel := context.WithCancel(t.Context())
	defer midCancel()
	deps := f.deps
	deps.Objects = &relationshipCancelObjects{ReferenceObjects: f.store, cancel: midCancel}
	midOwner, err := inv.ReopenReference(f.path, deps)
	if err != nil {
		t.Fatal(err)
	}
	f.store.reset()
	mid, err := midOwner.ReadContext(midCtx, f.run, discovery)
	if !errors.Is(err, context.Canceled) || mid.Run != "" || len(f.store.gets) != 1 {
		t.Fatal("P6 mid-read cancellation", mid, err, f.store.gets)
	}

	// The cursor binds real persisted state, not merely a caller-supplied string.
	first := f.read(t, inv.Selection{Discovery: &inv.DiscoveryRequest{Page: inv.PageRequest{Size: 1}}})
	if first.Page.Next == "" {
		t.Fatal("fixture needs multiple identities")
	}
	continued := inv.Selection{Discovery: &inv.DiscoveryRequest{Page: inv.PageRequest{After: first.Page.Next}}}
	reopened, err := inv.ReopenReference(f.path, f.deps)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = reopened.Read(f.run, continued); err != nil {
		t.Fatal("P5 unchanged reopen invalidated cursor", err)
	}
	if err = f.owner.Cancel(f.run); err != nil {
		t.Fatal(err)
	}
	if _, err = f.owner.Read(f.run, continued); !errors.Is(err, inv.ErrStale) {
		t.Fatal("P5 changed state accepted cursor", err)
	}
	f.store.corrupt = true
	if _, err := f.owner.Read(f.run, discovery); err == nil {
		t.Fatal("P6 corrupt global reference accepted")
	}
}

type relationshipCancelObjects struct {
	inv.ReferenceObjects
	cancel context.CancelFunc
}

func (s *relationshipCancelObjects) Get(id sourceobject.Identity) (sourceobject.Object, error) {
	object, err := s.ReferenceObjects.Get(id)
	s.cancel()
	return object, err
}

func TestInventoryRelationshipsClosedJSONAndHelp(t *testing.T) {
	f := offlineRelationshipFixture(t)
	for _, raw := range []string{`{"Discovery":{"Name":"A","SQL":"select"}}`, `{"Relations":{"NodeIDs":["unknown"],"Kind":"graph","Direction":"sideways"}}`, `{"Discovery":{},"Relations":{"NodeIDs":["unknown"],"Kind":"graph","Direction":"both"}}`} {
		var out, diagnostic bytes.Buffer
		if code := runInventory(t.Context(), []string{"read", filepath.Dir(f.path), string(f.run), "-"}, strings.NewReader(raw), &out, &diagnostic); code == 0 || out.Len() != 0 {
			t.Fatal("P5 closed selector accepted", raw)
		}
	}
	var out, diagnostic bytes.Buffer
	if runInventory(t.Context(), []string{"--help"}, nil, &out, &diagnostic) != 0 {
		t.Fatal(diagnostic.String())
	}
	for _, term := range []string{"Discovery", "NodeIDs", "Relations", "observations", "incoming"} {
		if !strings.Contains(out.String(), term) {
			t.Fatal("missing relationships help", term)
		}
	}
}
