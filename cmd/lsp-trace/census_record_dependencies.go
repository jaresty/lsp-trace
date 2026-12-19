//go:build darwin || linux

package main

import (
	qt "lsp-trace/internal/adr0011querytarget"
	ai "lsp-trace/internal/applicationinventory"
	census "lsp-trace/internal/censusacquisition"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
)

const censusDependenciesCoverage = "Only retained CALLS rows with From exactly equal to the selected root NodeID are selected, in original order, without deduplication or recursive traversal. Direction describes the observation, not a second filter on the directed From->To relation. Unattributed/unbound-origin rows and broader execution evidence remain in relations/all-relations. Null Relations remains null; an observed empty collection or zero selected rows is NOT evidence of no dependencies. Target availability means a unique retained member identity, not source availability or authenticity; empty Body does not imply absent source. This compact view omits Unit.Body and other member evidence: read member and member-info for claim-critical source and qualifiers. No runtime, feature, completeness, authority or acceptance upgrade. Retained source remains ANALYZED_VERSION_UNVERIFIED."

const censusDependenciesInstructions = "For implementation navigation, follow each available Target.Operations record_member and record_member_info argv; send Binding itself on stdin, not {Binding:...}, then close stdin. Execute argv as arguments, never interpolated shell text. Follow NextOperation until Next=Total and keep Binding on stdin. Read Assignment.RetainedInstructions, record_root and record_manifest; historical V3 still requires complete shared context. relations and members remain fallback views for broader evidence."

type censusDependencyUnit struct {
	URI, SymbolID, PositionEncoding string
	DisplayRange, SelectionRange    qt.Range
	ClaimCeiling                    string
}
type censusDependencyTarget struct {
	Availability            string
	NodeID                  string
	Status                  string                `json:",omitempty"`
	DocumentSymbolExecution string                `json:",omitempty"`
	Unit                    *censusDependencyUnit `json:",omitempty"`
	Operations              map[string][]string   `json:",omitempty"`
}
type censusDependencyRow struct {
	Relation census.MixedGroupingDisposition
	Target   censusDependencyTarget
}
type censusDependenciesContent struct {
	RootNodeID   string
	Coverage     string
	Instructions string
	Relations    []censusDependencyRow
}

// Presentation only: the caller has verified the shared backing and task. Keep
// identity checks here too so pure callers cannot silently select the first of
// several members. No names, URIs, bodies or execution IDs act as join keys.
func censusViewDependencies(m sc.RetainedWorkspaceRootManifestV3, s sc.RetainedWorkspaceSharedContextV3, binding ai.RecordBinding, task, store, format string) (content, path, status, id string, err error) {
	bad := func() (string, string, string, string, error) { return "", "", "", "", ai.ErrDurableInventory }
	if m.Root.NodeID == "" || binding.RunID == "" || task == "" || store == "" || (format != "text" && format != "json") {
		return bad()
	}
	members := make(map[string]sc.RetainedWorkspaceMemberContext, len(s.Members))
	for _, member := range s.Members {
		if _, exists := members[member.NodeID]; member.NodeID == "" || exists {
			return bad()
		}
		members[member.NodeID] = member
	}
	root, exists := members[m.Root.NodeID]
	if !exists {
		return bad()
	}
	out := censusDependenciesContent{RootNodeID: m.Root.NodeID, Coverage: censusDependenciesCoverage, Instructions: censusDependenciesInstructions}
	if s.Relations != nil {
		out.Relations = make([]censusDependencyRow, 0)
	}
	for _, relation := range s.Relations {
		if relation.Kind != "CALLS" || relation.From != m.Root.NodeID {
			continue
		}
		target := censusDependencyTarget{Availability: "UNAVAILABLE_TARGET_MEMBER", NodeID: relation.To}
		if member, ok := members[relation.To]; relation.To != "" && ok {
			target.Availability = "RETAINED_MEMBER"
			target.Status, target.DocumentSymbolExecution = member.Status, member.DocumentSymbolExecution
			target.Unit = &censusDependencyUnit{URI: member.Unit.URI, SymbolID: member.Unit.SymbolID, PositionEncoding: member.Unit.PositionEncoding, DisplayRange: member.Unit.DisplayRange, SelectionRange: member.Unit.SelectionRange, ClaimCeiling: member.Unit.ClaimCeiling}
			target.Operations = map[string][]string{}
			for name, section := range map[string]string{"record_member": "member", "record_member_info": "member-info"} {
				target.Operations[name] = []string{"lsp-trace", "census", "durable", "record-view", binding.RunID, task, section, member.NodeID, "0", format, "--store", store}
			}
		}
		out.Relations = append(out.Relations, censusDependencyRow{Relation: relation, Target: target})
	}
	content, err = censusViewJSON(out)
	return content, "shared-context.Relations[Kind=CALLS,From=" + m.Root.NodeID + "] with exact retained target member metadata and read argv", root.Status, m.Root.NodeID, err
}
