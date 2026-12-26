package retainedprojectiontestfixture

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/acquisition"
	syntax "lsp-trace/internal/adr0011methodsyntax"
	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/manageddiagnostic"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/source"
	"lsp-trace/sessionruntime"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// MixedReferenceParent acquires a controlled mixed carrier and deletes its
// workspace before returning it. Notifications retain distinct document versions.
func NativeFixture(t *testing.T, options MixedReferenceOptions) ([]byte, *publication.Root) {
	t.Helper()
	path := t.TempDir()
	if err := os.Chmod(path, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := publication.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	raw, _ := MixedReferenceParentOptions(t, options, root)
	return raw, root
}

func MixedReferenceParent(t *testing.T, notification bool, nativeRoot *publication.Root) ([]byte, publication.StoredObject) {
	return MixedReferenceParentOptions(t, MixedReferenceOptions{Notification: notification}, nativeRoot)
}

// Options exercise real empty bytes, source-unavailable acquisition, and actual
// successful-empty method responses without manufacturing manifest metadata.
type MixedReferenceOptions struct {
	Notification, EmptySource, MissingCapture, EmptyMethods, DistinctVersions, ZeroVersion bool
	Generation                                                                             uint64
	// UTF16Source retains an emoji in A; SplitUTF16CallSite ends inside its surrogate pair.
	UTF16Source, SplitUTF16CallSite bool
}

func MixedReferenceParentOptions(t *testing.T, options MixedReferenceOptions, nativeRoot *publication.Root) ([]byte, publication.StoredObject) {
	t.Helper()
	notification, emptySource, missingCapture, emptyMethods := options.Notification, options.EmptySource, options.MissingCapture, options.EmptyMethods
	root := t.TempDir()
	path := filepath.Join(root, "a.go")
	content := []byte("func A() { B() }\n\nfunc B() {}\n\nfunc Ghost() {}\n\n\n\nx\n\n\n")
	if options.UTF16Source {
		content = []byte("func A() { B(\"😀\") }\n\nfunc B() {}\n\nfunc Ghost() {}\n\n\n\nx\n\n\n")
	}
	if emptySource {
		content = []byte{}
	}
	if err := os.WriteFile(path, content, 0600); err != nil {
		t.Fatal(err)
	}
	uri := fileuri.FromPath(path)
	item := func(name string, line uint32) lsp.CallHierarchyItem {
		return lsp.CallHierarchyItem{Name: name, Kind: 12, URI: uri, Range: lsp.Range{Start: lsp.Position{Line: line}, End: lsp.Position{Line: line, Character: 11}}, SelectionRange: lsp.Range{Start: lsp.Position{Line: line, Character: 5}, End: lsp.Position{Line: line, Character: 6}}}
	}
	a, b, ghost := item("A", 0), item("B", 2), item("Ghost", 4)
	site := lsp.Range{Start: lsp.Position{Character: 11}, End: lsp.Position{Character: 12}}
	if options.UTF16Source {
		a.Range.End.Character = 20
		site.Start.Character, site.End.Character = 14, 16
		if options.SplitUTF16CallSite {
			site.End.Character = 15
		}
	}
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
		case "callHierarchy/outgoingCalls":
			var p struct {
				Item lsp.CallHierarchyItem `json:"item"`
			}
			_ = json.Unmarshal(w.Params, &p)
			if p.Item.Name == "A" {
				return json.Marshal([]lsp.CallHierarchyOutgoingCall{{To: b, FromRanges: []lsp.Range{site}}})
			}
		case "callHierarchy/incomingCalls":
			var p struct {
				Item lsp.CallHierarchyItem `json:"item"`
			}
			_ = json.Unmarshal(w.Params, &p)
			if p.Item.Name == "B" {
				return json.Marshal([]lsp.CallHierarchyIncomingCall{{From: a, FromRanges: []lsp.Range{site}}})
			}
		}
		return json.RawMessage(`[]`), nil
	})
	version := 0
	generation := options.Generation
	if generation == 0 {
		generation = 1
	}
	client := acquisition.WithDocumentSupply(wire, func(_ context.Context, ac acquisition.AcquisitionContext, l acquisition.Locator) (acquisition.Supply, error) {
		supply := acquisition.Supply{URI: l.URI, LanguageID: "go"}
		if notification {
			version++
			observed := content
			if options.DistinctVersions && version > 1 {
				observed = append(append([]byte{}, content...), '\n')
			}
			method := "textDocument/didOpen"
			parameters := map[string]any{"textDocument": map[string]any{"uri": l.URI, "languageId": "go", "version": version, "text": string(observed)}}
			if version > 1 {
				method = "textDocument/didChange"
				parameters = map[string]any{"textDocument": map[string]any{"uri": l.URI, "version": version}, "contentChanges": []any{map[string]any{"text": string(observed)}}}
			}
			params, _ := json.Marshal(parameters)
			supply.Observation, _ = json.Marshal(sessionruntime.DocumentSupply{Classification: graphprovenance.Supplied, SessionID: ac.SessionID, Generation: ac.Generation, URI: l.URI, DocumentVersion: version, Method: method, Content: observed, Params: params})
		}
		return supply, nil
	})
	line, char := uint32(0), uint32(5)
	bl, bc := uint32(2), uint32(5)
	q := acquisition.Request{RootTraversalPolicy: acquisition.CensusFrontiersV1, CompletionPolicy: acquisition.CensusEvidenceV1, Mode: acquisition.Slice, Context: acquisition.AcquisitionContext{ID: "mixed", SessionID: "session", Generation: generation, PositionEncoding: "utf-16"}, Root: acquisition.Target{ID: "root", Locator: acquisition.Locator{URI: uri, Line: &line, Character: &char}, DownDepth: 1, UpDepth: 1}, RequiredTargets: []acquisition.Target{{ID: "target", Locator: acquisition.Locator{URI: uri, Line: &bl, Character: &bc}, UpDepth: 1}}, TopmostSiblings: true, Limits: acquisition.Limits{MaxNodes: 100, MaxRequests: new(100), MaxEvidenceBytes: 1 << 20, MaxPathWork: 1000, Timeout: 10 * time.Second, RequestTimeout: time.Second, MaxResponseBytes: 1 << 20, MaxMessages: 64}}
	r, replay, err := acquisition.AcquireNativeReplay(context.Background(), client, q, func(_ context.Context, _ acquisition.AcquisitionContext, _ acquisition.Supply, method string, _ lsp.Position, _, _ int) (acquisition.DefinitionObservation, error) {
		rows := []lsp.Location{{URI: uri, Range: &b.SelectionRange}}
		if method == "textDocument/definition" {
			rows = append(rows, lsp.Location{URI: uri, Range: &lsp.Range{Start: lsp.Position{Line: 8}, End: lsp.Position{Line: 8, Character: 1}}})
		}
		if emptyMethods {
			rows = []lsp.Location{}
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
	}, graphprovenance.AdmitManagedReplaySupply)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Graph.Edges) == 0 || (notification && !emptyMethods && (len(r.Definitions) == 0 || len(r.References) == 0 || len(r.DefinitionGaps) == 0)) {
		t.Fatalf("fixture lacks expected evidence: calls=%d D=%d R=%d gaps=%d", len(r.Graph.Edges), len(r.Definitions), len(r.References), len(r.DefinitionGaps))
	}
	if missingCapture {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	if nativeRoot == nil {
		t.Fatal("native fixture requires host root")
	}
	{
		captured, readErr := os.ReadFile(path)
		status := "READABLE"
		if os.IsNotExist(readErr) {
			status = "MISSING"
		} else if readErr != nil {
			t.Fatal(readErr)
		}
		a := source.Acquisition{Status: source.Readable, Provenance: source.Provenance{Mechanism: graphprovenance.PostTraversal + "/" + status, Locator: uri}}
		if status != "READABLE" {
			a.Status = source.Unreadable
			a.Failure = &source.AcquisitionFailure{Reason: status}
		}
		_, captured, canonical, e := source.CanonicalizeReceipt(source.DiscoveredItem{ID: uri, Locator: uri}, a, captured)
		if e != nil {
			t.Fatal(e)
		}
		receipt := graphprovenance.Receipt{URI: uri, Path: "a.go", Classification: graphprovenance.PostTraversal, AnalyzedVersion: graphprovenance.Unverified, Status: status, Content: captured, CanonicalReceipt: canonical}
		encoded, _ := json.Marshal(receipt)
		receipt.ID = fmt.Sprintf("sha256:%x", sha256.Sum256(append([]byte(graphprovenance.VersionV2+":receipt\x00"), encoded...)))
		cache, pathStop := replay.Interruptions()
		ref, err := graphprovenance.CaptureNativeRecord(t.Context(), nativeRoot, graphprovenance.NativeCaptureInput{Replay: acquisition.ReplayInput{Request: r.Request, Policy: r.Policy, Records: r.Requests, CacheStops: append([]acquisition.CacheQueryStop{}, cache...), PathStop: pathStop}, WorkspaceURI: fileuri.FromPath(root), Enrichment: graphprovenance.V5Enrichment{ServerCommand: "fixture"}, Diagnostics: manageddiagnostic.QueryResult{Status: manageddiagnostic.QueryUnavailable, Records: []manageddiagnostic.Record{}}, PostTraversal: []graphprovenance.Receipt{receipt}}, graphprovenance.NativeRetentionLimits{})
		if err != nil {
			t.Fatal(err)
		}
		parent, err := publication.ReadObjectExactContext(t.Context(), nativeRoot, "native-acquisition-v1-", ref)
		if err != nil {
			t.Fatal(err)
		}
		if options.ZeroVersion {
			// Native wire admission permits explicit zero; managed capture's legacy
			// notification contract remains unchanged. This is not live zero issuance.
			var authored graphprovenance.NativeRecord
			if err = json.Unmarshal(parent, &authored); err != nil {
				t.Fatal(err)
			}
			for i := range authored.Operations {
				if s := authored.Operations[i].Observation.Source; s != nil && s.Content != nil {
					s.Version = new(int64(0))
					break
				}
			}
			parent, err = json.Marshal(authored)
			if err != nil {
				t.Fatal(err)
			}
			ref, err = publication.StoreObjectContext(t.Context(), nativeRoot, "native-acquisition-v1-", parent)
			if err != nil {
				t.Fatal(err)
			}
		}
		if _, err = graphprovenance.OpenNativeRecord(t.Context(), nativeRoot, ref, graphprovenance.NativeRetentionLimits{}, nil); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(root); err != nil {
			t.Fatal(err)
		}
		return parent, ref
	}
}
