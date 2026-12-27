package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	inv "lsp-trace/inventory"
)

// Controlled CLI reopen mechanics, not an actual model/process restart trial.
// Every invocation reopens the fixture. The journal belongs to one stable worker;
// neither an allocator nor a controller is introduced by this test.
func TestInventorySavedOperationRecovery(t *testing.T) {
	dir, run := workCLIFixture(t)
	journal := t.TempDir()
	request := []string{"read", dir, "--worker", "stable-author", "--request", "saved-request"}
	save := func(name string, value any) string {
		t.Helper()
		p := filepath.Join(journal, name)
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, raw, 0600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	load := func(p string) []byte {
		t.Helper()
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	requestPath := save("request.json", request) // Durable before first claim attempt.
	snapshot := filepath.Join(dir, "inventory.json")
	before := load(snapshot)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var out, stderr bytes.Buffer
	if code := runInventoryWithQuestion(ctx, request, nil, &out, &stderr, nil); code != 1 || out.Len() != 0 || !bytes.Equal(before, load(snapshot)) {
		t.Fatal("precommit interruption changed claim", code, &out, &stderr)
	}
	// Lose the first claim acknowledgement after the allocation is committed.
	broken := &failingReceiptWriter{}
	stderr.Reset()
	if code := runInventoryWithQuestion(context.Background(), request, nil, broken, &stderr, nil); code != 1 || broken.calls != 1 {
		t.Fatal("claim output failure not observed", code, broken.calls, &stderr)
	}
	committed := load(snapshot)
	if bytes.Equal(before, committed) {
		t.Fatal("claim not committed before lost output")
	}
	var restored []string
	if err := json.Unmarshal(load(requestPath), &restored); err != nil {
		t.Fatal(err)
	}
	code, raw, diagnostic := invokeWorkCLI(t, restored, "")
	var work inventoryWorkResult
	if code != 0 || json.Unmarshal(raw, &work) != nil || work.Assignment == nil || work.Assignment.Worker != "stable-author" || work.Assignment.Request != "saved-request" {
		t.Fatal("saved request not recovered", code, diagnostic, string(raw))
	}
	if !bytes.Equal(committed, load(snapshot)) {
		t.Fatal("request retry duplicated claim history")
	}
	wrong := append([]string(nil), restored...)
	wrong[3] = "rotated-identity"
	if code, _, _ := invokeWorkCLI(t, wrong, ""); code == 0 || !bytes.Equal(committed, load(snapshot)) {
		t.Fatal("worker rotation recovered someone else's request")
	}
	task := work.Assignment.Task
	description := []byte(`{"verdict":"COMPLETE","target_role":"Controlled restart fixture","consumer_need":{"status":"UNRESOLVED","value":""},"provided_behavior":{"value":"Controlled behavior","consumer_relative":false},"boundary_contribution":"Controlled boundary","limitations":["CLI mechanics only, not model restart"]}`)
	response := save("answer.json", inv.Answer{Assignment: work.Assignment.ID, Actor: "stable-author", Description: description})
	submit := []string{"submit", dir, string(run), string(task.ID), fmt.Sprint(task.Revision), "stable-author", response}
	submitPath := save("submit.json", submit)
	exact := load(response) // Exact native response survives the interrupted delivery.
	broken = &failingReceiptWriter{}
	stderr.Reset()
	if code := runInventoryWithQuestion(context.Background(), submit, nil, broken, &stderr, nil); code != 1 || broken.calls != 1 || !strings.Contains(stderr.String(), "submission accepted; receipt output failed") {
		t.Fatal("lost accepted acknowledgement", code, broken.calls, &stderr)
	}
	submitted := load(snapshot)
	if bytes.Equal(committed, submitted) {
		t.Fatal("response not committed before lost output")
	}
	if err := json.Unmarshal(load(submitPath), &restored); err != nil {
		t.Fatal(err)
	}
	code, raw, diagnostic = invokeWorkCLI(t, restored, "")
	var ack inventorySubmissionResult
	if code != 0 || json.Unmarshal(raw, &ack) != nil || !ack.Accepted || !ack.Receipt.Duplicate || ack.Receipt.Assignment != work.Assignment.ID {
		t.Fatal("saved exact answer not recovered", code, diagnostic, string(raw))
	}
	if !bytes.Equal(exact, load(response)) || !bytes.Equal(submitted, load(snapshot)) {
		t.Fatal("exact retry changed response or duplicated submission")
	}
	code, raw, diagnostic = invokeWorkCLI(t, request, "")
	var completed inventoryWorkResult
	if code != 0 || json.Unmarshal(raw, &completed) != nil || completed.Disposition != "completed" || completed.Assignment.ID != work.Assignment.ID || !bytes.Equal(submitted, load(snapshot)) {
		t.Fatal("completed request allocated again", code, diagnostic, string(raw))
	}
	// Changed content is not an exact retry, even under the same stable fence.
	altered := inv.Answer{Assignment: work.Assignment.ID, Actor: "stable-author", Description: bytes.Replace(description, []byte("Controlled behavior"), []byte("Changed behavior"), 1)}
	alteredPath := save("different-answer.json", altered)
	changed := append([]string(nil), submit...)
	changed[len(changed)-1] = alteredPath
	if code, raw, _ := invokeWorkCLI(t, changed, ""); code == 0 || len(raw) != 0 || !bytes.Equal(submitted, load(snapshot)) {
		t.Fatal("changed response treated as exact recovery", code, string(raw))
	}
}
