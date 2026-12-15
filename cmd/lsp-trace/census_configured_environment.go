//go:build linux || (darwin && !lsp_trace_retained_go_fixture)

package main

import (
	ai "lsp-trace/internal/applicationinventory"
)

func configuredCensusEnvironment(batch ai.InventoryNativeBatchV1, env []string) ([]string, error) {
	if batch.Provider == nil {
		return nil, errCensusProviderRequired
	}
	r := batch.Provider
	p, err := resolveProfileEnvironment(r.Name, serverProfile{Environment: &r.Environment})
	if err != nil {
		return nil, err
	}
	isolated := make([]string, 0, len(p.Environment))
	for _, entry := range p.Environment {
		if len(entry) > 8192 {
			return nil, ordinaryProfileErrorV1()
		}
		isolated = append(isolated, entry)
	}
	return isolated, nil
}
