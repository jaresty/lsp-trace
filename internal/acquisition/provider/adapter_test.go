package provider

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/jsonrpc"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/source"
)

// The provider is a framed pipe peer, not an acquisition fixture or accepted graph.
// Its responses depend on the actual request's URI, position and item.
type peer struct {
	mu                              sync.Mutex
	methods                         []string
	results                         [][]byte
	fail, block                     string
	outside                         bool
	nullMethod                      string
	blocked                         chan struct{}
	opened                          []lsp.TextDocumentItem
	sourceText                      string
	afterPrepare                    func(string, int)
	missingMethod, disconnectMethod string
}

func fixture(t *testing.T, p *peer) (*lsp.Client, Scope) {
	t.Helper()
	root := t.TempDir()
	text := p.sourceText
	if text == "" {
		text = "package p\nfunc A() { B() }\nfunc B() {}\n"
	}
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "excluded.go"), []byte("package p\nfunc Excluded() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cr, pw := io.Pipe()
	pr, cw := io.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer pr.Close()
		prepareCount := 0
		documents := map[string]*controlledDocument{}
		r := bufio.NewReader(pr)
		for {
			line, e := r.ReadString('\n')
			if e != nil {
				return
			}
			n, e := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "Content-Length:")))
			if e != nil {
				return
			}
			if _, e = r.ReadString('\n'); e != nil {
				return
			}
			raw := make([]byte, n)
			if _, e = io.ReadFull(r, raw); e != nil {
				return
			}
			var q struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
				Params json.RawMessage `json:"params"`
			}
			if json.Unmarshal(raw, &q) != nil {
				return
			}
			p.mu.Lock()
			p.methods = append(p.methods, q.Method)
			p.mu.Unlock()
			if q.Method == "textDocument/didOpen" {
				var opened lsp.DidOpenTextDocumentParams
				if err := json.Unmarshal(q.Params, &opened); err != nil {
					t.Error(err)
					return
				}
				p.mu.Lock()
				p.opened = append(p.opened, opened.TextDocument)
				p.mu.Unlock()
				document, err := parseControlledDocument(opened.TextDocument)
				if err != nil {
					t.Error(err)
					return
				}
				documents[opened.TextDocument.URI] = document
			}
			if len(q.ID) == 0 {
				continue
			}
			if q.Method == p.disconnectMethod {
				_ = pw.CloseWithError(errors.New("controlled transport closed"))
				return
			}
			if q.Method == p.block {
				close(p.blocked)
				continue
			}
			var a struct {
				TextDocument lsp.TextDocumentIdentifier `json:"textDocument"`
				Position     lsp.Position               `json:"position"`
				Item         lsp.CallHierarchyItem      `json:"item"`
			}
			_ = json.Unmarshal(q.Params, &a)
			uri := a.TextDocument.URI
			if uri == "" {
				uri = a.Item.URI
			}
			var result any = []any{}
			if q.Method == "initialize" {
				result = map[string]any{"capabilities": map[string]any{"documentSymbolProvider": true, "callHierarchyProvider": true}}
			} else if document := documents[uri]; document != nil {
				result = document.reply(q.Method, a.Position, a.Item, p.outside)
			} else {
				t.Errorf("provider request before didOpen or wrong URI: %s %s", q.Method, uri)
			}
			if q.Method == "textDocument/prepareCallHierarchy" {
				prepareCount++
				if p.afterPrepare != nil {
					p.afterPrepare(uri, prepareCount)
				}
			}
			if q.Method == p.nullMethod {
				result = nil
			}
			body, _ := json.MarshalIndent(result, "", " ")
			// Whitespace is intentional: retained bytes must not be re-marshaled values.
			body = append([]byte(" \n"), body...)
			response := []byte(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":%s}`, q.ID, body))
			if q.Method == p.missingMethod {
				response = []byte(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s}`, q.ID))
			}
			if q.Method == p.fail {
				response = []byte(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"error":{"code":-32601,"message":"controlled unavailable"}}`, q.ID))
			}
			p.mu.Lock()
			p.results = append(p.results, append([]byte(nil), response...))
			p.mu.Unlock()
			if _, e = fmt.Fprintf(pw, "Content-Length: %d\r\n\r\n%s", len(response), response); e != nil {
				return
			}
		}
	}()
	t.Cleanup(func() {
		_ = cw.Close()
		_ = cr.Close()
		_ = pw.Close()
		_ = pr.Close()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Error("pipe peer leaked")
		}
	})
	client := lsp.NewClient(jsonrpc.New(cr, cw))
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := client.Initialize(ctx, (&url.URL{Scheme: "file", Path: root}).String()); err != nil {
		t.Fatal(err)
	}
	return client, Scope{Traversal: source.Limits{MaxEntries: 100, MaxWork: 100, MaxPathBytes: 4096, MaxDepth: 10}, Workspace: root, Roots: []string{"."}, Filters: censusacquisition.Filters{Excludes: []string{"excluded.go"}}, Context: acquisition.AcquisitionContext{ID: "batch-a", SessionID: "controlled", Generation: 1, PositionEncoding: "utf-16"}, DownDepth: 1, UpDepth: 1, Limits: acquisition.Limits{MaxNodes: 100, MaxEvidenceBytes: 1 << 20, MaxPathWork: 10000, MaxResponseBytes: 1 << 20, MaxMessages: 100}}
}
func TestAcquireSourceProvider(t *testing.T) {
	p := &peer{}
	client, scope := fixture(t, p)
	got, err := Acquire(context.Background(), client, scope)
	if err != nil {
		t.Fatal(err)
	}
	if err = got.Validate(); err != nil {
		t.Fatal(err)
	}
	if len(got.Discovery.Targets) != 2 || len(got.Sources) != 1 || got.Discovery.Targets[0].SymbolIdentity != "main.go#1:5:12:A:0" {
		t.Fatalf("source selection: %+v", got.Discovery)
	}
	if got.Sources[0].Digest != fmt.Sprintf("sha256:%x", sha256.Sum256(got.Sources[0].Content)) {
		t.Fatal("source digest")
	}
	if len(got.Execution.Graph.Edges) == 0 || len(got.Execution.Definitions) == 0 || len(got.Execution.References) == 0 {
		t.Fatalf("missing mixed evidence: edges=%d D=%d R=%d", len(got.Execution.Graph.Edges), len(got.Execution.Definitions), len(got.Execution.References))
	}
	names := map[string]string{}
	for _, n := range got.Execution.Graph.Nodes {
		names[n.ID] = n.Name
	}
	for _, edge := range got.Execution.Graph.Edges {
		if names[edge.CallerNodeID] != "A" || names[edge.CalleeNodeID] != "B" {
			t.Fatalf("reversed or invented call edge: %+v", edge)
		}
	}
	seen := map[string]bool{}
	for _, o := range got.Observations {
		seen[o.Method] = true
		if o.Error == "" && o.Method != "source/prepareDocument" && !json.Valid(o.Result) {
			t.Fatalf("bad payload: %+v", o)
		}
	}
	for _, m := range []string{"textDocument/documentSymbol", "textDocument/prepareCallHierarchy", "textDocument/definition", "textDocument/references", "callHierarchy/incomingCalls", "callHierarchy/outgoingCalls"} {
		if !seen[m] {
			t.Errorf("not dispatched: %s", m)
		}
	}
	empty, frontier := false, false
	for _, target := range got.Execution.Targets {
		for _, d := range []acquisition.DirectionResult{target.Incoming, target.Outgoing} {
			frontier = frontier || len(d.FrontierIDs) > 0
			for _, e := range d.Expansions {
				for _, m := range e.Methods {
					empty = empty || m.Status == acquisition.SuccessEmpty
				}
			}
		}
	}
	if !empty || !frontier {
		t.Fatalf("method empty=%v frontier=%v", empty, frontier)
	}
	// Each retained raw result is the exact result token of a real response envelope.
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, o := range got.Observations {
		if o.Method == "source/prepareDocument" || o.Error != "" {
			continue
		}
		found := false
		for _, b := range p.results {
			var msg struct {
				Result json.RawMessage `json:"result"`
			}
			_ = json.Unmarshal(b, &msg)
			if string(msg.Result) == string(o.Result) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("invented result: %s", o.Result)
		}
	}
	got.Observations[len(got.Observations)-1].Result = []byte(`[{}]`)
	if got.Validate() == nil {
		t.Fatal("altered payload accepted")
	}
	got.Observations[len(got.Observations)-1].Digest = digest([]byte(`[{}]`))
	if got.Validate() == nil {
		t.Fatal("coordinated digest and payload mutation accepted")
	}
}
func TestAcquireProviderFailure(t *testing.T) {
	p := &peer{fail: "textDocument/references"}
	client, scope := fixture(t, p)
	got, err := Acquire(context.Background(), client, scope)
	if err != nil {
		t.Fatal(err)
	}
	failed := false
	for _, o := range got.Observations {
		if o.Method == p.fail {
			failed = failed || o.Error != ""
			if len(o.Result) != 0 {
				t.Fatal("fabricated success on failure")
			}
		}
	}
	if !failed || got.Execution.AcquisitionComplete {
		t.Fatal("provider failure hidden")
	}
	paired := false
	for _, target := range got.Execution.Targets {
		for _, expansion := range target.Incoming.Expansions {
			for _, method := range expansion.Methods {
				if method.Method == p.fail {
					paired = true
					if method.Status == acquisition.SuccessEmpty || method.Status == acquisition.SuccessNonempty {
						t.Fatalf("unavailable references mislabeled: %+v", method)
					}
				}
			}
		}
	}
	if !paired {
		t.Fatal("missing method-paired unavailable state")
	}
	if err = got.Validate(); err != nil {
		t.Fatal(err)
	}
}
func TestAcquireCancellation(t *testing.T) {
	p := &peer{block: "callHierarchy/outgoingCalls", blocked: make(chan struct{})}
	client, scope := fixture(t, p)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		got, err := Acquire(ctx, client, scope)
		if got.Execution.AcquisitionComplete {
			done <- errors.New("fabricated completion")
			return
		}
		done <- err
	}()
	select {
	case <-p.blocked:
		cancel()
	case <-time.After(2 * time.Second):
		t.Fatal("zero timeout prevented request")
	}
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("want canceled: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("cancellation blocked")
	}
}
