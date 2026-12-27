package provider

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	ac "lsp-trace/internal/acquisition"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/jsonrpc"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/scopejob"
	"lsp-trace/internal/sourceobject"
	sg "lsp-trace/internal/structuralgrouping"
)

type returnedWire struct {
	Method     string
	Params, ID json.RawMessage
}

// In-process framed controlled server. No external program or live LSP provider.
func returnedClient(t *testing.T, endpoints []lsp.CallHierarchyItem, prepare ...func(string) []lsp.CallHierarchyItem) (*lsp.Client, func() []returnedWire) {
	t.Helper()
	left, right := net.Pipe()
	conn := jsonrpc.New(left, left)
	done := make(chan []returnedWire, 1)
	go func() {
		defer right.Close()
		var seen []returnedWire
		defer func() { done <- seen }()
		reader := bufio.NewReader(right)
		for {
			size := 0
			for {
				line, err := reader.ReadString('\n')
				if err != nil {
					return
				}
				if line == "\r\n" {
					break
				}
				if strings.HasPrefix(line, "Content-Length: ") {
					size, _ = strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "Content-Length: ")))
				}
			}
			raw := make([]byte, size)
			if _, err := io.ReadFull(reader, raw); err != nil {
				return
			}
			var message returnedWire
			if json.Unmarshal(raw, &message) != nil {
				return
			}
			seen = append(seen, message)
			if message.Method == "exit" {
				return
			}
			if len(message.ID) == 0 {
				continue
			}
			result := json.RawMessage(`[]`)
			span := lsp.Range{End: lsp.Position{Line: 0, Character: 10}}
			switch message.Method {
			case "initialize":
				result = json.RawMessage(`{"capabilities":{"documentSymbolProvider":true,"callHierarchyProvider":true}}`)
			case "shutdown":
				result = json.RawMessage(`null`)
			case "textDocument/documentSymbol":
				result, _ = json.Marshal([]lsp.DocumentSymbol{{Name: "f", Kind: 12, Range: span, SelectionRange: span}})
			case "textDocument/prepareCallHierarchy":
				var params lsp.PrepareCallHierarchyParams
				_ = json.Unmarshal(message.Params, &params)
				result, _ = json.Marshal([]lsp.CallHierarchyItem{{Name: "f", Kind: 12, URI: params.TextDocument.URI, Range: span, SelectionRange: span}})
				if len(prepare) != 0 {
					result, _ = json.Marshal(prepare[0](params.TextDocument.URI))
				}
			case "callHierarchy/outgoingCalls":
				calls := []lsp.CallHierarchyOutgoingCall{}
				for _, item := range endpoints {
					calls = append(calls, lsp.CallHierarchyOutgoingCall{To: item, FromRanges: []lsp.Range{span}})
				}
				result, _ = json.Marshal(calls)
			}
			response, _ := json.Marshal(struct {
				JSONRPC string          `json:"jsonrpc"`
				ID      json.RawMessage `json:"id"`
				Result  json.RawMessage `json:"result"`
			}{"2.0", message.ID, result})
			if _, err := fmt.Fprintf(right, "Content-Length: %d\r\n\r\n%s", len(response), response); err != nil {
				return
			}
		}
	}()
	t.Cleanup(func() { left.Close(); right.Close(); <-conn.Done() })
	client := lsp.NewClient(conn)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := client.Initialize(ctx, "file:///controlled"); err != nil {
		t.Fatal(err)
	}
	return client, func() []returnedWire {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := client.Shutdown(ctx); err != nil {
			t.Fatal(err)
		}
		select {
		case seen := <-done:
			return seen
		case <-ctx.Done():
			t.Fatal(ctx.Err())
			return nil
		}
	}
}
func returnedJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func returnedClone(t *testing.T, r Record) Record {
	t.Helper()
	var out Record
	if err := json.Unmarshal(returnedJSON(t, r), &out); err != nil {
		t.Fatal(err)
	}
	return out
}
func returnedItem(uri string) lsp.CallHierarchyItem {
	return lsp.CallHierarchyItem{Name: "g", Kind: 12, URI: uri, Range: lsp.Range{End: lsp.Position{Line: 1}}, SelectionRange: lsp.Range{}}
}

type returnedObjects map[sourceobject.Identity][]byte

func (m returnedObjects) Get(id sourceobject.Identity) (sourceobject.Object, error) {
	raw, ok := m[id]
	if !ok {
		return sourceobject.Object{}, os.ErrNotExist
	}
	return sourceobject.Object{Identity: id, Bytes: raw}, nil
}
func retainedReturned(t *testing.T, r Record) (RetainedRecord, returnedObjects) {
	t.Helper()
	retained, objects, err := RetainRecord(r)
	if err != nil {
		t.Fatal(err)
	}
	lookup := returnedObjects{}
	for _, object := range objects {
		lookup[object.Identity] = object.Bytes
	}
	return retained, lookup
}

func returnedTempDir(t *testing.T) string {
	t.Helper()
	p, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func returnedFixture(t *testing.T, adjust ...func(*Scope)) (Record, []returnedWire, []string) {
	t.Helper()
	workspace := returnedTempDir(t)
	outside := returnedTempDir(t)
	selected := filepath.Join(workspace, "selected.go")
	other := filepath.Join(workspace, "other.go")
	external := filepath.Join(outside, "external.go")
	for _, name := range []string{selected, other, external} {
		if err := os.WriteFile(name, []byte("func f() {}\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	endpoints := []lsp.CallHierarchyItem{returnedItem(fileuri.FromPath(other)), returnedItem(fileuri.FromPath(external))}
	client, finish := returnedClient(t, endpoints)
	scope := Scope{Workspace: workspace, Roots: []string{"selected.go"}, DownDepth: 1, Context: ac.AcquisitionContext{ID: "controlled", SessionID: "controlled", Generation: 1, PositionEncoding: "utf-16"}}
	for _, change := range adjust {
		change(&scope)
	}
	evidence, err := Acquire(context.Background(), client, scope)
	if err != nil {
		t.Fatal(err)
	}
	seen := finish()
	record, err := evidence.Record()
	if err != nil {
		t.Fatal(err)
	}
	if err = record.Validate(); err != nil {
		t.Fatal(err)
	}
	return record, seen, []string{selected, other, external}
}

func TestReturnedSourcesFrontierAndReplay(t *testing.T) {
	r, wire, paths := returnedFixture(t)
	if r.Version != 2 || len(r.Files) != 1 || len(r.Discovery.Targets) != 1 || len(r.Sources) != 3 {
		t.Fatalf("capture changed denominator or missed sources: version=%d files=%d targets=%d sources=%d", r.Version, len(r.Files), len(r.Discovery.Targets), len(r.Sources))
	}
	selected := fileuri.FromPath(paths[0])
	for _, message := range wire {
		if message.Method == "initialize" || message.Method == "initialized" || message.Method == "shutdown" || message.Method == "exit" {
			continue
		}
		var params struct {
			TextDocument struct{ URI string }
			Item         *lsp.CallHierarchyItem
		}
		_ = json.Unmarshal(message.Params, &params)
		uri := params.TextDocument.URI
		if params.Item != nil {
			uri = params.Item.URI
		}
		if uri != "" && uri != selected {
			t.Fatalf("capture issued extra provider traffic to %s: %s", uri, message.Method)
		}
	}
	receipts := 0
	for _, ob := range r.Observations {
		if ob.Method == "callHierarchy/outgoingCalls" {
			for _, receipt := range ob.ReturnedSources {
				if receipt.Outcome != "CAPTURED" || receipt.Source == nil || receipt.Source.Kind != returnedSourceKind {
					t.Fatalf("frontier source not captured: %+v", receipt)
				}
				receipts++
			}
		}
	}
	if receipts != 2 {
		t.Fatalf("returned receipt count=%d", receipts)
	}
	input, err := r.GroupingInput(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(input.Nodes) != 3 {
		t.Fatalf("returned sources not joined at originating execution: nodes=%d", len(input.Nodes))
	}
	units := 0
	for _, d := range input.Dispositions {
		if d.Disposition == "INCLUDED_UNIT" {
			units++
		}
	}
	if units != 2 {
		t.Fatalf("unit weights lost or expanded: %d", units)
	}
	retained, objects := retainedReturned(t, r)
	if retained.Version != ResultSourceRetainedVersion {
		t.Fatal("new retained version missing")
	}
	for _, name := range paths {
		if err := os.Remove(name); err != nil {
			t.Fatal(err)
		}
	}
	replay, err := ValidateRetained(retained, objects)
	if err != nil {
		t.Fatal(err)
	}
	got, err := replay.GroupingInput(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(returnedJSON(t, input), returnedJSON(t, got)) {
		t.Fatal("offline grouping differs")
	}
	// Source content stays separately available, never fetched from the workspace.
	for _, s := range retained.Sources {
		object, err := objects.Get(s.Object)
		if err != nil || digest(object.Bytes) != s.Object.Digest {
			t.Fatal("retained content missing")
		}
	}
}

func TestReturnedSourcesRefusalsAndChange(t *testing.T) {
	workspace := returnedTempDir(t)
	good := filepath.Join(workspace, "good.go")
	if err := os.WriteFile(good, []byte("func g() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	policy, err := scopejob.FreezeLanguagePolicy([]string{"go"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	scope := Scope{Workspace: workspace, Roots: []string{"selected.go"}, LanguagePolicy: policy, Filters: censusacquisition.Filters{Excludes: []string{"denied.go"}}, Context: ac.AcquisitionContext{PositionEncoding: "utf-16"}}
	dir := filepath.Join(workspace, "directory.go")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	symlink := filepath.Join(workspace, "alias.go")
	if err := os.Symlink(good, symlink); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ uri, reason string }{{fileuri.FromPath(filepath.Join(workspace, "denied.go")), "PATH_EXCLUDED"}, {fileuri.FromPath(filepath.Join(workspace, "excluded.py")), "LANGUAGE_EXCLUDED"}, {"https://example.test/a.go", "NONLOCAL_OR_NONCANONICAL_URI"}, {"file://host/a.go", "NONLOCAL_OR_NONCANONICAL_URI"}, {fileuri.FromPath(dir), "SOURCE_NOT_REGULAR"}, {fileuri.FromPath(symlink), "SOURCE_ALIAS"}, {fileuri.FromPath(filepath.Join(workspace, "missing.go")), "SOURCE_UNAVAILABLE"}} {
		t.Run(c.reason, func(t *testing.T) {
			e := Evidence{Scope: scope, BindingVersion: ResultSourceVersion}
			o := owner{out: &e, sources: map[string]Source{}}
			items := []lsp.CallHierarchyItem{returnedItem(c.uri)}
			ob := Observation{ID: "operation", Method: "textDocument/prepareCallHierarchy", Result: returnedJSON(t, items)}
			receipts := o.captureReturned(context.Background(), ob, ac.OperationValue{Prepared: &items})
			if len(receipts) != 1 || receipts[0].Reason != c.reason || receipts[0].Source != nil || len(e.Sources) != 0 {
				t.Fatalf("refusal: %+v", receipts)
			}
		})
	}
	content, _, err := readStableSource(context.Background(), good, func() { _ = os.WriteFile(good, []byte("changed\n"), 0600) })
	if err == nil || content != nil {
		t.Fatal("changed read accepted")
	}
	e := Evidence{Scope: scope, BindingVersion: ResultSourceVersion}
	o := owner{out: &e, sources: map[string]Source{}}
	items := []lsp.CallHierarchyItem{returnedItem(fileuri.FromPath(good))}
	ob := Observation{ID: "first", Method: "textDocument/prepareCallHierarchy"}
	first := o.captureReturned(context.Background(), ob, ac.OperationValue{Prepared: &items})
	if first[0].Outcome != "CAPTURED" {
		t.Fatal(first)
	}
	if err = os.WriteFile(good, []byte("again\n"), 0600); err != nil {
		t.Fatal(err)
	}
	ob.ID = "second"
	second := o.captureReturned(context.Background(), ob, ac.OperationValue{Prepared: &items})
	if second[0].Reason != "SOURCE_CHANGED" || second[0].Source != nil {
		t.Fatal("stale source cached as current")
	}
	alias := filepath.Join(workspace, "hard.go")
	if err = os.Link(good, alias); err != nil {
		t.Fatal(err)
	}
	items = []lsp.CallHierarchyItem{returnedItem(fileuri.FromPath(alias))}
	if got := o.captureReturned(context.Background(), ob, ac.OperationValue{Prepared: &items}); got[0].Reason != "SOURCE_ALIAS" {
		t.Fatal("observed hardlink alias admitted")
	}
}

func TestReturnedSourcesReceiptTampering(t *testing.T) {
	base, _, _ := returnedFixture(t)
	index := -1
	for i, o := range base.Observations {
		if o.Method == "callHierarchy/outgoingCalls" {
			index = i
			break
		}
	}
	if index < 0 {
		t.Fatal("missing outgoing observation")
	}
	changes := []struct {
		name   string
		mutate func(*ResultSourceReceipt)
	}{
		{"operation", func(r *ResultSourceReceipt) { r.OperationID = "later-operation" }},
		{"ordinal", func(r *ResultSourceReceipt) { r.Identity.Ordinal++ }},
		{"URI", func(r *ResultSourceReceipt) { r.Identity.URI = "file:///different.go" }},
		{"digest", func(r *ResultSourceReceipt) { r.Source.Object.Digest = digest([]byte("other")) }},
		{"phase", func(r *ResultSourceReceipt) { r.Phase = "BEFORE_QUERY" }},
		{"encoding", func(r *ResultSourceReceipt) { r.Encoding = "utf-8" }},
		{"role", func(r *ResultSourceReceipt) { r.Identity.Role = "INCOMING_FROM" }},
		{"language", func(r *ResultSourceReceipt) { r.Source.LanguageID = "python" }},
	}
	for _, change := range changes {
		t.Run(change.name, func(t *testing.T) {
			r := returnedClone(t, base)
			change.mutate(&r.Observations[index].ReturnedSources[0])
			if r.Validate() == nil {
				t.Fatal("portable receipt mutation admitted")
			}
			r.Failure = "controlled partial"
			if r.Validate() == nil {
				t.Fatal("partial receipt mutation admitted")
			}
			retained, objects := retainedReturned(t, base)
			var state referenceState
			if err := json.Unmarshal(objects[retained.State], &state); err != nil {
				t.Fatal(err)
			}
			change.mutate(&state.Observations[index].ReturnedSources[0])
			raw := returnedJSON(t, state)
			retained.State = retainedIdentity(raw)
			objects[retained.State] = raw
			if _, err := ValidateRetained(retained, objects); err == nil {
				t.Fatal("retained rehashed mutation admitted")
			}
			state.Failure = "controlled partial"
			raw = returnedJSON(t, state)
			retained.State = retainedIdentity(raw)
			objects[retained.State] = raw
			if _, err := ValidateRetained(retained, objects); err == nil {
				t.Fatal("partial retained rehashed mutation admitted")
			}
		})
	}
}

func TestReturnedSourcesExcludedCaptureReplay(t *testing.T) {
	r, _, paths := returnedFixture(t, func(s *Scope) {
		s.Filters.Excludes = []string{"other.go"}
		var err error
		s.LanguagePolicy, err = scopejob.FreezeLanguagePolicy([]string{"go"}, nil)
		if err != nil {
			t.Fatal(err)
		}
	})
	denied := fileuri.FromPath(paths[1])
	for _, s := range r.Sources {
		if s.URI == denied {
			t.Fatal("explicitly excluded body retained")
		}
	}
	seen := false
	for _, o := range r.Observations {
		for _, receipt := range o.ReturnedSources {
			if receipt.Identity.URI == denied {
				seen = true
				if receipt.Reason != "PATH_EXCLUDED" || receipt.Source != nil {
					t.Fatal("excluded receipt changed")
				}
			}
		}
	}
	if !seen {
		t.Fatal("excluded raw reference disappeared")
	}
	retained, objects := retainedReturned(t, r)
	if _, err := ValidateRetained(retained, objects); err != nil {
		t.Fatal(err)
	}
	input, err := r.GroupingInput(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(input.Nodes) != 2 {
		t.Fatal("excluded source admitted to weighted node universe")
	}
	r.Failure = "controlled partial"
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	retained, objects = retainedReturned(t, r)
	if _, err := ValidateRetained(retained, objects); err != nil {
		t.Fatal(err)
	}
}

func TestReturnedSourcesLocationAndCancellation(t *testing.T) {
	workspace := returnedTempDir(t)
	name := filepath.Join(workspace, "location.go")
	if err := os.WriteFile(name, []byte("func g() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	uri := fileuri.FromPath(name)
	raw := []byte(fmt.Sprintf("[ {\"uri\":%q,\"range\":{\"start\":{\"line\":0,\"character\":0},\"end\":{\"line\":0,\"character\":1}}} ]", uri))
	value, err := ac.DecodeOperationPayload("textDocument/references", raw)
	if err != nil {
		t.Fatal(err)
	}
	e := Evidence{BindingVersion: ResultSourceVersion, Scope: Scope{Workspace: workspace, Context: ac.AcquisitionContext{PositionEncoding: "utf-16"}}}
	o := owner{out: &e, sources: map[string]Source{}}
	ob := Observation{ID: "reference-operation", Method: "textDocument/references", Result: bytes.Clone(raw)}
	receipts := o.captureReturned(context.Background(), ob, value)
	if len(receipts) != 1 || receipts[0].Outcome != "CAPTURED" || receipts[0].Identity.Role != "LOCATION" {
		t.Fatalf("location receipt: %+v", receipts)
	}
	if !bytes.Equal(ob.Result, raw) || len(e.Execution.Graph.Nodes) != 0 || len(e.Discovery.Targets) != 0 {
		t.Fatal("capture rewrote raw bytes or inferred graph/discovery")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	receipts = o.captureReturned(ctx, ob, value)
	if receipts[0].Outcome != "UNAVAILABLE" || receipts[0].Reason != "CONTEXT_STOP" || receipts[0].Source != nil {
		t.Fatal("canceled capture reused successful identity")
	}
	e.Scope.Filters.Excludes = []string{"private/*.go"}
	outside := returnedItem(fileuri.FromPath(filepath.Join(returnedTempDir(t), "outside.go")))
	items := []lsp.CallHierarchyItem{outside}
	receipts = o.captureReturned(context.Background(), ob, ac.OperationValue{Prepared: &items})
	if receipts[0].Reason != "EXTERNAL_EXCLUSION_AMBIGUOUS" {
		t.Fatal("outside relative glob silently bypassed")
	}
}

func TestReturnedSourcesLanguageReadProhibition(t *testing.T) {
	workspace := returnedTempDir(t)
	denied := filepath.Join(workspace, "denied.py")
	for _, name := range []string{filepath.Join(workspace, "selected.go"), denied} {
		if err := os.WriteFile(name, []byte("func f() {}\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	policy, err := scopejob.FreezeLanguagePolicy([]string{"go"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	deniedURI := fileuri.FromPath(denied)
	client, finish := returnedClient(t, []lsp.CallHierarchyItem{returnedItem(deniedURI)})
	scope := Scope{Workspace: workspace, Roots: []string{"."}, LanguagePolicy: policy, DownDepth: 1, Context: ac.AcquisitionContext{ID: "language", SessionID: "language", Generation: 1, PositionEncoding: "utf-16"}}
	evidence, err := Acquire(context.Background(), client, scope)
	if err != nil {
		t.Fatal(err)
	}
	wire := finish()
	if len(evidence.Files) != 2 || len(evidence.Discovery.Targets) != 1 || len(evidence.Sources) != 1 {
		t.Fatal("language exclusion changed denominator or retained denied body")
	}
	for _, m := range wire {
		var p struct {
			TextDocument lsp.TextDocumentIdentifier
			Item         *lsp.CallHierarchyItem
		}
		_ = json.Unmarshal(m.Params, &p)
		if p.TextDocument.URI == deniedURI || p.Item != nil && p.Item.URI == deniedURI {
			t.Fatal("excluded language received provider traffic")
		}
	}
	found := false
	for _, o := range evidence.Observations {
		for _, receipt := range o.ReturnedSources {
			if receipt.Identity.URI == deniedURI {
				found = true
				if receipt.Reason != "LANGUAGE_EXCLUDED" || receipt.Source != nil {
					t.Fatal("excluded language body admitted")
				}
			}
		}
	}
	if !found {
		t.Fatal("excluded language reference lost")
	}
	r, err := evidence.Record()
	if err != nil {
		t.Fatal(err)
	}
	retained, objects := retainedReturned(t, r)
	if _, err := ValidateRetained(retained, objects); err != nil {
		t.Fatal(err)
	}
}

func TestReturnedSourcesQueryBindingBoundary(t *testing.T) {
	r, _, _ := returnedFixture(t)
	execution, err := r.Projection()
	if err != nil {
		t.Fatal(err)
	}
	facts, err := r.groupingFacts(execution)
	if err != nil {
		t.Fatal(err)
	}
	for i := range facts.Executions {
		e := &facts.Executions[i]
		if e.Query.Method != "callHierarchy/outgoingCalls" {
			continue
		}
		var p struct{ Item lsp.CallHierarchyItem }
		if err := json.Unmarshal(e.Query.Params, &p); err != nil {
			t.Fatal(err)
		}
		prior := e.Sources[p.Item.URI]
		if prior == "" {
			t.Fatal("fixture query lacks prior supply")
		}
		e.ReturnedSources[p.Item.URI] = prior
		e.Sources = nil
		e.SourceID = ""
	}
	input, err := sg.ProjectGroupingFactsV2(context.Background(), facts)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range input.Dispositions {
		if d.Disposition == "INCLUDED_UNIT" {
			t.Fatal("returned receipt supplied missing prior query binding")
		}
	}
}

func TestReturnedSourcesLegacyCompatibility(t *testing.T) {
	r, _, _ := returnedFixture(t)
	r.Version = 1
	sources := []Source{}
	for _, s := range r.Sources {
		if s.Kind == "" {
			sources = append(sources, s)
		}
	}
	r.Sources = sources
	for i := range r.Observations {
		r.Observations[i].ReturnedSources = nil
	}
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	retained, objects := retainedReturned(t, r)
	if retained.Version != RetainedRecordVersion {
		t.Fatal("legacy version rewritten")
	}
	if _, err := ValidateRetained(retained, objects); err != nil {
		t.Fatal(err)
	}
}
