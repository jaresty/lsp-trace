package graphprovenance

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"lsp-trace/internal/acquisition"
	syntax "lsp-trace/internal/adr0011methodsyntax"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/schema"
	"lsp-trace/sessionruntime"
	"strings"
)

// The historical shared fixture models Census frontiers/evidence completion.
// Trace replay callers select independent-root/request-scope policies explicitly.
func mixedAcquisitionFixture(t *testing.T) (acquisition.Result, string) {
	t.Helper()
	return mixedAcquisitionWithPolicies(t, acquisition.CensusFrontiersV1, acquisition.CensusEvidenceV1)
}

func mixedAcquisitionWithPolicies(t *testing.T, traversal acquisition.RootTraversalPolicy, completion acquisition.CompletionPolicy) (acquisition.Result, string) {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, "a.go")
	if err := os.WriteFile(path, []byte("func A() {}\n\nfunc B() {}\n\nfunc Ghost() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	uri := (&url.URL{Scheme: "file", Path: path}).String()
	item := func(name string, line uint32) lsp.CallHierarchyItem {
		return lsp.CallHierarchyItem{Name: name, Kind: 12, URI: uri, Range: lsp.Range{Start: lsp.Position{Line: line}, End: lsp.Position{Line: line, Character: 11}}, SelectionRange: lsp.Range{Start: lsp.Position{Line: line, Character: 5}, End: lsp.Position{Line: line, Character: 6}}}
	}
	a, b, ghost := item("A", 0), item("B", 2), item("Ghost", 4)
	wire := acquisition.NewWireClient(func(_ context.Context, w acquisition.WireRequest) (json.RawMessage, error) {
		switch w.Method {
		case "textDocument/prepareCallHierarchy":
			var p lsp.PrepareCallHierarchyParams
			if err := json.Unmarshal(w.Params, &p); err != nil {
				return nil, err
			}
			for _, n := range []lsp.CallHierarchyItem{a, b} {
				if p.Position == n.SelectionRange.Start {
					return json.Marshal([]lsp.CallHierarchyItem{n})
				}
			}
			return json.RawMessage(`[]`), nil
		case "textDocument/documentSymbol":
			rows := []lsp.DocumentSymbol{}
			for _, n := range []lsp.CallHierarchyItem{a, b, ghost} {
				rows = append(rows, lsp.DocumentSymbol{Name: n.Name, Kind: n.Kind, Range: n.Range, SelectionRange: n.SelectionRange})
			}
			return json.Marshal([]lsp.DocumentSymbol{{Name: "document", Kind: 2, Range: lsp.Range{End: lsp.Position{Line: 10}}, Children: rows}})
		default:
			return json.RawMessage(`[]`), nil
		}
	})
	client := acquisition.WithDocumentSupply(wire, func(_ context.Context, ac acquisition.AcquisitionContext, l acquisition.Locator) (acquisition.Supply, error) {
		content := []byte("func A() {}\n\nfunc B() {}\n\nfunc Ghost() {}\n")
		params, _ := json.Marshal(map[string]any{"textDocument": map[string]any{"uri": l.URI, "languageId": "go", "version": 1, "text": string(content)}})
		observation, err := json.Marshal(sessionruntime.DocumentSupply{Classification: Supplied, SessionID: ac.SessionID, Generation: ac.Generation, URI: l.URI, DocumentVersion: 1, Method: "textDocument/didOpen", Content: content, Params: params})
		return acquisition.Supply{URI: l.URI, LanguageID: "go", Observation: observation}, err
	})
	line, char := uint32(0), uint32(5)
	q := acquisition.Request{RootTraversalPolicy: traversal, CompletionPolicy: completion, Mode: acquisition.Slice, Context: acquisition.AcquisitionContext{ID: "mixed", SessionID: "session", Generation: 1, PositionEncoding: "utf-16"}, Root: acquisition.Target{ID: "root", Locator: acquisition.Locator{URI: uri, Line: &line, Character: &char}, DownDepth: 1, UpDepth: 1}, TopmostSiblings: true, Limits: acquisition.Limits{MaxNodes: 100, MaxRequests: new(100), MaxEvidenceBytes: 1 << 20, MaxPathWork: 1000, Timeout: 10 * time.Second, RequestTimeout: time.Second, MaxResponseBytes: 1 << 20, MaxMessages: 64}}
	bline, bchar := uint32(2), uint32(5)
	q.RequiredTargets = []acquisition.Target{{ID: "target", Locator: acquisition.Locator{URI: uri, Line: &bline, Character: &bchar}, UpDepth: 1}}
	r, err := acquisition.AcquireMixed(context.Background(), client, q, func(_ context.Context, _ acquisition.AcquisitionContext, _ acquisition.Supply, method string, _ lsp.Position, _, _ int) (acquisition.DefinitionObservation, error) {
		rows := []lsp.Location{{URI: uri, Range: &b.SelectionRange}}
		if method == "textDocument/definition" {
			rows = append(rows, lsp.Location{URI: uri, Range: &lsp.Range{Start: lsp.Position{Line: 8}, End: lsp.Position{Line: 8, Character: 1}}})
		}
		raw, e := json.Marshal(rows)
		if e != nil {
			return acquisition.DefinitionObservation{}, e
		}
		parsed, failure := syntax.ParseRaw(method, raw, 1000)
		if failure != nil {
			t.Fatal(failure)
		}
		pair, e := json.Marshal(struct{ ResultBase64 []byte }{raw})
		return acquisition.DefinitionObservation{Pair: pair, Locations: parsed}, e
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Definitions) == 0 || len(r.References) == 0 || len(r.DefinitionGaps) == 0 || len(r.Omissions) == 0 {
		t.Fatalf("genuine mixed fixture lacks evidence: D=%d R=%d gaps=%d omissions=%d targets=%+v requests=%+v", len(r.Definitions), len(r.References), len(r.DefinitionGaps), len(r.Omissions), r.Targets, r.Requests)
	}
	return r, root
}

func mixedEnvelopeFixture(t *testing.T) (acquisition.Result, []byte, V5Enrichment) {
	t.Helper()
	r, root := mixedAcquisitionFixture(t)
	carrier, err := CaptureV2(context.Background(), r, root)
	if err != nil {
		t.Fatal(err)
	}
	return r, carrier, V5Enrichment{ServerCommand: "fixture"}
}

func TestMixedV5EnvelopeLimitUnchanged(t *testing.T) {
	if MaxEnvelopeBytesV5 != 192<<20+MaxDiagnosticBytes {
		t.Fatal("V5 envelope cap changed")
	}
	if _, err := validateForV5(make([]byte, MaxEnvelopeBytesV5+1)); err == nil || !strings.Contains(err.Error(), "byte limit") {
		t.Fatalf("oversized V5 not rejected: %v", err)
	}
}

func TestMixedV4ExactCarrierAndReplay(t *testing.T) {
	r, _, _ := mixedEnvelopeFixture(t)
	v4, err := CaptureV4(r, unavailableDiagnostics())
	if err != nil {
		t.Fatal(err)
	}
	var four EvidenceV4
	if err = json.Unmarshal(v4, &four); err != nil {
		t.Fatal(err)
	}
	want, _ := json.Marshal(r)
	got, _ := json.Marshal(four.Acquisition)
	if !bytes.Equal(want, got) {
		t.Fatal("V4 lost exact mixed acquisition")
	}
	for name, mutate := range map[string]func(*acquisition.Result){
		"definitions": func(r *acquisition.Result) { r.Definitions = nil },
		"references":  func(r *acquisition.Result) { r.References = nil },
		"gaps":        func(r *acquisition.Result) { r.DefinitionGaps = nil },
		"omissions":   func(r *acquisition.Result) { r.Omissions = nil },
	} {
		t.Run("v4-rehashed-"+name, func(t *testing.T) {
			var e EvidenceV4
			_ = json.Unmarshal(v4, &e)
			mutate(&e.Acquisition)
			a, _ := json.Marshal(e.Acquisition)
			e.AcquisitionSHA256 = digestV4(VersionV4+":acquisition", a)
			bad, _ := json.Marshal(e)
			if _, err := ValidateFor(bad, Family, "v4"); err == nil {
				t.Fatal("V4 replay mutation admitted")
			}
		})
	}
	if len(r.Targets[0].Outgoing.Expansions[0].Methods) != 2 || len(r.Targets[1].Incoming.Expansions[0].Methods) != 2 {
		t.Fatal("missing mixed method outcomes")
	}
}

// Admission remains live. This fixed artifact is independent of the removed
// producer and is never presented as a supported current acquisition output.
func TestHistoricalMixedV5AdmissionAndProjection(t *testing.T) {
	raw, err := os.ReadFile("testdata/historical-mixed-v5.json")
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != "4730b6cbe6aca69b90c12030fc479148bf4e4b51233a5930d2c3205892583563" {
		t.Fatal("historical fixture identity changed")
	}
	var five EvidenceV5
	if err = json.Unmarshal(raw, &five); err != nil {
		t.Fatal(err)
	}
	if five.MixedProfile != MixedProfileV5 || five.MixedAcquisition == nil {
		t.Fatal("historical profile absent")
	}
	carrier, in := five.MixedAcquisition.Bytes, five.MixedAcquisition.Enrichment
	native, _ := base64.StdEncoding.DecodeString(five.GraphV5)
	var s EvidenceV2
	if err = json.Unmarshal(carrier, &s); err != nil {
		t.Fatal(err)
	}
	workspace, _ := mixedWorkspaceV5(s.WorkspaceURI)
	r := s.Acquisition
	r.Graph.SiblingCandidates, err = acquisition.ReplaySiblingCandidatesForProjection(r)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := ProjectGraphV5(r, workspace, in)
	if err != nil || !bytes.Equal(native, expected) {
		for i := 0; i < len(native) && i < len(expected); i++ {
			if native[i] != expected[i] {
				t.Fatalf("native projection differs at %d: carrier=%s original=%s", i, native[max(0, i-60):min(len(native), i+180)], expected[max(0, i-60):min(len(expected), i+180)])
			}
		}
		t.Fatalf("native projection changed: %v", err)
	}
	if five.AnalyzedVersion != Unverified || five.DependencyCompleteness != "UNKNOWN_INCOMPLETE" {
		t.Fatal("source authority ceiling changed")
	}
	if _, err = ValidateFor(raw, Family, "v5"); err != nil {
		t.Fatal(err)
	}
	if _, err = ValidateGraphOnlyV5(raw); err == nil {
		t.Fatal("graph-only admission accepted mixed input")
	}
	// This profile is an unsigned consistency contract, not proof against stripping
	// both optional members into a separately valid classic V5 artifact.
	classic := five
	classic.MixedProfile, classic.MixedAcquisition = "", nil
	classicRaw, _ := json.Marshal(classic)
	if _, err := ValidateFor(classicRaw, Family, "v5"); err != nil {
		t.Fatalf("classic V5 compatibility changed: %v", err)
	}
	for name, mutate := range map[string]func(*EvidenceV5){
		"missing-carrier": func(e *EvidenceV5) { e.MixedAcquisition = nil },
		"missing-profile": func(e *EvidenceV5) { e.MixedProfile = "" },
		"session":         func(e *EvidenceV5) { e.SessionID = "foreign" },
		"generation":      func(e *EvidenceV5) { e.Generation++ },
		"workspace":       func(e *EvidenceV5) { e.WorkspaceURI += "/other" },
		"ceiling":         func(e *EvidenceV5) { e.AnalyzedVersion = "VERIFIED" },
		"budget":          func(e *EvidenceV5) { e.CaptureBudget.Attempts++ },
		"bindings":        func(e *EvidenceV5) { e.Bindings = e.Bindings[1:] },
		"captures":        func(e *EvidenceV5) { e.Captures = []Receipt{} },
		"supplies":        func(e *EvidenceV5) { e.Supplies = []SupplyReceiptV2{} },
		"source-binding":  func(e *EvidenceV5) { e.Bindings[0].Pointer += "/forged" },
		"completeness":    func(e *EvidenceV5) { e.DependencyCompleteness = "COMPLETE" },
		"graph-rehashed": func(e *EvidenceV5) {
			b, err := ProjectGraphV5(r, workspace+"/different", in)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = schema.ValidateFor(b, schema.FamilyGraph, "v5"); err != nil {
				t.Fatalf("mutation is not independently valid graph: %v", err)
			}
			e.GraphV5 = base64.StdEncoding.EncodeToString(b)
			e.GraphV5SHA256 = fmt.Sprintf("sha256:%x", sha256.Sum256(b))
		},
	} {
		t.Run(name, func(t *testing.T) {
			var e EvidenceV5
			_ = json.Unmarshal(raw, &e)
			mutate(&e)
			bad, _ := json.Marshal(e)
			if _, err := ValidateFor(bad, Family, "v5"); err == nil {
				t.Fatal("mutation admitted")
			} else if name == "graph-rehashed" && !strings.Contains(err.Error(), "projection mismatch") {
				t.Fatalf("graph mutation did not reach projection guard: %v", err)
			}
		})
	}
	for _, field := range []string{"resolves_to_definition", "references_symbol", "definition_gaps", "omissions"} {
		t.Run("replay-"+field, func(t *testing.T) {
			var e EvidenceV5
			_ = json.Unmarshal(raw, &e)
			var doc map[string]json.RawMessage
			_ = json.Unmarshal(carrier, &doc)
			var ac map[string]json.RawMessage
			_ = json.Unmarshal(doc["acquisition"], &ac)
			ac[field] = json.RawMessage(`[]`)
			doc["acquisition"], _ = json.Marshal(ac)
			e.MixedAcquisition.Bytes, _ = json.Marshal(doc)
			e.MixedAcquisition.SHA256 = digest(VersionV5+":mixed-acquisition", e.MixedAcquisition.Bytes)
			bad, _ := json.Marshal(e)
			if _, err := ValidateFor(bad, Family, "v5"); err == nil {
				t.Fatal("rehashed carrier replay mutation admitted")
			}
		})
	}
	for _, field := range []string{"mixed_acquisition", "enrichment"} {
		t.Run("unknown-"+field, func(t *testing.T) {
			var doc map[string]any
			_ = json.Unmarshal(raw, &doc)
			m := doc["mixed_acquisition"].(map[string]any)
			if field == "enrichment" {
				m = m["enrichment"].(map[string]any)
			}
			m["unexpected"] = true
			bad, _ := json.Marshal(doc)
			if _, err := ValidateFor(bad, Family, "v5"); err == nil {
				t.Fatal("unknown field admitted")
			}
		})
	}
}
