package provider

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/lsp"
)

func recursiveLocation(uri string, c int) string {
	return fmt.Sprintf(`{"uri":%q,"range":{"start":{"line":1,"character":%d},"end":{"line":1,"character":%d}}}`, uri, c, c+1)
}
func recursiveItem(uri string, c int) string {
	return fmt.Sprintf(`{"name":"N","kind":12,"uri":%q,"range":{"start":{"line":1,"character":0},"end":{"line":1,"character":11}},"selectionRange":{"start":{"line":1,"character":%d},"end":{"line":1,"character":%d}},"data":{"opaque":[%d,{"keep":true}]}}`, uri, c, c+1, c)
}
func recursivePosition(raw json.RawMessage) int {
	var p struct {
		Position lsp.Position `json:"position"`
		Item     struct {
			SelectionRange struct {
				Start lsp.Position `json:"start"`
			} `json:"selectionRange"`
		} `json:"item"`
	}
	_ = json.Unmarshal(raw, &p)
	if p.Item.SelectionRange.Start.Line != 0 {
		return int(p.Item.SelectionRange.Start.Character)
	}
	return int(p.Position.Character)
}

func TestCaptureRecursiveReuseReplay(t *testing.T) {
	scope, plan, _ := captureFixture(t)
	plan.DownDepth = 6
	plan.UpDepth = 0
	q := &plan.Queries[0]
	q.Position = lsp.Position{Line: 1}
	q.References = false
	q.IncludeDeclaration = nil
	q.Prepare = false
	q.Incoming = false
	q.Outgoing = false
	plan.Queries = append(plan.Queries, *q)
	uri := fileuri.FromPath(filepath.Join(scope.Workspace, "x.go"))
	f := &captureFake{caps: `{"definitionProvider":true}`, resultFor: func(method string, params json.RawMessage) string {
		if method != "textDocument/definition" {
			return "[]"
		}
		switch recursivePosition(params) {
		case 0:
			return "[" + recursiveLocation(uri, 2) + "," + recursiveLocation(uri, 4) + "," + recursiveLocation(uri, 0) + "]"
		case 2, 4:
			return "[" + recursiveLocation(uri, 6) + "," + recursiveLocation(uri, 6) + "]"
		case 6:
			return "[" + recursiveLocation(uri, 0) + "]"
		}
		return "[]"
	}}
	inv, state := runCaptureFixture(t, scope, plan, f)
	n := 0
	for _, a := range state.Attempts {
		if a.Attempted && a.Method == "textDocument/definition" {
			n++
		}
	}
	if n != 4 {
		t.Fatalf("P1 exact operation reuse: definition dispatches=%d want=4", n)
	}
	seeds := map[int]bool{}
	visited, reused := 0, 0
	for _, u := range state.Traversals {
		seeds[u.Seed] = true
		if u.Reason == "visited" {
			visited++
			if u.ReuseOf < 0 || len(u.Operations) == 0 {
				t.Fatal("P1 convergence lost operation results")
			}
		}
		for _, r := range u.Reused {
			if r {
				reused++
			}
		}
	}
	if len(seeds) != 2 || visited < 4 || reused < 4 {
		t.Fatalf("P1 cycle/multiseed uses missing: %+v", state.Traversals)
	}
	for name, mutate := range map[string]func(*CaptureInvocation, *CaptureState){
		"method":    func(_ *CaptureInvocation, s *CaptureState) { s.Attempts[1].Method = "textDocument/references" },
		"params":    func(_ *CaptureInvocation, s *CaptureState) { s.Attempts[1].Params = []byte(`{}`) },
		"key":       func(_ *CaptureInvocation, s *CaptureState) { s.Attempts[1].OperationKey = "different" },
		"use-depth": func(_ *CaptureInvocation, s *CaptureState) { s.Traversals[0].Depth++ },
		"origin": func(_ *CaptureInvocation, s *CaptureState) {
			for i := range s.Traversals {
				if s.Traversals[i].Origin != nil {
					s.Traversals[i].Origin.Item++
					return
				}
			}
		},
		"surplus":  func(_ *CaptureInvocation, s *CaptureState) { s.Attempts = append(s.Attempts, s.Attempts[1]) },
		"revision": func(i *CaptureInvocation, _ *CaptureState) { i.GitBefore.Repository.Commit = strings.Repeat("0", 40) },
		"length":   func(i *CaptureInvocation, _ *CaptureState) { i.Sources[0].Object.ByteLength++ },
	} {
		t.Run(name, func(t *testing.T) {
			var i CaptureInvocation
			var s CaptureState
			b, _ := json.Marshal(inv)
			_ = json.Unmarshal(b, &i)
			b, _ = json.Marshal(state)
			_ = json.Unmarshal(b, &s)
			mutate(&i, &s)
			if repairReplay(i, s) == nil {
				t.Fatal("P2 changed recursive evidence accepted")
			}
		})
	}
}

func TestCaptureRecursiveCallOrigin(t *testing.T) {
	t.Run("opaque-distinct", func(t *testing.T) {
		scope, plan, _ := captureFixture(t)
		plan.DownDepth, plan.UpDepth = 2, 0
		q := &plan.Queries[0]
		q.Position = lsp.Position{Line: 1}
		q.Definition = false
		q.References = false
		q.IncludeDeclaration = nil
		q.Incoming = false
		uri := fileuri.FromPath(scope.Workspace + "/x.go")
		f := &captureFake{caps: `{"callHierarchyProvider":true}`, resultFor: func(method string, params json.RawMessage) string {
			if method == "textDocument/prepareCallHierarchy" {
				return "[" + recursiveItem(uri, 0) + "]"
			}
			if method == "callHierarchy/outgoingCalls" && recursivePosition(params) == 0 {
				item := recursiveItem(uri, 2)
				other := strings.Replace(item, `"keep":true`, `"keep":false`, 1)
				spaced := strings.Replace(item, `"opaque":[`, `"opaque": [ `, 1)
				return `[{"to":` + item + `,"fromRanges":[]},{"to":` + other + `,"fromRanges":[]},{"to":` + spaced + `,"fromRanges":[]}]`
			}
			return "[]"
		}}
		_, state := runCaptureFixture(t, scope, plan, f)
		count := 0
		for _, a := range state.Attempts {
			if a.Attempted && a.Method == "callHierarchy/outgoingCalls" {
				count++
			}
		}
		if count != 4 {
			t.Fatalf("P2 exact opaque item identity: calls=%d want=4", count)
		}
	})
	t.Run("exact-key-anchor", func(t *testing.T) {
		raw := strings.Replace(recursiveItem("file:///x.go", 2), `"selectionRange":{"start":`, `"selectionRange":{"Start":{"line":99,"character":99},"start":`, 1)
		_, pos, err := captureItemAnchor([]byte(raw))
		if err != nil || pos.Line != 1 || pos.Character != 2 {
			t.Fatal("P2 exact lowercase anchor lost", pos, err)
		}
		duplicate := strings.Replace(raw, `"name":"N"`, `"name":"N","name":"Other"`, 1)
		if _, _, err := captureItemAnchor([]byte(duplicate)); err == nil {
			t.Fatal("P2 duplicate anchor authority accepted")
		}
		for _, field := range []string{"name", "kind", "uri", "range", "selectionRange", "location", "children", "from"} {
			result := []byte(`[{"to":` + recursiveItem("file:///x.go", 2) + `,"fromRanges":[],"` + field + `":null}]`)
			reached := captureReachedResults(CaptureAttempt{ID: "observed", Method: "callHierarchy/outgoingCalls", Outcome: "nonempty", Result: result}, 1, 0)
			if len(reached) != 1 || reached[0].refusal != "ambiguous-call-wrapper" {
				t.Fatalf("P2 hybrid wrapper expanded: %s", field)
			}
		}
	})
	t.Run("outgoing", func(t *testing.T) { recursiveCallOrigin(t, false) })
	t.Run("incoming", func(t *testing.T) { recursiveCallOrigin(t, true) })
}
func recursiveCallOrigin(t *testing.T, incoming bool) {
	scope, plan, _ := captureFixture(t)
	plan.DownDepth = 3
	plan.UpDepth = 0
	q := &plan.Queries[0]
	q.Position = lsp.Position{Line: 1}
	q.References = false
	q.IncludeDeclaration = nil
	q.Incoming = false
	method, component, opposite := "callHierarchy/outgoingCalls", "to", "from"
	if incoming {
		plan.DownDepth, plan.UpDepth = 0, 3
		q.Incoming, q.Outgoing = true, false
		q.Definition = false
		q.References = true
		yes := true
		q.IncludeDeclaration = &yes
		method, component, opposite = "callHierarchy/incomingCalls", "from", "to"
	}
	uri := fileuri.FromPath(filepath.Join(scope.Workspace, "x.go"))
	f := &captureFake{caps: `{"callHierarchyProvider":true,"definitionProvider":true,"referencesProvider":true}`, resultFor: func(requestMethod string, params json.RawMessage) string {
		c := recursivePosition(params)
		if requestMethod == "textDocument/prepareCallHierarchy" {
			return "[" + recursiveItem(uri, c) + "]"
		}
		if requestMethod == method && c < 4 {
			return `[{"` + component + `":` + recursiveItem(uri, c+2) + `,"fromRanges":[{"start":{"line":1,"character":0},"end":{"line":1,"character":1}}]}]`
		}
		return "[]"
	}}
	inv, state := runCaptureFixture(t, scope, plan, f)
	prepares, calls := 0, 0
	for _, a := range state.Attempts {
		if !a.Attempted {
			continue
		}
		if a.Method == "textDocument/prepareCallHierarchy" {
			prepares++
		}
		if a.Method == method {
			calls++
			c := recursivePosition(a.Params)
			if c > 0 {
				if a.Component != component || string(a.Params) != `{"item":`+recursiveItem(uri, c)+`}` {
					t.Fatalf("P2 exact recursive item origin lost: %+v", a)
				}
			}
		}
	}
	if prepares != 1 || calls != 3 {
		t.Fatalf("P1 calls=%d prepares=%d", calls, prepares)
	}
	for i, a := range state.Attempts {
		if a.Component == component {
			state.Attempts[i].Params = []byte(strings.Replace(string(a.Params), `"keep":true`, `"keep":false`, 1))
			if repairReplay(inv, state) == nil {
				t.Fatal("P2 changed opaque item data accepted")
			}
			state.Attempts[i].Params = a.Params
			state.Attempts[i].Component = opposite
			break
		}
	}
	if repairReplay(inv, state) == nil {
		t.Fatal("P2 forged call origin accepted")
	}
}

func TestCaptureRecursiveSupport(t *testing.T) {
	t.Run("invalid-source-range", func(t *testing.T) {
		scope, plan, _ := captureFixture(t)
		plan.DownDepth, plan.UpDepth = 2, 0
		q := &plan.Queries[0]
		q.Position = lsp.Position{Line: 1}
		q.References = false
		q.IncludeDeclaration = nil
		q.Prepare = false
		q.Incoming = false
		q.Outgoing = false
		uri := fileuri.FromPath(scope.Workspace + "/x.go")
		result := fmt.Sprintf(`[{"uri":%q,"range":{"start":{"line":1,"character":2},"end":{"line":99,"character":0}}}]`, uri)
		_, state := runCaptureFixture(t, scope, plan, &captureFake{caps: `{"definitionProvider":true}`, result: map[string]string{"textDocument/definition": result}})
		count, refused := 0, false
		for _, a := range state.Attempts {
			if a.Attempted && a.Method == "textDocument/definition" {
				count++
			}
		}
		for _, u := range state.Traversals {
			refused = refused || u.Reason == "invalid-source-range"
		}
		if count != 1 || !refused {
			t.Fatalf("P2 invalid source range expanded: queries=%d refused=%v", count, refused)
		}
	})
	for _, mode := range []string{"explicit", "selected-only", "excluded"} {
		t.Run(mode, func(t *testing.T) {
			scope, plan, body := captureFixture(t)
			scope.Roots = []string{"x.go"}
			plan.DownDepth = 2
			plan.UpDepth = 0
			q := &plan.Queries[0]
			q.Position = lsp.Position{Line: 1}
			q.References = false
			q.IncludeDeclaration = nil
			q.Prepare = false
			q.Incoming = false
			q.Outgoing = false
			if e := os.WriteFile(filepath.Join(scope.Workspace, "y.go"), body, 0600); e != nil {
				t.Fatal(e)
			}
			captureCommitFixture(t, scope.Workspace)
			if mode != "selected-only" {
				plan.ExplorationRoots = []string{"."}
			}
			if mode == "excluded" {
				scope.Filters.Excludes = []string{"y.go"}
			}
			target := fileuri.FromPath(filepath.Join(scope.Workspace, "y.go"))
			f := &captureFake{caps: `{"definitionProvider":true}`, resultFor: func(method string, params json.RawMessage) string {
				if method == "textDocument/definition" && strings.Contains(string(params), "x.go") {
					return "[" + recursiveLocation(target, 2) + "]"
				}
				return "[]"
			}}
			inv, state := runCaptureFixture(t, scope, plan, f)
			if len(inv.Sources) != 1 {
				t.Fatal("P3 support promoted to selection")
			}
			want := 0
			if mode == "explicit" {
				want = 1
			}
			if len(state.SupportSources) != want {
				t.Fatalf("P3 support admission mode=%s: %+v", mode, state.SupportSources)
			}
			if want == 1 {
				support := state.SupportSources[0]
				if support.Source.Git == nil || support.Origin == nil || !support.OpenAttempted {
					t.Fatal("P2 support custody missing")
				}
				state.SupportSources[0].Source.Git.ByteLength++
				state.SupportSources[0].Source.Object.ByteLength++
				if repairReplay(inv, state) == nil {
					t.Fatal("P2 support digest/length operation mismatch accepted")
				}
			}
		})
	}
}
