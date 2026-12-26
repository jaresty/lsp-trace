package source

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestReadRegularInputContextIntegrity(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "source"), []byte("source"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "directory"), 0700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	for _, tc := range []struct{ name, target string }{{"local-link", "source"}, {"escape-link", outside}} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.Symlink(tc.target, filepath.Join(dir, tc.name)); err != nil {
				t.Skipf("symlink unavailable: %v", err)
			}
			got, err := ReadRegularInputContext(t.Context(), root, tc.name)
			if tc.name == "local-link" {
				// Trusted-workspace reads retain os.Root's contained-symlink
				// semantics, not an atomic no-follow policy.
				if err != nil || !bytes.Equal(got, []byte("source")) {
					t.Fatalf("contained symlink read: %q %v", got, err)
				}
			} else if err == nil || got != nil {
				t.Fatalf("symlink escape admitted: %q %v", got, err)
			}
		})
	}
	if got, err := ReadRegularInputContext(t.Context(), root, "directory"); err == nil || got != nil {
		t.Fatalf("nonregular input admitted: %q %v", got, err)
	}
}

func TestReadRegularInputContext(t *testing.T) {
	dir := t.TempDir()
	content := []byte("complete source content")
	if err := os.WriteFile(filepath.Join(dir, "a.go"), content, 0600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	got, err := ReadRegularInputContext(t.Context(), root, "a.go")
	if err != nil || !bytes.Equal(got, content) {
		t.Fatalf("complete read: %q %v", got, err)
	}
	// The old explicitly bounded reader remains an unrelated legacy interface.
	// Its tiny ceiling establishes the contrasting mechanism without a large body.
	if _, err := ReadRegularInputBounded(root, "a.go", 1); err == nil {
		t.Fatal("bounded control accepted oversize input")
	}
	for _, name := range []string{"../a.go", ".", "missing.go"} {
		if _, err := ReadRegularInputContext(t.Context(), root, name); err == nil {
			t.Fatalf("accepted invalid/unavailable input %q", name)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := ReadRegularInputContext(ctx, root, "a.go"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled read: %v", err)
	}
	if _, err := ReadRegularInputContext(nil, root, "a.go"); err == nil {
		t.Fatal("nil context accepted")
	}
	if _, err := ReadRegularInputContext(t.Context(), nil, "a.go"); err == nil {
		t.Fatal("nil root accepted")
	}
}

type cancelAfterRead struct {
	cancel context.CancelFunc
	reads  int
}

func (r *cancelAfterRead) Read(p []byte) (int, error) {
	r.reads++
	if r.reads > 1 {
		return 0, errors.New("read after cancellation")
	}
	copy(p, "x")
	r.cancel()
	return 1, nil
}
func TestRegularInputCancellationBetweenReads(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	underlying := &cancelAfterRead{cancel: cancel}
	if _, err := io.ReadAll(regularInputReader{ctx: ctx, file: underlying}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
	if underlying.reads != 1 {
		t.Fatalf("read after cancel: %d", underlying.reads)
	}
}
