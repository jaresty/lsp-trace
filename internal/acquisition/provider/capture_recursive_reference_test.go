package provider

import (
	"encoding/json"
	"strings"
	"testing"

	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/lsp"
)

func TestCaptureRecursiveReferenceOnly(t *testing.T) {
	scope, plan, _ := captureFixture(t)
	plan.DownDepth, plan.UpDepth = 0, 3
	q := &plan.Queries[0]
	q.Position = lsp.Position{Line: 1}
	q.Definition = false
	q.Prepare = false
	q.Incoming = false
	q.Outgoing = false
	second := *q
	no := false
	second.IncludeDeclaration = &no
	plan.Queries = append(plan.Queries, second)
	uri := fileuri.FromPath(scope.Workspace + "/x.go")
	f := &captureFake{caps: `{"referencesProvider":true}`, resultFor: func(method string, params json.RawMessage) string {
		if method != "textDocument/references" {
			return "[]"
		}
		c := recursivePosition(params)
		if c < 4 {
			return "[" + recursiveLocation(uri, c+2) + "]"
		}
		return "[]"
	}}
	inv, state := runCaptureFixture(t, scope, plan, f)
	count := 0
	trueKey, falseKey := "", ""
	for _, a := range state.Attempts {
		if !a.Attempted {
			continue
		}
		if a.Method != "textDocument/references" {
			t.Fatalf("P1 D/R-only dispatch depended on %s", a.Method)
		}
		count++
		if recursivePosition(a.Params) == 0 {
			if strings.Contains(string(a.Params), `"includeDeclaration":true`) {
				trueKey = a.OperationKey
			} else {
				falseKey = a.OperationKey
			}
		}
	}
	if count != 6 || trueKey == "" || falseKey == "" || trueKey == falseKey {
		t.Fatalf("P2 includeDeclaration reuse identity: count=%d true=%s false=%s", count, trueKey, falseKey)
	}
	for i, a := range state.Attempts {
		if a.Attempted {
			state.Attempts[i].Params = []byte(strings.Replace(string(a.Params), `"includeDeclaration":true`, `"includeDeclaration":false`, 1))
			break
		}
	}
	if repairReplay(inv, state) == nil {
		t.Fatal("P2 altered includeDeclaration accepted")
	}
}
