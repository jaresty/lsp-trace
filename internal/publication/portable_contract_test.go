package publication

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestReservedComparisonOnly(t *testing.T) {
	for _, s := range []string{".STORAGE-ACCOUNTING-V2", ".Storage-Quota-V1.extra", ".LSP-TRACE-CANDIDATE-PUBLICATION.LOCK"} {
		if !StorageReservedSelector(s) {
			t.Fatalf("mixed-case reserved selector admitted: %s", s)
		}
	}
	if got := canonicalFinalComponent("E\u0301XAMPLE"); got != "éxample" {
		t.Fatalf("NFC/lowercase comparison: %q", got)
	}
	root, err := OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	name := "Allowed-E\u0301-CASE"
	body := []byte("Exact\x00Bytes")
	if _, err = PublishObjectFileContext(context.Background(), root, name, body, func(b []byte) error {
		if !bytes.Equal(b, body) {
			return errors.New("content")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	names, err := os.ReadDir(root.Path())
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 1 || names[0].Name() != name {
		t.Fatalf("allowed name rewritten: %v", names)
	}
	if _, err = OpenRoot(filepath.Join(root.Path(), "absent")); err == nil {
		t.Fatal("missing root admitted")
	}
}

func TestReservedAncestryAndExactMarkers(t *testing.T) {
	base := t.TempDir()
	ancestor := filepath.Join(base, "DuRaBlE-QuOtA-V1")
	child := filepath.Join(ancestor, "store")
	if err := os.MkdirAll(child, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenRoot(child); !errors.Is(err, ErrStoragePolicy) {
		t.Fatalf("reserved ancestor admitted: %v", err)
	}
	for _, name := range []string{storageLedgerName, legacyStorageLedgerName, storageGuardName} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, name), []byte("not decoded"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenRoot(dir); !errors.Is(err, ErrStoragePolicy) {
			t.Fatalf("exact marker admitted %s: %v", name, err)
		}
	}
	// Case aliases remain filesystem lookup semantics, not a claim made by folding.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".STORAGE-ACCOUNTING-V2"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	_, lookup := os.Lstat(filepath.Join(dir, storageLedgerName))
	root, err := OpenRoot(dir)
	if lookup == nil {
		if !errors.Is(err, ErrStoragePolicy) {
			t.Fatalf("visible marker ignored: %v", err)
		}
	} else if errors.Is(lookup, os.ErrNotExist) {
		if err != nil {
			t.Fatal(err)
		}
		if err = root.Close(); err != nil {
			t.Fatal(err)
		}
		t.Log("mixed-case marker not visible through exact spelling on this filesystem; no alias-completeness claim")
	} else {
		t.Fatal(lookup)
	}
}

func TestImmutableCleanupFailureNoReceipt(t *testing.T) {
	root, err := OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	sentinel := errors.New("injected stage cleanup failure")
	testHookObjectFile = func(stage string) error {
		if stage == "cleanup" {
			return sentinel
		}
		return nil
	}
	defer func() { testHookObjectFile = nil }()
	receipt, err := PublishObjectFileContext(context.Background(), root, "object", []byte("body"), func([]byte) error { return nil })
	if receipt != nil || !errors.Is(err, sentinel) {
		t.Fatalf("cleanup failure hidden: %v %v", receipt, err)
	}
}

func TestStoredMetadataMissingCorrupt(t *testing.T) {
	root, err := OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	ctx := context.Background()
	raw := []byte(`{"Version":"unchanged"}`)
	id, err := StoreObjectContext(ctx, root, "inventory-provider-", raw)
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(root.Path(), "inventory-provider-"+id.ID+".json")
	if err = os.WriteFile(name, bytes.Repeat([]byte("x"), len(raw)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = ReadObjectExactContext(ctx, root, "inventory-provider-", id); err == nil {
		t.Fatal("corrupt metadata admitted")
	}
	if err = os.Remove(name); err != nil {
		t.Fatal(err)
	}
	if _, err = ReadObjectExactContext(ctx, root, "inventory-provider-", id); err == nil {
		t.Fatal("missing metadata admitted")
	}
}
