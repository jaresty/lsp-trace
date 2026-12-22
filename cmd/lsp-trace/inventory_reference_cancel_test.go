package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceobject"
	inv "lsp-trace/inventory"
)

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
	c := inventorySourceConfig{Workspace: workspace, Roots: []string{"."}, DownDepth: 1, UpDepth: 1, Command: os.Args[0], Args: []string{"-test.run=^TestInventorySourcePeer$"}, Env: []string{"INVENTORY_SOURCE_PEER=1", "INVENTORY_SOURCE_BLOCK=" + marker}}
	raw, _ := json.Marshal(c)
	input := filepath.Join(dir, "config.json")
	if err := os.WriteFile(input, raw, 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "snapshot.json")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan int, 1)
	go func() {
		var out, err bytes.Buffer
		done <- runInventory(ctx, []string{"--artifact-store", rootPath, "source-start", path, input}, nil, &out, &err)
	}()
	deadline := time.After(5 * time.Second)
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
waiting:
	for {
		select {
		case <-deadline:
			t.Fatal("controlled peer never blocked")
		case <-tick.C:
			if _, err := os.Stat(marker); err == nil {
				break waiting
			}
		}
	}
	cancel()
	select {
	case code := <-done:
		if code == 0 {
			t.Fatal("canceled reference acquisition succeeded")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("reference cancellation leaked provider/root lifetime")
	}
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
	raw, err = os.ReadFile(path)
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
