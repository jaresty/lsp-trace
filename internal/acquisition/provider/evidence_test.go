package provider

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestAcquireOutsideScope(t *testing.T) {
	p := &peer{outside: true}
	client, scope := fixture(t, p)
	got, err := Acquire(context.Background(), client, scope)
	if err != nil {
		t.Fatal(err)
	}
	outside := false
	for _, o := range got.Observations {
		if strings.Contains(string(o.Params), "excluded.go") {
			if o.Error != "OUTSIDE_SOURCE_SCOPE" {
				t.Fatalf("outside scope dispatched or misclassified: %+v", o)
			}
			outside = true
		}
	}
	if !outside || got.Complete() {
		t.Fatal("outside scope not retained as incomplete")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	// Incoming responses may mention outside endpoints, but no outside document is opened.
	for _, s := range got.Sources {
		if strings.Contains(s.URI, "excluded.go") {
			t.Fatal("outside source supplied")
		}
	}
}
func TestAcquireNullPayload(t *testing.T) {
	p := &peer{nullMethod: "textDocument/references"}
	client, scope := fixture(t, p)
	got, err := Acquire(context.Background(), client, scope)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, o := range got.Observations {
		if o.Method == p.nullMethod {
			found = true
			if string(o.Result) != "null" || o.Error != "" {
				t.Fatalf("lost original null: %+v", o)
			}
		}
	}
	if !found {
		t.Fatal("no reference request")
	}
}
func TestAcquireZeroDepth(t *testing.T) {
	p := &peer{}
	client, scope := fixture(t, p)
	scope.DownDepth, scope.UpDepth = 0, 0
	got, err := Acquire(context.Background(), client, scope)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range got.Observations {
		switch o.Method {
		case "textDocument/definition", "textDocument/references", "callHierarchy/incomingCalls", "callHierarchy/outgoingCalls":
			t.Fatalf("zero depth dispatched %s", o.Method)
		}
	}
	if len(got.Execution.Graph.Edges) != 0 || len(got.Execution.Definitions) != 0 || len(got.Execution.References) != 0 {
		t.Fatal("zero depth fabricated relations")
	}
}

func TestAcquirePreCanceled(t *testing.T) {
	p := &peer{}
	client, scope := fixture(t, p)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got, err := Acquire(ctx, client, scope)
	if !errors.Is(err, context.Canceled) || got.Complete() || len(got.Observations) != 0 {
		t.Fatalf("pre-canceled: %v %+v", err, got)
	}
}
func TestEvidenceReplayMutation(t *testing.T) {
	p := &peer{}
	client, scope := fixture(t, p)
	got, err := Acquire(context.Background(), client, scope)
	if err != nil {
		t.Fatal(err)
	}
	// Use a separate acquisition for each mutation, preserving decoder-only fields.
	for _, kind := range []string{"source", "params", "discovery-params", "graph", "selected", "depth"} {
		t.Run(kind, func(t *testing.T) {
			p := &peer{}
			client, scope := fixture(t, p)
			e, err := Acquire(context.Background(), client, scope)
			if err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "source":
				e.Sources[0].Content[0] = 'X'
			case "params":
				for i := range e.Observations {
					if e.Observations[i].Phase == "execution" {
						e.Observations[i].Params = json.RawMessage(`{}`)
						break
					}
				}
			case "discovery-params":
				e.Observations[0].Params = json.RawMessage(`{}`)
			case "graph":
				e.Execution.Graph.Edges = nil
			case "selected":
				e.Discovery.Targets[0].SymbolIdentity = "invented"
			case "depth":
				e.Scope.DownDepth++
			}
			if e.Validate() == nil {
				t.Fatalf("%s mutation accepted", kind)
			}
		})
	}
	if err = got.Validate(); err != nil {
		t.Fatal(err)
	}
}
