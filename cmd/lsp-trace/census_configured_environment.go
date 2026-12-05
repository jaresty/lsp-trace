//go:build linux || (darwin && !lsp_trace_retained_go_fixture)

package main

import (
	ai "lsp-trace/internal/applicationinventory"
	"os"
)

func configuredCensusEnvironment(batch ai.InventoryNativeBatchV1, env []string) ([]string, error) {
	if batch.Provider == nil {
		return os.Environ(), nil
	}
	return env, nil
}
