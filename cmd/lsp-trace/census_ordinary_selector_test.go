package main

import (
	"context"
	"testing"

	"lsp-trace/internal/lsp"
	"lsp-trace/internal/prepareselector"
)

func TestOrdinaryDiscoveryDoesNotExposeDirectRootSelector(t *testing.T) {
	type selector interface {
		PrepareSelectorDecision(context.Context, lsp.PrepareCallHierarchyParams, func(lsp.CallHierarchyItem) bool) (prepareselector.Decision, error)
	}
	if _, ok := any((*productionDiscoveryClient)(nil)).(selector); ok {
		t.Fatal("ordinary discovery opted into direct-root selection")
	}
}
