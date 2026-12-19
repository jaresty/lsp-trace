//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	ai "lsp-trace/internal/applicationinventory"
)

// Optional real-source qualification, distinct from synthetic description-review
// regressions. Uses an existing pinned capture and fresh temporary destination
// only. No provider, workspace acquisition, semantic answer, or old owner is invoked.
func TestRetainedStartPinnedOfflineCLI(t *testing.T) {
	binary := os.Getenv("LSP_RECORD_CLI")
	base := os.Getenv("LSP_TRACE_RETAINED_REFERENCE_CASE")
	if binary == "" || base == "" {
		t.Skip("fresh CLI and offline retained fixture required")
	}
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(parent, 0700); err != nil {
		t.Fatal(err)
	}
	store := filepath.Join(parent, "fresh")
	request := censusRetainedStartInput{
		PinnedSeal: &censusRetainedPinnedSeal{
			Path:       filepath.Join(base, "record-cli-three-observed.6ny_as15/mixed-collection.json"),
			Digest:     "sha256:c2fe8b0131bc38a3c916410ed68b3361c01d553d00dd70bc3d131c76f835eb25",
			ByteLength: 84977400,
		},
		Interpreter: "offline-test-interpreter", Reviewer: "offline-test-reviewer", ReviewMode: "SUBAGENTS",
	}
	input, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	invoke := func(input []byte, argv ...string) []byte {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binary, argv...)
		cmd.Stdin = bytes.NewReader(input)
		var diagnostic bytes.Buffer
		cmd.Stderr = &diagnostic
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("CLI failed: %v: %s", err, diagnostic.Bytes())
		}
		return out
	}
	var task ai.DurableTask
	if err = json.Unmarshal(invoke(input, "census", "durable", "start-retained", "--store", store), &task); err != nil || task.RunID == "" || task.Phase != "Describe" || task.Status != "PENDING" {
		t.Fatalf("fresh task: %+v %v", task, err)
	}
	argv := task.Contract.Operations["current_task"]
	if len(argv) < 2 || argv[0] != "lsp-trace" {
		t.Fatal("missing advertised current-task operation")
	}
	var reopened ai.DurableTask
	if err = json.Unmarshal(invoke(nil, argv[1:]...), &reopened); err != nil || reopened.TaskID != task.TaskID {
		t.Fatal("fresh-process task identity", err)
	}
	var work ai.WorkManifest
	if err = json.Unmarshal(invoke(nil, "census", "durable", "work", task.RunID, "--store", store), &work); err != nil || len(work.Records) != 8 || work.Task.TaskID != task.TaskID {
		t.Fatal("fresh-process work manifest", err)
	}
	readingRequest, readingParent := readingRequestForTest(t, work.Task.TaskID, work.Records[0].Binding)
	var receipt censusReadingReceipt
	if err = json.Unmarshal(invoke(readingRequest, "census", "durable", "record-packet", task.RunID, "0", "--reading-dir", readingParent, "--store", store), &receipt); err != nil || receipt.Binding != work.Records[0].Binding {
		t.Fatal("fresh-process reading binding", err)
	}
	packet := readingAssignmentForTest(t, receipt)
	if packet.Assignment.TaskID != work.Task.TaskID || !packet.Assignment.CanSubmit {
		t.Fatal("fresh-process reading assignment")
	}
}
