//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	ai "lsp-trace/internal/applicationinventory"
	"lsp-trace/internal/publication"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// Companion to (not a replacement for) the fixed public guard. Observe both
// owners after the producer exits and verify that the selected head points at
// the returned task, not merely another readable inventory in the store.
func TestFirstFolderPublicOwnerLink(t *testing.T) {
	provenanceEnv(t)
	w := provenanceSource(t)
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	exe, e = filepath.EvalSymlinks(exe)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/sandbox-exec", "-p", fmt.Sprintf("(version 1)(allow default)(deny network*)(deny process-exec (require-not (literal %q)))", exe), exe, "-test.run=^TestFirstDescribeProcess$", "--", w)
	cmd.Env = append(os.Environ(), "CENSUS_FIRST_DESCRIBE_CHILD=candidate")
	var diag bytes.Buffer
	cmd.Stderr = &diag
	raw, e := cmd.Output()
	if e != nil {
		t.Fatalf("producer: %v %s %s", e, &diag, raw)
	}
	var task ai.DurableTask
	var job struct{ Store, RunID string }
	if json.Unmarshal(raw, &task) != nil || json.NewDecoder(&diag).Decode(&job) != nil {
		t.Fatal("invalid producer response")
	}
	root, e := publication.OpenRoot(job.Store)
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	s := ai.DurableStore{Root: root, Directory: job.Store}
	v, e := censusOwnerStatus(s, ctx, job.RunID)
	if e != nil || v.Capability != "FIRST_DESCRIBE_LINKED" || v.FirstFolderLink == nil || v.FirstFolderClaim == nil {
		t.Fatal("no confirmed owner link", v, e)
	}
	l, n := v.FirstFolderLink, v.FirstFolderClaim
	if l.RunID != task.RunID || l.TaskID != task.TaskID || l.ControllerCharge[5] != 0 || l.ControllerCharge[6] != 0 || l.ControllerCharge[2] == 0 || v.Acquisition != nil || len(v.Operations) != 1 {
		t.Fatal("invalid terminal stage accounting")
	}
	if len(n.Members) != 3 || n.Members[1].Path != "go.mod" {
		t.Fatal("claim omitted static member", n.Members)
	}
	t.Logf("owner discovery allocation write=%d, separate verified controller charge write=%d, linked task=%s", n.Allocated[2], l.ControllerCharge[2], l.TaskID)
}
