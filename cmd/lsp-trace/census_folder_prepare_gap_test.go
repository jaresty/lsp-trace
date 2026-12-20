//go:build darwin

package main

import (
	"lsp-trace/internal/censusacquisition"
	df "lsp-trace/internal/discoveryfailure"
	"lsp-trace/sessionruntime"
	"testing"
)

func TestAllFolderPreparesRejected(t *testing.T) {
	ord := 3
	rows := []sessionruntime.FolderCandidate{{Ordinal: ord, Outcome: "QUERIED_NOT_CONFIRMED", Reason: "REQUEST_FAILED"}}
	f := censusacquisition.ProviderFailure{Stage: "PREPARE_CALL_HIERARCHY", Code: "REQUEST_FAILED", SymbolOrdinal: &ord, PrepareCause: df.RPCServer}
	for cat := df.ServerCodeUnknown; cat <= df.ServerCodeOther; cat++ {
		f.ServerCodeCategory = cat
		d := censusacquisition.Discovery{ProviderFailures: []censusacquisition.ProviderFailure{f}}
		want := cat == df.InvalidParams || cat == df.RequestFailed || cat == df.ServerCodeOther
		if (folderPrepareBlock(d, rows) == "") != want {
			t.Errorf("category %v: want admission %v", cat, want)
		}
	}
	f.ServerCodeCategory = df.ServerCodeOther
	other := ord + 1
	for _, change := range []func(*censusacquisition.ProviderFailure){
		func(f *censusacquisition.ProviderFailure) { f.SymbolOrdinal = nil },
		func(f *censusacquisition.ProviderFailure) { f.SymbolOrdinal = &other },
		func(f *censusacquisition.ProviderFailure) { f.PrepareCause = df.SessionCrashed },
	} {
		v := f
		change(&v)
		if folderPrepareBlock(censusacquisition.Discovery{ProviderFailures: []censusacquisition.ProviderFailure{v}}, rows) == "" {
			t.Fatal("unbound or non-server failure admitted", v)
		}
	}
}
