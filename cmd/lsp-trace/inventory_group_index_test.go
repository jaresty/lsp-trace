package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	inv "lsp-trace/inventory"
)

// Canonical census uses a controlled source peer, then removes the workspace
// and provider profile. Directory continuation exercises the production generic
// decoder and cross-process writer guard without reacquisition.
func TestInventoryCLIGroupIndexSelection(t *testing.T) {
	path, started := inventoryCanonicalFixture(t)
	decode := func(raw string) inv.View {
		t.Helper()
		var v inv.View
		if err := json.Unmarshal([]byte(raw), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	run := started.Run
	read := func(selection inv.Selection) inv.View {
		t.Helper()
		return decode(inventoryExpectSuccess(t, inventoryStartProcess(t, "", selection, "read", path, string(run), "-")))
	}
	empty := read(inv.Selection{GroupIndex: &inv.PageRequest{}})
	if empty.GroupIndex == nil || empty.Page == nil || empty.Page.Total != 0 || empty.Next != nil || !empty.GroupIndex.Pending || empty.GroupIndex.LastApprovedGrouping != nil {
		t.Fatal("initial discovery", empty)
	}
	index := read(inv.Selection{})
	task := index.Index[0].Task
	a := inventoryProcessAnswer("GROUP_INDEX_DESCRIPTION_SENTINEL")
	inventoryAccepted(t, inventoryStartProcess(t, "", a, inventorySubmitArgs(path, run, task)...))
	it := read(inv.Selection{Evidence: []inv.EvidenceRef{task.Evidence}}).Items[0]
	reviewArgs := []string{"submit", path, string(run), string(it.Task.ID), strconv.FormatUint(uint64(it.Task.Revision), 10), "controlled-reviewer"}
	inventoryAccepted(t, inventoryStartProcess(t, "", inv.Answer{Review: &inv.Decision{Candidate: it.Candidate.ID, Approve: true, Reason: "controlled review"}}, reviewArgs...))
	binding := inv.ReviewedRequest{Evidence: task.Evidence, Candidate: it.Candidate.ID, Revision: it.Candidate.Revision}
	unassigned := read(inv.Selection{GroupIndex: &inv.PageRequest{}})
	if len(unassigned.GroupIndex.Rows) != 1 || unassigned.GroupIndex.Rows[0].Kind != "unassigned" || *unassigned.GroupIndex.Rows[0].Reviewed != binding {
		t.Fatal("approved binding discovery")
	}
	g := read(inv.Selection{Grouping: true}).Grouping
	proposal, _ := json.Marshal(inv.GroupProposal{Groups: []inv.Group{{ID: "g", Label: "Controlled group", Reason: "GROUP_INDEX_REASON_SENTINEL", Members: []string{binding.Candidate}}}, RejectionConditions: []string{"GROUP_INDEX_PROPOSAL_SENTINEL"}, Uncertainty: "unknown"})
	inventoryAccepted(t, inventoryStartProcess(t, "", inv.Answer{Grouping: proposal}, inventorySubmitArgs(path, run, g.Task)...))
	g = read(inv.Selection{Grouping: true}).Grouping
	reviewArgs = []string{"submit", path, string(run), string(g.Task.ID), strconv.FormatUint(uint64(g.Task.Revision), 10), "controlled-group-reviewer"}
	inventoryAccepted(t, inventoryStartProcess(t, "", inv.Answer{Review: &inv.Decision{Candidate: g.Candidate.ID, Approve: true, Reason: "controlled grouping review"}}, reviewArgs...))
	selection := inv.Selection{GroupIndex: &inv.PageRequest{Size: 1}}
	selectionPath := filepath.Join(t.TempDir(), "selection.json")
	raw, err := json.Marshal(selection)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(selectionPath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	// Exercise cross-process admission without the unrelated TCP output barrier.
	_, release, err := inventoryAdmit(filepath.Join(path, "inventory.json"))
	if err != nil {
		t.Fatal(err)
	}
	released := false
	t.Cleanup(func() {
		if !released {
			_ = release()
		}
	})
	inventoryExpectBusy(t, inventoryStartProcess(t, "", selection, "read", path, string(run), "-"))
	if err = release(); err != nil {
		t.Fatal(err)
	}
	released = true
	first := inventoryStartProcess(t, "", nil, "read", path, string(run), selectionPath)
	header := decode(inventoryExpectSuccess(t, first))
	inventoryExpectReleased(t, filepath.Join(path, "inventory.json"))
	if header.GroupIndex == nil || header.Grouping != nil || header.Next != nil || header.Page.Total != 2 || header.Page.Next == "" || len(header.GroupIndex.Rows) != 1 || header.GroupIndex.Rows[0].Kind != "group" || header.GroupIndex.Rows[0].Label != "Controlled group" {
		t.Fatal("group header page")
	}
	if again := read(selection); !reflect.DeepEqual(header, again) {
		t.Fatal("file/stdin differ")
	}
	member := read(inv.Selection{GroupIndex: &inv.PageRequest{After: header.Page.Next}})
	if member.Page.Next != "" || member.GroupIndex.Rows[0].Kind != "member" || member.GroupIndex.Rows[0].GroupID != "g" || member.GroupIndex.Rows[0].Label != "" || *member.GroupIndex.Rows[0].Reviewed != binding {
		t.Fatal("headerless member page")
	}
	exact := read(inv.Selection{Reviewed: member.GroupIndex.Rows[0].Reviewed})
	if exact.Reviewed == nil || !bytes.Equal(exact.Reviewed.Description, a.Description) {
		t.Fatal("follow binding")
	}
	raw, _ = json.Marshal(member)
	for _, s := range []string{"GROUP_INDEX_DESCRIPTION_SENTINEL", "GROUP_INDEX_REASON_SENTINEL", "GROUP_INDEX_PROPOSAL_SENTINEL", `"Description":`, `"History":`} {
		if bytes.Contains(raw, []byte(s)) {
			t.Fatal("payload leak", s)
		}
	}
	defaultView := decode(inventoryExpectSuccess(t, inventoryStartProcess(t, "", nil, "read", path, string(run))))
	if defaultView.Grouping != nil || defaultView.GroupIndex != nil || defaultView.Coverage.Pending != 1 || len(defaultView.Index) != 1 {
		t.Fatal("CLI default changed")
	}
	for _, bad := range []string{
		`{"GroupIndex":{"Size":1,"Unexpected":true}}`,
		`{"GroupIndex":{"Size":1,"Size":2}}`,
		`{"GroupIndex":{},"GroupIndex":{}}`,
		`{"GroupIndex":{"Size":-1}}`,
		`{"GroupIndex":{"Size":1.5}}`,
		`{"GroupIndex":{"Size":18446744073709551616}}`,
		`{"GroupIndex":{"After":false}}`,
		`{"GroupIndex":{},"Grouping":true}`,
	} {
		var out, diagnostic bytes.Buffer
		if code := runInventory(t.Context(), []string{"read", path, string(run), "-"}, strings.NewReader(bad), &out, &diagnostic); code == 0 || out.Len() != 0 {
			t.Fatal("strict GroupIndex JSON admitted", bad)
		}
		inventoryExpectReleased(t, filepath.Join(path, "inventory.json"))
	}
}
