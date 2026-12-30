package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/lsp"
)

// This fixture has positional D/R edges followed by call edges. A call-only
// hop counter, opposite-direction continuation, or mandatory symbols breaks it.
func TestCaptureRecursiveMixedHops(t *testing.T) {
	for depth := 0; depth <= 2; depth++ {
		t.Run(fmt.Sprint(depth), func(t *testing.T) {
			scope, base, _ := captureFixture(t)
			q := base.Queries[0]
			q.Position = lsp.Position{Line: 1, Character: 0}
			wire, _ := json.Marshal(map[string]any{"version": "lsp-trace.capture-queries.v2", "downDepth": depth, "upDepth": depth, "queries": []CaptureQuery{q}})
			plan, err := DecodeCapturePlan(wire)
			if err != nil {
				t.Fatalf("mixed-depth contract admission: %v", err)
			}
			session, err := PrepareCapture(context.Background(), scope, plan, repairPublisher)
			if err != nil {
				t.Fatal(err)
			}
			uri := fileuri.FromPath(scope.Workspace + "/x.go")
			loc := func(c int) string {
				return fmt.Sprintf(`{"uri":%q,"range":{"start":{"line":1,"character":%d},"end":{"line":1,"character":%d}}}`, uri, c, c+1)
			}
			item := func(c int) string {
				return fmt.Sprintf(`{"name":"n","kind":12,"uri":%q,"range":{"start":{"line":1,"character":0},"end":{"line":1,"character":11}},"selectionRange":{"start":{"line":1,"character":%d},"end":{"line":1,"character":%d}},"data":{"position":%d}}`, uri, c, c+1, c)
			}
			init := lsp.InitializationObservation{Result: []byte(`{"capabilities":{"definitionProvider":true,"referencesProvider":true,"callHierarchyProvider":true}}`)}
			state := CaptureState{Initialization: init, Encoding: "utf-16", OpenErrors: []string{""}}
			var calls []string
			next := func(a CaptureAttempt) (CaptureAttempt, error) {
				a.Attempted = a.Reason == ""
				if !a.Attempted {
					a.Outcome = "unqueried"
					return a, nil
				}
				var p struct {
					Position lsp.Position `json:"position"`
					Item     struct {
						SelectionRange struct {
							Start lsp.Position `json:"start"`
						} `json:"selectionRange"`
					} `json:"item"`
				}
				_ = json.Unmarshal(a.Params, &p)
				c := int(p.Position.Character)
				if a.Method == "callHierarchy/incomingCalls" || a.Method == "callHierarchy/outgoingCalls" {
					c = int(p.Item.SelectionRange.Start.Character)
				}
				calls = append(calls, fmt.Sprintf("%s:%d", a.Method, c))
				result := "[]"
				switch a.Method {
				case "textDocument/definition":
					if c == 0 {
						result = "[" + loc(2) + "]"
					}
				case "textDocument/references":
					if c == 0 {
						result = "[" + loc(4) + "]"
					}
				case "textDocument/prepareCallHierarchy":
					result = "[" + item(c) + "]"
				case "callHierarchy/outgoingCalls":
					if c == 2 {
						result = `[{"to":` + item(6) + `,"fromRanges":[]}]`
					}
				case "callHierarchy/incomingCalls":
					if c == 4 {
						result = `[{"from":` + item(8) + `,"fromRanges":[]}]`
					}
				}
				a.Result = []byte(result)
				a.Outcome = captureOutcome(a)
				session.state.Attempts = append(session.state.Attempts, a)
				return a, nil
			}
			err = captureRecursiveWalk(session.invocation, &state, next, session.captureResolve(context.Background(), nil))
			if err != nil {
				t.Fatal(err)
			}
			have := map[string]bool{}
			for _, c := range calls {
				have[c] = true
			}
			for _, c := range []string{"textDocument/definition:0", "textDocument/references:0"} {
				if have[c] != (depth > 0) {
					t.Errorf("mixed-hop seed %s depth=%d calls=%v", c, depth, calls)
				}
			}
			for _, c := range []string{"textDocument/definition:2", "callHierarchy/outgoingCalls:2", "textDocument/references:4", "callHierarchy/incomingCalls:4"} {
				if have[c] != (depth > 1) {
					t.Errorf("mixed-hop first anchor %s depth=%d calls=%v", c, depth, calls)
				}
			}
			for _, c := range []string{"textDocument/references:2", "callHierarchy/incomingCalls:2", "textDocument/definition:4", "callHierarchy/outgoingCalls:4", "callHierarchy/outgoingCalls:6", "callHierarchy/incomingCalls:8"} {
				if have[c] {
					t.Errorf("opposite-direction or beyond-depth dispatch %s", c)
				}
			}
		})
	}
}
