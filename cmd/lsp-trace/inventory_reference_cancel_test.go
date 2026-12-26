package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceobject"
	inv "lsp-trace/inventory"
)

type inventoryReferenceRunResult struct {
	code           int
	stdout, stderr string
}

func waitInventoryReferencePeer(marker string, done <-chan inventoryReferenceRunResult, deadline, ticks <-chan time.Time) error {
	exited := func(result inventoryReferenceRunResult) error {
		return fmt.Errorf("reference command exited before controlled peer blocked: code=%d stdout=%q stderr=%q", result.code, result.stdout, result.stderr)
	}
	for {
		// Prefer a captured completion over an already-ready tick or deadline.
		select {
		case result := <-done:
			return exited(result)
		default:
		}
		select {
		case result := <-done:
			return exited(result)
		case <-deadline:
			select {
			case result := <-done:
				return exited(result)
			default:
			}
			return fmt.Errorf("controlled peer never blocked")
		case <-ticks:
			if _, err := os.Stat(marker); err == nil {
				select {
				case result := <-done:
					return exited(result)
				default:
				}
				return nil
			}
		}
	}
}

func TestInventoryReferenceWaitReportsEarlyExit(t *testing.T) {
	// Controlled completion events test the harness, not a fake storage backend.
	done := make(chan inventoryReferenceRunResult, 1)
	done <- inventoryReferenceRunResult{code: 1, stdout: "captured stdout", stderr: "POLICY"}
	deadline := make(chan time.Time, 1)
	deadline <- time.Time{}
	err := waitInventoryReferencePeer(filepath.Join(t.TempDir(), "never-created"), done, deadline, nil)
	if err == nil || !strings.Contains(err.Error(), "code=1") || !strings.Contains(err.Error(), "captured stdout") || !strings.Contains(err.Error(), "POLICY") {
		t.Fatalf("ASSERT_EARLY_EXIT_DIAGNOSTICS: %v", err)
	}
}

func TestInventoryReferenceWaitMarkerAndDeadline(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "blocked")
	if err := os.WriteFile(marker, []byte("blocked"), 0600); err != nil {
		t.Fatal(err)
	}
	ticks := make(chan time.Time, 1)
	ticks <- time.Time{}
	if err := waitInventoryReferencePeer(marker, nil, nil, ticks); err != nil {
		t.Fatal(err)
	}
	done := make(chan inventoryReferenceRunResult, 1)
	done <- inventoryReferenceRunResult{code: 7, stderr: "early terminal"}
	ticks <- time.Time{}
	if err := waitInventoryReferencePeer(marker, done, nil, ticks); err == nil || !strings.Contains(err.Error(), "code=7") {
		t.Fatalf("ASSERT_EXIT_NOT_HIDDEN_BY_MARKER: %v", err)
	}
	deadline := make(chan time.Time, 1)
	deadline <- time.Time{}
	if err := waitInventoryReferencePeer(marker, nil, deadline, nil); err == nil || err.Error() != "controlled peer never blocked" {
		t.Fatalf("ASSERT_DEADLINE_RETAINED: %v", err)
	}
}

func TestInventoryReferenceCancel(t *testing.T) {
	dir := t.TempDir()
	workspace := filepath.Join(dir, "workspace")
	rootPath := filepath.Join(dir, "objects")
	for _, p := range []string{workspace, rootPath} {
		if err := os.Mkdir(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(workspace, "main.go"), []byte("package p\nfunc A() { B() }\nfunc B() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(dir, "blocked")
	configureSourceCensusPeer(t, rootPath)
	t.Setenv("INVENTORY_SOURCE_BLOCK", marker)
	directory := filepath.Join(dir, "inventory")
	options, err := parseCensusCLIOptions([]string{workspace, directory, "--down-depth", "1", "--up-depth", "1"})
	if err != nil {
		t.Fatal(err)
	}
	options, err = resolveCensusDirectoryOptions(options)
	if err != nil {
		t.Fatal(err)
	}
	config, err := censusSourceConfig(options)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, "inventory.json")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan inventoryReferenceRunResult, 1)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		var out, stderr bytes.Buffer
		code := runCensusDirectory(ctx, directory, config, &out, &stderr)
		done <- inventoryReferenceRunResult{code: code, stdout: out.String(), stderr: stderr.String()}
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-finished:
		case <-time.After(5 * time.Second):
			t.Error("reference command cleanup did not join")
		}
	})
	deadline := time.After(5 * time.Second)
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	if err := waitInventoryReferencePeer(marker, done, deadline, tick.C); err != nil {
		t.Fatal(err)
	}
	// The real provider is now blocked, and startup still owns admission.
	_, unexpectedRelease, busyErr := inventoryAdmit(path)
	if unexpectedRelease != nil {
		_ = unexpectedRelease()
	}
	if !errors.Is(busyErr, errInventoryBusy) {
		t.Fatal("blocked acquisition released admission", busyErr)
	}
	cancel()
	select {
	case result := <-done:
		if result.code == 0 {
			t.Fatalf("canceled reference acquisition succeeded: code=%d stdout=%q stderr=%q", result.code, result.stdout, result.stderr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("reference cancellation leaked provider/root lifetime")
	}
	inventoryExpectReleased(t, path)
	_, release, err := inventoryAdmit(path)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	root, err := publication.OpenRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	store, err := sourceobject.NewUnbounded(root)
	if err != nil {
		t.Fatal(err)
	}
	deps := inv.ReferenceDependencies{Artifacts: root, Objects: store}
	owner, err := inv.ReopenReference(path, deps)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var e referenceTestEnvelope
	if err = json.Unmarshal(raw, &e); err != nil {
		t.Fatal(err)
	}
	view, err := owner.Read(e.State.Run, inv.Selection{Structure: true})
	if err != nil {
		t.Fatal(err)
	}
	if view.Status != "canceled" || view.ReferenceEvidence == nil || view.ReferenceEvidence.Failure == "" || view.Coverage.EvidenceRecords != 0 {
		t.Fatalf("partial reference observation lost or admitted: %+v", view)
	}
	if view.Source != nil || view.ReferenceValidation != "PARTIAL_LOCAL_CORRESPONDENCE_VALIDATED; GLOBAL_REPLAY_NOT_COMPLETED" || len(view.ReferenceContentVerified) != 0 {
		t.Fatal("partial view overclaimed validation")
	}
	if e.State.Batch.Source != nil || e.State.Batch.Reference == nil {
		t.Fatal("partial carrier embedded in state")
	}
}
