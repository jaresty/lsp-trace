package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"lsp-trace/internal/sourceobject"
	inv "lsp-trace/inventory"
)

// Exercise the actual CLI selection of the one-shot reopen/delivery path for
// claims, ordinary reads, assignment exports and reference exports. The inventory
// package's TestReadOperationSingleAdmission pins its expensive-admission count.
func TestInventoryReadOperationDelivery(t *testing.T) {
	dir, run := workCLIFixture(t)
	claimDirectory := filepath.Join(t.TempDir(), "claim")
	code, raw, stderr := invokeWorkCLI(t, []string{"read", dir, "--worker", "author", "--request", "one-shot", "--out", claimDirectory}, "")
	var work inventoryWorkResult
	if code != 0 || json.Unmarshal(raw, &work) != nil || work.View == nil || work.Selection == nil {
		t.Fatalf("claim: %d %s", code, stderr)
	}
	root, err := openConfiguredArtifactStore("")
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	objects, err := sourceobject.NewUnbounded(root)
	if err != nil {
		t.Fatal(err)
	}
	owner, err := inv.ReopenReferenceContext(context.Background(), filepath.Join(dir, "inventory.json"), inv.ReferenceDependencies{Artifacts: root, Objects: objects})
	if err != nil {
		t.Fatal(err)
	}
	same := func(got, want inv.View) {
		t.Helper()
		a, _ := json.Marshal(got)
		b, _ := json.Marshal(want)
		if !bytes.Equal(a, b) {
			t.Fatal("CLI delivery differs from fresh public read")
		}
	}
	baseline, err := owner.ReadContext(context.Background(), run, *work.Selection)
	if err != nil {
		t.Fatal(err)
	}
	same(*work.View, baseline)
	claimPacket, err := os.ReadFile(filepath.Join(claimDirectory, "packet.json"))
	if err != nil {
		t.Fatal(err)
	}
	var bundled inv.View
	if err := json.Unmarshal(claimPacket, &bundled); err != nil {
		t.Fatal(err)
	}
	same(bundled, baseline)
	selection, _ := json.Marshal(work.Selection)
	code, raw, stderr = invokeWorkCLI(t, []string{"read", dir, string(selection)}, "")
	var read inv.View
	if code != 0 || json.Unmarshal(raw, &read) != nil {
		t.Fatalf("read: %d %s", code, stderr)
	}
	same(read, baseline)
	task := work.Assignment.Task
	destination := filepath.Join(t.TempDir(), "export")
	code, _, stderr = invokeWorkCLI(t, []string{"assignment", dir, string(run), string(task.ID), strconv.FormatUint(uint64(task.Revision), 10), string(task.Evidence), task.Kind, "--out", destination}, "")
	if code != 0 {
		t.Fatalf("assignment: %d %s", code, stderr)
	}
	raw, err = os.ReadFile(filepath.Join(destination, "packet.json"))
	if err != nil {
		t.Fatal(err)
	}
	var exported inv.View
	if err := json.Unmarshal(raw, &exported); err != nil {
		t.Fatal(err)
	}
	same(exported, baseline)
	code, raw, stderr = invokeWorkCLI(t, []string{"export-references", dir, string(run)}, "")
	if code != 0 {
		t.Fatalf("reference export: %d %s", code, stderr)
	}
	// Decode into a zero view because omitted fields do not clear existing values.
	exported = inv.View{}
	if err := json.Unmarshal(raw, &exported); err != nil {
		t.Fatal(err)
	}
	baseline, err = owner.ReadContext(context.Background(), run, inv.Selection{Export: &inv.ReferenceExportRequest{}})
	if err != nil {
		t.Fatal(err)
	}
	same(exported, baseline)
}
