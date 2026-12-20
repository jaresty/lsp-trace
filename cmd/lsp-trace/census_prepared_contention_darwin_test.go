//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"syscall"
	"testing"
	"time"

	ai "lsp-trace/internal/applicationinventory"
	"lsp-trace/internal/publication"
)

func preparedContentionFault(fault string) bool {
	switch fault {
	case "claim-lock-busy", "claim-retirement-quota-busy", "claim-staging-quota-busy", "observed-lock-busy", "task-head-lock-busy", "acceptance-lock-busy", "owner-link-lock-busy", "owner-link-quota-busy":
		return true
	}
	return false
}

// Exercises the real prepare-describe entry with caller-owned cancellation.
// The existing owner-link fault holds its real CAS inode; observed contention
// holds the same controller inode used by the original fixture.
func verifyPreparedLockContention(t *testing.T, fault, store, owner, head string, run func([]string) ([]byte, error)) ([]byte, bool) {
	t.Helper()
	read := func(path string) []byte {
		b, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	type ownerState struct {
		Status               string
		TerminalHandoffSpent bool
		Used, Work, Limit    uint64
		TerminalHandoffEnd   int64
		FirstFolderLink      *struct{ RunID, TaskID string }
	}
	ownerPath := filepath.Join(store, "inventory-run-"+owner+".json")
	readOwner := func() ownerState {
		var env struct{ Content ownerState }
		if err := json.Unmarshal(read(ownerPath), &env); err != nil {
			t.Fatal(err)
		}
		return env.Content
	}
	before := readOwner()
	parent := filepath.Join(store, "first-folder-"+owner, "folder-controller", "inventory-successor/heads/private/v2/current")
	selected, e := filepath.Glob(filepath.Join(parent, "*.json"))
	if e != nil || len(selected) != 1 {
		t.Fatalf("controller: %v %v", selected, e)
	}
	type ledger struct {
		Charged     map[string]uint64 `json:"cumulative_charged"`
		Windows     uint64            `json:"consumed_windows"`
		Disposition string            `json:"disposition"`
		Reservation string            `json:"reservation_prefix_selector"`
	}
	var prepaid ledger
	if json.Unmarshal(read(selected[0]), &prepaid) != nil || prepaid.Disposition != "PENDING" {
		t.Fatal("missing prepaid controller")
	}
	control := t.TempDir()
	t.Setenv("LSP_TRACE_FIXTURE_LOCK_CONTROL", control)
	initialClaim := fault == "claim-lock-busy" || fault == "claim-retirement-quota-busy" || fault == "claim-staging-quota-busy"
	var lock *os.File
	if fault == "observed-lock-busy" || fault == "claim-lock-busy" || fault == "claim-retirement-quota-busy" {
		lockParent, lockName := parent, ".lsp-trace-candidate-publication.lock"
		if initialClaim {
			lockParent = store
		}
		if fault == "claim-retirement-quota-busy" {
			lockName = ".storage-quota-v1"
		}
		lock, e = os.OpenFile(filepath.Join(lockParent, lockName), os.O_RDWR, 0)
		if e != nil {
			t.Fatal(e)
		}
		defer lock.Close()
		if e = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
			t.Fatal(e)
		}
		defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	}
	root, e := publication.OpenRoot(store)
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ctx = publication.WithPreparationQuotaLockWait(ctx, 10*time.Millisecond)
	type result struct {
		body []byte
		err  error
		code int
	}
	done := make(chan result, 1)
	go func() {
		var out bytes.Buffer
		var failure error
		code := consumePreparedTerminal(ctx, ai.DurableStore{Root: root, Directory: store}, owner, head, "prepare-describe", nil, &out, func(err error) int { failure = err; return 1 })
		done <- result{out.Bytes(), failure, code}
	}()
	// Await the exact held seam, not a guessed amount of preparation time.
	watchdog := time.NewTimer(15 * time.Second)
	defer watchdog.Stop()
	for {
		ready := false
		if lock != nil && initialClaim {
			ready = true // The exact initial-claim inode is already held.
		} else if lock != nil {
			receipts, err := filepath.Glob(filepath.Join(store, "durable", "inventory-accepted-*.receipt"))
			if err != nil {
				t.Fatal(err)
			}
			ready = len(receipts) == 1
		} else {
			_, err := os.Stat(filepath.Join(control, "acquired"))
			ready = err == nil
		}
		if ready {
			break
		}
		select {
		case r := <-done:
			t.Fatalf("returned before held seam: code=%d err=%v body=%s", r.code, r.err, r.body)
		case <-watchdog.C:
			t.Fatal("test watchdog: held seam not reached")
		case <-time.After(time.Millisecond):
		}
	}
	select {
	case r := <-done:
		t.Fatalf("uncanceled held lock returned before release: code=%d err=%v body=%s", r.code, r.err, r.body)
	case <-time.After(400 * time.Millisecond):
	}
	canceled := os.Getenv("LSP_TRACE_FIXTURE_LOCK_CANCEL") == "1"
	if canceled {
		cancel()
	} else if lock != nil {
		if e = syscall.Flock(int(lock.Fd()), syscall.LOCK_UN); e != nil {
			t.Fatal(e)
		}
	} else if e = os.WriteFile(filepath.Join(control, "release"), nil, 0600); e != nil {
		t.Fatal(e)
	}
	var r result
	select {
	case r = <-done:
	case <-watchdog.C:
		t.Fatal("test watchdog: released/canceled operation did not return")
	}
	after := readOwner()
	var observed ledger
	if json.Unmarshal(read(selected[0]), &observed) != nil || !reflect.DeepEqual(prepaid.Charged, observed.Charged) || prepaid.Windows != observed.Windows || prepaid.Reservation != observed.Reservation {
		t.Fatalf("controller funding changed: %+v -> %+v", prepaid, observed)
	}
	wantSpent := !(canceled && initialClaim)
	if after.TerminalHandoffSpent != wantSpent || after.Used != before.Used || after.Work != before.Work || after.Limit != before.Limit || after.TerminalHandoffEnd != 0 {
		t.Fatalf("owner custody/funding changed: %+v -> %+v", before, after)
	}
	accepted, e := filepath.Glob(filepath.Join(store, "durable", "inventory-accepted-*.receipt"))
	wantAccepted := 1
	if canceled && (initialClaim || fault == "task-head-lock-busy" || fault == "acceptance-lock-busy") {
		wantAccepted = 0
	}
	if e != nil || len(accepted) != wantAccepted {
		t.Fatalf("exactly one accepted private child required: %v %v", accepted, e)
	}
	if !canceled {
		var task ai.DurableTask
		if r.err != nil || r.code != 0 || json.Unmarshal(r.body, &task) != nil || task.Status != "PENDING" || task.Phase != "PrepareInputs" || after.Status != "LINKED" || after.FirstFolderLink == nil || after.FirstFolderLink.RunID != task.RunID || after.FirstFolderLink.TaskID != task.TaskID || observed.Disposition != "OBSERVED" {
			t.Fatalf("release did not commit/link exact child: %+v %v %s", after, r.err, r.body)
		}
		t.Logf("%s: held beyond 250ms; release committed OBSERVED and one linked child", fault)
		return r.body, false
	}
	want := "PENDING"
	if fault == "owner-link-lock-busy" || fault == "owner-link-quota-busy" {
		want = "OBSERVED"
	}
	if !errors.Is(r.err, context.Canceled) || r.code != 1 || len(r.body) != 0 || after.FirstFolderLink != nil || after.Status != "CLAIMED" || observed.Disposition != want {
		t.Fatalf("cancellation not truthful/spent/private: code=%d err=%v body=%s owner=%+v controller=%+v", r.code, r.err, r.body, after, observed)
	}
	heads, err := filepath.Glob(filepath.Join(store, "durable", "inventory-run-*.json"))
	wantHeads := 1
	if initialClaim || fault == "task-head-lock-busy" {
		wantHeads = 0
	}
	if err != nil || len(heads) != wantHeads {
		t.Fatalf("private child heads: %v %v", heads, err)
	}
	if wantHeads == 0 {
		return nil, true
	}
	var envelope struct {
		Content struct{ RunID, TaskID string }
	}
	if json.Unmarshal(read(heads[0]), &envelope) != nil || envelope.Content.RunID == "" || envelope.Content.TaskID == "" {
		t.Fatal("missing private child")
	}
	child := envelope.Content
	childPath := heads[0]
	unchanged := read(childPath)
	for _, op := range [][]string{{"task", child.RunID, child.TaskID}, {"read", child.RunID, child.TaskID, "input", "0", "256"}, {"submit", child.RunID, child.TaskID, "interpreter"}} {
		argv := append(append([]string{"lsp-trace", "census", "durable"}, op...), "--publication-root", store)
		if out, err := run(argv); err == nil || !bytes.Contains(out, []byte(`"reason":"RUN_UNAVAILABLE"`)) {
			t.Fatalf("unlinked child admitted %s: %v %s", op[0], err, out)
		}
	}
	if !bytes.Equal(unchanged, read(childPath)) {
		t.Fatal("unlinked child mutated")
	}
	t.Logf("%s: caller canceled while held; spent, unchanged funding, no advertised usable child", fault)
	return nil, true
}
