package acquisitionops

import (
	"lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/publication"
	"os"
	"testing"
)

func nativeTestStore(t *testing.T) *publication.Root {
	t.Helper()
	path := t.TempDir()
	if err := os.Chmod(path, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := publication.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return root
}
func nativeTestOpen(t *testing.T, root *publication.Root, raw []byte) graphprovenance.NativeOpened {
	t.Helper()
	opened, err := graphprovenance.OpenNativeRecordBytes(t.Context(), root, raw, graphprovenance.NativeRetentionLimits{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return opened
}
