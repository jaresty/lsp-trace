//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/lspwire"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Independent slice fixture: preserve canonical private temporary roots without
// retaining the retired folder-owner test fixture.
func sliceDepthTemp(t *testing.T) string {
	t.Helper()
	p, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, 0700); err != nil {
		t.Fatal(err)
	}
	return p
}

// Only protocol replies. No candidate graph, retained record or traversal is supplied to the slice caller.
func TestSharedDepthStdioPeer(t *testing.T) {
	log := os.Getenv("SHARED_DEPTH_LOG")
	if log == "" {
		t.Skip("peer only")
	}
	f, e := os.OpenFile(log, os.O_APPEND|os.O_WRONLY, 0600)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	root := os.Getenv("SHARED_DEPTH_WS")
	arm := os.Getenv("SHARED_DEPTH_ARM")
	mk := func(n string) lsp.CallHierarchyItem {
		p := func(col uint32) lsp.Position { return lsp.Position{Line: 1, Character: col} }
		return lsp.CallHierarchyItem{Name: n, Kind: 12, URI: (&url.URL{Scheme: "file", Path: filepath.Join(root, n+".go")}).String(), Range: lsp.Range{Start: p(0), End: p(15)}, SelectionRange: lsp.Range{Start: p(5), End: p(6)}}
	}
	r := lspwire.NewReader(os.Stdin, lspwire.DefaultLimits())
	w := lspwire.NewWriter(os.Stdout, lspwire.DefaultLimits())
	for {
		q, e := r.Read()
		if e != nil || q.Method == "exit" {
			os.Exit(0)
		}
		if len(q.ID) == 0 {
			continue
		}
		var p struct {
			TextDocument lsp.TextDocumentIdentifier
			Position     lsp.Position
			Item         lsp.CallHierarchyItem
		}
		if len(q.Params) > 0 && json.Unmarshal(q.Params, &p) != nil {
			os.Exit(2)
		}
		uri := p.TextDocument.URI
		if uri == "" {
			uri = p.Item.URI
		}
		name := strings.TrimSuffix(filepath.Base(uri), ".go")
		var v any
		if q.Method == "initialize" {
			v = map[string]any{"serverInfo": map[string]string{"name": "gopls", "version": "controlled-folder"}, "capabilities": map[string]any{"positionEncoding": "utf-16", "documentSymbolProvider": true, "callHierarchyProvider": true, "definitionProvider": true, "referencesProvider": true}}
		}
		switch q.Method {
		case "textDocument/documentSymbol", "textDocument/prepareCallHierarchy", "textDocument/definition", "textDocument/references", "callHierarchy/incomingCalls", "callHierarchy/outgoingCalls":
			v = []any{}
			if name == "A" || name == "B" || name == "C" || name == "D" {
				x := mk(name)
				switch q.Method {
				case "textDocument/documentSymbol":
					if arm != "unbound" || name != "B" {
						v = []lsp.DocumentSymbol{{Name: name, Kind: x.Kind, Range: x.Range, SelectionRange: x.SelectionRange}}
					}
				case "textDocument/prepareCallHierarchy":
					if p.Position == x.SelectionRange.Start {
						v = []lsp.CallHierarchyItem{x}
						if name == "B" {
							switch arm {
							case "definition-missing", "reference-gap":
								v = []lsp.CallHierarchyItem{}
							case "definition-ambiguous":
								y := x
								y.Name += "2"
								v = []lsp.CallHierarchyItem{x, y}
							}
						}
					}
				case "callHierarchy/incomingCalls":
					if (arm == "reference-siblings" || arm == "reference-malformed-sibling") && (name == "A" || name == "B") {
						from := "C"
						if name == "B" {
							from = "D"
						}
						v = []lsp.CallHierarchyIncomingCall{{From: mk(from), FromRanges: []lsp.Range{x.SelectionRange}}}
					}
				case "callHierarchy/outgoingCalls":
					to := ""
					if arm == "mixed" && name == "A" {
						to = "B"
					}
					if arm == "siblings" && name == "A" {
						to = "C"
					}
					if (arm == "definition-call" || arm == "siblings") && name == "B" {
						to = "D"
					}
					if to != "" {
						v = []lsp.CallHierarchyOutgoingCall{{To: mk(to), FromRanges: []lsp.Range{{Start: lsp.Position{Line: 1, Character: 10}, End: lsp.Position{Line: 1, Character: 11}}}}}
					}
				case "textDocument/definition", "textDocument/references":
					if q.Method == "textDocument/references" && name == "A" {
						switch arm {
						case "reference-malformed", "reference-malformed-sibling":
							v = []any{false}
						case "reference-self":
							v = []any{map[string]any{"uri": x.URI, "range": x.SelectionRange}}
						}
					}
					if p.Position == x.SelectionRange.Start && (name == "A" || name == "B") && ((q.Method == "textDocument/definition" && (arm == "definition" || arm == "mixed" && name == "B" || (arm == "definition-call" || arm == "siblings" || arm == "definition-missing" || arm == "definition-ambiguous") && name == "A")) || (q.Method == "textDocument/references" && (arm == "reference" || arm == "unbound" || (arm == "reference-siblings" || arm == "reference-gap") && name == "A"))) {
						next := mk(string(name[0] + 1))
						hit := map[string]any{"uri": next.URI, "range": next.SelectionRange}
						v = []any{hit}
						if arm == "reference-siblings" {
							v = []any{hit, hit}
						}
					}
				}
			}
		}
		raw, e := json.Marshal(v)
		if e != nil {
			os.Exit(2)
		}
		if json.NewEncoder(f).Encode([]string{"request", string(q.ID), q.Method, name, string(q.Params)}) != nil {
			os.Exit(2)
		}
		if w.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: q.ID, Result: raw}) != nil {
			os.Exit(2)
		}
		if json.NewEncoder(f).Encode([]string{"reply", string(q.ID), q.Method, name, string(raw)}) != nil {
			os.Exit(2)
		}
	}
}

func btoiDepth(b bool) int {
	if b {
		return 1
	}
	return 0
}
func TestSharedDepthActualCallers(t *testing.T) {
	for _, route := range []string{"slice"} {
		for _, arm := range []string{"definition", "reference", "mixed", "unbound", "definition-call", "siblings"} {
			for _, depth := range []int{0, 1, 2} {
				t.Run(fmt.Sprintf("%s/%s/%d", route, arm, depth), func(t *testing.T) {
					home := t.TempDir()
					t.Setenv("HOME", home)
					bin, ws := sliceDepthTemp(t), sliceDepthTemp(t)
					t.Setenv("PATH", bin)
					for _, k := range []string{censusDurableStoreEnv} {
						t.Setenv(k, "")
					}
					exe, e := os.Executable()
					if e != nil {
						t.Fatal(e)
					}
					quote := func(x string) string { return "'" + strings.ReplaceAll(x, "'", "'\\''") + "'" }
					log := filepath.Join(bin, "peer.jsonl")
					server := filepath.Join(bin, "gopls")
					write := func(p, s string, mode os.FileMode) {
						t.Helper()
						if e := os.WriteFile(p, []byte(s), mode); e != nil {
							t.Fatal(e)
						}
					}
					write(log, "", 0600)
					write(server, "#!/bin/sh\nexport SHARED_DEPTH_WS="+quote(ws)+" SHARED_DEPTH_ARM="+quote(arm)+" SHARED_DEPTH_LOG="+quote(log)+"\nexec "+quote(exe)+" -test.run '^TestSharedDepthStdioPeer$'\n", 0700)
					write(filepath.Join(ws, "go.mod"), "module example.test/typed\n\ngo 1.26\n", 0600)
					for _, n := range []string{"A", "B", "C", "D"} {
						body := "     "
						if arm == "siblings" && n == "A" {
							body = " C() "
						}
						if (arm == "siblings" || arm == "definition-call") && n == "B" {
							body = " D() "
						}
						if arm == "mixed" && n == "A" {
							body = " B() "
						}
						write(filepath.Join(ws, n+".go"), "package typed\nfunc "+n+"(){"+body+"}\n", 0600)
					}
					up, down := 0, depth
					if arm == "reference" || arm == "unbound" {
						up, down = depth, 0
					}
					var out, diag bytes.Buffer
					var code int
					uri := (&url.URL{Scheme: "file", Path: filepath.Join(ws, "A.go")}).String()
					manifest := fmt.Sprintf(`{"schema_version":"lsp-trace.seed-manifest.v2","coordinate_convention":"zero-based-session","root":{"id":"root","locator":{"uri":%q,"line":1,"character":5,"language_id":"go"},"down_depth":%d,"up_depth":%d},"required_targets":[],"limits":{}}`, uri, down, up)
					path := filepath.Join(bin, "manifest.json")
					write(path, manifest, 0600)
					code = runAcquisitionVersion("slice", "v3", []string{"--workspace", ws, "--server", server, "--seed-manifest", path, "--language-id", "go"}, &out, &diag)
					raw, e := os.ReadFile(log)
					if e != nil {
						t.Fatal(e)
					}
					var events []string
					counts := map[string]int{}
					for _, b := range bytes.FieldsFunc(raw, func(r rune) bool { return r == '\n' }) {
						var row [5]string
						if json.Unmarshal(b, &row) != nil {
							t.Fatal("bad peer log")
						}
						if row[0] == "request" {
							event := row[2] + ":" + row[3]
							events = append(events, event)
							counts[event]++
						}
					}
					t.Logf("exit=%d actual requests=%v peer=%s", code, events, log)
					if code != 0 {
						t.Fatalf("terminal refusal (no retained result): %s", diag.String())
					}
					var env graphprovenance.EvidenceV3
					if e = json.Unmarshal(out.Bytes(), &env); e != nil {
						t.Fatal(e)
					}
					inner, e := base64.StdEncoding.DecodeString(env.GraphProvenanceV2)
					if e != nil {
						t.Fatal(e)
					}
					var v graphprovenance.EvidenceV2
					if e = json.Unmarshal(inner, &v); e != nil {
						t.Fatal(e)
					}
					g := v.Acquisition
					if g.Policy != "SLICE_MIXED_RELATION_LAYERS_V1" {
						t.Fatalf("public result lacks mixed acquisition policy: %s", g.Policy)
					}
					if depth > 0 {
						switch arm {
						case "definition", "definition-call", "siblings":
							if len(g.Definitions) == 0 {
								t.Fatal("definition predecessor missing from public artifact")
							}
						case "reference", "unbound":
							if len(g.References) == 0 || g.References[0].SourceURI != (&url.URL{Scheme: "file", Path: filepath.Join(ws, "B.go")}).String() || g.References[0].TargetNodeID != g.Targets[0].Resolution.Identity.ID {
								t.Fatalf("missing reverse reference occurrence: %+v", g.References)
							}
							if arm == "unbound" && (g.References[0].BoundSourceNodeID != "" || g.References[0].Gap != "DOCUMENT_SYMBOL_ABSENT") {
								t.Fatalf("false binding for missing declaration: %+v", g.References[0])
							}
						}
					}
					if len(g.Targets) != 1 || g.Request.Root.Locator.URI != (&url.URL{Scheme: "file", Path: filepath.Join(ws, "A.go")}).String() {
						t.Fatal("single A membership unavailable")
					}
					t.Logf("retained nodes=%d edges=%d down=%v up=%v", len(g.Graph.Nodes), len(g.Graph.Edges), g.Targets[0].Outgoing.Expansions, g.Targets[0].Incoming.Expansions)
					method := "textDocument/definition:"
					if arm == "reference" || arm == "unbound" {
						method = "textDocument/references:"
					}
					if arm == "definition-call" || arm == "siblings" {
						names := map[string]string{}
						for _, n := range g.Graph.Nodes {
							names[n.ID] = n.Item.Name
						}
						hasD := false
						for _, e := range g.Graph.Edges {
							if names[e.CallerNodeID] == "B" && names[e.CalleeNodeID] == "D" {
								hasD = true
							}
						}
						if hasD != (depth == 2) {
							t.Errorf("retained B CALLS D=%v depth=%d", hasD, depth)
						}
						if counts["callHierarchy/outgoingCalls:B"] != btoiDepth(depth == 2) || counts["callHierarchy/outgoingCalls:D"] != 0 {
							t.Errorf("path-limit B calls=%d D calls=%d depth=%d", counts["callHierarchy/outgoingCalls:B"], counts["callHierarchy/outgoingCalls:D"], depth)
						}
						if arm == "siblings" && counts["textDocument/definition:C"] != btoiDepth(depth == 2) {
							t.Errorf("CALLS sibling C definition count=%d depth=%d", counts["textDocument/definition:C"], depth)
						}
					}
					wantA := depth > 0
					wantB := depth == 2 && arm != "unbound"
					if (counts[method+"A"] > 0) != wantA {
						t.Errorf("first typed request A got=%d want=%t", counts[method+"A"], wantA)
					}
					if (counts[method+"B"] > 0) != wantB {
						t.Errorf("second typed request B got=%d want=%t", counts[method+"B"], wantB)
					}
				})
			}
		}
	}
}
