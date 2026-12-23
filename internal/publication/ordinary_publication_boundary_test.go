//go:build darwin || linux

package publication

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func repairPrivateDir(t *testing.T, parent, name string) string {
	t.Helper()
	p := filepath.Join(parent, name)
	if e := os.Mkdir(p, 0700); e != nil {
		t.Fatal(e)
	}
	return p
}
func repairOpenRoot(t *testing.T, p string) *Root {
	t.Helper()
	r, e := OpenRoot(p)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() {
		if e := r.Close(); e != nil {
			t.Error(e)
		}
	})
	return r
}

func TestRetiredAccountingAncestorAliasRefused(t *testing.T) {
	base := t.TempDir()
	store := repairPrivateDir(t, base, "store")
	sub := repairPrivateDir(t, store, "sub")
	repairPrivateDir(t, sub, "nested")
	alias := filepath.Join(base, "alias")
	if e := os.Symlink(sub, alias); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(store, storageLedgerName), []byte("opaque marker"), 0600); e != nil {
		t.Fatal(e)
	}
	if r, e := OpenRoot(filepath.Join(alias, "nested")); r != nil || !errors.Is(e, ErrStoragePolicy) {
		t.Fatal("ancestor alias admitted", e)
	}
	entries, e := os.ReadDir(filepath.Join(sub, "nested"))
	if e != nil || len(entries) != 0 {
		t.Fatal("refusal effects", e)
	}
}

func TestOrdinaryPublicationReadbackFailureWithholdsReceipt(t *testing.T) {
	r := ordinaryObjectRoot(t)
	installed, reread := false, false
	var injection error
	prior := testHookObjectFile
	defer func() { testHookObjectFile = prior }()
	testHookObjectFile = func(stage string) error {
		if stage == "after-link" {
			installed = true
			injection = os.Remove(filepath.Join(r.Path(), "payload"))
		}
		if stage == "read-start" {
			reread = true
		}
		return nil
	}
	receipt, e := PublishObjectFileContext(context.Background(), r, "payload", []byte("committed"), func([]byte) error { return nil })
	testHookObjectFile = prior
	if injection != nil || !installed || !reread {
		t.Fatal("real readback seam not reached", injection)
	}
	if receipt != nil || !errors.Is(e, os.ErrNotExist) {
		t.Fatal("readback failure lost", receipt, e)
	}
}
