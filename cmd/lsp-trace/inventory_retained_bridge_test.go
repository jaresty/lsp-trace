//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"

	dr "lsp-trace/internal/describerequest"
	reading "lsp-trace/internal/inventoryreading"
	rc "lsp-trace/internal/retainedcontext"
	inv "lsp-trace/inventory"
)

// The common fixture uses supplied canonical bytes only: no legacy semantic
// owner, workspace access, provider acquisition or production-source assertion.
func commonRetainedEvidence(t *testing.T, index int, v3 bool) inv.Evidence {
	t.Helper()
	raw, err := os.ReadFile("testdata/inventory-grouped-native.json")
	if err != nil {
		t.Fatal(err)
	}
	_, batch, err := inventoryNativeAcquire(t.Context(), raw)
	if err != nil || index >= len(batch.Evidence) {
		t.Fatalf("common retained fixture: %v (%d evidence)", err, len(batch.Evidence))
	}
	e := batch.Evidence[index]
	if v3 {
		e.Request, err = dr.FormatRetainedWorkspaceReferenceRequest(e.Unit, e.Trace, 1000, 1<<20)
		if err != nil {
			t.Fatal(err)
		}
	}
	return e
}

func TestCommonAPIRetainedNativeBridge(t *testing.T) {
	for _, version := range []string{"v3", "v4"} {
		t.Run(version, func(t *testing.T) {
			e := commonRetainedEvidence(t, 0, version == "v3")
			var manifest rc.RetainedWorkspaceRootManifestV3
			if err := json.Unmarshal(e.Trace, &manifest); err != nil {
				t.Fatal(err)
			}
			manifest, err := rc.ValidateRetainedWorkspaceManifestV3(e.Trace, e.Unit, manifest.RunID, manifest.LeadID)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := rc.ValidateRetainedWorkspaceIndexV3(e.Retained.SharedIndex, manifest); err != nil {
				t.Fatal(err)
			}
			shared, err := reading.VerifyShared(e.Retained.SharedContext, manifest)
			if err != nil {
				t.Fatal(err)
			}
			root := manifest.Root.NodeID
			var available []string
			for _, member := range shared.Members {
				available = append(available, member.NodeID)
			}
			path := filepath.Join(t.TempDir(), "run.json")
			o, err := inv.New(path, func(context.Context, inv.Scope) (inv.Batch, error) {
				return inv.Batch{Evidence: []inv.Evidence{e}, Coverage: inv.SourceCoverage{Run: "controlled-native", Plan: "original-selection", Denominator: "original-root", PlanMembers: 1, EligibleSources: 1}}, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			run, err := o.Start(t.Context(), inv.Scope{Roots: []string{"controlled-native-root"}})
			if err != nil {
				t.Fatal(err)
			}
			until := time.Now().Add(5 * time.Second)
			var task inv.Task
			for {
				v, err := o.Read(run, inv.Selection{})
				if err != nil {
					t.Fatal(err)
				}
				if v.Status == "ready" {
					task = v.Index[0].Task
					break
				}
				if v.Status != "acquiring" || time.Now().After(until) {
					t.Fatal("acquisition", v.Status, v.Failure)
				}
				runtime.Gosched()
			}
			read := func(owner *inv.Owner) map[string][]byte {
				t.Helper()
				out := map[string][]byte{}
				q := inv.PacketRequest{Task: task, Members: []string{root}, Sections: []inv.PacketSelection{{Section: "shared-context", MemberID: "-"}, {Section: "shared-index", MemberID: "-"}}}
				for {
					v, err := owner.Read(run, inv.Selection{Packet: &q})
					if err != nil {
						t.Fatal(err)
					}
					if len(v.Packet.Parts) != 1 || !reflect.DeepEqual(v.Packet.Members, available) {
						t.Fatal("small original selection")
					}
					for _, part := range v.Packet.Parts {
						if (part.Section == "member" || part.Section == "member-info") && part.MemberID != root {
							t.Fatal("unselected member delivered", part.MemberID)
						}
						key := part.Section + ":" + part.MemberID
						out[key] = append(out[key], part.Content...)
					}
					q.Page.After = v.Page.Next
					if q.Page.After == "" {
						break
					}
				}
				return out
			}
			parts := read(o)
			instructions := dr.VariantEPromptPrefix + dr.RetainedReferenceInstructionsUntimed
			if version == "v3" {
				instructions = dr.VariantEPromptPrefix + dr.RetainedReferenceInstructions
			}
			if string(parts["instructions:"]) != instructions {
				t.Fatal("common retained instructions changed")
			}
			for _, section := range []string{"root", "manifest", "member", "member-info"} {
				member := "-"
				if section == "member" || section == "member-info" {
					member = root
				}
				content, _, _, id, err := reading.RetainedContent(manifest, shared, section, member)
				if err != nil || string(parts[section+":"+id]) != content {
					t.Fatal("shared projection drift", section, err)
				}
			}
			if !bytes.Equal(parts["shared-context:"+root], e.Retained.SharedContext) || !bytes.Equal(parts["shared-index:"+root], e.Retained.SharedIndex) {
				t.Fatal("original backing drift")
			}
			original, err := o.Read(run, inv.Selection{Evidence: []inv.EvidenceRef{e.Ref}})
			if err != nil || len(original.Items) != 1 || !reflect.DeepEqual(original.Items[0].Evidence, e) {
				t.Fatal("original evidence drift", err)
			}
			o, err = inv.Reopen(path)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(read(o), parts) {
				t.Fatal("reopen missing retained input")
			}
			reopened, err := o.Read(run, inv.Selection{Evidence: []inv.EvidenceRef{e.Ref}})
			if err != nil || !reflect.DeepEqual(reopened.Items, original.Items) {
				t.Fatal("reopen changed original evidence", err)
			}
		})
	}
}
