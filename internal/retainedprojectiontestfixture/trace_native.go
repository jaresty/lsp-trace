package retainedprojectiontestfixture

import (
	"context"
	"encoding/json"
	"errors"
	"lsp-trace/internal/acquisition"
	syntax "lsp-trace/internal/adr0011methodsyntax"
	"lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/manageddiagnostic"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
	"testing"
	"time"
)

// Native fixture production is separate from the transport executor under test.
// Empty, failed and budget-truncated observations are replayed, never asserted
// by editing a graph summary or embedded historical envelope.
func TraceNativeFixture(t *testing.T, root *publication.Root, incomplete, truncated bool) []byte {
	return traceNativeFixture(t, root, incomplete, truncated, false, false)
}

func TraceNativeSiblingFixture(t *testing.T, root *publication.Root, failed bool) []byte {
	return traceNativeFixture(t, root, false, false, true, failed)
}

// NativeReferenceMarker is harmless synthetic provider detail for view tests.
const NativeReferenceMarker = "HARMLESS_REFERENCE_DETAIL_B1"

func TraceNativeReferenceFixture(t *testing.T, root *publication.Root, status string) []byte {
	return traceNativeReferenceFixture(t, root, false, false, false, false, status)
}

func traceNativeFixture(t *testing.T, root *publication.Root, incomplete, truncated, topmost, failedSymbols bool) []byte {
	return traceNativeReferenceFixture(t, root, incomplete, truncated, topmost, failedSymbols, "")
}

func traceNativeReferenceFixture(t *testing.T, root *publication.Root, incomplete, truncated, topmost, failedSymbols bool, referenceStatus string) []byte {
	t.Helper()
	ctx := context.Background()
	uri := "file:///fixture/code.go"
	item := lsp.CallHierarchyItem{Name: "F", Kind: 12, URI: uri, Range: lsp.Range{Start: lsp.Position{Line: 1}, End: lsp.Position{Line: 1, Character: 11}}, SelectionRange: lsp.Range{Start: lsp.Position{Line: 1, Character: 5}, End: lsp.Position{Line: 1, Character: 6}}}
	wire := acquisition.NewWireClient(func(_ context.Context, w acquisition.WireRequest) (json.RawMessage, error) {
		switch w.Method {
		case "textDocument/documentSymbol":
			if failedSymbols {
				return nil, errors.New("controlled document-symbol failure")
			}
			if referenceStatus != "" {
				return json.Marshal([]lsp.DocumentSymbol{{Name: item.Name, Kind: item.Kind, Range: item.Range, SelectionRange: item.SelectionRange}})
			}
		case "textDocument/prepareCallHierarchy":
			var p lsp.PrepareCallHierarchyParams
			if err := json.Unmarshal(w.Params, &p); err != nil {
				t.Fatal(err)
			}
			if referenceStatus != "" && p.TextDocument.URI != uri {
				other := item
				other.URI = p.TextDocument.URI
				switch referenceStatus {
				case "FAILED":
					return nil, errors.New(NativeReferenceMarker)
				case "UNSUPPORTED":
					return nil, errors.New("json-rpc error -32601: " + NativeReferenceMarker)
				case "AMBIGUOUS":
					second := other
					second.Range.End.Character--
					return json.Marshal([]lsp.CallHierarchyItem{other, second})
				case "RESOLVED":
					return json.Marshal([]lsp.CallHierarchyItem{other})
				default:
					t.Fatal("unknown reference fixture status")
				}
			}
			if incomplete {
				return nil, errors.New("controlled prepare failure")
			}
			return json.Marshal([]lsp.CallHierarchyItem{item})
		case "callHierarchy/outgoingCalls":
			if truncated {
				other := item
				other.Name = "Other"
				other.URI = "file:///fixture/other.go"
				return json.Marshal([]lsp.CallHierarchyOutgoingCall{{To: other, FromRanges: []lsp.Range{}}})
			}
		}
		return json.RawMessage(`[]`), nil
	})
	client := acquisition.WithDocumentSupply(wire, func(_ context.Context, c acquisition.AcquisitionContext, l acquisition.Locator) (acquisition.Supply, error) {
		content := []byte("package fixture\nfunc F() {}\n")
		params, _ := json.Marshal(map[string]any{"textDocument": map[string]any{"uri": l.URI, "languageId": "go", "version": 1, "text": string(content)}})
		observed, _ := json.Marshal(sessionruntime.DocumentSupply{Classification: "LSP_SUPPLIED", SessionID: c.SessionID, Generation: c.Generation, URI: l.URI, DocumentVersion: 1, Method: "textDocument/didOpen", Content: content, Params: params})
		return acquisition.Supply{URI: l.URI, LanguageID: "go", Observation: observed}, nil
	})
	line, char := uint32(1), uint32(5)
	maxNodes := 100
	if truncated {
		maxNodes = 1
	}
	q := acquisition.Request{CompletionPolicy: acquisition.CensusEvidenceV1, RootTraversalPolicy: acquisition.IndependentRootsV1, Mode: acquisition.Slice, TopmostSiblings: topmost, Context: acquisition.AcquisitionContext{ID: "matrix", SessionID: "fixture", Generation: 1, PositionEncoding: "utf-16"}, Root: acquisition.Target{ID: "root", Locator: acquisition.Locator{URI: uri, Line: &line, Character: &char}, DownDepth: 2, UpDepth: 2}, Limits: acquisition.Limits{MaxNodes: maxNodes, MaxRequests: new(100), MaxEvidenceBytes: 1 << 20, MaxPathWork: 1000, Timeout: time.Second, RequestTimeout: time.Second, MaxResponseBytes: 1 << 20, MaxMessages: 64}}
	if referenceStatus != "" {
		q.Root.UpDepth = 1
		q.Root.DownDepth = 0
		q.CompletionPolicy = acquisition.RequestScopeV1
	}
	acquired, replay, err := acquisition.AcquireNativeReplay(ctx, client, q, func(_ context.Context, _ acquisition.AcquisitionContext, _ acquisition.Supply, method string, _ lsp.Position, _, _ int) (acquisition.DefinitionObservation, error) {
		result := []byte("[]")
		if referenceStatus != "" && method == "textDocument/references" {
			result, _ = json.Marshal([]lsp.Location{{URI: "file:///fixture/reference.go", Range: &item.SelectionRange}})
		}
		pair, _ := json.Marshal(struct{ ResultBase64 []byte }{result})
		locations, failure := syntax.ParseRaw(method, result, 1000)
		if failure != nil {
			t.Fatal(failure)
		}
		return acquisition.DefinitionObservation{Pair: pair, Locations: locations}, nil
	}, graphprovenance.AdmitManagedReplaySupply)
	if err != nil {
		t.Fatal(err)
	}
	stops, pathStop := replay.Interruptions()
	parent, err := graphprovenance.CaptureNativeRecord(ctx, root, graphprovenance.NativeCaptureInput{Replay: acquisition.ReplayInput{Request: acquired.Request, Policy: acquired.Policy, Records: acquired.Requests, CacheStops: append([]acquisition.CacheQueryStop{}, stops...), PathStop: pathStop}, WorkspaceURI: "file:///fixture", Enrichment: graphprovenance.V5Enrichment{ServerCommand: "controlled-matrix"}, Diagnostics: manageddiagnostic.QueryResult{Status: manageddiagnostic.QueryUnavailable}}, graphprovenance.NativeRetentionLimits{})
	if err != nil {
		t.Fatal(err)
	}
	opened, err := graphprovenance.OpenNativeRecord(ctx, root, parent, graphprovenance.NativeRetentionLimits{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if referenceStatus == "" && !incomplete && !truncated && !failedSymbols && (!opened.Views.AcquisitionComplete || len(opened.Views.Graph.Edges) != 0) {
		t.Fatal("fixture is not successful empty traversal")
	}

	if truncated {
		budgetStop := false
		for _, target := range opened.Views.Targets {
			for _, expansion := range target.Outgoing.Expansions {
				for _, method := range expansion.Methods {
					if method.Method == "callHierarchy/outgoingCalls" && method.Reason == "MAX_NODES" && method.Status == acquisition.Partial {
						budgetStop = true
					}
				}
			}
		}
		if opened.Views.AcquisitionComplete || !budgetStop || opened.Views.Nodes > 1 {
			t.Fatal("fixture did not retain typed MAX_NODES cutoff")
		}
	}

	raw, err := publication.ReadObjectExactContext(ctx, root, graphprovenance.NativeRecordPrefix, parent)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
