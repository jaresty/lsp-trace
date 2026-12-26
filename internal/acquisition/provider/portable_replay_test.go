package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/sourceobject"
)

// portableProviderRecord creates evidence at its recorded addresses from the
// controlled document model, then runs the real discovery and scheduler engines.
// No serialized record, graph, digest, or request identity is rewritten.
func portableProviderRecord(t *testing.T, workspace, uri string) Record {
	t.Helper()
	content := []byte("package p\n// λ🙂\nfunc A() { B(); B() }\nfunc B() {}\n")
	doc, err := parseControlledDocument(lsp.TextDocumentItem{URI: uri, LanguageID: "go", Version: 1, Text: string(content)})
	if err != nil {
		t.Fatal(err)
	}
	file := censusacquisition.SourceFile{Path: "main.go", URI: uri, LanguageID: "go"}
	src := Source{Path: file.Path, URI: uri, LanguageID: file.LanguageID, Digest: digest(content), Content: content}
	scope := Scope{Workspace: workspace, Roots: []string{"."}, Context: acquisition.AcquisitionContext{ID: "portable", SessionID: "controlled-portable", Generation: 1, PositionEncoding: "utf-16"}, DownDepth: 1, UpDepth: 1}
	var observations []Observation
	record := func(phase, id, method string, params []byte, result any) []byte {
		raw, err := json.MarshalIndent(result, "", " ")
		if err != nil {
			t.Fatal(err)
		}
		raw = append(append([]byte(" \n"), raw...), '\t')
		observations = append(observations, Observation{ID: id, Phase: phase, Method: method, Params: params, Result: raw, Digest: digest(raw)})
		return raw
	}
	discoveryData := censusacquisition.RetainedDiscovery{Workspace: workspace, Session: censusacquisition.SessionIdentity{SessionID: scope.Context.SessionID, Generation: 1}, Files: []censusacquisition.SourceFile{file}, Sources: []censusacquisition.SourceFile{file}}
	observeDiscovery := func(method string, params any, position lsp.Position) {
		raw, err := json.Marshal(params)
		if err != nil {
			t.Fatal(err)
		}
		result := record("discovery", fmt.Sprintf("discovery-%d", len(observations)), method, raw, doc.reply(method, position, lsp.CallHierarchyItem{}, false))
		discoveryData.Observations = append(discoveryData.Observations, censusacquisition.RetainedDiscoveryObservation{Method: method, Params: raw, Result: result})
	}
	observeDiscovery("textDocument/documentSymbol", lsp.DocumentSymbolParams{TextDocument: lsp.TextDocumentIdentifier{URI: uri}}, lsp.Position{})
	for _, symbol := range doc.symbols {
		observeDiscovery("textDocument/prepareCallHierarchy", lsp.PrepareCallHierarchyParams{TextDocument: lsp.TextDocumentIdentifier{URI: uri}, Position: symbol.SelectionRange.Start}, symbol.SelectionRange.Start)
	}
	discovery, err := censusacquisition.ReplayDiscovery(discoveryData)
	if err != nil || len(discovery.Targets) != 2 {
		t.Fatalf("native portable discovery: %v %+v", err, discovery)
	}
	request := acquisition.Request{Mode: acquisition.Slice, RootTraversalPolicy: acquisition.CensusFrontiersV1, CompletionPolicy: acquisition.CensusEvidenceV1, Context: scope.Context, Limits: scope.Limits}
	for i, target := range discovery.Targets {
		line, character := target.SelectionRange.Start.Line, target.SelectionRange.Start.Character
		selected := acquisition.Target{ID: fmt.Sprintf("selected-%d", target.CensusOrdinal), Locator: acquisition.Locator{URI: uri, LanguageID: "go", Line: &line, Character: &character}, DownDepth: 1, UpDepth: 1}
		if i == 0 {
			selected.ID = "root"
			request.Root = selected
		} else {
			request.RequiredTargets = append(request.RequiredTargets, selected)
		}
	}
	boundary := portableProviderBoundary{execute: func(op acquisition.ScheduledOperation, id string) acquisition.OperationResult {
		var address struct {
			URI          string                     `json:"uri"`
			TextDocument lsp.TextDocumentIdentifier `json:"textDocument"`
			Position     lsp.Position               `json:"position"`
			Item         lsp.CallHierarchyItem      `json:"item"`
		}
		if err := json.Unmarshal(op.Params, &address); err != nil {
			t.Fatal(err)
		}
		targetURI := address.URI
		if address.TextDocument.URI != "" {
			targetURI = address.TextDocument.URI
		}
		if address.Item.URI != "" {
			targetURI = address.Item.URI
		}
		if targetURI != uri {
			t.Fatalf("unexpected controlled URI %q", targetURI)
		}
		var result any
		if op.Method == "source/prepareDocument" {
			result = src
		} else {
			result = doc.reply(op.Method, address.Position, address.Item, false)
		}
		raw := record("execution", id, op.Method, op.Params, result)
		var value acquisition.OperationValue
		if op.Method == "source/prepareDocument" {
			value.Supply = &acquisition.Supply{URI: uri, LanguageID: "go", Observation: raw}
		} else {
			value, err = acquisition.DecodeOperationPayload(op.Method, raw)
			if err != nil {
				t.Fatal(err)
			}
		}
		return acquisition.OperationResult{Outcome: "SUCCESS", CaptureComplete: true, Value: value, ResponseBytes: len(raw), EvidenceBytes: len(op.Params) + len(raw)}
	}}
	execution, err := acquisition.AcquireMixedScopeWithBoundary(context.Background(), request, &boundary)
	if err != nil {
		t.Fatal(err)
	}
	executionBytes, err := marshalExecution(execution)
	if err != nil {
		t.Fatal(err)
	}
	scopeBytes, _ := json.Marshal(scope)
	filesBytes, _ := json.Marshal(discoveryData.Files)
	requestBytes, _ := json.Marshal(request)
	r := Record{Version: 1, Scope: scope, Files: discoveryData.Files, Discovery: discovery, Sources: []Source{src}, Execution: executionBytes, Inputs: RecordedInputs{Scope: scopeBytes, Files: filesBytes, Request: requestBytes}}
	for _, o := range observations {
		r.Observations = append(r.Observations, RecordedObservation{o.ID, o.Phase, o.Method, o.Params, o.Result, o.Digest, o.Error, o.ErrorCode, o.ContextStop})
	}
	return r
}

type portableProviderBoundary struct {
	next    int
	execute func(acquisition.ScheduledOperation, string) acquisition.OperationResult
}

func (b *portableProviderBoundary) Reserve(_ context.Context, op acquisition.ScheduledOperation) (acquisition.OperationAdmission, error) {
	b.next++
	id := fmt.Sprintf("execution-%d", b.next)
	return acquisition.OperationAdmission{Binding: acquisition.OperationBinding{ExecutionID: id, UseID: fmt.Sprintf("use-%d", b.next), Disposition: acquisition.OperationIssued}, Native: native(func(context.Context) acquisition.OperationResult { return b.execute(op, id) })}, nil
}

func TestPortableRetainedProviderRecord(t *testing.T) {
	for _, tc := range []struct{ name, root, uri string }{{"posix", "/portable-provider", "file:///portable-provider/main.go"}, {"drive", `C:\portable-provider`, "file:///C:/portable-provider/main.go"}} {
		t.Run(tc.name, func(t *testing.T) {
			r := portableProviderRecord(t, tc.root, tc.uri)
			if err := r.Validate(); err != nil {
				t.Fatal("portable provider replay:", err)
			}
			raw, err := json.Marshal(r)
			if err != nil {
				t.Fatal(err)
			}
			fixture, err := os.ReadFile(filepath.Join("..", "..", "..", "cmd", "lsp-trace", "testdata", "inventory-provider-"+tc.name+"-record.json"))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(raw, fixture) {
				t.Fatal("committed CLI fixture differs from native construction")
			}
			retained, objects, err := RetainRecord(r)
			if err != nil {
				t.Fatal(err)
			}
			lookup := &retainedTestLookup{objects: map[sourceobject.Identity][]byte{}, gets: map[sourceobject.Identity]int{}}
			for _, object := range objects {
				lookup.objects[object.Identity] = object.Bytes
			}
			for _, source := range retained.Sources {
				if source.URI != tc.uri || source.Object.Digest != r.Sources[0].Digest || source.Object.ByteLength != uint64(len(r.Sources[0].Content)) {
					t.Fatal("retained source identity changed")
				}
				delete(lookup.objects, source.Object)
			}
			got, err := ValidateRetained(retained, lookup)
			if err != nil {
				t.Fatal(err)
			}
			want, err := r.Projection()
			if err != nil {
				t.Fatal(err)
			}
			actual := got.Projection()
			if !equalJSON(actual.Graph, want.Graph) || !equalJSON(actual.Targets, want.Targets) || !equalJSON(actual.Definitions, want.Definitions) || !equalJSON(actual.References, want.References) || !equalJSON(actual.Usage, want.Usage) {
				t.Fatal("portable projection changed")
			}
			for i, o := range r.Observations {
				actual := got.e.Observations[i]
				if !bytes.Equal(o.Params, actual.Params) || (o.Method != "source/prepareDocument" && !bytes.Equal(o.Result, actual.Result)) {
					t.Fatal("exact observation bytes changed")
				}
			}
			if !reflect.DeepEqual(got.e.Scope, r.Scope) || got.e.Sources[0].URI != tc.uri || got.e.Sources[0].Digest != r.Sources[0].Digest {
				t.Fatal("retained identity changed")
			}
		})
	}
}
