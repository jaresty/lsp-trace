package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/lsp"
)

func TestCaptureRecursiveStops(t *testing.T) {
	t.Run("existing-request-budget", func(t *testing.T) {
		scope, plan, _ := captureFixture(t)
		one := 1
		scope.Limits.MaxRequests = &one
		plan.DownDepth = 4
		plan.UpDepth = 0
		q := &plan.Queries[0]
		q.Position = lsp.Position{Line: 1}
		q.References = false
		q.IncludeDeclaration = nil
		q.Prepare = false
		q.Incoming = false
		q.Outgoing = false
		uri := fileuri.FromPath(scope.Workspace + "/x.go")
		f := &captureFake{caps: `{"definitionProvider":true}`, result: map[string]string{"textDocument/definition": "[" + recursiveLocation(uri, 2) + "]"}}
		_, state := runCaptureFixture(t, scope, plan, f)
		attempted, budget := 0, false
		for _, a := range state.Attempts {
			if a.Attempted {
				attempted++
			}
			budget = budget || a.Reason == "request-budget"
		}
		if attempted != 1 || !budget || state.Failure != "" {
			t.Fatalf("P1 existing elected budget not retained: %+v", state)
		}
	})
	t.Run("request-timeout-and-terminal", func(t *testing.T) {
		scope, plan, _ := captureFixture(t)
		scope.Limits.RequestTimeout = 10 * time.Millisecond
		f := &captureFake{caps: `{"definitionProvider":true}`, noResponse: map[string]bool{"textDocument/definition": true}}
		session, e := PrepareCapture(context.Background(), scope, plan, repairPublisher)
		if e != nil {
			t.Fatal(e)
		}
		client := f.client(t)
		init, e := client.InitializeObserved(context.Background(), fileuri.FromPath(scope.Workspace))
		if e != nil {
			t.Fatal(e)
		}
		e = session.Execute(context.Background(), client, init)
		if !errors.Is(e, context.DeadlineExceeded) {
			t.Fatal("P2 request timeout not preserved", e)
		}
		result := session.Finish(e)
		inv, state := result.Bytes()
		_, st, e := ReplayCapture(inv, state)
		if e != nil || st.ContextStop == "" {
			t.Fatal("P2 timeout replay", e)
		}
		again := session.Finish(errors.New("late cleanup mutation"))
		inv2, state2 := again.Bytes()
		if !bytes.Equal(inv, inv2) || !bytes.Equal(state, state2) {
			t.Fatal("P2 terminal evidence changed")
		}
		if e = session.Execute(context.Background(), client, init); e == nil {
			t.Fatal("P2 terminal session restarted")
		}
		// Public Bytes never lends mutable backing storage.
		state[0] = '!'
		_, state3 := result.Bytes()
		var check CaptureState
		if json.Unmarshal(state3, &check) != nil {
			t.Fatal("P2 terminal bytes were aliased")
		}
	})
}
