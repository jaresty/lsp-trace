package retainedoperation

import (
	"encoding/json"
	"lsp-trace/internal/operation"
	"lsp-trace/internal/publication"
	ri "lsp-trace/internal/retainedinspection"
	rm "lsp-trace/internal/retainedmanifest"
	mixedfixture "lsp-trace/internal/retainedprojectiontestfixture"
	"lsp-trace/internal/sourceobject"
	"os"
	"testing"
)

type mixedOnlyLookup struct {
	store   *sourceobject.Store
	allowed sourceobject.Identity
	gets    int
	t       *testing.T
}

func (s *mixedOnlyLookup) Get(id sourceobject.Identity) (sourceobject.Object, error) {
	s.gets++
	if id != s.allowed {
		s.t.Fatal("unselected object loaded", id)
	}
	return s.store.Get(id)
}
func TestMixedReferenceSelectedOnlyAndOptionalLimits(t *testing.T) {
	path := t.TempDir()
	if err := os.Chmod(path, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := publication.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	_, ref := mixedfixture.MixedReferenceParentOptions(t, mixedfixture.MixedReferenceOptions{Notification: true, DistinctVersions: true}, root)
	manifest, err := ExportNativeReference(t.Context(), root, ref, MixedRetentionLimits{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := rm.CheckMetadataV2(manifest)
	if err != nil {
		t.Fatal(err)
	}
	identities := map[sourceobject.Identity]bool{}
	for _, o := range m.Observations {
		if o.Source != nil {
			identities[*o.Source] = true
		}
	}
	if len(identities) != 2 {
		t.Fatal("fixture must have two distinct source identities", len(identities))
	}
	chosen := m.Observations[0]
	store, err := sourceobject.NewUnbounded(root)
	if err != nil {
		t.Fatal(err)
	}
	lookup := &mixedOnlyLookup{store: store, allowed: *chosen.Source, t: t}
	request := ri.MixedRequest{Mode: ri.MixedMode, Manifest: string(manifest), Validation: "SEMANTIC", Body: "INCLUDE", Selections: []ri.MixedSelection{}}
	for _, b := range m.Bindings {
		if b.Range != nil {
			request.Selections = append(request.Selections, ri.MixedSelection{BindingID: b.ID, ObservationID: chosen.ID})
		}
	}
	call := func() *operation.Failure {
		raw, _ := json.Marshal(request)
		_, f := NewInspectHydratedHandlerWithMixed(nil, lookup)(t.Context(), operation.Request{Name: operation.InspectHydrated, Input: raw, ArtifactStore: root})
		return f
	}
	if f := call(); f != nil || lookup.gets != 1 {
		t.Fatal("only selected identity once", f, lookup.gets)
	}
	one := uint64(1)
	zero := uint64(0)
	for _, limits := range []*ri.MixedLimits{{MaxSourceBytes: &one}, {MaxParentBytes: &one}, {MaxSourceBytes: &zero}} {
		lookup.gets = 0
		request.Limits = limits
		if f := call(); f == nil || lookup.gets != 0 {
			t.Fatal("caller limit before selected reads", f, lookup.gets)
		}
	}
	request.Limits = nil
	request.Selections = append(request.Selections, ri.MixedSelection{BindingID: "absent"})
	lookup.gets = 0
	if f := call(); f == nil || lookup.gets != 0 {
		t.Fatal("complete selection must precede source reads", f, lookup.gets)
	}
	request.Selections = request.Selections[:len(request.Selections)-1]
	request.Validation = "METADATA"
	request.Body = "INCLUDE"
	if f := call(); f == nil || lookup.gets != 0 {
		t.Fatal("metadata cannot disclose bodies", f)
	}
	request.Body = "OMIT"
	request.Limits = &ri.MixedLimits{MaxOutputBytes: &one}
	if f := call(); f == nil || lookup.gets != 0 {
		t.Fatal("caller output limit ignored", f)
	}
}
