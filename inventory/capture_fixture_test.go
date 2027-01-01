package inventory

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"lsp-trace/census"
	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/capturegit"
	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/jsonrpc"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceobject"
)

const projectionBody = "package p\nfunc a() {}\nfunc b() {}\nfunc c() {}\nfunc extra() {}\n// unresolved\n"
const projectionSupport = "package p\nfunc e() {}\nfunc f() {}\nfunc g() {}\n"

type projectionOptions struct {
	nested, beforeExecution, selectionOnly, emptyRange, largeBody, lifecycle, pairedRoots, conflict, ambiguous, noUnits, flat, supportOnly, incoming, duplicateRows, hostile, link, noPlan, crossSelected, originConflict bool
	terminal                                                                                                                                                                                                              string
}

// Real retained capture, shared Git qualification, in-memory fake provider; never
// feeds invented mixed carriers or a precomputed partition into the service.
func projectionFixture(t *testing.T, options projectionOptions) (census.Dependencies, census.Reference, string, string) {
	t.Helper()
	body := projectionBody
	if options.largeBody {
		body = strings.Replace(body, "func a() {}", "func a() { /*"+strings.Repeat("λ captured bytes ", 1700)+"*/ }", 1)
	}
	artifacts, err := publication.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := artifacts.Close(); err != nil {
			t.Error(err)
		}
	})
	objects, err := sourceobject.NewUnbounded(artifacts)
	if err != nil {
		t.Fatal(err)
	}
	deps := census.Dependencies{Artifacts: artifacts, Objects: objects}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"x.go": body, "y.go": projectionSupport} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-c", "core.hooksPath=" + os.DevNull, "-c", "commit.gpgsign=false", "-c", "user.name=CaptureFixture", "-c", "user.email=capture@invalid", "-C", root}, args...)...)
		cmd.Env = capturegit.Environment()
		if raw, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("fixture git %v: %v %s", args, err, raw)
		}
	}
	git("init", "-q")
	git("add", "-A")
	git("commit", "-qm", "controlled projection fixture")
	uri := fileuri.FromPath(filepath.Join(root, "x.go"))
	supportURI := fileuri.FromPath(filepath.Join(root, "y.go"))
	rng := func(line, start, end int) string {
		return fmt.Sprintf(`{"start":{"line":%d,"character":%d},"end":{"line":%d,"character":%d}}`, line, start, line, end)
	}
	symbol := func(name, u string, line int, call, conflict bool) string {
		end := 11
		if name == "a" && options.largeBody {
			end = len([]rune(strings.Split(body, "\n")[1]))
		}
		if name == "extra" {
			end = 15
		}
		if conflict {
			end = 10
		}
		extra := ""
		if call {
			extra = `,"uri":` + strconv.Quote(u)
		}
		start, selectionEnd := 0, 5+len(name)
		if options.conflict && call && (name == "a" || name == "c") {
			start = 4
		}
		if options.nested && call {
			start, end = 5, selectionEnd
		}
		if name == "a" && options.selectionOnly {
			start, end = 5, 6
			if options.emptyRange {
				end = 5
				selectionEnd = 5
			}
		}
		return fmt.Sprintf(`{"name":%q,"kind":12%s,"range":%s,"selectionRange":%s}`, name, extra, rng(line, start, end), rng(line, 5, selectionEnd))
	}
	aItem, bItem, cItem, eItem := symbol("a", uri, 1, true, false), symbol("b", uri, 2, true, false), symbol("c", uri, 3, true, false), symbol("e", supportURI, 1, true, false)
	fItem, gItem := symbol("f", supportURI, 2, true, false), symbol("g", supportURI, 3, true, false)
	location := func(line int) string { return `{"uri":` + strconv.Quote(uri) + `,"range":` + rng(line, 5, 6) + `}` }
	plan := &provider.CapturePlan{Version: provider.CapturePlanVersion, DownDepth: 1, UpDepth: 1, ExplorationRoots: []string{"."}}
	seedLines := []int{1, 3, 1, 5}
	if options.pairedRoots {
		seedLines = []int{1, 2, 3, 1, 5}
	}
	if options.lifecycle {
		seedLines = []int{1, 2, 3}
	}
	for _, line := range seedLines {
		yes := true
		plan.Queries = append(plan.Queries, provider.CaptureQuery{Path: "x.go", Digest: capturegit.Digest([]byte(body)), ByteLength: uint64(len(body)), Encoding: "utf-16", Position: lsp.Position{Line: uint32(line), Character: 5}, Prepare: true, Incoming: true, Outgoing: true, Definition: true, References: true, IncludeDeclaration: &yes})
	}
	if options.lifecycle {
		for i := range plan.Queries {
			plan.Queries[i].Incoming = false
			plan.Queries[i].Definition = false
			plan.Queries[i].References = false
			plan.Queries[i].IncludeDeclaration = nil
		}
	}
	if options.noPlan {
		plan = nil
	}
	left, right := net.Pipe()
	conn := jsonrpc.New(left, left)
	done := make(chan struct{})
	go func() {
		defer close(done)
		reader := bufio.NewReader(right)
		for {
			n := 0
			for {
				line, err := reader.ReadString('\n')
				if err != nil {
					return
				}
				if line == "\r\n" {
					break
				}
				if strings.HasPrefix(line, "Content-Length: ") {
					n, _ = strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "Content-Length: ")))
				}
			}
			raw := make([]byte, n)
			if _, err := io.ReadFull(reader, raw); err != nil {
				return
			}
			var msg struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
				Params struct {
					Position     lsp.Position `json:"position"`
					TextDocument struct {
						URI string `json:"uri"`
					} `json:"textDocument"`
					Item struct {
						Name string `json:"name"`
					} `json:"item"`
				} `json:"params"`
			}
			if json.Unmarshal(raw, &msg) != nil {
				return
			}
			if len(msg.ID) == 0 {
				continue
			}
			result := "[]"
			switch msg.Method {
			case "initialize":
				result = `{"capabilities":{"documentSymbolProvider":true,"callHierarchyProvider":true,"definitionProvider":true,"referencesProvider":true}}`
			case "textDocument/documentSymbol":
				result = "[" + symbol("a", uri, 1, false, options.conflict) + "," + symbol("b", uri, 2, false, false) + "," + symbol("c", uri, 3, false, options.conflict) + "," + symbol("extra", uri, 4, false, false) + "]"
				if options.crossSelected && msg.Params.TextDocument.URI == supportURI {
					result = "[" + symbol("e", supportURI, 1, false, false) + "," + symbol("f", supportURI, 2, false, false) + "," + symbol("g", supportURI, 3, false, false) + "]"
					if options.originConflict {
						result = strings.Replace(result, `"name":"f"`, `"name":"h"`, 1)
					}
				}
				if options.flat {
					result = `[{"name":"flat","kind":12,"location":{"uri":` + strconv.Quote(uri) + `,"range":` + rng(4, 0, 15) + `}}]`
				}
			case "textDocument/prepareCallHierarchy":
				if msg.Params.Position.Line == 1 {
					result = "[" + aItem + "]"
					if options.ambiguous {
						result = "[" + aItem + "," + strings.Replace(aItem, `"name":"a"`, `"name":"z"`, 1) + "]"
					}
				}
				if msg.Params.Position.Line == 3 {
					result = "[" + cItem + "]"
				}
				if options.pairedRoots && msg.Params.Position.Line == 2 {
					result = "[" + bItem + "]"
				}
				if (options.supportOnly || options.crossSelected) && msg.Params.Position.Line == 5 {
					result = "[" + fItem + "]"
				}
			case "callHierarchy/incomingCalls":
				if options.incoming && msg.Params.Item.Name == "a" {
					result = `[{"from":` + bItem + `,"fromRanges":[` + rng(2, 5, 6) + `]}]`
				}
			case "callHierarchy/outgoingCalls":
				if !options.noUnits {
					if msg.Params.Item.Name == "a" || msg.Params.Item.Name == "z" {
						row := `{"to":` + bItem + `,"fromRanges":[` + rng(1, 5, 6) + `,` + rng(1, 5, 6) + `,{"start":{"line":1,"character":5}}]}`
						if options.hostile {
							row = strings.Replace(row, `"line":1,"character":5}}]`, `"line":1,"line":1,"character":5}}]`, 1)
						}
						result = "[" + row + "]"
						if options.duplicateRows {
							result = "[" + row + "," + row + "]"
						}
					}
					if msg.Params.Item.Name == "c" {
						result = `[{"to":` + eItem + `,"fromRanges":[` + rng(3, 5, 6) + `]}]`
					}
					if (options.supportOnly || options.crossSelected) && msg.Params.Item.Name == "f" {
						result = `[{"to":` + gItem + `,"fromRanges":[` + rng(2, 5, 6) + `]}]`
					}
				}
			case "textDocument/definition", "textDocument/references":
				if msg.Params.Position.Line == 1 && !options.noUnits {
					result = "[" + location(2) + "," + location(1) + "]"
					if options.link && msg.Method == "textDocument/definition" {
						result = `[{"targetUri":` + strconv.Quote(uri) + `,"targetRange":` + rng(2, 0, 11) + `,"targetSelectionRange":` + rng(2, 5, 6) + `}]`
					}
				}
			}
			response := fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":%s}`, msg.ID, result)
			if msg.Method == "callHierarchy/incomingCalls" && !options.incoming {
				response = fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"error":{"code":-32601,"message":"controlled unavailable channel"}}`, msg.ID)
			}
			if _, err := fmt.Fprintf(right, "Content-Length: %d\r\n\r\n%s", len(response), response); err != nil {
				return
			}
		}
	}()
	defer func() { _ = left.Close(); _ = right.Close(); <-conn.Done(); <-done }()
	manifest := filepath.Join(t.TempDir(), "capture.json")
	captureContext, cancelCapture := context.WithCancel(context.Background())
	defer cancelCapture()
	cleanupFailure := errors.New("controlled transport cleanup failed")
	m, err := census.CaptureIndependent(captureContext, manifest, deps, func(ctx context.Context) (provider.CaptureResult, error) {
		roots := []string{"x.go"}
		if options.crossSelected {
			roots = append(roots, "y.go")
		}
		// The completed provider acquisition owns its final Git check. Cancel
		// the outer capture separately so diagnostic source bindings remain real.
		providerContext := ctx
		if options.terminal == "canceled" {
			providerContext = context.WithoutCancel(ctx)
		}
		session, e := provider.PrepareCapture(providerContext, provider.Scope{Workspace: root, Roots: roots}, plan, deps.Objects.Publish)
		if e != nil {
			return session.Finish(e), e
		}
		if options.beforeExecution {
			e := errors.New("controlled failure before initialization")
			return session.Finish(e), e
		}
		client := lsp.NewClient(conn)
		init, ie := client.InitializeObserved(ctx, fileuri.FromPath(root))
		run := session.Execute(ctx, client, init)
		e = errors.Join(ie, run)
		if options.terminal != "" {
			if e != nil {
				t.Fatal("provider failed before terminal injection", e)
			}
			if options.terminal != "failed" && options.terminal != "canceled" {
				t.Fatal("unknown terminal fixture", options.terminal)
			}
			e = errors.Join(e, cleanupFailure)
			if options.terminal == "canceled" {
				cancelCapture()
				e = errors.Join(e, captureContext.Err())
			}
		}
		return session.Finish(e), e
	})
	if options.terminal != "" {
		if !errors.Is(err, cleanupFailure) || m.Status != options.terminal || m.Evidence == nil {
			t.Fatal("terminal injection lost", m, err)
		}
		if options.terminal == "canceled" && !errors.Is(err, context.Canceled) {
			t.Fatal("capture cancellation lost", err)
		}
		inspected, inspectErr := census.InspectCapture(context.Background(), manifest, deps)
		if inspectErr != nil || inspected.Manifest.Status != options.terminal || inspected.Manifest.Evidence == nil || *inspected.Manifest.Evidence != *m.Evidence {
			t.Fatal("fresh terminal inspection", inspected, inspectErr)
		}
	} else if options.beforeExecution {
		if err == nil || m.Status != "failed" || m.Evidence == nil {
			t.Fatal("failed capture control", m, err)
		}
	} else if err != nil {
		t.Fatal(err)
	}
	return deps, *m.Evidence, root, manifest
}
