//go:build darwin

package main

import (
	"context"
	"testing"

	"lsp-trace/internal/lsp"
	"lsp-trace/internal/prepareselector"
)

func TestMixedSelectorCapability(t *testing.T) {
	type selector interface {
		PrepareSelectorDecision(context.Context, lsp.PrepareCallHierarchyParams, func(lsp.CallHierarchyItem) bool) (prepareselector.Decision, error)
	}
	var _ selector = mixedFolderDiscovery{}
}
