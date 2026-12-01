//go:build darwin || linux

package inventorysuccessor_test

import (
	"context"
	"errors"
	"io"
	app "lsp-trace/internal/applicationinventory"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/publication"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// TestRetainedOriginalsV2CrossBatchPure is archived at
// 142b5113469d75d8ab7edace257a11f1ccccfbe5 in this file. CI 46662606521,
// Linux-4 job 142695904426, failed both cross-file/external-endpoint leaves
// at Create (old line 57): setup admission RED, not downstream coverage.
// Raw provenance: ci-46662606521-reconciliation/linux-4/
// go-test-linux-4-YwCflv/invocations/ordinary/stdout.jsonl:23955,23960.
// The V3 tests separately cover retained originals and history. This test grants
// no V2 admission, graph completion, proof/composite replay or shared session.
func TestRetainedOriginalsV2CrossBatchAdmissionRefused(t *testing.T) {
	for _, name := range []string{"cross-file", "external-endpoint"} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			directory := controlledRetainedChainDirectory(t, t.TempDir())
			root, err := publication.OpenRoot(directory)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			workspace, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			// Preserve the historical supplied-source setup. The endpoint labels
			// identify old scenarios; no endpoint query is reached at admission.
			for i, body := range []string{"package fixture\nfunc A() { B() }\nfunc C() {}\n", "package fixture\nfunc B() {}\nfunc D() {}\n"} {
				if err := os.WriteFile(filepath.Join(workspace, []string{"a.go", "b.go"}[i]), []byte(body), 0600); err != nil {
					t.Fatal(err)
				}
			}
			base := controlledRetainedChainConfig(t, workspace)
			policy := *base.LinuxPolicy
			policy.OriginalRetention = is.InventoryOriginalRetentionPolicyV3
			cfg, err := app.RetainedLinuxAcquisitionConfig(*base.Enumeration, base.BudgetBytes, *base.AcquisitionLimits, policy)
			if err != nil || cfg.LinuxPolicy == nil || *cfg.LinuxPolicy != policy {
				t.Fatalf("V3 constructor control failed: %v", err)
			}
			store := app.DurableStore{Root: root, Directory: directory}
			positive, err := store.Create(ctx, cfg)
			if err != nil || positive.RunID == "" || positive.Head == "" || positive.Status != "READY" || positive.Phase != "Enumerating" {
				t.Fatalf("V3 public Create control failed: status=%+v err=%v", positive, err)
			}
			reopened, err := store.JobStatus(ctx, positive.RunID)
			if err != nil || !reflect.DeepEqual(reopened, positive) {
				t.Fatalf("V3 public status unusable: status=%+v err=%v", reopened, err)
			}
			before := retainedV2AdmissionStoreSnapshot(t, directory)
			if _, ok := before["inventory-run-"+positive.RunID+".json"]; !ok {
				t.Fatal("positive Create head absent from snapshot")
			}

			// Copy the pointer-owned policy, not the baseline. Only its retention
			// coordinate changes. The constructor and public Create must agree.
			refusedConfig := cfg
			refusedPolicy := *cfg.LinuxPolicy
			refusedPolicy.OriginalRetention = is.InventoryOriginalRetentionPolicyV2
			refusedConfig.LinuxPolicy = &refusedPolicy
			constructed, constructorErr := app.RetainedLinuxAcquisitionConfig(*cfg.Enumeration, cfg.BudgetBytes, *cfg.AcquisitionLimits, refusedPolicy)
			if !errors.Is(constructorErr, app.ErrDurableInventory) || !reflect.DeepEqual(constructed, app.OwnedInventoryConfig{}) {
				t.Fatalf("V2 constructor refusal disagrees: config=%+v err=%v", constructed, constructorErr)
			}
			refused, createErr := store.Create(ctx, refusedConfig)
			if !errors.Is(createErr, app.ErrDurableInventory) {
				t.Errorf("V2 public Create must return ErrDurableInventory: %v", createErr)
			}
			if !reflect.DeepEqual(refused, app.InventoryJobStatus{}) {
				t.Errorf("V2 public Create returned nonzero status: %+v", refused)
			}
			after := retainedV2AdmissionStoreSnapshot(t, directory)
			if !reflect.DeepEqual(after, before) {
				t.Error("V2 refusal changed private publication state")
			}
			reopened, err = store.JobStatus(ctx, positive.RunID)
			if err != nil || !reflect.DeepEqual(reopened, positive) {
				t.Errorf("V2 refusal changed existing public status: status=%+v err=%v", reopened, err)
			}
			// Public Create chooses a fresh ID. Identical V3 configuration remains
			// admissible in the same store: refusal was not a duplicate-ID guard.
			again, err := store.Create(ctx, cfg)
			if err != nil || again.RunID == "" || again.RunID == positive.RunID || again.Head == "" || again.Status != "READY" || again.Phase != "Enumerating" {
				t.Fatalf("identical V3 repeat control failed: status=%+v err=%v", again, err)
			}
			t.Logf("ADMISSION scenario=%s V3_READY=true V2_typed_refusal=%t V2_zero_status=%t publication_unchanged=%t distinct_V3_runs=true", name, errors.Is(createErr, app.ErrDurableInventory), reflect.DeepEqual(refused, app.InventoryJobStatus{}), reflect.DeepEqual(after, before))
		})
	}
}

// This is the entire fresh, flat, test-owned publication namespace, not a repo
// scan. Include names, modes and exact bytes so extra heads/indexes/objects or
// temporary artifacts cannot hide behind an unchanged known head. Bounds are
// test observation limits, not changed production budgets.
func retainedV2AdmissionStoreSnapshot(t *testing.T, directory string) map[string]struct {
	Mode os.FileMode
	Body string
} {
	t.Helper()
	dir, err := os.Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	entries, err := dir.ReadDir(33)
	if err != nil && !errors.Is(err, io.EOF) || len(entries) > 32 {
		t.Fatalf("publication snapshot entry bound: count=%d err=%v", len(entries), err)
	}
	out := make(map[string]struct {
		Mode os.FileMode
		Body string
	}, len(entries))
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
			t.Fatalf("unexpected publication entry: %s err=%v", entry.Name(), err)
		}
		f, err := os.Open(filepath.Join(directory, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		body, readErr := io.ReadAll(io.LimitReader(f, (1<<20)+1))
		closeErr := f.Close()
		if readErr != nil || closeErr != nil || len(body) > 1<<20 {
			t.Fatalf("publication snapshot read: %s read=%v close=%v", entry.Name(), readErr, closeErr)
		}
		out[entry.Name()] = struct {
			Mode os.FileMode
			Body string
		}{info.Mode(), string(body)}
	}
	return out
}
