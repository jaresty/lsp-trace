package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	inv "lsp-trace/inventory"
)

func inventoryExpectBusy(t *testing.T, p *inventoryCLIProcess) {
	t.Helper()
	code, _, diagnostic := p.finish()
	if code == 0 || !strings.Contains(diagnostic, "snapshot busy") {
		t.Fatalf("expected process admission refusal, exit=%d: %s", code, diagnostic)
	}
}
func inventoryExpectSuccess(t *testing.T, p *inventoryCLIProcess) string {
	t.Helper()
	code, raw, diagnostic := p.finish()
	if code != 0 {
		t.Fatal(diagnostic)
	}
	return raw
}
func inventoryExpectReleased(t *testing.T, path string) {
	t.Helper()
	if _, e := os.Lstat(path + ".inventory-writer"); !errors.Is(e, os.ErrNotExist) {
		t.Fatalf("writer guard not released: %v", e)
	}
}

func TestInventoryCLIWriterCancelSubmit(t *testing.T) {
	t.Run("submit then cancel", func(t *testing.T) {
		path, run, task := inventoryProcessFixture(t)
		answer := inventoryProcessAnswer("accepted")
		first := inventoryStartProcess(t, "output", answer, inventorySubmitArgs(path, run, task)...)
		first.barrier(t)
		inventoryExpectBusy(t, inventoryStartProcess(t, "", nil, "cancel", path, string(run)))
		first.resume(t)
		receipt := inventoryAccepted(t, first)
		inventoryExpectSuccess(t, inventoryStartProcess(t, "", nil, "cancel", path, string(run)))
		o := inventoryCanonicalOwner(t, path)
		v, e := o.Read(run, inv.Selection{Evidence: []inv.EvidenceRef{task.Evidence}})
		if e != nil || v.Status != "canceled" || v.Items[0].Candidate == nil || !bytes.Equal(v.Items[0].Candidate.Description, answer.Description) {
			t.Fatalf("cancel lost accepted submission: %v", e)
		}
		answer.Actor = "controlled-author"
		r, e := o.Submit(t.Context(), run, receipt.Task, receipt.Revision, answer)
		if e != nil || !r.Duplicate {
			t.Fatal("cancel lost receipt", e)
		}
		inventoryExpectReleased(t, filepath.Join(path, "inventory.json"))
	})
	t.Run("cancel then submit", func(t *testing.T) {
		path, run, task := inventoryProcessFixture(t)
		first := inventoryStartProcess(t, "output", nil, "cancel", path, string(run))
		first.barrier(t)
		inventoryExpectBusy(t, inventoryStartProcess(t, "", inventoryProcessAnswer("late"), inventorySubmitArgs(path, run, task)...))
		first.resume(t)
		inventoryExpectSuccess(t, first)
		code, _, diagnostic := inventoryStartProcess(t, "", inventoryProcessAnswer("late"), inventorySubmitArgs(path, run, task)...).finish()
		if code == 0 || !strings.Contains(diagnostic, "canceled") {
			t.Fatal("canceled snapshot accepted submit", diagnostic)
		}
		inventoryExpectReleased(t, filepath.Join(path, "inventory.json"))
	})
}

func TestInventoryCLIWriterStartAndErrors(t *testing.T) {
	raw, err := os.ReadFile(inventorySourceFixtureConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	var config inventorySourceConfig
	if err := json.Unmarshal(raw, &config); err != nil {
		t.Fatal(err)
	}
	configureSourceCensusPeer(t, t.TempDir())
	path := filepath.Join(t.TempDir(), "inventory")
	args := []string{"census", config.Workspace, path, "--down-depth", "1", "--up-depth", "1"}
	first := inventoryStartProcess(t, "output", nil, args...)
	first.barrier(t)
	// Startup output is still within admission. Continuation must observe busy;
	// a second census separately refuses the already-created directory.
	inventoryExpectBusy(t, inventoryStartProcess(t, "", nil, "read", path))
	first.resume(t)
	inventoryExpectSuccess(t, first)
	before, e := os.ReadFile(filepath.Join(path, "inventory.json"))
	if e != nil {
		t.Fatal(e)
	}
	code, _, diagnostic := inventoryStartProcess(t, "", nil, args...).finish()
	if code == 0 || !strings.Contains(diagnostic, "exists") {
		t.Fatal("existing start accepted", diagnostic)
	}
	after, e := os.ReadFile(filepath.Join(path, "inventory.json"))
	if e != nil || !bytes.Equal(before, after) {
		t.Fatal("existing destination overwritten", e)
	}
	inventoryExpectReleased(t, filepath.Join(path, "inventory.json"))
	// Rejected answers release admission without spending a task/revision.
	path, run, task := inventoryProcessFixture(t)
	bad := inv.Answer{Review: &inv.Decision{Candidate: "wrong", Approve: true, Reason: "wrong task kind"}}
	code, _, _ = inventoryStartProcess(t, "", bad, inventorySubmitArgs(path, run, task)...).finish()
	if code == 0 {
		t.Fatal("invalid review accepted")
	}
	inventoryExpectReleased(t, filepath.Join(path, "inventory.json"))
	// EOF is cancellation of the test rendezvous, not permission to continue.
	// The following valid submission must still own the original revision.
	unreleased := inventoryStartProcess(t, "input", inventoryProcessAnswer("must not commit"), inventorySubmitArgs(path, run, task)...)
	unreleased.barrier(t)
	if err := unreleased.gate.Close(); err != nil {
		t.Fatal(err)
	}
	if code, output, diagnostic := unreleased.finish(); code == 0 || !strings.HasPrefix(output, "--- FAIL: TestInventoryCLIProcessHelper") || !strings.Contains(diagnostic, "invalid gate release: EOF") {
		t.Fatal("closed release pipe did not fail at the gate", code, output, diagnostic)
	}
	inventoryExpectReleased(t, filepath.Join(path, "inventory.json"))
	inventoryAccepted(t, inventoryStartProcess(t, "", inventoryProcessAnswer("after error"), inventorySubmitArgs(path, run, task)...))
	inventoryExpectReleased(t, filepath.Join(path, "inventory.json"))
}

func TestInventoryCLIWriterCrashGuard(t *testing.T) {
	path, run, task := inventoryProcessFixture(t)
	answer := inventoryProcessAnswer("committed before process crash")
	first := inventoryStartProcess(t, "output", answer, inventorySubmitArgs(path, run, task)...)
	first.barrier(t)
	if err := first.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := first.finish(); code == 0 {
		t.Fatal("killed process unexpectedly succeeded")
	}
	inventoryExpectBusy(t, inventoryStartProcess(t, "", answer, inventorySubmitArgs(path, run, task)...))
	// This test knows the only admitted process has exited. Production recovery
	// requires the operator to establish the same fact, never an age heuristic.
	if err := os.Remove(filepath.Join(path, "inventory.json.inventory-writer")); err != nil {
		t.Fatal(err)
	}
	raw := inventoryExpectSuccess(t, inventoryStartProcess(t, "", answer, inventorySubmitArgs(path, run, task)...))
	var result struct{ Receipt *inv.Receipt }
	if err := json.Unmarshal([]byte(raw), &result); err != nil || result.Receipt == nil || !result.Receipt.Duplicate {
		t.Fatal("committed update not preserved across manual recovery", err)
	}
	inventoryExpectReleased(t, filepath.Join(path, "inventory.json"))
}

func TestInventoryCLIWriterAliasesAndUncertainGuard(t *testing.T) {
	path, run, task := inventoryProcessFixture(t)
	aliasDir := filepath.Join(t.TempDir(), "alias")
	if e := os.Symlink(filepath.Dir(path), aliasDir); e != nil {
		t.Fatal(e)
	}
	// A different directory whose inventory.json aliases the same snapshot
	// must collide too; a directory-only CLI does not take file arguments.
	aliasSnapshotDirectory := t.TempDir()
	if e := os.Symlink(filepath.Join(path, "inventory.json"), filepath.Join(aliasSnapshotDirectory, "inventory.json")); e != nil {
		t.Fatal(e)
	}
	first := inventoryStartProcess(t, "output", inventoryProcessAnswer("winner"), inventorySubmitArgs(path, run, task)...)
	first.barrier(t)
	// The checkout and test temp directory can be on different Windows drives.
	// Exercise a genuine relative alias from the inventory directory's parent.
	t.Chdir(filepath.Dir(path))
	relative := filepath.Base(path)
	var e error
	for _, alias := range []string{filepath.Join(aliasDir, filepath.Base(path)), aliasSnapshotDirectory, relative} {
		inventoryExpectBusy(t, inventoryStartProcess(t, "", inventoryProcessAnswer("loser"), inventorySubmitArgs(alias, run, task)...))
		// Read uses Reopen, which may write interruption state, so it participates too.
		inventoryExpectBusy(t, inventoryStartProcess(t, "", nil, "read", alias, string(run)))
	}
	first.resume(t)
	inventoryAccepted(t, first)
	inventoryExpectReleased(t, filepath.Join(path, "inventory.json"))
	guard := filepath.Join(path, "inventory.json.inventory-writer")
	marker := []byte("uncertain owner; must not be erased automatically")
	if e = os.WriteFile(guard, marker, 0600); e != nil {
		t.Fatal(e)
	}
	inventoryExpectBusy(t, inventoryStartProcess(t, "", nil, "cancel", aliasSnapshotDirectory, string(run)))
	got, e := os.ReadFile(guard)
	if e != nil || !bytes.Equal(got, marker) {
		t.Fatal("uncertain guard changed", e)
	}
	// Explicit test/operator cleanup after every process is known to have stopped.
	if e = os.Remove(guard); e != nil {
		t.Fatal(e)
	}
	inventoryExpectSuccess(t, inventoryStartProcess(t, "", nil, "read", aliasSnapshotDirectory, string(run)))
}
