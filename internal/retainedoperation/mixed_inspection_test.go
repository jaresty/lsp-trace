package retainedoperation

import (
	"bytes"
	"context"
	"encoding/json"
	"lsp-trace/internal/operation"
	"lsp-trace/internal/publication"
	ri "lsp-trace/internal/retainedinspection"
	rm "lsp-trace/internal/retainedmanifest"
	rp "lsp-trace/internal/retainedprojection"
	mixedfixture "lsp-trace/internal/retainedprojectiontestfixture"
	"lsp-trace/internal/schema"
	"lsp-trace/internal/sourceobject"
	"os"
	"path/filepath"
	"testing"
)

type mixedSpy struct {
	store            *sourceobject.Store
	gets             int
	missing, corrupt bool
	cancel           context.CancelFunc
}

func (s *mixedSpy) Get(id sourceobject.Identity) (sourceobject.Object, error) {
	s.gets++
	if s.cancel != nil {
		s.cancel()
	}
	if s.missing {
		return sourceobject.Object{}, &sourceobject.Error{Code: sourceobject.CodeMissing}
	}
	o, e := s.store.Get(id)
	if s.corrupt {
		o.Bytes = []byte("corrupt")
	}
	return o, e
}
func TestMixedReferencePublicHandlerSelectionAndBoundaries(t *testing.T) {
	path := t.TempDir()
	if err := os.Chmod(path, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := publication.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	_, ref := mixedfixture.MixedReferenceParent(t, true, root)
	manifest, err := ExportNativeReference(t.Context(), root, ref, MixedRetentionLimits{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := rm.CheckMetadataV2(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = schema.ValidateFor(manifest, schema.FamilyRetainedAvailability, "v2"); err == nil {
		t.Fatal("native manifest incorrectly accepted as retired mixed schema", err)
	}
	store, err := sourceobject.NewUnbounded(root)
	if err != nil {
		t.Fatal(err)
	}
	spy := &mixedSpy{store: store}
	request := ri.MixedRequest{Mode: ri.MixedMode, Manifest: string(manifest), Validation: "METADATA", Body: "OMIT", Selections: []ri.MixedSelection{}}
	call := func(ctx context.Context) (operation.Result, *operation.Failure) {
		raw, _ := json.Marshal(request)
		return NewInspectHydratedHandlerWithMixed(nil, spy)(ctx, operation.Request{Name: operation.InspectHydrated, Input: raw, ArtifactStore: root})
	}
	metadata, f := call(t.Context())
	if f != nil || spy.gets != 0 || !bytes.Contains(metadata.Artifact, []byte(rm.MetadataOnlyV2)) {
		t.Fatalf("metadata: gets=%d failure=%v", spy.gets, f)
	}
	request.Validation = "SEMANTIC"
	if _, f = call(t.Context()); f != nil || spy.gets != 0 {
		t.Fatal("semantic OMIT source access", f, spy.gets)
	}
	request.Body = "INCLUDE"
	kinds := map[string]bool{}
	siblings := map[string]bool{}
	for _, b := range m.Bindings {
		if b.Range == nil || len(b.Candidates) == 0 {
			continue
		}
		request.Selections = append(request.Selections, ri.MixedSelection{BindingID: b.ID, ObservationID: b.Candidates[0]})
		kinds[b.Kind] = true
		if b.Kind == "SIBLING" {
			siblings[b.Role+":"+b.RangeRole] = true
		}
	}
	projected, f := call(t.Context())
	if f != nil || spy.gets != 1 {
		t.Fatalf("selected dedup: gets=%d failure=%v", spy.gets, f)
	}
	var result rp.MixedResult
	if err = json.Unmarshal(projected.Artifact, &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Rows) != len(request.Selections) || len(siblings) != 6 || !kinds["D"] || !kinds["R"] || !kinds["CALLS"] || result.AnalyzedVersion != "ANALYZED_VERSION_UNVERIFIED" {
		t.Fatalf("typed rows/kinds/ranges: %v %v rows=%d", kinds, siblings, len(result.Rows))
	}
	for _, row := range result.Rows {
		if row.Projection == nil || len(row.Projection.EmittedSpans) == 0 {
			t.Fatalf("no exact range body: %+v", row)
		}
	}
	if _, err = schema.ValidateFor(projected.Artifact, schema.FamilyMixedSourceProjection, "v1"); err != nil {
		t.Fatal("public projection schema", err)
	}
	// Choosing another same-byte version changes observation attribution, not content identity.
	request.Selections = []ri.MixedSelection{{BindingID: request.Selections[0].BindingID}}
	spy.gets = 0
	ambiguous, f := call(t.Context())
	if f != nil || spy.gets != 0 || !bytes.Contains(ambiguous.Artifact, []byte(`"state":"AMBIGUOUS"`)) {
		t.Fatal("ambiguous must not select first", f, spy.gets)
	}
	// Use the exact selected binding's candidate, not table order.
	for _, b := range m.Bindings {
		if b.ID == request.Selections[0].BindingID {
			request.Selections[0].ObservationID = b.Candidates[len(b.Candidates)-1]
		}
	}
	spy.missing = true
	missing, f := call(t.Context())
	if f != nil || !bytes.Contains(missing.Artifact, []byte(`"state":"UNAVAILABLE"`)) {
		t.Fatal("missing selected source", f)
	}
	spy.missing = false
	spy.corrupt = true
	if _, f = call(t.Context()); f == nil {
		t.Fatal("corrupt source accepted")
	}
	spy.corrupt = false
	ctx, cancel := context.WithCancel(t.Context())
	spy.cancel = cancel
	if _, f = call(ctx); f == nil {
		t.Fatal("post-Get cancellation delivered")
	}
	spy.cancel = nil
	if err = os.Remove(filepath.Join(path, rm.MixedParentPrefix+m.Parent.Object.ID+".json")); err != nil {
		t.Fatal(err)
	}
	spy.gets = 0
	if _, f = call(t.Context()); f == nil || spy.gets != 0 {
		t.Fatal("missing parent allowed semantic lookup", f, spy.gets)
	}
	request.Validation = "METADATA"
	request.Body = "OMIT"
	if _, f = call(t.Context()); f != nil || spy.gets != 0 {
		t.Fatal("metadata required parent", f, spy.gets)
	}
}
