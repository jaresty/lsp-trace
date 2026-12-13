package acquisition

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"lsp-trace/internal/lsp"
)

func TestFrozenSymbolFirstFailedRecord(t *testing.T) {
	first := RequestRecord{Method: "textDocument/documentSymbol", Outcome: "FAILED", PrepareDiagnostic: PrepareDiagnostic{Path: PrepareRetained, FailureStage: "exchange", RetainedRefusal: &RetainedRefusal{RetainedSize, 12, 11}}}
	second := RequestRecord{Method: first.Method, Outcome: "FAILED", PrepareDiagnostic: PrepareDiagnostic{Path: PrepareRetained, FailureStage: "exchange", RetainedRefusal: &RetainedRefusal{RetainedWorkReserve, 13, 12}}}
	result := Result{Request: Request{folderGroupWidth: 1, RequiredTargets: []Target{{}}}, Requests: []RequestRecord{first, second}}
	for _, want := range []PrepareDiagnostic{first.PrepareDiagnostic, second.PrepareDiagnostic} {
		check, err := result.FolderDeliveryCheckPrivate()
		got, ok := RejectedFolderExchangePrivate(err)
		if check != "exchange_outcome" || !ok || got.PrepareDiagnostic != want {
			t.Fatalf("first failure: %s %+v %v", check, got, err)
		}
		result.Requests = result.Requests[1:]
	}
}

func TestFrozenSymbolRetainedExchange(t *testing.T) {
	ctx := context.WithValue(context.Background(), callScopeKey{}, callScope{limits: Limits{MaxResponseBytes: 4096}})
	c := NewWireClient(func(context.Context, WireRequest) (json.RawMessage, error) {
		t.Fatal("unexpected exchange")
		return nil, nil
	})
	want := RetainedRefusal{RetainedWorkReserve, 13, 12}
	c.SetPrepareExchangePrivate(func(_ context.Context, q WireRequest) (json.RawMessage, PreparePath, error) {
		*q.RetainedRefusal = want
		return nil, PrepareRetained, errors.New("not for disclosure")
	})
	_, err := c.DocumentSymbols(ctx, lsp.DocumentSymbolParams{})
	var f prepareFailure
	if !errors.As(err, &f) || f.RetainedRefusal == nil || *f.RetainedRefusal != want || f.FailureStage != "exchange" {
		t.Fatalf("missing native operands: %+v", f)
	}
	b, err := json.Marshal(RequestRecord{Outcome: "SUCCESS"})
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(b, &fields); err != nil {
		t.Fatal(err)
	}
	if _, ok := fields["retained_refusal"]; ok {
		t.Fatal("success serialized a refusal")
	}
}

func TestFrozenSymbolPairedResponses(t *testing.T) {
	ctx := context.WithValue(context.Background(), callScopeKey{}, callScope{limits: Limits{MaxResponseBytes: 4096}})
	c := NewWireClient(func(context.Context, WireRequest) (json.RawMessage, error) {
		t.Fatal("unexpected unobserved exchange")
		return nil, nil
	})
	for _, tc := range []struct {
		name, raw  string
		path, want PreparePath
		stage      string
	}{
		{"retained-shape", "{}", PrepareRetained, PrepareRetained, "wire_shape"},
		{"fresh-success", "[]", PrepareFresh, "", ""},
		{"local-exchange", "", "untrusted", PrepareUnknown, "exchange"},
		{"fresh-shape", "{}", PrepareFresh, PrepareFresh, "wire_shape"},
		{"retained-typed", `[{"name":"m","kind":1,"location":{"uri":"file:///m","range":{"start":{"line":0,"character":0},"end":{"line":0,"character":0}}},"private-canary":true}]`, PrepareRetained, PrepareRetained, "typed_decode"},
		{"retained-success", "null", PrepareRetained, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c.SetPrepareExchangePrivate(func(context.Context, WireRequest) (json.RawMessage, PreparePath, error) {
				if tc.raw == "" {
					return nil, tc.path, errors.New("private peer text")
				}
				return json.RawMessage(tc.raw), tc.path, nil
			})
			_, err := c.DocumentSymbols(ctx, lsp.DocumentSymbolParams{})
			if tc.stage == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			var f prepareFailure
			if !errors.As(err, &f) || f.method != "textDocument/documentSymbol" || f.Path != tc.want || f.FailureStage != tc.stage || f.Error() != "frozen document symbol: "+tc.stage {
				t.Fatalf("unexpected failure: %v", err)
			}
			if !(FolderExchangePrivate{Method: f.method, Outcome: "FAILED", PrepareDiagnostic: f.PrepareDiagnostic}).Valid() {
				t.Fatal("diagnostic rejected")
			}
		})
	}
}
