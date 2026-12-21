package inventoryreading

import (
	qt "lsp-trace/internal/adr0011querytarget"
	census "lsp-trace/internal/censusacquisition"
	rc "lsp-trace/internal/retainedcontext"
)

const DependenciesCoverage = "Only retained CALLS rows with From exactly equal to the selected root NodeID are selected, in original order, without deduplication or recursive traversal. Direction describes the observation, not a second filter on the directed From->To relation. Unattributed/unbound-origin rows and broader execution evidence remain in relations/all-relations. Null Relations remains null; an observed empty collection or zero selected rows is NOT evidence of no dependencies. Target availability means a unique retained member identity, not source availability or authenticity; empty Body does not imply absent source. This compact view omits Unit.Body and other member evidence: read member and member-info for claim-critical source and qualifiers. No runtime, feature, completeness, authority or acceptance upgrade. Retained source remains ANALYZED_VERSION_UNVERIFIED."

type DependencyUnit struct {
	URI, SymbolID, PositionEncoding string
	DisplayRange, SelectionRange    qt.Range
	ClaimCeiling                    string
}
type DependencyTarget struct {
	Availability            string
	NodeID                  string
	Status                  string              `json:",omitempty"`
	DocumentSymbolExecution string              `json:",omitempty"`
	Unit                    *DependencyUnit     `json:",omitempty"`
	Operations              map[string][]string `json:",omitempty"`
}
type DependencyRow struct {
	Relation census.MixedGroupingDisposition
	Target   DependencyTarget
}
type DependenciesContent struct {
	RootNodeID   string
	Coverage     string
	Instructions string
	Relations    []DependencyRow
}

// Presentation only: the caller has verified the shared backing and task. Keep
// identity checks here too so pure callers cannot silently select the first of
// several members. No names, URIs, bodies or execution IDs act as join keys.
func RetainedDependencies(m rc.RetainedWorkspaceRootManifestV3, s rc.RetainedWorkspaceSharedContextV3, instructions string, navigate func(string) map[string][]string) (content, path, status, id string, err error) {
	bad := func() (string, string, string, string, error) { return "", "", "", "", ErrInvalid }
	if m.Root.NodeID == "" || navigate == nil {
		return bad()
	}
	members := make(map[string]rc.RetainedWorkspaceMemberContext, len(s.Members))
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
	out := DependenciesContent{RootNodeID: m.Root.NodeID, Coverage: DependenciesCoverage, Instructions: instructions}
	if s.Relations != nil {
		out.Relations = make([]DependencyRow, 0)
	}
	for _, relation := range s.Relations {
		if relation.Kind != "CALLS" || relation.From != m.Root.NodeID {
			continue
		}
		target := DependencyTarget{Availability: "UNAVAILABLE_TARGET_MEMBER", NodeID: relation.To}
		if member, ok := members[relation.To]; relation.To != "" && ok {
			target.Availability = "RETAINED_MEMBER"
			target.Status, target.DocumentSymbolExecution = member.Status, member.DocumentSymbolExecution
			target.Unit = &DependencyUnit{URI: member.Unit.URI, SymbolID: member.Unit.SymbolID, PositionEncoding: member.Unit.PositionEncoding, DisplayRange: member.Unit.DisplayRange, SelectionRange: member.Unit.SelectionRange, ClaimCeiling: member.Unit.ClaimCeiling}
			target.Operations = navigate(member.NodeID)
		}
		out.Relations = append(out.Relations, DependencyRow{Relation: relation, Target: target})
	}
	content, err = JSON(out)
	return content, "shared-context.Relations[Kind=CALLS,From=" + m.Root.NodeID + "] with exact retained target member metadata and read argv", root.Status, m.Root.NodeID, err
}
