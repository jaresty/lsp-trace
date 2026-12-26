package graphprovenance

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/lsp"
)

// A few dozen one-byte files cross the former file-count ceiling without a
// large source body or a live provider. Acquisition quotas are still a separate
// migration obligation; this guard isolates post-traversal source retention.
func nativePostTraversalFixture(t *testing.T) (acquisition.Result, string) {
	t.Helper()
	workspace := t.TempDir()
	items := make([]lsp.CallHierarchyItem, 65)
	for i := range items {
		path := filepath.Join(workspace, fmt.Sprintf("f%02d.go", i))
		if err := os.WriteFile(path, []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
		span := lsp.Range{End: lsp.Position{Character: 1}}
		items[i] = lsp.CallHierarchyItem{Name: fmt.Sprintf("f%d", i), Kind: 12, URI: fileuri.FromPath(path), Range: span, SelectionRange: span}
	}
	client := acquisition.NewWireClient(func(_ context.Context, w acquisition.WireRequest) (json.RawMessage, error) {
		switch w.Method {
		case "textDocument/prepareCallHierarchy":
			var p lsp.PrepareCallHierarchyParams
			if err := json.Unmarshal(w.Params, &p); err != nil {
				return nil, err
			}
			for _, item := range items {
				if item.URI == p.TextDocument.URI {
					return json.Marshal([]lsp.CallHierarchyItem{item})
				}
			}
			return nil, fmt.Errorf("unexpected target")
		case "callHierarchy/outgoingCalls":
			return json.Marshal([]lsp.CallHierarchyOutgoingCall{{To: items[64], FromRanges: []lsp.Range{{End: lsp.Position{Character: 1}}}}})
		default:
			return json.RawMessage(`[]`), nil
		}
	})
	zero := uint32(0)
	target := func(i int) acquisition.Target {
		return acquisition.Target{ID: fmt.Sprintf("t%d", i), Locator: acquisition.Locator{URI: items[i].URI, Line: &zero, Character: &zero}}
	}
	request := acquisition.Request{Mode: acquisition.Slice, Context: acquisition.AcquisitionContext{ID: "capture", SessionID: "fixture", Generation: 1, PositionEncoding: "utf-16"}, Root: target(0), RootTraversalPolicy: acquisition.CensusFrontiersV1, CompletionPolicy: acquisition.CensusEvidenceV1, Limits: acquisition.Limits{MaxNodes: 100, MaxEvidenceBytes: 1 << 20, MaxResponseBytes: 1 << 20, MaxMessages: 64, MaxPathWork: 100000}}
	request.Root.ID = "root"
	request.Root.DownDepth = 1
	for i := 1; i < 64; i++ {
		request.RequiredTargets = append(request.RequiredTargets, target(i))
	}
	result, err := acquisition.Acquire(t.Context(), client, request)
	if err != nil {
		t.Fatal(err)
	}
	return result, workspace
}

// Five distinct bodies each exceed the former 1 MiB per-file ceiling and
// together exceed the former 4 MiB aggregate ceiling. No provider is launched.
func TestNativePostTraversalFormerByteCaps(t *testing.T) {
	result, workspace := nativePostTraversalFixture(t)
	want := map[string][]byte{}
	for i := 0; i < 5; i++ {
		name := fmt.Sprintf("f%02d.go", i)
		body := bytes.Repeat([]byte{byte('a' + i)}, (1<<20)+1)
		if err := os.WriteFile(filepath.Join(workspace, name), body, 0600); err != nil {
			t.Fatal(err)
		}
		want[name] = body
	}
	captured, err := CaptureNativePostTraversal(t.Context(), result, workspace)
	if err != nil {
		t.Fatal(err)
	}
	if len(captured) != 65 {
		t.Fatalf("source coverage: got %d want 65", len(captured))
	}
	for _, r := range captured {
		body, large := want[r.Path]
		if !large {
			body = []byte("x")
		}
		if r.Status != "READABLE" || !bytes.Equal(r.Content, body) || sha256.Sum256(r.Content) != sha256.Sum256(body) {
			t.Fatalf("quota truncated source %s: status=%s bytes=%d want=%d", r.Path, r.Status, len(r.Content), len(body))
		}
		if r.Classification != PostTraversal || r.AnalyzedVersion != Unverified || r.Supply != nil || r.ID != sealV2(r).ID {
			t.Fatalf("post-traversal custody changed: %s", r.Path)
		}
		delete(want, r.Path)
	}
	if len(want) != 0 {
		t.Fatalf("large sources missing: %d", len(want))
	}
}

func TestNativePostTraversalAllSources(t *testing.T) {
	result, workspace := nativePostTraversalFixture(t)
	captured, err := CaptureNativePostTraversal(t.Context(), result, workspace)
	if err != nil {
		t.Fatal(err)
	}
	if len(captured) != 65 {
		t.Fatalf("source coverage: got %d want 65", len(captured))
	}
	for _, r := range captured {
		if r.Status != "READABLE" || !bytes.Equal(r.Content, []byte("x")) {
			t.Fatalf("incomplete source %s: %s %q", r.URI, r.Status, r.Content)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := CaptureNativePostTraversal(ctx, result, workspace); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
}
