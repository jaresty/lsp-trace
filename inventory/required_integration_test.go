package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// This peer only measures native commands. Baseline and candidate run the same
// guard; admission, body validation and accepted retry are measured separately.
func init() {
	if os.Getenv("INVENTORY_REQUIRED_COUNT") != "1" {
		return
	}
	cmd := exec.Command(os.Getenv("INVENTORY_REQUIRED_GIT"), os.Args[1:]...)
	cmd.Stdin = os.Stdin
	cmd.Stderr = os.Stderr
	raw, err := cmd.Output()
	f, e := os.OpenFile(os.Getenv("INVENTORY_REQUIRED_LOG"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if e != nil {
		os.Exit(101)
	}
	if json.NewEncoder(f).Encode(os.Args[1:]) != nil {
		os.Exit(102)
	}
	if f.Close() != nil {
		os.Exit(103)
	}
	_, _ = os.Stdout.Write(raw)
	if err != nil {
		os.Exit(104)
	}
	os.Exit(0)
}
func requiredInventoryCounter(t *testing.T) func() [][]string {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, name := range []string{"git", "git.exe"} {
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0700); err != nil {
			t.Fatal(err)
		}
	}
	log := filepath.Join(dir, "calls.jsonl")
	t.Setenv("INVENTORY_REQUIRED_COUNT", "1")
	t.Setenv("INVENTORY_REQUIRED_GIT", git)
	t.Setenv("INVENTORY_REQUIRED_LOG", log)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func() [][]string {
		raw, err := os.ReadFile(log)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			t.Fatal(err)
		}
		var out [][]string
		for _, line := range bytes.Split(bytes.TrimSpace(raw), []byte{'\n'}) {
			var args []string
			if err := json.Unmarshal(line, &args); err != nil {
				t.Fatal(err)
			}
			out = append(out, args)
		}
		return out
	}
}
func TestRequiredIntegrationCounts(t *testing.T) {
	owner, run, deps, task, answer, objects := submissionFixture(t)
	ctx := context.Background()
	// Explicitly require all available fixture members, not all invocation sources.
	for _, m := range owner.state.Partition.Members {
		if m.Source != nil {
			answer.ReferenceMembers = append(answer.ReferenceMembers, m.ID)
		}
	}
	calls := requiredInventoryCounter(t)
	start := time.Now()
	reader, err := owner.referenceReader(ctx)
	if err != nil {
		t.Fatal(err)
	}
	admission := len(calls())
	t.Logf("MEASURE admission native=%d duration=%s", admission, time.Since(start))
	tracker := &bodyScopeObjects{ReferenceObjects: deps.Objects}
	reader.deps.Objects = tracker
	items, groups, err := replayWithGroups(owner.state)
	if err != nil {
		t.Fatal(err)
	}
	start = time.Now()
	if err := reader.validateSubmission(items, groups, task.ID, answer); err != nil {
		t.Fatal(err)
	}
	bodies := len(calls()) - admission
	selected, err := reader.groupSelector(task.Evidence)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, id := range append(append([]string{}, selected.Members...), answer.ReferenceMembers...) {
		ids[id] = true
	}
	want := 0
	for id := range ids {
		m, err := reader.member(id)
		if err != nil {
			t.Fatal(err)
		}
		if m.Source != nil && m.Status != "UNAVAILABLE" {
			want++
		}
	}
	if tracker.calls != want {
		t.Fatalf("body replay count=%d want=%d", tracker.calls, want)
	}
	t.Logf("MEASURE body native=%d replays=%d duration=%s", bodies, tracker.calls, time.Since(start))
	if _, err := owner.Submit(ctx, run, task.ID, task.Revision, answer); err != nil {
		t.Fatal(err)
	}
	before := len(calls())
	reads := len(objects.reads)
	disk, err := os.ReadFile(owner.path)
	if err != nil {
		t.Fatal(err)
	}
	state := clone(owner.state)
	duplicate, err := owner.Submit(ctx, run, task.ID, task.Revision, answer)
	if err != nil || !duplicate.Duplicate || len(calls()) != before || len(objects.reads) != reads {
		t.Fatal("retry performed dependency/native I/O", err)
	}
	after, err := os.ReadFile(owner.path)
	if err != nil || !bytes.Equal(disk, after) || !reflect.DeepEqual(state, owner.state) {
		t.Fatal("retry changed state", err)
	}
	// Commands reading blobs must remain finite selected reads, never a daemon.
	for _, args := range calls() {
		for _, arg := range args {
			if strings.Contains(arg, "--batch-command") {
				t.Fatal("unexpected persistent protocol")
			}
		}
	}
	t.Log("ASSERT P2 replay count and exact retry zero I/O")
}
