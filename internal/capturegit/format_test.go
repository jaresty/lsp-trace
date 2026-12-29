package capturegit

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestCaptureGitObjectFormat(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		t.Run(format, func(t *testing.T) {
			dir := t.TempDir()
			fixtureGit(t, dir, "init", "-q", "--object-format="+format)
			raw := []byte("language independent committed bytes\n")
			if e := os.WriteFile(filepath.Join(dir, "document.txt"), raw, 0600); e != nil {
				t.Fatal(e)
			}
			fixtureGit(t, dir, "add", "document.txt")
			fixtureGit(t, dir, "commit", "-qm", "object format fixture")
			o, e := Observe(context.Background(), dir)
			if e != nil {
				t.Fatal("fixture admission", e)
			}
			entries, e := Entries(context.Background(), *o.Repository)
			if e != nil || len(entries) != 1 {
				t.Fatal("fixture tree", e)
			}
			entry := entries[0]
			source := Source{Path: entry.Path, Mode: entry.Mode, Blob: entry.OID, Digest: Digest(raw), ByteLength: uint64(len(raw))}
			got, e := Resolve(context.Background(), *o.Repository, source)
			if e != nil || o.Repository.ObjectFormat != format || string(got) != string(raw) {
				t.Fatalf("P2.object-format %s: format=%s bytes=%q err=%v", format, o.Repository.ObjectFormat, got, e)
			}
		})
	}
}
