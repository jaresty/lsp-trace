//go:build darwin || linux

package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	ai "lsp-trace/internal/applicationinventory"
	census "lsp-trace/internal/censusacquisition"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	"lsp-trace/internal/publication"
	tp "lsp-trace/internal/targetpacket"
)

func TestRecordViewResponseBound(t *testing.T) {
	for _, format := range []string{"json", "text"} {
		for _, source := range []string{"func complete() { return 123456789012345678901234567890 }\n", strings.Repeat("😀e\u0301中\n<&\"\\", 8000)} {
			d := censusRecordViewDocument{Format: format, Content: source, Page: censusRecordViewPage{Section: "root", Coverage: censusViewCoverage, Assignment: censusRecordAssignment{Rules: strings.Repeat("metadata ", 500), Operations: map[string][]string{"work": {"lsp-trace", "work"}}}}}
			var all strings.Builder
			pages := 0
			for off := 0; off < len(source); {
				raw, err := censusBoundRecordView(d, off, "/synthetic/store")
				if err != nil || len(raw) > censusRecordViewBytes {
					t.Fatalf("ASSERT_RESPONSE_BOUND: format=%s bytes=%d err=%v", format, len(raw), err)
				}
				var p censusRecordViewPage
				if format == "json" {
					err = json.Unmarshal(raw, &p)
				} else {
					marker := "\n--- Content (display-escaped; newline/tab preserved; offsets/digest refer to original UTF-8, not displayed escapes) ---\n"
					parts := strings.SplitN(string(raw), marker, 2)
					if len(parts) != 2 {
						t.Fatal("text marker")
					}
					err = json.Unmarshal([]byte(parts[0]), &p)
					p.Content = strings.TrimSuffix(parts[1], "\n")
				}
				if err != nil || p.Offset != off || p.Next != off+len(p.Content) || p.Total != len(source) || !utf8.ValidString(p.Content) || p.Next <= off {
					t.Fatal("ASSERT_SOURCE_PAGES: invalid page", err)
				}
				if p.Next < p.Total && len(p.NextOperation) == 0 {
					t.Fatal("ASSERT_SOURCE_PAGES: missing continuation")
				}
				all.WriteString(p.Content)
				off = p.Next
				pages++
			}
			if all.String() != source || len(source) < 100 && pages != 1 {
				t.Fatal("ASSERT_SOURCE_PAGES: source changed or fitting source paginated")
			}
			t.Logf("ASSERT_RESPONSE_BOUND: %s entire responses <=32768, pages=%d source-bytes=%d", format, pages, len(source))
			t.Log("ASSERT_SOURCE_PAGES: complete fitting source and exact Unicode reconstruction")
		}
	}
	d := censusRecordViewDocument{Format: "json", Content: "😀", Page: censusRecordViewPage{}}
	if _, err := censusBoundRecordView(d, 1, "store"); err == nil {
		t.Fatal("mid-rune accepted")
	}
	d.Page.Coverage = strings.Repeat("x", censusRecordViewBytes)
	if _, err := censusBoundRecordView(d, 0, "store"); err == nil {
		t.Fatal("oversized metadata accepted")
	}
}

func TestRecordViewRetainedSelection(t *testing.T) {
	root := tp.PrivateSourceUnit{InputID: "node-a", SymbolID: "duplicate", Body: "root complete source"}
	helper := tp.PrivateSourceUnit{InputID: "node-b", SymbolID: "duplicate", Body: "helper complete source"}
	m := sc.RetainedWorkspaceRootManifestV3{Root: census.MixedGroupingRoot{NodeID: "node-a", Projection: census.MixedRootProjection{ExecutionIDs: []string{"root-exec"}}}, RootUnit: root}
	zero := 0
	s := sc.RetainedWorkspaceSharedContextV3{Members: []sc.RetainedWorkspaceMemberContext{{NodeID: "node-a", Status: "RETAINED", Unit: root}, {NodeID: "node-b", Status: "RETAINED", Unit: helper}, {NodeID: "node-c", Status: "DOCUMENT_SYMBOL_OR_SOURCE_UNAVAILABLE"}}, Relations: []census.MixedGroupingDisposition{{From: "node-a", To: "node-b", Kind: "CALLS", Disposition: "INCLUDED"}, {Key: census.MixedOccurrenceKey{ExecutionID: "root-exec"}, Disposition: "OUTSIDE"}}, Facets: []census.MixedFacet{{ExecutionID: "empty", State: "OBSERVED_EMPTY", EntryCount: &zero}, {ExecutionID: "missing", State: "UNAVAILABLE"}}}
	if _, _, _, _, err := censusViewContent(m, s, "member", "duplicate"); err == nil {
		t.Fatal("ASSERT_IDENTITY: ambiguous bare name selected")
	}
	content, _, _, id, err := censusViewContent(m, s, "member", "node-b")
	if err != nil || content != helper.Body || id != "node-b" {
		t.Fatal("ASSERT_IDENTITY: exact member source lost")
	}
	relations, _, _, _, err := censusViewContent(m, s, "relations", "-")
	var rows []census.MixedGroupingDisposition
	if err != nil || json.Unmarshal([]byte(relations), &rows) != nil || !reflect.DeepEqual(rows, s.Relations) {
		t.Fatal("ASSERT_RELATIONS: selected root relation correspondence lost")
	}
	content, _, status, _, err := censusViewContent(m, s, "member", "node-c")
	if err != nil || content != "" || status != "DOCUMENT_SYMBOL_OR_SOURCE_UNAVAILABLE" {
		t.Fatal("ASSERT_AVAILABILITY: unavailable source changed")
	}
	expectedFacets, _ := json.Marshal(s.Facets)
	facets, _, _, _, err := censusViewContent(m, s, "facets", "-")
	var fs []census.MixedFacet
	decodeErr := json.Unmarshal([]byte(facets), &fs)
	actualFacets, _ := json.Marshal(fs)
	if err != nil || decodeErr != nil || string(actualFacets) != string(expectedFacets) {
		t.Fatal("ASSERT_AVAILABILITY: empty/null/unavailable changed")
	}
	manifest, _, _, _, _ := censusViewContent(m, s, "manifest", "-")
	if strings.Contains(manifest, "\"Body\"") || !strings.Contains(manifest, "duplicate") {
		t.Fatal("ASSERT_COVERAGE: omitted source mapping not reversible")
	}
	for _, tc := range []struct {
		rows []census.MixedGroupingDisposition
		want string
	}{{nil, "null"}, {[]census.MixedGroupingDisposition{}, "[]"}} {
		s.Relations = tc.rows
		got, _, _, _, e := censusViewContent(m, s, "relations", "-")
		if e != nil || got != tc.want {
			t.Fatal("ASSERT_AVAILABILITY: null/empty relation collection changed")
		}
	}
	t.Log("ASSERT_IDENTITY: duplicate names refused; exact NodeID selects original source")
	t.Log("ASSERT_RELATIONS: selected relation/source correspondence and outside rows preserved")
	t.Log("ASSERT_AVAILABILITY: observed empty and unavailable/null remain distinct")
	t.Log("ASSERT_COVERAGE: manifest omits only separately displayed Body")
}

func TestRecordViewBackingAndCancellation(t *testing.T) {
	m := sc.RetainedWorkspaceRootManifestV3{SourceVersion: sc.RetainedWorkspaceStageVersionV3, Root: census.MixedGroupingRoot{NodeID: "root"}, RootUnit: tp.PrivateSourceUnit{InputID: "root", Body: "source"}}
	s := sc.RetainedWorkspaceSharedContextV3{Version: sc.RetainedWorkspaceSharedVersionV3, SourceVersion: m.SourceVersion, Members: []sc.RetainedWorkspaceMemberContext{{NodeID: "root", Unit: m.RootUnit}}}
	raw, _ := json.Marshal(s)
	m.SharedContext = publication.StoredObject{ID: fmt.Sprintf("%x", sha256.Sum256(raw)), Bytes: len(raw)}
	if _, err := censusViewShared(raw, m); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]byte{nil, append(append([]byte(nil), raw...), '\n'), []byte(`{}`)} {
		if _, err := censusViewShared(bad, m); err == nil {
			t.Fatal("ASSERT_BACKING: tampered/missing shared evidence accepted")
		}
	}
	m.RootUnit.Body = "substituted"
	if _, err := censusViewShared(raw, m); err == nil {
		t.Fatal("ASSERT_BACKING: root/source mismatch accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := censusRecordView(ctx, ai.DurableStore{}, "", ai.RecordBinding{}, "root", "-", "json"); err != context.Canceled {
		t.Fatal("ASSERT_CANCEL: cancellation lost", err)
	}
	t.Log("ASSERT_BACKING: exact backing identity and root/source joins enforced")
	t.Log("ASSERT_CANCEL: canceled native view refused before store access")
}
