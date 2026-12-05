//go:build darwin && lsp_trace_retained_native && lsp_trace_retained_go_fixture

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	ai "lsp-trace/internal/applicationinventory"
	"lsp-trace/sessionruntime"
)

// Inspect the actual construction; never call its starter. The only child is
// a bounded system-shell probe running `go version` with the final environment.
func TestRetainedGoOnlyFinalSpec(t *testing.T) {
	workspace := t.TempDir()
	provider, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	tool, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	tool, binding := hostedRetainedGoBinding(t, workspace, provider, tool)
	old := retainedGoBinding
	retainedGoBinding = binding
	t.Cleanup(func() { retainedGoBinding = old })
	t.Setenv("PATH", "/ambient-trap")
	t.Setenv("GOROOT", "/ambient-root")
	t.Setenv("GOPROXY", "https://invalid.invalid")
	route := &ai.OrdinaryProviderRoute{Name: "gopls", Executable: provider, IsolatedEnvironment: true}
	batch := ai.InventoryNativeBatchV1{Provider: route, Workspace: workspace, Retained: true, Members: []sessionruntime.PrivateDiscoveryMember{{LanguageID: "go"}}}
	deadline := time.Now().Add(10 * time.Second)
	c, err := censusProductionInventoryConstruction(batch, deadline, nil)
	if err != nil {
		t.Fatal(err)
	}
	spec := c.Start.Process
	if spec.Path != provider || len(spec.Args) != 0 || spec.Dir != workspace || c.Start.Deadline != deadline || len(spec.Env) == 0 {
		t.Fatal("provider launch identity changed")
	}
	dir := strings.TrimSuffix(strings.TrimPrefix(spec.Env[0], "PATH="), ":/usr/bin:/bin")
	if !slices.Equal(spec.Env, []string{"PATH=" + dir + ":/usr/bin:/bin", "GOENV=off", "GOTOOLCHAIN=local", "GOPROXY=off", "GOSUMDB=off", "GOVCS=*:off", "GOTELEMETRY=off"}) {
		t.Fatal("unexpected final environment")
	}
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-ec", `test "$(command -v go)" = "$1/go"; test "$(readlink "$1/go")" = "$2"; exec go version`, "probe", dir, tool)
	cmd.Env = spec.Env
	cmd.Dir = workspace
	out, err := cmd.CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "go version "+runtime.Version()+" "+runtime.GOOS+"/"+runtime.GOARCH {
		t.Fatalf("Go lookup/version: %s %v", out, err)
	}
	// Read the tool's effective settings, not just its proposed environment.
	policy := exec.CommandContext(ctx, filepath.Join(dir, "go"), "env", "GOTOOLCHAIN", "GOPROXY", "GOSUMDB", "GOVCS", "GOTELEMETRY")
	policy.Env, policy.Dir = spec.Env, workspace
	out, err = policy.CombinedOutput()
	if err != nil || string(out) != "local\noff\noff\n*:off\noff\n" {
		t.Fatalf("effective Go policy: %q %v", out, err)
	}
	refuse := func() {
		t.Helper()
		if _, err := censusProductionInventoryConstruction(batch, deadline, nil); err == nil {
			t.Fatal("accepted invalid fixture")
		}
	}
	retainedGoBinding = ""
	refuse()
	retainedGoBinding = binding
	batch.Workspace = t.TempDir()
	refuse()
	batch.Workspace = workspace
	route.Executable = "/usr/bin/false"
	refuse()
	route.Executable = provider
	if err := os.WriteFile(filepath.Join(dir, "extra"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	refuse()
	if err := os.Remove(filepath.Join(dir, "extra")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "go")); err != nil {
		t.Fatal(err)
	}
	refuse()
	if err := os.Symlink("/usr/bin/true", filepath.Join(dir, "go")); err != nil {
		t.Fatal(err)
	}
	refuse()
}
