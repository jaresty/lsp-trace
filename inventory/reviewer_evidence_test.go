package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"

	dr "lsp-trace/internal/describerequest"
	reading "lsp-trace/internal/inventoryreading"
	rc "lsp-trace/internal/retainedcontext"
)

// reviewSelectedOriginals runs IN the independent process. It reconstructs
// source-bearing structs from delivered parts and compares with trusted original
// acquisition input, not a second rendering of the potentially incorrect packet.
func exactMetadataWithoutBody(raw []byte, original any, unitField string) bool {
	encoded, err := json.Marshal(original)
	if err != nil {
		return false
	}
	var expected, actual map[string]any
	if json.Unmarshal(encoded, &expected) != nil || json.Unmarshal(raw, &actual) != nil {
		return false
	}
	unit, ok := expected[unitField].(map[string]any)
	if !ok {
		return false
	}
	delete(unit, "Body")
	return reflect.DeepEqual(actual, expected)
}

func reviewSelectedOriginals(p Packet, e Evidence) bool {
	m, shared, _, err := retainedInput(e)
	if err != nil || p.Evidence != e.Ref || p.Task.Evidence != e.Ref || p.RequestID != e.Request.RecordID || p.InputSHA256 != e.Request.Envelope.InputSHA256 || p.Root != m.Root.NodeID {
		return false
	}
	var ids []string
	for _, member := range shared.Members {
		ids = append(ids, member.NodeID)
	}
	if !reflect.DeepEqual(ids, p.Members) {
		return false
	}
	sections := packetSections(p)
	offsets := map[string]int{}
	for _, part := range p.Parts {
		key := part.Section + ":" + part.MemberID
		if part.Offset != offsets[key] || part.Total != len(sections[key]) || part.SHA256 != digest(sections[key]) {
			return false
		}
		offsets[key] += len(part.Content)
	}
	root, ok := sections["root:"+m.Root.NodeID]
	if !ok || !bytes.Equal(root, []byte(e.Unit.Body)) {
		return false
	}
	var manifest rc.RetainedWorkspaceRootManifestV3
	if json.Unmarshal(sections["manifest:"+m.Root.NodeID], &manifest) != nil {
		return false
	}
	manifest.RootUnit.Body = string(root)
	if !reflect.DeepEqual(manifest, m) || !exactMetadataWithoutBody(sections["manifest:"+m.Root.NodeID], m, "RootUnit") {
		return false
	}
	// This controlled claim explicitly requires helper body AND all metadata.
	// Absence is not a successful empty read.
	var helper rc.RetainedWorkspaceMemberContext
	for _, member := range shared.Members {
		if member.NodeID == "helper" {
			helper = member
		}
	}
	body, ok := sections["member:helper"]
	if !ok || helper.NodeID != "helper" || !bytes.Equal(body, []byte(helper.Unit.Body)) {
		return false
	}
	var info rc.RetainedWorkspaceMemberContext
	if json.Unmarshal(sections["member-info:helper"], &info) != nil {
		return false
	}
	info.Unit.Body = string(body)
	if !reflect.DeepEqual(info, helper) || !exactMetadataWithoutBody(sections["member-info:helper"], helper, "Unit") {
		return false
	}
	for _, part := range p.Parts {
		if (part.Section == "member" || part.Section == "member-info") && part.MemberID == "helper" && part.Status != helper.Status {
			return false
		}
		if part.Section == "instructions" || part.Section == "rejection" || part.Section == "feedback" {
			return false
		}
	}
	// The old fixture instructions are observed as input-specific obligations,
	// not a version requirement of the canonical assignment API.
	if e.Request.Lineage.AlternativeID == "RETAINED_WORKSPACE_REFERENCE_V3" && !bytes.Equal(sections["shared-context:"+m.Root.NodeID], e.Retained.SharedContext) {
		return false
	}
	if raw, ok := sections["shared-context:"+m.Root.NodeID]; ok && !bytes.Equal(raw, e.Retained.SharedContext) {
		return false
	}
	var deps reading.DependenciesContent
	if json.Unmarshal(sections["dependencies:"+m.Root.NodeID], &deps) != nil || len(deps.Relations) != len(shared.Relations) {
		return false
	}
	for _, sel := range []PacketSelection{{Section: "relations", MemberID: "helper"}, {Section: "facets", MemberID: "-"}} {
		content, _, _, id, err := reading.RetainedContent(m, shared, sel.Section, sel.MemberID)
		if raw, ok := sections[sel.Section+":"+id]; ok && (err != nil || string(raw) != content) {
			return false
		}
	}
	return true
}

// The original acquisition fixture is the oracle, never the packet under test.
// These are protocol checks, not semantic or model review.
func TestReviewerSelectedEvidenceWitness(t *testing.T) {
	for _, version := range []string{"RETAINED_WORKSPACE_REFERENCE_V3", dr.RetainedDescribeContractV4} {
		t.Run(version, func(t *testing.T) {
			b, _, _ := retainedSample(t, version)
			o, err := New(filepath.Join(t.TempDir(), "run.json"), func(context.Context, Scope) (Batch, error) { return b, nil })
			if err != nil {
				t.Fatal(err)
			}
			run, err := o.Start(t.Context(), Scope{Roots: []string{"controlled"}})
			if err != nil {
				t.Fatal(err)
			}
			ready(t, o, run)
			author := retainedTask(t, o, run)
			if _, err := o.Submit(t.Context(), run, author.ID, author.Revision, description("selected evidence")); err != nil {
				t.Fatal(err)
			}
			q := PacketRequest{Task: retainedTask(t, o, run), Members: []string{"helper"}}
			if version == "RETAINED_WORKSPACE_REFERENCE_V3" {
				q.Sections = []PacketSelection{{Section: "shared-context", MemberID: "-"}}
			}
			p := retainedRead(t, o, run, q)
			if _, _, err := retainedReviewProcess(p, b.Evidence[0]); err != nil {
				t.Fatal("valid original evidence refused", err)
			}
			cases := []string{"omit-root", "change-root", "omit-member", "change-member", "omit-metadata", "change-metadata", "wrong-request", "wrong-evidence", "wrong-context", "wrong-version", "wrong-input-digest", "wrong-member-order", "wrong-member-status", "author-history-link"}
			if version == "RETAINED_WORKSPACE_REFERENCE_V3" {
				cases = append(cases, "omit-context", "change-context")
			}
			for _, name := range cases {
				t.Run(name, func(t *testing.T) {
					bad := clone(p)
					original := clone(b.Evidence[0])
					switch name {
					case "wrong-input-digest":
						bad.InputSHA256 = "wrong"
					case "wrong-member-order":
						bad.Members[0], bad.Members[1] = bad.Members[1], bad.Members[0]
					case "wrong-member-status":
						for i := range bad.Parts {
							if bad.Parts[i].Section == "member-info" {
								bad.Parts[i].Status = "UNAVAILABLE"
							}
						}
					case "author-history-link":
						ref := bad.Evidence
						bad.RejectionReading = &Selection{Rejection: &ref}
					case "wrong-request":
						bad.RequestID = "wrong"
					case "wrong-evidence":
						bad.Evidence = "wrong"
					case "wrong-context":
						original.Retained.SharedContext = []byte(`{}`)
					case "wrong-version":
						original.Request.Lineage.AlternativeID = "wrong"
					default:
						section := "root"
						if name == "omit-context" || name == "change-context" {
							section = "shared-context"
						}
						if name == "omit-member" || name == "change-member" {
							section = "member"
						}
						if name == "omit-metadata" || name == "change-metadata" {
							section = "member-info"
						}
						var parts []PacketPart
						for _, part := range bad.Parts {
							if part.Section == section {
								if name[:4] == "omit" {
									continue
								}
								part.Content = []byte("changed selected evidence")
								if name == "change-metadata" {
									var info map[string]any
									if err := json.Unmarshal(packetSections(p)["member-info:helper"], &info); err != nil {
										t.Fatal(err)
									}
									info["Unit"].(map[string]any)["URI"] = "file:///wrong-source.go"
									part.Content, _ = json.Marshal(info)
								}
								part.SHA256 = digest(part.Content)
								part.Total = len(part.Content)
							}
							parts = append(parts, part)
						}
						bad.Parts = parts
					}
					if _, _, err := retainedReviewProcess(bad, original); err == nil {
						t.Fatal("review witness accepted omitted or changed required selected evidence")
					}
				})
			}
		})
	}
}
