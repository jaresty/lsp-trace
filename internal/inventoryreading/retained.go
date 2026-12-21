package inventoryreading

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	census "lsp-trace/internal/censusacquisition"
	rc "lsp-trace/internal/retainedcontext"
	"reflect"
)

func RetainedSelection(section, member string) error {
	switch section {
	case "root", "manifest", "members", "facets", "partition", "all-relations", "dependencies":
		if member != "-" {
			return ErrInvalid
		}
	case "member", "member-info", "relations":
		if member == "" {
			return ErrInvalid
		}
	default:
		return ErrInvalid
	}
	return nil
}

func VerifyShared(raw []byte, m rc.RetainedWorkspaceRootManifestV3) (rc.RetainedWorkspaceSharedContextV3, error) {
	var s rc.RetainedWorkspaceSharedContextV3
	bad := func() (rc.RetainedWorkspaceSharedContextV3, error) {
		return rc.RetainedWorkspaceSharedContextV3{}, ErrInvalid
	}
	if len(raw) != m.SharedContext.Bytes || fmt.Sprintf("%x", sha256.Sum256(raw)) != m.SharedContext.ID || json.Unmarshal(raw, &s) != nil {
		return bad()
	}
	canonical, err := json.Marshal(s)
	if err != nil || !bytes.Equal(canonical, raw) || s.Version != rc.RetainedWorkspaceSharedVersionV3 || s.SourceVersion != m.SourceVersion || s.SealDigest != m.SealDigest || s.GroupingDigest != m.GroupingDigest || s.GlobalPartition != m.GlobalPartition || s.PolicyStatus != m.PolicyStatus || s.SourceCeiling != m.SourceCeiling || s.Completeness != m.Completeness || s.Absence != m.Absence || s.Authority != m.Authority || s.Accepted != m.Accepted {
		return bad()
	}
	found := false
	seen := map[string]bool{}
	for _, member := range s.Members {
		if member.NodeID == "" || seen[member.NodeID] {
			return bad()
		}
		seen[member.NodeID] = true
		if member.NodeID == m.Root.NodeID {
			if !reflect.DeepEqual(member.Unit, m.RootUnit) {
				return bad()
			}
			found = true
		}
	}
	if !found {
		return bad()
	}
	return s, nil
}

// Body removal is presentation-only and explicitly mapped in Coverage. No empty
// Body is substituted for an omitted body; the key is absent from the view.
func WithoutBody(value any, unitKey string) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	var object map[string]json.RawMessage
	if err = json.Unmarshal(raw, &object); err != nil {
		return "", err
	}
	var unit map[string]json.RawMessage
	if err = json.Unmarshal(object[unitKey], &unit); err != nil {
		return "", err
	}
	delete(unit, "Body")
	object[unitKey], err = json.Marshal(unit)
	if err != nil {
		return "", err
	}
	return JSON(object)
}
func JSON(value any) (string, error) {
	raw, err := json.MarshalIndent(value, "", "  ")
	return string(raw), err
}

func RetainedContent(m rc.RetainedWorkspaceRootManifestV3, s rc.RetainedWorkspaceSharedContextV3, section, member string) (content, path, status, id string, err error) {
	id = member
	if member == "-" {
		id = m.Root.NodeID
	}
	var selected *rc.RetainedWorkspaceMemberContext
	for i := range s.Members {
		if s.Members[i].NodeID == id {
			if selected != nil {
				err = ErrInvalid
				return
			}
			selected = &s.Members[i]
		}
	}
	if selected == nil {
		err = ErrInvalid
		return
	}
	status = selected.Status
	switch section {
	case "root":
		content, path = m.RootUnit.Body, "Evidence.Trace.RootUnit.Body"
	case "manifest":
		content, err = WithoutBody(m, "RootUnit")
		path = "Evidence.Trace (RootUnit.Body omitted; root section)"
	case "member":
		content, path = selected.Unit.Body, "shared-context.Members[NodeID="+id+"].Unit.Body"
	case "member-info":
		content, err = WithoutBody(*selected, "Unit")
		path = "shared-context.Members[NodeID=" + id + "] (Unit.Body omitted; member section)"
	case "members":
		type entry struct{ NodeID, Status, DocumentSymbolExecution, URI, SymbolID string }
		rows := make([]entry, len(s.Members))
		for i, v := range s.Members {
			rows[i] = entry{v.NodeID, v.Status, v.DocumentSymbolExecution, v.Unit.URI, v.Unit.SymbolID}
		}
		content, err = JSON(rows)
		path = "shared-context.Members[*].{NodeID,Status,DocumentSymbolExecution,Unit.URI,Unit.SymbolID}"
	case "relations":
		var rows []census.MixedGroupingDisposition
		if s.Relations != nil {
			rows = make([]census.MixedGroupingDisposition, 0)
		}
		executions := map[string]bool{}
		if id == m.Root.NodeID {
			for _, e := range m.Root.Projection.ExecutionIDs {
				executions[e] = true
			}
		}
		for _, r := range s.Relations {
			if r.From == id || r.To == id || executions[r.Key.ExecutionID] {
				rows = append(rows, r)
			}
		}
		content, err = JSON(rows)
		path = "shared-context.Relations filtered by From/To NodeID or selected-root ExecutionIDs; no inferred absence"
	case "all-relations":
		content, err = JSON(s.Relations)
		path = "shared-context.Relations"
	case "facets":
		content, err = JSON(s.Facets)
		path = "shared-context.Facets (global; preserve ExecutionID and nullable counts)"
	case "partition":
		content, err = JSON(s.Partition)
		path = "shared-context.Partition (numerical candidates, not feature boundaries)"
	default:
		err = ErrInvalid
	}
	return
}
