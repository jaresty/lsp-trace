package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"lsp-trace/census"
	ac "lsp-trace/internal/acquisition"
	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/capturegit"
	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/jsonrpc"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceobject"
	inv "lsp-trace/inventory"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Controlled in-process protocol fixture. No executable, installed provider,
// downloads, workspace fallback, or actual semantic reviewer is involved.
func assignmentCLIBatch(t *testing.T, adjust ...func(*provider.Scope)) (inv.Batch, inv.ReferenceDependencies, provider.Record) {
	return assignmentCLISeedBatch(t, []int{0, 2}, adjust...)
}

func assignmentCLISeedBatch(t *testing.T, seeds []int, adjust ...func(*provider.Scope)) (inv.Batch, inv.ReferenceDependencies, provider.Record) {
	t.Helper()
	workspace, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for i := 0; i < 8; i++ {
		lines = append(lines, fmt.Sprintf("func F%d() { F%d() }", i, i^1))
	}
	raw := []byte(strings.Join(lines, "\n") + "\n")
	for name, body := range map[string][]byte{"selected.go": raw, "context.go": []byte("func Context() {}\n")} {
		if err := os.WriteFile(filepath.Join(workspace, name), body, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"commit", "-qm", "capture fixture"}} {
		cmd := exec.Command("git", append([]string{"-c", "core.hooksPath=" + os.DevNull, "-c", "commit.gpgsign=false", "-c", "user.name=Fixture", "-c", "user.email=fixture@invalid", "-C", workspace}, args...)...)
		cmd.Env = capturegit.Environment()
		if out, e := cmd.CombinedOutput(); e != nil {
			t.Fatalf("fixture git: %v %s", e, out)
		}
	}
	uri := fileuri.FromPath(filepath.Join(workspace, "selected.go"))
	item := func(i int) lsp.CallHierarchyItem {
		return lsp.CallHierarchyItem{Name: fmt.Sprintf("F%d", i), Kind: 12, URI: uri, Range: lsp.Range{Start: lsp.Position{Line: uint32(i)}, End: lsp.Position{Line: uint32(i), Character: uint32(len(lines[i]))}}, SelectionRange: lsp.Range{Start: lsp.Position{Line: uint32(i), Character: 5}, End: lsp.Position{Line: uint32(i), Character: 7}}}
	}
	contextItem := lsp.CallHierarchyItem{Name: "Context", Kind: 12, URI: fileuri.FromPath(filepath.Join(workspace, "context.go")), Range: lsp.Range{End: lsp.Position{Character: 17}}, SelectionRange: lsp.Range{Start: lsp.Position{Character: 5}, End: lsp.Position{Character: 12}}}
	left, right := net.Pipe()
	conn := jsonrpc.New(left, left)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer right.Close()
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
			var m struct {
				Method     string
				ID, Params json.RawMessage
			}
			if json.Unmarshal(raw, &m) != nil {
				return
			}
			if m.Method == "exit" {
				return
			}
			if len(m.ID) == 0 {
				continue
			}
			var result any = []any{}
			switch m.Method {
			case "initialize":
				result = map[string]any{"capabilities": map[string]any{"documentSymbolProvider": true, "callHierarchyProvider": true, "definitionProvider": true, "referencesProvider": true}}
			case "shutdown":
				result = nil
			case "textDocument/documentSymbol":
				symbols := []lsp.DocumentSymbol{}
				for i := 0; i < 8; i++ {
					n := item(i)
					symbols = append(symbols, lsp.DocumentSymbol{Name: n.Name, Kind: n.Kind, Range: n.Range, SelectionRange: n.SelectionRange})
				}
				result = symbols
			case "textDocument/prepareCallHierarchy":
				var p lsp.PrepareCallHierarchyParams
				_ = json.Unmarshal(m.Params, &p)
				result = []lsp.CallHierarchyItem{item(int(p.Position.Line))}
			case "callHierarchy/outgoingCalls":
				var p struct{ Item lsp.CallHierarchyItem }
				_ = json.Unmarshal(m.Params, &p)
				i := int(p.Item.Range.Start.Line)
				calls := []lsp.CallHierarchyOutgoingCall{{To: item(i ^ 1), FromRanges: []lsp.Range{item(i).SelectionRange}}}
				if i < 2 {
					calls = append(calls, lsp.CallHierarchyOutgoingCall{To: contextItem, FromRanges: []lsp.Range{item(i).SelectionRange}})
				}
				result = calls
			case "callHierarchy/incomingCalls":
				var p struct{ Item lsp.CallHierarchyItem }
				_ = json.Unmarshal(m.Params, &p)
				i := int(p.Item.Range.Start.Line)
				result = []lsp.CallHierarchyIncomingCall{{From: item(i ^ 1), FromRanges: []lsp.Range{item(i ^ 1).SelectionRange}}}
			}
			response, _ := json.Marshal(struct {
				JSONRPC string          `json:"jsonrpc"`
				ID      json.RawMessage `json:"id"`
				Result  any             `json:"result"`
			}{"2.0", m.ID, result})
			if _, err := fmt.Fprintf(right, "Content-Length: %d\r\n\r\n%s", len(response), response); err != nil {
				return
			}
		}
	}()
	t.Cleanup(func() { left.Close(); right.Close(); <-conn.Done(); <-done })
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client := lsp.NewClient(conn)
	init, err := client.InitializeObserved(ctx, fileuri.FromPath(workspace))
	if err != nil {
		t.Fatal(err)
	}
	scope := provider.Scope{Workspace: workspace, Roots: []string{"selected.go"}, DownDepth: 1, UpDepth: 1, Context: ac.AcquisitionContext{ID: "controlled", SessionID: "controlled", Generation: 1, PositionEncoding: "utf-16"}}
	for _, change := range adjust {
		change(&scope)
	}
	evidence, err := provider.Acquire(ctx, client, scope)
	if err != nil {
		t.Fatal(err)
	}
	// Capture below uses this same controlled connection; shutdown follows owned capture.
	record, err := evidence.Record()
	if err != nil {
		t.Fatal(err)
	}
	root, err := publication.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	objects, err := sourceobject.NewUnbounded(root)
	if err != nil {
		t.Fatal(err)
	}
	deps := inv.ReferenceDependencies{Artifacts: root, Objects: objects}
	plan := &provider.CapturePlan{Version: provider.CapturePlanVersion, DownDepth: 1, UpDepth: 1, ExplorationRoots: []string{"."}}
	// Two actual disconnected communities suffice for CLI lifecycle/concurrency controls.
	for _, i := range seeds {
		plan.Queries = append(plan.Queries, provider.CaptureQuery{Path: "selected.go", Digest: capturegit.Digest(raw), ByteLength: uint64(len(raw)), Encoding: "utf-16", Position: lsp.Position{Line: uint32(i), Character: 5}, Prepare: true, Outgoing: true})
	}
	captured, err := census.CaptureIndependent(ctx, filepath.Join(t.TempDir(), "capture.json"), census.Dependencies{Artifacts: root, Objects: objects}, func(ctx context.Context) (provider.CaptureResult, error) {
		s, e := provider.PrepareCapture(ctx, provider.Scope{Workspace: workspace, Roots: []string{"selected.go"}}, plan, objects.Publish)
		if e != nil {
			return s.Finish(e), e
		}
		e = s.Execute(ctx, client, init)
		return s.Finish(e), e
	})
	if err != nil {
		t.Fatal(err)
	}
	batch, err := inv.BatchFromCensus(ctx, *captured.Evidence, deps)
	if err != nil {
		t.Fatal(err)
	}
	if err = client.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"selected.go", "context.go"} {
		if err = os.Remove(filepath.Join(workspace, name)); err != nil {
			t.Fatal(err)
		}
	} // Keep Git, not workspace source bytes.
	return batch, deps, record
}
