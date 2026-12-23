package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTraceRequiresExplicitStoreBeforeProvider(t *testing.T) {
	workspace := t.TempDir()
	marker := filepath.Join(workspace, "methods.log")
	args := []string{"trace", "--workspace", workspace, "--server", os.Args[0], "--server-arg", "-test.run=^TestFakeLanguageServerProcess$", "--server-env", "LSP_TRACE_FAKE_SERVER=1", "--server-env", "LSP_TRACE_FAKE_METHOD_LOG=" + marker, "--at", "main.go:1:1"}
	out, stderr, code := captureRun(t, args)
	if code != 1 || out != "" || !strings.Contains(stderr, "trace requires --artifact-store") {
		t.Fatalf("preflight: code=%d stdout=%q stderr=%q", code, out, stderr)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("provider executed: %v", err)
	}
}
