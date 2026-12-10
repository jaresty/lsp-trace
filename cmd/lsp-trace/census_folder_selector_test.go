package main

import (
	"context"
	"testing"

	"lsp-trace/internal/lsp"
	"lsp-trace/internal/prepareselector"
	"lsp-trace/sessionruntime"
)

func TestMixedSelectorCapability(t *testing.T) {
	type selector interface {
		PrepareSelectorDecision(context.Context, lsp.PrepareCallHierarchyParams, func(lsp.CallHierarchyItem) bool) (prepareselector.Decision, error)
	}
	var _ selector = mixedFolderDiscovery{}
	if _, ok := any((*sessionruntime.PrivateDiscoverySession)(nil)).(selector); ok {
		t.Fatal("ordinary discovery opted into direct-root selection")
	}
}
