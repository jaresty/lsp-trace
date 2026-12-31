package main

import (
	"debug/buildinfo"
	_ "embed"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"testing"
)

// Embedded like internal/testgit: building must not depend on the test's CWD.
//
//go:embed testdata/native-workflow-peer/main.go
var nativeWorkflowPeerSource []byte

func TestCaptureNativeRetainedWorkflow(t *testing.T) {
	goExecutable, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	goExecutable, err = filepath.Abs(goExecutable)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	source := filepath.Join(dir, "main.go")
	binary := filepath.Join(dir, "native-workflow-peer.exe")
	if err := os.WriteFile(source, nativeWorkflowPeerSource, 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(goExecutable, "build", "-race=false", "-mod=readonly", "-o", binary, source)
	cmd.Dir = dir
	// Explicit local/offline compilation; leave GORACE and parent instrumentation alone.
	cmd.Env = append(os.Environ(), "GOENV=off", "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local", "GOWORK=off", "GOTELEMETRY=off", "GOPACKAGESDRIVER=off", "GOFLAGS=-mod=readonly")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build native workflow peer: %v\n%s", err, out)
	}
	t.Logf("standalone peer build: %s", cmd.String())
	assertNativeWorkflowNonRaceChild(t, binary)
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range info.Settings {
			if setting.Key == "-race" {
				t.Logf("parent build setting: %s=%s", setting.Key, setting.Value)
			}
		}
	}
	runCaptureRetainedWorkflow(t, binary, "")
}

func assertNativeWorkflowNonRaceChild(t *testing.T, binary string) {
	t.Helper()
	if !filepath.IsAbs(binary) {
		t.Fatal("absolute standalone child required")
	}
	info, err := buildinfo.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	for _, setting := range info.Settings {
		if setting.Key == "-race" && setting.Value != "false" {
			t.Fatalf("standalone child is race instrumented: %s", binary)
		}
	}
	t.Logf("standalone child build info checked (non-race): %s", binary)
}
