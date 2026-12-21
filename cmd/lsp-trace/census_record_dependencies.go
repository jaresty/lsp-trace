//go:build darwin || linux

package main

import (
	ai "lsp-trace/internal/applicationinventory"
	reading "lsp-trace/internal/inventoryreading"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
)

const censusDependenciesCoverage = reading.DependenciesCoverage

const censusDependenciesInstructions = "For implementation navigation, follow each available Target.Operations record_member and record_member_info argv; send Binding itself on stdin, not {Binding:...}, then close stdin. Execute argv as arguments, never interpolated shell text. Follow NextOperation until Next=Total and keep Binding on stdin. Read Assignment.RetainedInstructions, record_root and record_manifest; historical V3 still requires complete shared context. relations and members remain fallback views for broader evidence."

type censusDependencyUnit = reading.DependencyUnit
type censusDependencyTarget = reading.DependencyTarget
type censusDependencyRow = reading.DependencyRow
type censusDependenciesContent = reading.DependenciesContent

func censusViewDependencies(m sc.RetainedWorkspaceRootManifestV3, s sc.RetainedWorkspaceSharedContextV3, binding ai.RecordBinding, task, store, format string) (string, string, string, string, error) {
	if binding.RunID == "" || task == "" || store == "" || (format != "text" && format != "json") {
		return "", "", "", "", ai.ErrDurableInventory
	}
	content, path, status, id, err := reading.RetainedDependencies(m, s, censusDependenciesInstructions, func(id string) map[string][]string {
		out := map[string][]string{}
		for name, section := range map[string]string{"record_member": "member", "record_member_info": "member-info"} {
			out[name] = []string{"lsp-trace", "census", "durable", "record-view", binding.RunID, task, section, id, "0", format, "--store", store}
		}
		return out
	})
	if err == reading.ErrInvalid {
		err = ai.ErrDurableInventory
	}
	return content, path, status, id, err
}
