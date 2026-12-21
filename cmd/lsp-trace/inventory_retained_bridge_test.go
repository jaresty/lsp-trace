//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"

	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	inv "lsp-trace/inventory"
)

// Reuse the existing controlled native evidence producer/parser fixture. Its
// original request, manifest, context and now-complete index are passed across
// acquisition unchanged. This is not a captured or production-source inventory.
func TestCommonAPIRetainedNativeBridge(t *testing.T) {
	for _, version := range []string{sc.RetainedWorkspaceEvidenceVersionV3, sc.RetainedWorkspaceEvidenceVersionV4} {
		t.Run(version, func(t *testing.T) {
			f := consumerNative(t, version)
			var original struct {
				Unit    inv.SourceUnit
				Request inv.Request
				Trace   json.RawMessage
			}
			if err := json.Unmarshal(f.packet.Evidence, &original); err != nil {
				t.Fatal(err)
			}
			e := inv.Evidence{Ref: inv.EvidenceRef(original.Unit.ID), Unit: original.Unit, Request: original.Request, Trace: original.Trace, Retained: &inv.RetainedInput{Manifest: original.Trace, SharedContext: f.backing, SharedIndex: f.sharedIndex}}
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
			assignment, err := censusAssignRecord(f.work.Task, f.work.Records[0], f.packet)
			if err != nil {
				t.Fatal(err)
			}
			read := func(owner *inv.Owner) map[string][]byte {
				out := map[string][]byte{}
				q := inv.PacketRequest{Task: task, Members: []string{"root"}, Sections: []inv.PacketSelection{{Section: "shared-context", MemberID: "-"}, {Section: "shared-index", MemberID: "-"}}}
				for {
					v, err := owner.Read(run, inv.Selection{Packet: &q})
					if err != nil {
						t.Fatal(err)
					}
					if len(v.Packet.Parts) != 1 || !reflect.DeepEqual(v.Packet.Members, []string{"root"}) {
						t.Fatal("small original selection")
					}
					for _, part := range v.Packet.Parts {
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
			if string(parts["instructions:"]) != assignment.Assignment.RetainedInstructions {
				t.Fatal("native assignment instructions changed")
			}
			shared, err := censusViewShared(f.backing, f.manifest)
			if err != nil {
				t.Fatal(err)
			}
			for _, section := range []string{"root", "manifest", "member", "member-info"} {
				member := "-"
				if section == "member" || section == "member-info" {
					member = "root"
				}
				content, _, _, id, err := censusViewContent(f.manifest, shared, section, member)
				if err != nil || string(parts[section+":"+id]) != content {
					t.Fatal("legacy/shared projection drift", section, err)
				}
			}
			if !bytes.Equal(parts["shared-context:root"], f.backing) || !bytes.Equal(parts["shared-index:root"], f.sharedIndex) {
				t.Fatal("original backing drift")
			}
			o, err = inv.Reopen(path)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(read(o), parts) {
				t.Fatal("reopen missing retained input")
			}
		})
	}
}
