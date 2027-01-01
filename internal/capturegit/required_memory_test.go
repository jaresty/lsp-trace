package capturegit

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// A modest diagnostic, not a quota or a memory-safety acceptance test.
func TestRequiredLargePayload(t *testing.T) {
	dir := t.TempDir()
	fixtureGit(t, dir, "init", "-q")
	sizes := []int{0, 128 << 10, 1 << 20, 8 << 20}
	var sources []Source
	for i, size := range sizes {
		// Deterministic, moderately varied actual bytes; no allocation from native size.
		body := make([]byte, size)
		for j := range body {
			body[j] = byte((j*31 + i*17 + j/257) % 251)
		}
		name := fmt.Sprintf("payload-%d", i)
		if err := os.WriteFile(filepath.Join(dir, name), body, 0600); err != nil {
			t.Fatal(err)
		}
		sources = append(sources, Source{Path: name, Mode: "100644", Digest: Digest(body), ByteLength: uint64(size)})
	}
	fixtureGit(t, dir, "add", "--all")
	fixtureGit(t, dir, "commit", "-qm", "memory diagnostic")
	observed, err := Observe(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	r := *observed.Repository
	for i := range sources {
		sources[i].Blob = fixtureGit(t, dir, "rev-parse", "HEAD:"+sources[i].Path)
	}
	requiredPeer(t, r, "measure", "")
	scope := NewReadScope(context.Background())
	defer scope.Close()
	if err := scope.PreloadRequired(context.Background(), bindings(r, sources)); err != nil {
		t.Fatal(err)
	}
	for _, s := range sources {
		raw, err := scope.Resolve(context.Background(), r, s)
		if err != nil || Digest(raw) != s.Digest || uint64(len(raw)) != s.ByteLength {
			t.Fatal("large payload mismatch", err)
		}
		if len(raw) > 0 && bytes.Equal(raw, make([]byte, len(raw))) {
			t.Fatal("unexpected zero payload")
		}
	}
	t.Logf("DIAGNOSTIC bindings=%d bytes=%d largest=%d stats=%+v", len(sources), scope.Stats().PayloadBytes, sizes[len(sizes)-1], scope.Stats())
	scope.Close()
	if scope.Stats().Retained != 0 {
		t.Fatal("logical retention after close")
	}
}
