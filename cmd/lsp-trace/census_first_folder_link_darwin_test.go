//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	ai "lsp-trace/internal/applicationinventory"
	"lsp-trace/internal/publication"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
	path := filepath.Join(job.Store, "inventory-run-"+job.RunID+".json")
	original, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	fresh := func() bool {
		c := exec.CommandContext(ctx, "/usr/bin/sandbox-exec", "-p", fmt.Sprintf("(version 1)(allow default)(deny network*)(deny process-exec (require-not (literal %q)))", exe), exe, "-test.run=^TestFirstDescribeProcess$", "--", "census", "durable", "status", job.RunID, "--store", job.Store)
		c.Env = append(os.Environ(), "CENSUS_FIRST_DESCRIBE_CHILD=consumer")
		b, e := c.Output()
		return e == nil && bytes.Contains(b, []byte("FIRST_DESCRIBE_LINKED"))
	}
	if !fresh() {
		t.Fatal("fresh status did not confirm genuine link")
	}
	// A second genuine issuance supplies a coherent foreign link rather than a
	// malformed ID. Both successors remain readable in the same durable store.
	other := exec.CommandContext(ctx, cmd.Path, cmd.Args[1:]...)
	other.Env = cmd.Env
	var otherDiag bytes.Buffer
	other.Stderr = &otherDiag
	if _, err := other.Output(); err != nil {
		t.Fatal("second issuer", err, otherDiag.String())
	}
	var otherJob struct{ Store, RunID string }
	if json.NewDecoder(&otherDiag).Decode(&otherJob) != nil || otherJob.RunID == job.RunID || otherJob.Store != job.Store {
		t.Fatal("distinct owner fixture", otherDiag.String())
	}
	otherStatus, err := censusOwnerStatus(s, ctx, otherJob.RunID)
	if err != nil || otherStatus.FirstFolderLink == nil {
		t.Fatal("foreign link not verified", err)
	}
	for _, key := range []string{"TaskID", "RunID", "Producer", "ControllerHead", "ControllerCharge", "ForeignOwner"} {
		t.Run(key, func(t *testing.T) {
			defer os.WriteFile(path, original, 0600)
			var env struct {
				Digest  string
				Content json.RawMessage
			}
			if json.Unmarshal(original, &env) != nil {
				t.Fatal("envelope")
			}
			var from, to string
			switch key {
			case "ForeignOwner":
				x, _ := json.Marshal(l)
				y, _ := json.Marshal(otherStatus.FirstFolderLink)
				from, to = string(x), string(y)
			case "TaskID":
				from = l.TaskID
				to = strings.Repeat("f", len(from))
			case "RunID":
				from = l.RunID
				to = strings.Repeat("f", len(from))
			case "Producer":
				from = l.Producer
				to = "sha256:" + strings.Repeat("f", 64)
			case "ControllerHead":
				from = l.ControllerHead
				to = "sha256:" + strings.Repeat("f", 64)
			case "ControllerCharge":
				a := l.ControllerCharge
				b := a
				b[2]++
				x, _ := json.Marshal(a)
				y, _ := json.Marshal(b)
				from, to = string(x), string(y)
			}
			if bytes.Count(env.Content, []byte(from)) != 1 {
				t.Fatal("substitution fixture", key)
			}
			env.Content = bytes.Replace(env.Content, []byte(from), []byte(to), 1)
			env.Digest = fmt.Sprintf("sha256:%x", sha256.Sum256(env.Content))
			sealed, _ := json.Marshal(env)
			if e := os.WriteFile(path, sealed, 0600); e != nil {
				t.Fatal(e)
			}
			if fresh() {
				t.Fatal("resealed substitution advertised first Describe", key)
			}
		})
	}
	sr, e := publication.OpenRoot(filepath.Join(job.Store, "durable"))
	if e != nil {
		t.Fatal(e)
	}
	defer sr.Close()
	succ := ai.DurableStore{Root: sr, Directory: filepath.Join(job.Store, "durable")}
	for off := 0; off < task.Artifacts[0].Bytes; {
		page, e := succ.Read(ctx, task.RunID, task.TaskID, "input", off, 32768)
		if e != nil || len(page.Data) == 0 {
			t.Fatal("advance read", e)
		}
		off += len(page.Data)
	}
	next, e := succ.Submit(ctx, task.RunID, task.TaskID, task.Role, []byte(task.Contract.Example))
	if e != nil || next.PreviousTaskID != task.TaskID || next.TaskID == task.TaskID || !fresh() {
		t.Fatal("historical link after advancement", e, next.Phase)
	}
	t.Logf("owner discovery allocation write=%d, separate verified controller charge write=%d, linked task=%s", n.Allocated[2], l.ControllerCharge[2], l.TaskID)
}
