package retainedoperation

import (
	"encoding/json"
	"reflect"
	"testing"

	gp "lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/publication"
	ri "lsp-trace/internal/retainedinspection"
	rm "lsp-trace/internal/retainedmanifest"
	rp "lsp-trace/internal/retainedprojection"
	fixture "lsp-trace/internal/retainedprojectiontestfixture"
	rr "lsp-trace/internal/retainedresolver"
	"lsp-trace/internal/sourceobject"
	sp "lsp-trace/internal/sourceprojection"
)

// These are independent native bindings, not the retired V2 document envelope.
// The item discloses the full function; the selection names A; the call site
// selects only the emoji. A split call site is retained protocol evidence whose
// coordinates must be rejected when source bytes are actually projected.
func nativeConformanceFixture(t *testing.T, split bool) (ri.MixedRequest, rm.ManifestV2, *publication.Root, sourceobject.Object) {
	t.Helper()
	parent, root := fixture.NativeFixture(t, fixture.MixedReferenceOptions{Notification: true, UTF16Source: true, SplitUTF16CallSite: split})
	ref, err := publication.StoreObjectContext(t.Context(), root, gp.NativeRecordPrefix, parent)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := ExportNativeReference(t.Context(), root, ref, MixedRetentionLimits{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := rm.CheckMetadataV2(raw)
	if err != nil {
		t.Fatal(err)
	}
	request := ri.MixedRequest{Mode: ri.MixedMode, Manifest: string(raw), Validation: "SEMANTIC", Body: "INCLUDE", Selections: []ri.MixedSelection{}}
	seen := map[string]bool{}
	var id sourceobject.Identity
	for _, b := range m.Bindings {
		key := b.Kind + "/" + b.RangeRole
		if b.Range == nil || b.Range.Start.Line != 0 || len(b.Candidates) == 0 || seen[key] {
			continue
		}
		if key != "ENDPOINT/ITEM_RANGE" && key != "ENDPOINT/SELECTION_RANGE" && key != "CALLS/CALL_SITE" {
			continue
		}
		observation := b.Candidates[0]
		for _, o := range m.Observations {
			if o.ID != observation || o.Source == nil {
				continue
			}
			if id.Digest != "" && id != *o.Source {
				t.Fatal("fixture selections do not share a source")
			}
			id = *o.Source
			request.Selections = append(request.Selections, ri.MixedSelection{BindingID: b.ID, ObservationID: observation})
			seen[key] = true
		}
	}
	if len(seen) != 3 {
		t.Fatal("fixture lacks independent item/selection/call-site bindings", seen)
	}
	store, err := sourceobject.NewUnbounded(root)
	if err != nil {
		t.Fatal(err)
	}
	object, err := store.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	return request, m, root, object
}

func TestNativeConformanceUTF16RangesAndQualification(t *testing.T) {
	request, m, root, object := nativeConformanceFixture(t, false)
	if m.Authority != 0 || m.Accepted || m.SourceGraphComplete != "UNKNOWN" || m.GraphFactsAdded != 0 || m.Qualification != "NO_AUTHENTICATED_ANALYZED_SOURCE_IDENTITY" || m.AnalyzedVersion != gp.Unverified {
		t.Fatal("native manifest overclaims authority/completeness/source identity")
	}
	lookup := &countingLookup{object: object}
	result, failure := executeNative(t, request, root, lookup)
	if failure != nil {
		t.Fatal(failure)
	}
	if lookup.calls != 1 {
		t.Fatal("shared native source was not read exactly once", lookup.calls)
	}
	var view rp.MixedResult
	if err := json.Unmarshal(result.Artifact, &view); err != nil {
		t.Fatal(err)
	}
	if view.Qualification != m.Qualification || view.AnalyzedVersion != m.AnalyzedVersion || !reflect.DeepEqual(view.Parent, m.Parent) || !reflect.DeepEqual(view.Observations, m.Observations) || !reflect.DeepEqual(view.Outcomes, m.Outcomes) {
		t.Fatal("projection invented qualification, observations or outcomes")
	}
	wanted := map[string]rm.MixedBindingV2{}
	for _, s := range request.Selections {
		for _, b := range m.Bindings {
			if b.ID == s.BindingID {
				wanted[b.ID] = b
			}
		}
	}
	if len(view.Rows) != len(wanted) {
		t.Fatal("requested selection coverage differs")
	}
	bodies := map[string]string{"ENDPOINT/ITEM_RANGE": "func A() { B(\"😀\") }", "ENDPOINT/SELECTION_RANGE": "A", "CALLS/CALL_SITE": "😀"}
	ranges := map[string]sp.Range{
		"ENDPOINT/ITEM_RANGE":      {Start: sp.Position{}, End: sp.Position{Character: 20}},
		"ENDPOINT/SELECTION_RANGE": {Start: sp.Position{Character: 5}, End: sp.Position{Character: 6}},
		"CALLS/CALL_SITE":          {Start: sp.Position{Character: 14}, End: sp.Position{Character: 16}},
	}
	for _, row := range view.Rows {
		binding, ok := wanted[row.Binding.ID]
		if !ok || !reflect.DeepEqual(binding, row.Binding) {
			t.Fatal("invented, duplicate or changed binding")
		}
		delete(wanted, row.Binding.ID)
		key := binding.Kind + "/" + binding.RangeRole
		p := row.Projection
		if row.State != "SELECTED_OBJECT_VERIFIED; ANALYZED_VERSION_UNVERIFIED" || p == nil || len(p.Units) != 1 {
			t.Fatal("native body disposition", row.State)
		}
		unit := p.Units[0]
		if unit.Range != ranges[key] || unit.Body != bodies[key] || unit.PositionEncoding != "utf-16" || unit.SourceDigest != object.Identity.Digest || unit.SourceByteLength != len(object.Bytes) || unit.OccurrenceID != binding.Location.Pointer || unit.GraphSubjectID != binding.ID || unit.RelationProvenance != "SERVER_REPORTED" {
			t.Fatalf("native range/provenance/UTF16 body changed for %s: %+v", key, unit)
		}
		if p.Accounting.Candidates != 1 || p.Accounting.Selected != 1 || p.Accounting.Terminal != 1 || p.Accounting.Omitted != 0 || p.Accounting.Unevaluated != 0 || p.Accounting.LogicalSelectedBytes != len(unit.Body) || len(p.Omissions) != 0 || !p.PrivacySummary.BodyRequested || p.PrivacySummary.BodyReturned != 1 || p.PrivacySummary.BodyWithheld != 0 {
			t.Fatal("native row disclosure accounting differs", p.Accounting, p.PrivacySummary)
		}
	}
	if len(wanted) != 0 {
		t.Fatal("requested bindings omitted")
	}
}

func TestNativeConformanceQualificationCannotBePromoted(t *testing.T) {
	request, manifest, _, object := nativeConformanceFixture(t, false)
	for name, mutate := range map[string]func(*rm.ManifestV2){
		"authority":        func(m *rm.ManifestV2) { m.Authority = 1 },
		"acceptance":       func(m *rm.ManifestV2) { m.Accepted = true },
		"completeness":     func(m *rm.ManifestV2) { m.SourceGraphComplete = "COMPLETE" },
		"graph-facts":      func(m *rm.ManifestV2) { m.GraphFactsAdded = 1 },
		"analyzed-version": func(m *rm.ManifestV2) { m.AnalyzedVersion = "VERIFIED" },
	} {
		t.Run(name, func(t *testing.T) {
			m := manifest
			mutate(&m)
			raw, err := json.Marshal(m)
			if err != nil {
				t.Fatal(err)
			}
			r := request
			r.Manifest = string(raw)
			lookup := &countingLookup{object: object}
			result, failure := executeNative(t, r, nil, lookup)
			assertNativeFailure(t, result, failure, "RESOLVE", "PROJECTION_FAILED")
			if lookup.calls != 0 {
				t.Fatal("overclaimed qualification reached source IO")
			}
		})
	}
}

func TestNativeConformanceInvalidUTF16IsAtomic(t *testing.T) {
	request, _, root, object := nativeConformanceFixture(t, true)
	lookup := &countingLookup{object: object}
	result, failure := executeNative(t, request, root, lookup)
	assertNativeFailure(t, result, failure, "RESOLVE", "PROJECTION_FAILED")
	if lookup.calls != 1 {
		t.Fatal("invalid range did not reach exact-once source verification", lookup.calls)
	}
}

func TestNativeConformanceOmitSelectionCoverage(t *testing.T) {
	request, m, root, object := nativeConformanceFixture(t, false)
	request.Body = "OMIT"
	for _, validation := range []string{"METADATA", "SEMANTIC"} {
		t.Run(validation, func(t *testing.T) {
			request.Validation = validation
			lookup := &countingLookup{object: object}
			host := root
			if validation == "METADATA" {
				host = nil
			}
			result, failure := executeNative(t, request, host, lookup)
			if failure != nil || lookup.calls != 0 {
				t.Fatal("OMIT fetched source or failed", failure, lookup.calls)
			}
			var view rp.MixedResult
			if err := json.Unmarshal(result.Artifact, &view); err != nil {
				t.Fatal(err)
			}
			expected := map[string]string{}
			for _, s := range request.Selections {
				for _, b := range m.Bindings {
					if b.ID == s.BindingID {
						expected[b.ID] = b.Availability
					}
				}
			}
			if len(view.Rows) != len(expected) {
				t.Fatal("OMIT selection coverage differs")
			}
			for _, row := range view.Rows {
				state, ok := expected[row.Binding.ID]
				if !ok || row.State != state || row.Projection != nil {
					t.Fatal("OMIT invented disclosure or lost availability")
				}
				delete(expected, row.Binding.ID)
			}
			if len(expected) != 0 {
				t.Fatal("OMIT lost requested binding")
			}
		})
	}
}

func TestNativeConformanceMissingSelectionBeforeAnyIO(t *testing.T) {
	request, _, _, _ := nativeConformanceFixture(t, false)
	request.Selections = append(request.Selections, ri.MixedSelection{BindingID: "absent"})
	gets := 0
	raw, err := rp.ProjectNativeObserved(t.Context(), request, nil, nil, func(gp.NativeObjectRole, sourceobject.Identity) { gets++ })
	if !rr.IsCode(err, rr.CodeEntryMissing) || raw != nil || gets != 0 {
		t.Fatal("missing selection reached IO or produced artifact", err, gets)
	}
}
