package publication

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestLargeStoredObjectReadback(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	raw := bytes.Repeat([]byte("x"), (8<<20)+1)
	ref, err := StoreObject(root, "large-", raw)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ReadObject(root, "large-", ref)
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatalf("intact object failed readback: %v", err)
	}
	raw[len(raw)-1] = 'y'
	if err = os.WriteFile(filepath.Join(dir, "large-"+ref.ID+".json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = ReadObject(root, "large-", ref); err == nil {
		t.Fatal("accepted same-length corrupted object")
	}
}
