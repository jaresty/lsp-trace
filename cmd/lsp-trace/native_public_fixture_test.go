package main

import (
	"context"
	"lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/publication"
	"os"
	"testing"
)

func privateNativeStore(t *testing.T) string {
	t.Helper()
	path := t.TempDir()
	if err := os.Chmod(path, 0700); err != nil {
		t.Fatal(err)
	}
	return path
}
func admitPublicNative(t *testing.T, path string, raw []byte) graphprovenance.NativeOpened {
	t.Helper()
	root, err := publication.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	opened, err := graphprovenance.OpenNativeRecordBytes(context.Background(), root, raw, graphprovenance.NativeRetentionLimits{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return opened
}
