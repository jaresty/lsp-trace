package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	inv "lsp-trace/inventory"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

type inventoryOutputBarrier struct {
	entered, release chan struct{}
	once             sync.Once
	bytes.Buffer
}

func (b *inventoryOutputBarrier) Write(p []byte) (int, error) {
	b.once.Do(func() { close(b.entered); <-b.release })
	return b.Buffer.Write(p)
}

func TestInventoryWriterGuardLifetime(t *testing.T) {
	dir, _ := workCLIFixture(t)
	out := &inventoryOutputBarrier{entered: make(chan struct{}), release: make(chan struct{})}
	var stderr bytes.Buffer
	done := make(chan int, 1)
	bundle := filepath.Join(t.TempDir(), "claim")
	go func() {
		done <- runInventoryWithQuestion(context.Background(), []string{"read", dir, "--worker", "first", "--request", "first", "--out", bundle}, nil, out, &stderr, nil)
	}()
	select {
	case <-out.entered: // Claim is committed; writer still owns the output lifetime.
	case code := <-done:
		t.Fatalf("writer ended before output: %d %s", code, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(bundle, "claim.json")); err != nil {
		t.Error("bundle not published before stdout", err)
	}
	code, _, diagnostic := invokeWorkCLI(t, []string{"read", dir}, "")
	if code != 0 {
		t.Error("committed snapshot read blocked", diagnostic)
	}
	code, _, diagnostic = invokeWorkCLI(t, []string{"read", dir, "--worker", "second", "--request", "second"}, "")
	if code != 1 || !strings.Contains(diagnostic, errInventoryBusy.Error()) {
		t.Error("writer guard ended before output", diagnostic)
	}
	close(out.release)
	if code := <-done; code != 0 {
		t.Fatal(code, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "inventory.json.inventory-writer")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("guard not released", err)
	}
	var first, second inventoryWorkResult
	if err := json.Unmarshal(out.Bytes(), &first); err != nil || first.Assignment == nil {
		t.Fatal("missing first assignment", err)
	}
	code, raw, diagnostic := invokeWorkCLI(t, []string{"read", dir, "--worker", "second", "--request", "second"}, "")
	if code != 0 || json.Unmarshal(raw, &second) != nil || second.Assignment == nil || second.Assignment.Task == first.Assignment.Task {
		t.Fatal("second writer lost first claim", code, diagnostic)
	}
	code, raw, diagnostic = invokeWorkCLI(t, []string{"read", dir, "--worker", "first", "--request", "first"}, "")
	var retry inventoryWorkResult
	if code != 0 || json.Unmarshal(raw, &retry) != nil || retry.Assignment == nil || retry.Assignment.ID != first.Assignment.ID {
		t.Fatal("first claim lost", code, diagnostic)
	}
}

// The held guard is deterministic: readers must neither acquire nor remove it.
func TestInventoryReadersWithWriterGuard(t *testing.T) {
	dir, run := workCLIFixture(t)
	code, raw, stderr := invokeWorkCLI(t, []string{"read", dir, "--worker", "author", "--request", "initial"}, "")
	var work inventoryWorkResult
	if code != 0 || json.Unmarshal(raw, &work) != nil || work.Assignment == nil {
		t.Fatal(code, stderr, string(raw))
	}
	task := work.Assignment.Task
	// Reserve the remaining fixture tasks, then persist a waiting outcome. Both
	// a new waiting request and its exact retry still require writer admission.
	for i := 0; i < 3; i++ {
		worker := fmt.Sprintf("reserved-%d", i)
		if code, _, stderr := invokeWorkCLI(t, []string{"read", dir, "--worker", worker, "--request", worker}, ""); code != 0 {
			t.Fatal(stderr)
		}
	}
	code, raw, stderr = invokeWorkCLI(t, []string{"read", dir, "--worker", "waiting", "--request", "waiting"}, "")
	if code != 0 || !bytes.Contains(raw, []byte(`"Disposition": "waiting"`)) {
		t.Fatal("waiting control", code, stderr, string(raw))
	}
	assignment := []string{"assignment", dir, string(run), string(task.ID), fmt.Sprint(task.Revision), string(task.Evidence), task.Kind, "--size", "1"}
	selection, _ := json.Marshal(inv.Selection{Packet: &inv.PacketRequest{Task: task, Page: inv.PageRequest{Size: 1}}})
	path, release, err := inventoryAdmit(filepath.Join(dir, "inventory.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := release(); err != nil {
			t.Error(err)
		}
	}()
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	snapshotInfo, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	guard, err := os.Stat(path + ".inventory-writer")
	if err != nil {
		t.Fatal(err)
	}
	unchanged := func(t *testing.T) {
		t.Helper()
		after, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatal("reader changed snapshot", err)
		}
		snapshotNow, err := os.Stat(path)
		if err != nil || !os.SameFile(snapshotInfo, snapshotNow) || !snapshotInfo.ModTime().Equal(snapshotNow.ModTime()) {
			t.Fatal("reader republished snapshot", err)
		}
		now, err := os.Stat(path + ".inventory-writer")
		if err != nil || !os.SameFile(guard, now) {
			t.Fatal("reader changed guard", err)
		}
	}
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"summary", []string{"read", dir}},
		{"packet", []string{"read", dir, string(selection)}},
		{"assignment", assignment},
		{"assignment-export", append(append([]string(nil), assignment...), "--out", filepath.Join(t.TempDir(), "export"))},
		{"browse", []string{"browse", dir, string(run)}},
		{"references", []string{"export-references", dir, string(run)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, raw, stderr := invokeWorkCLI(t, tc.args, "")
			if code != 0 || len(raw) == 0 {
				t.Errorf("read blocked by writer guard: code=%d stderr=%s", code, stderr)
			}
			unchanged(t)
		})
	}
	t.Run("aliases", func(t *testing.T) {
		alias := filepath.Join(t.TempDir(), "alias")
		if err := os.Symlink(dir, alias); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		if code, _, stderr := invokeWorkCLI(t, []string{"read", alias, string(selection)}, ""); code != 0 {
			t.Error("directory alias", stderr)
		}
		snapshotAlias := t.TempDir()
		if err := os.Symlink(path, filepath.Join(snapshotAlias, "inventory.json")); err != nil {
			t.Fatal(err)
		}
		if code, _, stderr := invokeWorkCLI(t, []string{"read", snapshotAlias, string(selection)}, ""); code != 0 {
			t.Error("snapshot alias", stderr)
		}
		if code, _, stderr := invokeWorkCLI(t, []string{"read", snapshotAlias, "--worker", "alias", "--request", "alias"}, ""); code != 1 || !strings.Contains(stderr, errInventoryBusy.Error()) {
			t.Error("mutation alias bypassed guard", code, stderr)
		}
		unchanged(t)
	})
	t.Run("relationship", func(t *testing.T) {
		var out, stderr bytes.Buffer
		code := runInventoryWithQuestion(context.Background(), []string{"read", dir}, nil, &out, &stderr, &relationshipQuestion{Directory: dir, Verb: "callees", Name: "F0", Size: 1})
		if code != 1 || !strings.Contains(stderr.String(), "UNAVAILABLE:") || strings.Contains(stderr.String(), errInventoryBusy.Error()) {
			t.Errorf("capture relationship disposition changed or was blocked by writer guard: %d %s", code, stderr.String())
		}
		unchanged(t)
	})
	t.Run("concurrent-packets", func(t *testing.T) {
		start := make(chan struct{})
		results := make(chan string, 4)
		var wg sync.WaitGroup
		for i := 0; i < 4; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				var out, stderr bytes.Buffer
				code := runInventoryWithQuestion(context.Background(), []string{"read", dir, string(selection)}, nil, &out, &stderr, nil)
				if code != 0 {
					results <- fmt.Sprintf("%d %s", code, stderr.String())
				}
			}()
		}
		close(start)
		wg.Wait()
		close(results)
		for result := range results {
			t.Error("concurrent reader failed:", result)
		}
		unchanged(t)
	})
	description := `{"verdict":"COMPLETE","target_role":"Controlled community","consumer_need":{"status":"UNRESOLVED","value":""},"provided_behavior":{"value":"Controlled behavior","consumer_relative":false},"boundary_contribution":"Controlled boundary","limitations":["Not semantic acceptance"]}`
	answer, _ := json.Marshal(inv.Answer{Assignment: work.Assignment.ID, Actor: "author", Description: []byte(description)})
	mutations := []struct {
		name  string
		args  []string
		input string
	}{
		{"worker", []string{"read", dir, "--worker", "other", "--request", "other"}, ""},
		{"worker-retry", []string{"read", dir, "--worker", "author", "--request", "initial"}, ""},
		{"waiting-retry", []string{"read", dir, "--worker", "waiting", "--request", "waiting"}, ""},
		{"release", []string{"release", dir, string(run), work.Assignment.ID, "author"}, ""},
		{"respond", []string{"respond", dir, string(run), string(task.ID), fmt.Sprint(task.Revision), "author", "describe", "-", "--assignment", work.Assignment.ID}, description},
		{"submit", []string{"submit", dir, string(run), string(task.ID), fmt.Sprint(task.Revision), "author", "-"}, string(answer)},
		{"cancel", []string{"cancel", dir, string(run)}, ""},
	}
	for _, tc := range mutations {
		t.Run(tc.name, func(t *testing.T) {
			code, raw, stderr := invokeWorkCLI(t, tc.args, tc.input)
			if code != 1 || len(raw) != 0 || !strings.Contains(stderr, errInventoryBusy.Error()) {
				t.Errorf("mutation bypassed guard: code=%d stderr=%s stdout-bytes=%d", code, stderr, len(raw))
			}
			unchanged(t)
		})
	}
	t.Run("admission-order", func(t *testing.T) {
		corrupt := []byte(`{"invalid":"snapshot"}`)
		if err := os.WriteFile(path, corrupt, 0600); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := os.WriteFile(path, before, 0600); err != nil {
				t.Error(err)
			}
		}()
		for _, tc := range mutations {
			code, raw, stderr := invokeWorkCLI(t, tc.args, tc.input)
			if code != 1 || len(raw) != 0 || !strings.Contains(stderr, errInventoryBusy.Error()) {
				t.Errorf("%s reopened before writer admission: %d %s", tc.name, code, stderr)
			}
		}
		code, raw, stderr := invokeWorkCLI(t, []string{"read", dir}, "")
		if code != 1 || len(raw) != 0 || strings.Contains(stderr, errInventoryBusy.Error()) {
			t.Errorf("read bypassed snapshot admission: %d %s", code, stderr)
		}
		after, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(corrupt, after) {
			t.Fatal("failed admission changed snapshot", err)
		}
		now, err := os.Stat(path + ".inventory-writer")
		if err != nil || !os.SameFile(guard, now) {
			t.Fatal("failed admission changed guard", err)
		}
	})
}
