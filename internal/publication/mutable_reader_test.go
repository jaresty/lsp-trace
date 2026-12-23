//go:build darwin || linux

package publication

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestMutableReplacementPreservesOpenReader(t *testing.T) {
	r := repairOpenRoot(t, repairPrivateDir(t, t.TempDir(), "strict"))
	old := bytes.Repeat([]byte("o"), 8192)
	if _, e := PublishBoundFile(r, "head", old, func([]byte) error { return nil }); e != nil {
		t.Fatal(e)
	}
	reader, e := os.Open(filepath.Join(r.Path(), "head"))
	if e != nil {
		t.Fatal(e)
	}
	defer reader.Close()
	if _, e = CompareAndReplaceBoundFile(context.Background(), r, "head", BoundFilePredecessor{Selector: "head", Digest: DigestForTest(old), ByteLength: uint64(len(old))}, bytes.Repeat([]byte("n"), 8192), func([]byte) error { return nil }); e != nil {
		t.Fatal(e)
	}
	b := make([]byte, len(old))
	if _, e = reader.ReadAt(b, 0); e != nil || !bytes.Equal(b, old) {
		t.Fatal("old reader custody lost", e)
	}
	if _, e = r.RemovePrivateFile("head"); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(filepath.Join(r.Path(), "head")); !os.IsNotExist(e) {
		t.Fatal("removal failed", e)
	}
	if _, e = reader.ReadAt(b, 0); e != nil || !bytes.Equal(b, old) {
		t.Fatal("removal invalidated open reader", e)
	}
}
