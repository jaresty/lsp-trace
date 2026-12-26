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

// Acquire through canonical census with a controlled source peer, then remove
// the workspace and provider profile. Separate continuation processes exercise
// the production generic JSON decoder and writer admission offline.
func TestInventoryCLIReviewedSelection(t *testing.T) {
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
	index := decode(inventoryExpectSuccess(t, inventoryStartProcess(t, "", inv.Selection{}, "read", path, string(run), "-")))
	task := index.Index[0].Task
	a := inventoryProcessAnswer("雪 — exact consumer bytes")
	a.Description = append(append([]byte(" \n\t"), a.Description...), '\n', ' ')
	inventoryAccepted(t, inventoryStartProcess(t, "", a, inventorySubmitArgs(path, run, task)...))
	evidence := inv.Selection{Evidence: []inv.EvidenceRef{task.Evidence}}
	current := decode(inventoryExpectSuccess(t, inventoryStartProcess(t, "", evidence, "read", path, string(run), "-"))).Items[0]
	c := current.Candidate
	reviewArgs := []string{"submit", path, string(run), string(current.Task.ID), strconv.FormatUint(uint64(current.Task.Revision), 10), "controlled-reviewer"}
	inventoryAccepted(t, inventoryStartProcess(t, "", inv.Answer{Review: &inv.Decision{Candidate: c.ID, Approve: true, Reason: "controlled protocol only; not acceptance"}}, reviewArgs...))
	q := inv.Selection{Reviewed: &inv.ReviewedRequest{Evidence: task.Evidence, Candidate: c.ID, Revision: c.Revision}}
	// File and stdin selections both pass the existing strict generic decoder.
	selectionPath := filepath.Join(t.TempDir(), "selection.json")
	selectionRaw, err := json.Marshal(q)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(selectionPath, selectionRaw, 0600); err != nil {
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
	inventoryExpectBusy(t, inventoryStartProcess(t, "", q, "read", path, string(run), "-"))
	if err = release(); err != nil {
		t.Fatal(err)
	}
	released = true
	first := inventoryStartProcess(t, "", nil, "read", path, string(run), selectionPath)
	got := decode(inventoryExpectSuccess(t, first))
	if got.Reviewed == nil || got.Grouping != nil || len(got.Items) != 0 || len(got.Index) != 0 || got.Page != nil || !bytes.Equal(got.Reviewed.Description, a.Description) || got.Reviewed.Candidate != c.ID || got.Reviewed.Revision != c.Revision {
		t.Fatal("explicit compact CLI selection changed exact reviewed result")
	}
	inventoryExpectReleased(t, filepath.Join(path, "inventory.json"))
	again := decode(inventoryExpectSuccess(t, inventoryStartProcess(t, "", q, "read", path, string(run), "-")))
	if !reflect.DeepEqual(got, again) {
		t.Fatal("stdin/file reviewed selection differs")
	}
	deep := decode(inventoryExpectSuccess(t, inventoryStartProcess(t, "", got.Reviewed.AdditionalReading, "read", path, string(run), "-")))
	if len(deep.Items) != 1 || deep.Items[0].Evidence.Unit.Body == "" || deep.Items[0].Evidence.Unit.SourceDigest == "" || !bytes.Equal(deep.Items[0].Reviewed.Description, a.Description) {
		t.Fatal("explicit deep route lost provider-bound evidence or exact reviewed bytes")
	}
	defaultView := decode(inventoryExpectSuccess(t, inventoryStartProcess(t, "", nil, "read", path, string(run))))
	if defaultView.Grouping != nil || defaultView.Reviewed != nil || defaultView.Coverage.Pending != 1 || len(defaultView.Index) != 1 {
		t.Fatal("CLI default changed")
	}
	for _, bad := range []string{
		`{"Reviewed":{"Evidence":"x","Candidate":"y","Revision":1,"Unexpected":true}}`,
		`{"Reviewed":{"Evidence":"x","Candidate":"y","Revision":1,"Revision":2}}`,
		`{"Reviewed":{"Evidence":"x","Candidate":"y","Revision":-1}}`,
		`{"Reviewed":{"Evidence":"x","Candidate":"y","Revision":18446744073709551616}}`,
	} {
		var out, diagnostic bytes.Buffer
		if code := runInventory(t.Context(), []string{"read", path, string(run), "-"}, strings.NewReader(bad), &out, &diagnostic); code == 0 || out.Len() != 0 {
			t.Fatal("strict reviewed JSON accepted", bad)
		}
		inventoryExpectReleased(t, filepath.Join(path, "inventory.json"))
	}
}
