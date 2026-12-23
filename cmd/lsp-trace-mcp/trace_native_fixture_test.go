package main

import (
	"lsp-trace/internal/publication"
	"os"
	"testing"
)

func privateTraceStore(t *testing.T) string {
	t.Helper()
	path := t.TempDir()
	if err := os.Chmod(path, 0700); err != nil {
		t.Fatal(err)
	}
	return path
}
func traceNativeRoot(t *testing.T) *publication.Root {
	t.Helper()
	root, err := publication.OpenRoot(privateTraceStore(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return root
}
