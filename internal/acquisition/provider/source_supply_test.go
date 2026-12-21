package provider

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lsp-trace/internal/lsp"
)

func assertOpenedSource(t *testing.T, p *peer, e Evidence) {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.opened) != len(e.Sources) {
		t.Fatalf("didOpen count=%d sources=%d", len(p.opened), len(e.Sources))
	}
	for i, s := range e.Sources {
		open := p.opened[i]
		if open.URI != s.URI || open.LanguageID != s.LanguageID || open.Version != 1 || open.Text != string(s.Content) {
			t.Fatalf("actual didOpen differs from source: %+v source=%+v", open, s)
		}
	}
}
func TestSourceSupplyDrivesProvider(t *testing.T) {
	p := &peer{sourceText: "package p\n// λ🙂\nfunc First() { Second() }\nfunc Second() {}\n"}
	client, scope := fixture(t, p)
	e, err := Acquire(context.Background(), client, scope)
	if err != nil {
		t.Fatal(err)
	}
	assertOpenedSource(t, p, e)
	if len(e.Discovery.Targets) != 2 || e.Discovery.Targets[0].Name != "First" || e.Discovery.Targets[1].Name != "Second" || e.Discovery.Targets[0].SelectionRange.Start.Line != 2 {
		t.Fatalf("provider ignored opened source: %+v", e.Discovery.Targets)
	}
	if !e.Discovery.Complete || e.Complete() || len(e.Execution.Graph.Edges) == 0 {
		t.Fatal("unchanged source must retain successful discovery and a depth-limited graph, not full closure")
	}
	for _, o := range e.Observations {
		if o.Error != "" {
			t.Fatalf("unchanged source failed: %+v", o)
		}
	}
	if err := e.Validate(); err != nil {
		t.Fatal(err)
	}
}
func TestSourceChangedAfterDiscovery(t *testing.T) {
	p := &peer{afterPrepare: func(uri string, n int) {
		if n != 2 {
			return
		}
		u, err := url.Parse(uri)
		if err != nil {
			t.Error(err)
			return
		}
		if err = os.WriteFile(filepath.FromSlash(u.Path), []byte("package p\nfunc Changed() {}\n"), 0600); err != nil {
			t.Error(err)
		}
	}}
	client, scope := fixture(t, p)
	e, err := Acquire(context.Background(), client, scope)
	if err != nil {
		t.Fatal(err)
	}
	assertOpenedSource(t, p, e)
	if e.Complete() {
		t.Fatal("changed source claimed unchanged completion")
	}
	failed := false
	for _, o := range e.Observations {
		if o.Phase == "execution" && o.Method == "source/prepareDocument" {
			if o.Error != "source changed since discovery" || len(o.Result) != 0 {
				t.Fatalf("changed source not refused: %+v", o)
			}
			failed = true
		}
	}
	if !failed {
		t.Fatal("no changed-source observation")
	}
	if err = e.Validate(); err != nil {
		t.Fatal(err)
	}
}
func TestRawMissingResultAndTransportError(t *testing.T) {
	for _, kind := range []string{"missing", "transport"} {
		t.Run(kind, func(t *testing.T) {
			p := &peer{}
			if kind == "missing" {
				p.missingMethod = "textDocument/references"
			} else {
				p.disconnectMethod = "textDocument/references"
			}
			client, scope := fixture(t, p)
			e, err := Acquire(context.Background(), client, scope)
			if err != nil {
				t.Fatal(err)
			}
			failed := false
			for _, o := range e.Observations {
				if o.Method == "textDocument/references" {
					if o.Error == "" || len(o.Result) != 0 {
						t.Fatalf("missing/error substituted with empty result: %+v", o)
					}
					failed = true
				}
			}
			if !failed || e.Complete() {
				t.Fatal("missing/transport failure hidden")
			}
		})
	}
}
func TestEngineTargetBatchBound(t *testing.T) {
	var text strings.Builder
	text.WriteString("package p\n")
	for i := 0; i < 65; i++ {
		fmt.Fprintf(&text, "func F%02d() {}\n", i)
	}
	p := &peer{sourceText: text.String()}
	client, scope := fixture(t, p)
	e, err := Acquire(context.Background(), client, scope)
	if err != nil || !e.Discovery.Complete || len(e.Discovery.Targets) != 65 || len(e.Execution.Targets) != 65 || len(e.Execution.Operations) == 0 {
		t.Fatalf("executor grouping lost inventory denominator: targets=%d ops=%d complete=%v err=%v", len(e.Discovery.Targets), len(e.Execution.Operations), e.Complete(), err)
	}
	assertOpenedSource(t, p, e)
}

// A direct wrong-position query must not receive a fixture's fallback symbol.
func TestControlledProviderRejectsWrongPosition(t *testing.T) {
	p := &peer{}
	client, scope := fixture(t, p)
	e, err := Acquire(context.Background(), client, scope)
	if err != nil {
		t.Fatal(err)
	}
	got, err := client.PrepareCallHierarchy(context.Background(), lsp.PrepareCallHierarchyParams{TextDocument: lsp.TextDocumentIdentifier{URI: e.Sources[0].URI}, Position: lsp.Position{Line: 99}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("provider ignored request position: %+v", got)
	}
}
