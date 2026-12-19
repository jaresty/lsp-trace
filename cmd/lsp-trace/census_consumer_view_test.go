//go:build darwin || linux

package main

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	ai "lsp-trace/internal/applicationinventory"
	census "lsp-trace/internal/censusacquisition"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	"lsp-trace/internal/inventoryview"
)

func TestConsumerSchema(t *testing.T) {
	for _, tc := range []struct {
		schema, manifest string
		want             bool
	}{
		{sc.RetainedWorkspaceEvidenceVersionV4, "v3", true},
		{sc.RetainedWorkspaceEvidenceVersionV3, "v4", false},
		{"", "v4", false}, {"unknown", "v4", false},
	} {
		raw, _ := json.Marshal(map[string]any{"Schema": tc.schema, "Trace": map[string]string{"Version": tc.manifest}})
		if censusConsumerEvidence(raw) != tc.want {
			t.Fatal("P2 schema classification incorrectly uses manifest version", tc)
		}
	}
	t.Log("P2 actual Schema, not Trace.Version, controls eligibility")
}
func TestConsumerSelection(t *testing.T) {
	for _, s := range []string{"context", "root", "dependencies"} {
		if censusConsumerSelection(s, "-") != nil || censusConsumerSelection(s, "node") == nil {
			t.Fatal("P5 root selector", s)
		}
	}
	for _, s := range []string{"member", "member-info"} {
		if censusConsumerSelection(s, "exact-id") != nil || censusConsumerSelection(s, "") == nil || censusConsumerSelection(s, "-") == nil {
			t.Fatal("P5 exact selector", s)
		}
	}
	for _, s := range []string{"manifest", "facets", "all-relations", "answer", "submit"} {
		if censusConsumerSelection(s, "-") == nil {
			t.Fatal("P6 expanded selection", s)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e := censusRecordViewProfile(ctx, ai.DurableStore{}, "", ai.RecordBinding{}, "root", "-", "json", true); e != context.Canceled {
		t.Fatal("P3 cancellation", e)
	}
	t.Log("P3/P5/P6 bounded selection and pre-access cancellation")
}
func TestConsumerDependencies(t *testing.T) {
	m, s, b := dependenciesFixture()
	zero := 0
	s.Facets = []census.MixedFacet{{ExecutionID: "same-execution", State: "OBSERVED_EMPTY", EntryCount: &zero}, {ExecutionID: "bind-a", State: "UNAVAILABLE"}, {ExecutionID: "same-execution", State: "OBSERVED_EMPTY", EntryCount: &zero}, {ExecutionID: "unrelated", State: "UNAVAILABLE"}}
	content, _, _, _, e := censusConsumerContent(m, s, b, "task", "/explicit store/$(literal)", "dependencies", "-", "json")
	if e != nil {
		t.Fatal(e)
	}
	var got struct {
		Instructions string
		Relations    []censusConsumerDependencyRow
		FacetsNull   bool
		FacetsCount  int
	}
	if e = json.Unmarshal([]byte(content), &got); e != nil {
		t.Fatal(e)
	}
	if len(got.Relations) != 5 || got.FacetsNull || got.FacetsCount != 4 {
		t.Fatal("P4 multiplicity/facet cardinality", got)
	}
	for i, j := range []int{0, 2, 3, 4, 5} {
		r := got.Relations[i]
		if !reflect.DeepEqual(r.Relation, s.Relations[j]) || !reflect.DeepEqual(r.Facets, s.Facets[:3]) || !reflect.DeepEqual(r.MissingFacetExecutions, []string{"bind-b"}) {
			t.Fatal("P4 relation/facets/missing coverage", r)
		}
		if i < 3 {
			for _, argv := range r.Target.Operations {
				if argv[3] != "consumer-view" || argv[7] != r.Target.NodeID || argv[len(argv)-1] != "/explicit store/$(literal)" {
					t.Fatal("P5 target argv", argv)
				}
			}
		} else if len(r.Target.Operations) != 0 {
			t.Fatal("P4 fabricated missing target")
		}
	}
	for _, word := range []string{"Assignment", "RetainedInstructions", "COMPLETE", "ResponseTemplate"} {
		if strings.Contains(content, word) {
			t.Fatal("P5 authoring payload", word)
		}
	}
	for _, facets := range [][]census.MixedFacet{nil, {}} {
		s.Facets = facets
		content, _, _, _, e = censusConsumerContent(m, s, b, "task", "/store", "dependencies", "-", "json")
		if e != nil || json.Unmarshal([]byte(content), &got) != nil {
			t.Fatal(e)
		}
		if got.FacetsNull != (facets == nil) || (got.Relations[0].Facets == nil) != (facets == nil) {
			t.Fatal("P4 null/empty facet distinction")
		}
	}
	t.Log("P4 complete ordered relations, repeated facets, null/empty and explicit missing coverage; P5 consumer argv")
}
func TestConsumerContext(t *testing.T) {
	m, s, b := dependenciesFixture()
	m.RootUnit = s.Members[0].Unit
	m.RootUnit.Body = "not-in-context"
	s.Members[0].Unit = m.RootUnit
	content, _, _, _, e := censusConsumerContent(m, s, b, "task", "/store", "context", "-", "json")
	if e != nil {
		t.Fatal(e)
	}
	var got struct {
		Manifest, RootMember json.RawMessage
		Omissions            string
	}
	if json.Unmarshal([]byte(content), &got) != nil {
		t.Fatal("decode")
	}
	manifest, _ := censusViewWithoutBody(m, "RootUnit")
	member, _ := censusViewWithoutBody(s.Members[0], "Unit")
	var actualM, expectedM, actualR, expectedR any
	json.Unmarshal(got.Manifest, &actualM)
	json.Unmarshal([]byte(manifest), &expectedM)
	json.Unmarshal(got.RootMember, &actualR)
	json.Unmarshal([]byte(member), &expectedR)
	if !reflect.DeepEqual(actualM, expectedM) || !reflect.DeepEqual(actualR, expectedR) || strings.Contains(content, "\"Body\"") || !strings.Contains(got.Omissions, "unread helpers") {
		t.Fatal("P4 complete context except explicit Body omission")
	}
	t.Log("P4 full manifest and root-member metadata without Body substitution")
}
func TestConsumerPages(t *testing.T) {
	source := strings.Repeat("😀中\x1b\u202e<&\"\\\n", 9000)
	d := censusRecordViewDocument{Format: "json", Content: source, Page: censusRecordViewPage{Section: "root", ContentSHA256: "stable-digest", Coverage: censusConsumerInstructions, Assignment: censusRecordAssignment{RetainedInstructions: "SECRET_AUTHORING"}}}
	var all strings.Builder
	for offset := 0; offset < len(source); {
		raw, e := censusBoundConsumerView(d, offset, "/store ' literal")
		if e != nil || len(raw) > 32768 {
			t.Fatal("P5 final bound", len(raw), e)
		}
		var p censusConsumerPage
		if json.Unmarshal(raw, &p) != nil || p.Offset != offset || p.Next <= offset || p.Next != offset+len(p.Content) || p.ContentSHA256 != "stable-digest" || p.Store != "/store ' literal" || p.Authority != 0 || p.Accepted || p.Completeness != "UNKNOWN" || p.Absence != "PROHIBITED" {
			t.Fatal("P5 page identities/offsets/qualifiers")
		}
		if strings.Contains(string(raw), "Assignment") || strings.Contains(string(raw), "SECRET_AUTHORING") {
			t.Fatal("P5 authoring leaked")
		}
		if p.Next < p.Total && (len(p.NextOperation) != 12 || p.NextOperation[3] != "consumer-view" || p.NextOperation[7] != "-") {
			t.Fatal("P5 continuation argv", p.NextOperation)
		}
		all.WriteString(p.Content)
		offset = p.Next
	}
	if all.String() != source {
		t.Fatal("P5 lossless reconstruction")
	}
	d.Format = "text"
	raw, e := censusBoundConsumerView(d, 0, "/store\x1b")
	if e != nil || len(raw) > 32768 || inventoryview.DisplaySafe(string(raw)) != string(raw) {
		t.Fatal("P5 display-safe bounded text", e)
	}
	if _, e = censusBoundConsumerView(d, 1, "/store"); e == nil {
		t.Fatal("P5 mid-rune offset")
	}
	d.Page.Coverage = strings.Repeat("x", 32768)
	if raw, e = censusBoundConsumerView(d, 0, "/store"); e == nil || raw != nil {
		t.Fatal("P5 oversized fixed header")
	}
	d.Page.Coverage = ""
	d.Content = ""
	raw, e = censusBoundConsumerView(d, 0, "/store")
	if e != nil || len(raw) == 0 {
		t.Fatal("P5 empty body")
	}
	t.Log("P5 lossless UTF-8 pagination, bounded encoding, no authoring, safe text and empty-body distinction")
}
