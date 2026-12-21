//go:build darwin || linux

package main

import (
	"context"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/sessionruntime"
	"reflect"
	"testing"
)

type languageSupplySpy struct {
	requests []sessionruntime.DocumentRequest
}

func (*languageSupplySpy) SessionID() string  { return "spy" }
func (*languageSupplySpy) Generation() uint64 { return 1 }
func (s *languageSupplySpy) PrepareDocument(_ context.Context, r sessionruntime.DocumentRequest) sessionruntime.DocumentResult {
	s.requests = append(s.requests, r)
	return sessionruntime.DocumentResult{URI: r.URI, LanguageID: r.LanguageID}
}

func TestSourcePolicySupplierExplicitLanguage(t *testing.T) {
	spy := &languageSupplySpy{}
	supplier := censusRuntimeDocumentSupplier{runtime: spy}
	for _, language := range []string{"typescript", "typescriptreact", "custom.lang"} {
		if e := supplier.Supply(context.Background(), censusacquisition.SourceFile{URI: "file:///fixture", LanguageID: language}); e != nil {
			t.Fatal(e)
		}
	}
	for i, want := range []string{"typescript", "typescriptreact", "custom.lang"} {
		if spy.requests[i].LanguageID != want || !spy.requests[i].CaptureSupply {
			t.Fatal(spy.requests)
		}
	}
}
func TestSourcePolicyProfileDeclarations(t *testing.T) {
	ids := []string{"typescriptreact", "typescript"}
	r, e := resolveProfileEnvironment("ts", serverProfile{LanguageIDs: &ids})
	if e != nil || r.LanguageID != "typescriptreact" || !reflect.DeepEqual(r.LanguageIDs, []string{"typescript", "typescriptreact"}) {
		t.Fatal(r, e)
	}
	ids[0] = "changed"
	if r.LanguageID != "typescriptreact" {
		t.Fatal(r)
	}
}
