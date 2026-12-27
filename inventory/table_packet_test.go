package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"lsp-trace/internal/readablejson"
	"testing"
)

func TestTablePacketCompleteOriginals(t *testing.T) {
	batch, deps, _ := sourceBatch(t)
	owner, run, view := startGroupFixture(t, batch, deps, nil)
	if view.Status != "ready" {
		t.Fatal(view.Failure)
	}
	reader, err := owner.referenceReader(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	nonroot := false
	for _, entry := range view.Index {
		packet, parts := readWholePacket(t, owner, run, entry.Task)
		type key struct{ section, member string }
		bodies := map[key][]byte{}
		metadataSeen := false
		for _, part := range parts {
			if part.Section == "root" || part.Section == "manifest" || part.Section == "dependencies" || part.Section == "member-info" {
				metadataSeen = true
			}
			if part.Section == "member" && metadataSeen {
				t.Fatal("community body appeared after detailed metadata")
			}
			k := key{part.Section, part.MemberID}
			if part.Offset != len(bodies[k]) {
				t.Fatal("contiguous packet offsets")
			}
			bodies[k] = append(bodies[k], part.Content...)
			for _, r := range part.Records {
				if r.Start >= part.Offset+len(part.Content) || r.End <= part.Offset {
					t.Fatal("nonintersecting context")
				}
			}
			if len(bodies[k]) == part.Total && digest(bodies[k]) != part.SHA256 {
				t.Fatal("whole section bytes")
			}
		}
		selector, err := reader.groupSelector(entry.Evidence)
		if err != nil {
			t.Fatal(err)
		}
		roots := map[string]bool{}
		var rootMembers []ReferenceMember
		for _, id := range selector.Roots {
			roots[id] = true
			m, err := reader.member(id)
			if err != nil {
				t.Fatal(err)
			}
			rootMembers = append(rootMembers, m)
		}
		for _, id := range packet.Members {
			m, err := reader.member(id)
			if err != nil {
				t.Fatal(err)
			}
			original, err := reader.body(m)
			if err != nil {
				t.Fatal(err)
			}
			body, ok := bodies[key{"member", id}]
			if !ok || !bytes.Equal(body, []byte(original)) {
				t.Fatal("mandatory body not exact", id)
			}
			nonroot = nonroot || !roots[id]
			originalInfo, _ := json.Marshal(m)
			restored, err := readablejson.Restore(context.Background(), bodies[key{"member-info", id}])
			if err != nil || !bytes.Equal(restored, originalInfo) {
				t.Fatal("member info not exact", err)
			}
		}
		contextValue, err := reader.groupContext(selector)
		if err != nil {
			t.Fatal(err)
		}
		expected := map[string]any{"root": rootMembers, "dependencies": contextValue}
		for section, value := range expected {
			original, _ := json.Marshal(value)
			restored, err := readablejson.Restore(context.Background(), bodies[key{section, "-"}])
			if err != nil || !bytes.Equal(original, restored) {
				t.Fatal("metadata not exact", section, err)
			}
		}
		manifest, err := readablejson.Restore(context.Background(), bodies[key{"manifest", "-"}])
		if err != nil {
			t.Fatal(err)
		}
		var decoded struct {
			Selector ReferenceTask
			Members  []ReferenceMember
		}
		if json.Unmarshal(manifest, &decoded) != nil || len(decoded.Members) != len(selector.Members) {
			t.Fatal("manifest denominator")
		}
		if len(bodies) != 6+2*len(packet.Members) {
			t.Fatal("complete section denominator")
		}
	}
	if !nonroot {
		t.Fatal("fixture did not exercise mandatory nonroot body")
	}
}
