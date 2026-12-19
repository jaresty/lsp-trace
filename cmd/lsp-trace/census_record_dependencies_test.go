//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	ai "lsp-trace/internal/applicationinventory"
	census "lsp-trace/internal/censusacquisition"
	dw "lsp-trace/internal/describeworker"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	"lsp-trace/internal/inventoryview"
	tp "lsp-trace/internal/targetpacket"
)

func dependenciesFixture() (sc.RetainedWorkspaceRootManifestV3, sc.RetainedWorkspaceSharedContextV3, ai.RecordBinding) {
	m := sc.RetainedWorkspaceRootManifestV3{Root: census.MixedGroupingRoot{NodeID: "root", Projection: census.MixedRootProjection{ExecutionIDs: []string{"same-execution"}}}}
	s := sc.RetainedWorkspaceSharedContextV3{Members: []sc.RetainedWorkspaceMemberContext{
		{NodeID: "root", Status: "ROOT"},
		{NodeID: "node-a", Status: "RETAINED", DocumentSymbolExecution: "doc-a", Unit: tp.PrivateSourceUnit{URI: "file:///a", SymbolID: "duplicate", Body: "body-a", PositionEncoding: "utf-16", ClaimCeiling: "ANALYZED_VERSION_UNVERIFIED"}},
		{NodeID: "node-b", Status: "SOURCE_UNAVAILABLE", DocumentSymbolExecution: "doc-b", Unit: tp.PrivateSourceUnit{URI: "file:///b", SymbolID: "duplicate", Body: "", ClaimCeiling: "bounded"}},
	}}
	s.Members[1].Unit.DisplayRange.Start.Line = 17
	s.Members[1].Unit.SelectionRange.End.Character = 9
	for i, pair := range [][3]string{{"root", "node-a", "CALLS"}, {"other", "node-b", "CALLS"}, {"root", "node-b", "CALLS"}, {"root", "node-a", "CALLS"}, {"root", "missing", "CALLS"}, {"root", "", "CALLS"}, {"root", "node-a", "DEFINES"}, {"node-a", "root", "CALLS"}, {"", "node-a", "CALLS"}} {
		s.Relations = append(s.Relations, census.MixedGroupingDisposition{Key: census.MixedOccurrenceKey{ExecutionID: "same-execution", Method: "incomingCalls", Direction: "INCOMING", EntryOrdinal: i, SiteOrdinal: i - 1}, Kind: pair[2], From: pair[0], To: pair[1], Disposition: "retained-disposition", BindingExecutions: []string{"bind-a", "bind-b"}, WeightNumerator: 3, WeightDenominator: 7})
	}
	return m, s, ai.RecordBinding{RunID: "exact-run", LeadID: "lead", Index: 2}
}

func dependenciesRead(t *testing.T, m sc.RetainedWorkspaceRootManifestV3, s sc.RetainedWorkspaceSharedContextV3, b ai.RecordBinding, format string) (censusDependenciesContent, string) {
	t.Helper()
	content, _, status, id, err := censusViewDependencies(m, s, b, "exact-task", "/exact store/$(not-shell)", format)
	if err != nil || id != "root" || status != "ROOT" {
		t.Fatal("fixture presentation", err, id, status)
	}
	var got censusDependenciesContent
	if err := json.Unmarshal([]byte(content), &got); err != nil {
		t.Fatal(err)
	}
	return got, content
}

func TestRecordDependenciesSelectionP1(t *testing.T) {
	m, s, b := dependenciesFixture()
	got, _ := dependenciesRead(t, m, s, b, "json")
	var ordinals []int
	for _, r := range got.Relations {
		ordinals = append(ordinals, r.Relation.Key.EntryOrdinal)
	}
	if !reflect.DeepEqual(ordinals, []int{0, 2, 3, 4, 5}) {
		t.Fatal("P1 exact From CALLS ordered observations", ordinals)
	}
	t.Log("P1 exact From CALLS ordered observations")
}

func TestRecordDependenciesProvenanceP2(t *testing.T) {
	m, s, b := dependenciesFixture()
	got, _ := dependenciesRead(t, m, s, b, "json")
	for i, j := range []int{0, 2, 3, 4, 5} {
		if i >= len(got.Relations) || !reflect.DeepEqual(got.Relations[i].Relation, s.Relations[j]) {
			t.Fatal("P2 full original relation preserved")
		}
	}
	t.Log("P2 full original relation preserved")
}

func TestRecordDependenciesIdentityP3(t *testing.T) {
	m, s, b := dependenciesFixture()
	got, content := dependenciesRead(t, m, s, b, "json")
	for i, j := range []int{1, 2, 1} {
		target := got.Relations[i].Target
		member := s.Members[j]
		want := censusDependencyUnit{URI: member.Unit.URI, SymbolID: member.Unit.SymbolID, PositionEncoding: member.Unit.PositionEncoding, DisplayRange: member.Unit.DisplayRange, SelectionRange: member.Unit.SelectionRange, ClaimCeiling: member.Unit.ClaimCeiling}
		if target.NodeID != member.NodeID || target.Availability != "RETAINED_MEMBER" || target.Status != member.Status || target.DocumentSymbolExecution != member.DocumentSymbolExecution || target.Unit == nil || *target.Unit != want {
			t.Fatal("P3 exact identity metadata and availability")
		}
	}
	if strings.Contains(content, "\"Body\"") || strings.Contains(content, "body-a") {
		t.Fatal("P3 exact identity metadata and availability")
	}
	for _, r := range got.Relations[3:] {
		if r.Target.Availability != "UNAVAILABLE_TARGET_MEMBER" || r.Target.Unit != nil || len(r.Target.Operations) != 0 {
			t.Fatal("P3 exact identity metadata and availability")
		}
	}
	// A label that resembles a retained symbol is not a NodeID.
	s.Relations = []census.MixedGroupingDisposition{{Kind: "CALLS", From: "root", To: "duplicate"}}
	got, _ = dependenciesRead(t, m, s, b, "json")
	if got.Relations[0].Target.Availability != "UNAVAILABLE_TARGET_MEMBER" || len(got.Relations[0].Target.Operations) != 0 {
		t.Fatal("P3 exact identity metadata and availability")
	}
	t.Log("P3 exact identity metadata and availability")
}

func TestRecordDependenciesAmbiguityP3(t *testing.T) {
	m, s, b := dependenciesFixture()
	for _, member := range []sc.RetainedWorkspaceMemberContext{s.Members[1], {NodeID: ""}, s.Members[0]} {
		bad := s
		bad.Members = append(append([]sc.RetainedWorkspaceMemberContext(nil), s.Members...), member)
		if _, _, _, _, err := censusViewDependencies(m, bad, b, "task", "/store", "json"); err == nil {
			t.Fatal("P3 ambiguous or empty member identity refused")
		}
	}
	t.Log("P3 ambiguous or empty member identity refused")
}

func TestRecordDependenciesOperationsP4(t *testing.T) {
	m, s, b := dependenciesFixture()
	for _, format := range []string{"text", "json"} {
		got, _ := dependenciesRead(t, m, s, b, format)
		for _, r := range got.Relations[:3] {
			for name, section := range map[string]string{"record_member": "member", "record_member_info": "member-info"} {
				want := []string{"lsp-trace", "census", "durable", "record-view", b.RunID, "exact-task", section, r.Relation.To, "0", format, "--store", "/exact store/$(not-shell)"}
				if !reflect.DeepEqual(r.Target.Operations[name], want) {
					t.Fatal("P4 exact argv and Binding stdin")
				}
			}
		}
		if !strings.Contains(got.Instructions, "Binding itself on stdin") {
			t.Fatal("P4 exact argv and Binding stdin")
		}
	}
	t.Log("P4 exact argv and Binding stdin")
}

func TestRecordDependenciesQualificationP5(t *testing.T) {
	m, s, b := dependenciesFixture()
	for _, rows := range [][]census.MixedGroupingDisposition{nil, {}, {{Kind: "CALLS", From: "other", To: "node-a"}}} {
		s.Relations = rows
		got, _ := dependenciesRead(t, m, s, b, "json")
		if (got.Relations == nil) != (rows == nil) || len(got.Relations) != 0 {
			t.Fatal("P5 null empty and nonabsence qualification")
		}
		for _, phrase := range []string{"NOT evidence of no dependencies", "Unattributed/unbound-origin", "ANALYZED_VERSION_UNVERIFIED", "No runtime, feature, completeness, authority or acceptance upgrade"} {
			if !strings.Contains(got.Coverage, phrase) {
				t.Fatal("P5 null empty and nonabsence qualification")
			}
		}
	}
	t.Log("P5 null empty and nonabsence qualification")
}

func TestRecordDependenciesPaginationP6(t *testing.T) {
	m, s, b := dependenciesFixture()
	// Enough Unicode-rich rows to require byte pagination, not top-N truncation.
	first := s.Relations[0]
	first.Disposition = strings.Repeat("中😀e\u0301\u202e\x1b\n", 8)
	s.Relations = nil
	for i := 0; i < 90; i++ {
		row := first
		row.Key.EntryOrdinal = i
		s.Relations = append(s.Relations, row)
	}
	for _, format := range []string{"json", "text"} {
		_, content := dependenciesRead(t, m, s, b, format)
		digest := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(content)))
		d := censusRecordViewDocument{Content: content, Format: format, Page: censusRecordViewPage{Binding: b, TaskID: "exact-task", Section: "dependencies", MemberID: "root", ContentSHA256: digest, Coverage: censusViewCoverage + " " + censusDependenciesCoverage}}
		d.Page.Index.ID, d.Page.Index.Bytes = "index-id", 123
		d.Page.Original.ID, d.Page.Original.Bytes = "original-id", 456
		d.Page.BackingReadCalls, d.Page.BackingDecodedBytes = 7, 456
		d.Page.Accounting = "synthetic counters; not physical I/O or elapsed time"
		var reconstructed strings.Builder
		pages, outputBytes := 0, 0
		for offset := 0; offset < len(content); {
			raw, err := censusBoundRecordView(d, offset, "/exact store/$(not-shell)")
			if err != nil || len(raw) > 32768 || !utf8.Valid(raw) {
				t.Fatal("P6 bounded exact continuation", err, len(raw))
			}
			again, _ := censusBoundRecordView(d, offset, "/exact store/$(not-shell)")
			if !bytes.Equal(raw, again) {
				t.Fatal("P6 bounded exact continuation")
			}
			var p censusRecordViewPage
			if format == "json" {
				err = json.Unmarshal(raw, &p)
			} else {
				parts := strings.SplitN(string(raw), "\n--- Content (display-escaped; newline/tab preserved; offsets/digest refer to original UTF-8, not displayed escapes) ---\n", 2)
				if len(parts) != 2 || strings.ContainsAny(string(raw), "\x1b\u202e") {
					t.Fatal("P6 bounded exact continuation")
				}
				err = json.Unmarshal([]byte(parts[0]), &p)
				// JSON section content already escapes controls; raw Unicode must still be display-safe.
				p.Content = content[p.Offset:p.Next]
				if strings.TrimSuffix(parts[1], "\n") != inventoryview.DisplaySafe(p.Content) {
					t.Fatal("P6 bounded exact continuation")
				}
			}
			if p.Index != d.Page.Index || p.Original != d.Page.Original || p.BackingReadCalls != 7 || p.BackingDecodedBytes != 456 || p.Accounting != d.Page.Accounting || p.Coverage != d.Page.Coverage {
				t.Fatal("P6 bounded exact continuation")
			}
			if err != nil || p.Binding != b || p.TaskID != "exact-task" || p.Offset != offset || p.Next <= offset || p.Total != len(content) || p.ContentSHA256 != digest || !utf8.ValidString(p.Content) {
				t.Fatal("P6 bounded exact continuation", err)
			}
			if p.Next < p.Total {
				want := []string{"lsp-trace", "census", "durable", "record-view", b.RunID, "exact-task", "dependencies", "-", strconv.Itoa(p.Next), format, "--store", "/exact store/$(not-shell)"}
				if !reflect.DeepEqual(p.NextOperation, want) {
					t.Fatal("P6 bounded exact continuation", p.NextOperation)
				}
			}
			reconstructed.WriteString(p.Content)
			offset = p.Next
			pages++
			outputBytes += len(raw)
		}
		if reconstructed.String() != content || pages < 2 {
			t.Fatal("P6 bounded exact continuation")
		}
		t.Logf("measurement format=%s invocations=%d outputBytes=%d contentBytes=%d backingIO=not-measured wallTime=go-test-only", format, pages, outputBytes, len(content))
	}
	t.Log("P6 bounded exact continuation")
}

func TestRecordDependenciesTwoTargetsP6(t *testing.T) {
	m, s, b := dependenciesFixture()
	s.Relations = []census.MixedGroupingDisposition{s.Relations[0], s.Relations[2]}
	evidence, _ := json.Marshal(struct {
		Schema string
		Limits dw.SuppliedResponseLimits
	}{sc.RetainedWorkspaceEvidenceVersionV4, dw.SuppliedResponseLimits{MaxAdapterBytes: 4096, MaxSemanticBytes: 2048}})
	assignment, err := censusAssignRecord(ai.DurableTask{RunID: b.RunID, TaskID: "exact-task", Status: "PUBLISHED", Phase: "Published"}, ai.RecordWork{Binding: b}, ai.RecordEvidencePacket{Binding: b, Evidence: evidence})
	if err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"json", "text"} {
		_, content := dependenciesRead(t, m, s, b, format)
		d := censusRecordViewDocument{Content: content, Format: format, Page: censusRecordViewPage{Binding: b, TaskID: "exact-task", Section: "dependencies", MemberID: "root", Assignment: assignment.Assignment, Coverage: censusViewCoverage + " " + censusDependenciesCoverage, Accounting: "Full backing read; not physical IO"}}
		raw, err := censusBoundRecordView(d, 0, "/exact store/$(not-shell)")
		if err != nil || len(raw) > 32768 {
			t.Fatal("P6 two targets with full assignment fit", err, len(raw))
		}
		var page censusRecordViewPage
		header := raw
		if format == "text" {
			header = []byte(strings.SplitN(string(raw), "\n--- Content", 2)[0])
		}
		if json.Unmarshal(header, &page) != nil || page.Next != len(content) || len(page.NextOperation) != 0 {
			t.Fatal("P6 two targets with full assignment fit")
		}
		t.Logf("two-target measurement format=%s invocations=1 outputBytes=%d contentBytes=%d", format, len(raw), len(content))
	}
	t.Log("P6 two targets with full assignment fit")
}

func TestRecordDependenciesContentIdentityP6(t *testing.T) {
	m, s, b := dependenciesFixture()
	get := func(store, format string) string {
		t.Helper()
		c, _, _, _, err := censusViewDependencies(m, s, b, "exact-task", store, format)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	a := get("/store-a", "json")
	if a != get("/store-a", "json") || a == get("/store-b", "json") || a == get("/store-a", "text") {
		t.Fatal("P6 content identity binds format and store")
	}
	t.Log("P6 content identity binds format and store")
}

func TestRecordDependenciesSelectorP7(t *testing.T) {
	if err := censusRecordViewSelection("dependencies", "-"); err != nil {
		t.Fatal("P7 non-root selector refusal", err)
	}
	for _, selector := range []string{"root", "node-a", "duplicate", ""} {
		if err := censusRecordViewSelection("dependencies", selector); err == nil {
			t.Fatal("P7 non-root selector refusal", selector)
		}
		if _, err := censusRecordView(context.Background(), ai.DurableStore{}, "task", ai.RecordBinding{}, "dependencies", selector, "json"); err != ai.ErrDurableInventory {
			t.Fatal("P7 non-root selector refusal", selector, err)
		}
	}
	t.Log("P7 non-root selector refusal")
}

func TestRecordDependenciesAdvertisementP7(t *testing.T) {
	for _, version := range []string{sc.RetainedWorkspaceEvidenceVersionV3, sc.RetainedWorkspaceEvidenceVersionV4} {
		binding := ai.RecordBinding{RunID: "run", Index: 0, LeadID: "lead"}
		task := ai.DurableTask{RunID: "run", TaskID: "task", Status: "PUBLISHED", Phase: "Published"}
		evidence, _ := json.Marshal(struct {
			Schema string
			Limits dw.SuppliedResponseLimits
		}{version, dw.SuppliedResponseLimits{MaxAdapterBytes: 4096, MaxSemanticBytes: 2048}})
		p, err := censusAssignRecord(task, ai.RecordWork{Binding: binding}, ai.RecordEvidencePacket{Binding: binding, Evidence: evidence})
		want := []string{"lsp-trace", "census", "durable", "record-view", "run", "task", "dependencies", "-", "0", "text"}
		if err != nil || !reflect.DeepEqual(p.Assignment.Operations["record_dependencies"], want) || !strings.Contains(p.Assignment.Reading, "record_dependencies") {
			t.Fatal("P7 assignment dependencies navigation missing", err)
		}
	}
	f, s := contextFixture()
	r := f.records[2]
	argv := []string{"lsp-trace", "census", "durable", "record-view", s.RunID, f.current.TaskID, "dependencies", "-", "0", "text"}
	r.Operations["record_dependencies"] = argv
	f.records[2] = r
	var out bytes.Buffer
	if err := writeCensusInventoryContext(context.Background(), f, s, "/exact/store", &out); err != nil {
		t.Fatal(err)
	}
	var h censusInventoryContextHandoff
	if err := json.Unmarshal(out.Bytes(), &h); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(h.Operations["record_dependencies"], append(argv, "--store", "/exact/store")) || !strings.Contains(h.Instructions, "record_dependencies") {
		t.Fatal("P7 handoff dependencies navigation missing")
	}
	t.Log("P7 advertised root-only dependencies route")
}
