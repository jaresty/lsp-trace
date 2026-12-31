package structure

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
	"reflect"
	"strconv"
	"strings"
	"testing"

	"lsp-trace/census"
	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/capturegit"
	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/jsonrpc"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/programc"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceobject"
)

const projectionBody = "package p\nfunc a() {}\nfunc b() {}\nfunc c() {}\nfunc extra() {}\n// unresolved\n"
const projectionSupport = "package p\nfunc e() {}\nfunc f() {}\nfunc g() {}\n"

type projectionOptions struct {
	conflict, ambiguous, noUnits, flat, supportOnly, incoming, duplicateRows, hostile, link, noPlan, crossSelected, originConflict bool
	malformedSite, callFault                                                                                                       string
	nested                                                                                                                         bool
}

// Real retained capture, shared Git qualification, in-memory fake provider; never
// feeds invented mixed carriers or a precomputed partition into the service.
func projectionFixture(t *testing.T, options projectionOptions) (census.Dependencies, census.Reference, string, string) {
	t.Helper()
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
	for name, body := range map[string]string{"x.go": projectionBody, "y.go": projectionSupport} {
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
		start, end := 0, 11
		if name == "extra" {
			end = 15
		}
		if options.conflict && call && (name == "a" || name == "c") {
			start = 4
		}
		if conflict {
			end = 10
		}
		if options.nested && call {
			start, end = 5, 5+len(name)
		}
		extra := ""
		if call {
			extra = `,"uri":` + strconv.Quote(u)
		}
		return fmt.Sprintf(`{"name":%q,"kind":12%s,"range":%s,"selectionRange":%s}`, name, extra, rng(line, start, end), rng(line, 5, 5+len(name)))
	}
	aItem, bItem, cItem, eItem := symbol("a", uri, 1, true, false), symbol("b", uri, 2, true, false), symbol("c", uri, 3, true, false), symbol("e", supportURI, 1, true, false)
	fItem, gItem := symbol("f", supportURI, 2, true, false), symbol("g", supportURI, 3, true, false)
	location := func(line int) string { return `{"uri":` + strconv.Quote(uri) + `,"range":` + rng(line, 5, 6) + `}` }
	plan := &provider.CapturePlan{Version: provider.CapturePlanVersion, DownDepth: 1, UpDepth: 1, ExplorationRoots: []string{"."}}
	for _, line := range []int{1, 3, 1, 5} {
		yes := true
		plan.Queries = append(plan.Queries, provider.CaptureQuery{Path: "x.go", Digest: capturegit.Digest([]byte(projectionBody)), ByteLength: uint64(len(projectionBody)), Encoding: "utf-16", Position: lsp.Position{Line: uint32(line), Character: 5}, Prepare: true, Incoming: true, Outgoing: true, Definition: true, References: true, IncludeDeclaration: &yes})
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
				if options.nested {
					result = strings.TrimSuffix(result, "]") + "," + symbol("a", uri, 1, false, false) + "]"
				}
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
						if options.malformedSite != "" {
							row = strings.Replace(row, `{"start":{"line":1,"character":5}}`, options.malformedSite, 1)
						}
						switch options.callFault {
						case "wrapper":
							row = strings.Replace(row, `{"to":`, `{"to":null,"to":`, 1)
						case "endpoint":
							row = strings.Replace(row, `"name":"b"`, `"name":"b","name":"other"`, 1)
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
	m, err := census.CaptureIndependent(context.Background(), manifest, deps, func(ctx context.Context) (provider.CaptureResult, error) {
		roots := []string{"x.go"}
		if options.crossSelected {
			roots = append(roots, "y.go")
		}
		session, e := provider.PrepareCapture(ctx, provider.Scope{Workspace: root, Roots: roots}, plan, deps.Objects.Publish)
		if e != nil {
			return session.Finish(e), e
		}
		client := lsp.NewClient(conn)
		init, ie := client.InitializeObserved(ctx, fileuri.FromPath(root))
		run := session.Execute(ctx, client, init)
		e = errors.Join(ie, run)
		return session.Finish(e), e
	})
	if err != nil {
		t.Fatal(err)
	}
	return deps, *m.Evidence, root, manifest
}

func captureDerived(t *testing.T, d census.Dependencies, ref census.Reference, request CaptureRequest) CaptureResult {
	t.Helper()
	out, err := DeriveCapture(context.Background(), ref, d, request)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
func captureNamed(t *testing.T, out CaptureResult, name string) census.CaptureSymbol {
	t.Helper()
	for _, o := range out.Occurrences {
		if o.Symbol.Name == name && o.Symbol.Subject != "" {
			return o.Symbol
		}
	}
	t.Fatalf("missing qualified %s", name)
	return census.CaptureSymbol{}
}
func TestCaptureProjectionKernel(t *testing.T) {
	d, ref, _, _ := projectionFixture(t, projectionOptions{})
	out := captureDerived(t, d, ref, CaptureRequest{})
	if out.Numerical == nil || out.Disposition != "PROVISIONAL" {
		t.Fatalf("P3 actual positive-unit kernel required: disposition=%s numerical=%v", out.Disposition, out.Numerical)
	}
	a, b, c, e := captureNamed(t, out, "a"), captureNamed(t, out, "b"), captureNamed(t, out, "c"), captureNamed(t, out, "e")
	want := map[[2]string]string{{a.Subject, b.Subject}: "3", {b.Subject, a.Subject}: "1", {c.Subject, e.Subject}: "1"}
	if len(out.Numerical.Pairs) != len(want) {
		t.Fatalf("P3 pairs: %+v", out.Numerical.Pairs)
	}
	for _, p := range out.Numerical.Pairs {
		if want[[2]string{p.From, p.To}] != p.Numerator || p.Denominator != "1" {
			t.Fatalf("P3 directed exact mass: %+v", p)
		}
	}
	var units []programc.RetainedWorkspaceUnit
	for _, u := range out.Units {
		if u.Mass == 1 {
			units = append(units, programc.RetainedWorkspaceUnit{Identity: u.ID, From: u.From, To: u.To})
		}
	}
	actual, _, err := programc.ComputeStructuralCandidate(context.Background(), out.Nodes, units, out.Parameters, nil)
	if err != nil || !reflect.DeepEqual(actual, *out.Numerical) {
		t.Fatalf("P3 actual kernel witness mismatch: %v", err)
	}
	if len(out.Communities) != 2 || len(out.Nodes) != 4 {
		t.Fatalf("P3 disconnected components/extra symbol: communities=%+v nodes=%v", out.Communities, out.Nodes)
	}
	for _, group := range out.Communities {
		members := map[string]bool{}
		for _, id := range group.Members {
			members[id] = true
		}
		if !(members[a.Subject] && members[b.Subject] || members[c.Subject] && members[e.Subject]) {
			t.Fatalf("P3 actual disconnected membership: %+v", group)
		}
		if !group.DescriptionEligible || len(group.Seeds) == 0 || len(group.Members) != 2 {
			t.Fatalf("P2 rooted component: %+v", group)
		}
	}
	positive, excluded, identity, entry := 0, 0, 0, 0
	for _, u := range out.Units {
		if u.Mass == 1 {
			positive++
		}
		if u.Kind == "call-site" && u.Disposition == "EXCLUDED" {
			excluded++
		}
		if u.Disposition == "IDENTITY_ZERO" {
			identity++
		}
		if u.Kind == "call-entry" && u.Mass == 0 {
			entry++
		}
	}
	if positive != 5 || excluded != 1 || identity != 2 || entry != 2 {
		t.Fatalf("P3 original units/reuse/local survival: %d %d %d %d", positive, excluded, identity, entry)
	}
}
