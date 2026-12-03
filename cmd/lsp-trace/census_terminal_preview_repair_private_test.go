//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	pilot "lsp-trace/internal/censuslineagepilot"
)

// Real ordinary CLI metadata output, never a private Go scope/hash constructor.
// It returns a path to exact canonical scope bytes; it does not author approval.
func terminalScopePreviewCLIPrivate(t *testing.T, x terminalProcessRunnerPrivate) (string, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	args := append(append([]string{"census"}, x.args...), "--private-inventory-scope-preview")
	cmd := exec.CommandContext(ctx, x.binary, args...)
	cmd.Env = append(os.Environ(), "LSP_TRACE_OWNED_TWO_ORIGIN_SERVER=1", "LSP_TRACE_OWNED_TERMINAL_SERVER=1")
	out, e := cmd.Output()
	code := -1
	if cmd.ProcessState != nil {
		code = cmd.ProcessState.ExitCode()
	}
	var meta struct{ Status, AttemptDirectory, ScopeSHA256 string }
	decode := json.Unmarshal(out, &meta)
	wait := struct {
		ExitCode, ProcessID int
		Joined, Stopped     bool
		Operation           string
	}{code, cmd.Process.Pid, cmd.ProcessState != nil, ctx.Err() != nil, "NONDELIVERY_SCOPE_PREVIEW"}
	path := filepath.Join(x.base, "preview-wait-"+time.Now().UTC().Format("150405.000000000")+".json")
	if we := writeCensusInventoryFilePrivate(path, wait); we != nil {
		t.Fatal(we)
	}
	t.Logf("ACTUAL_PREVIEW_WAIT exit=%d pid=%d joined=%t stopped=%t result=%s error=%v", code, wait.ProcessID, wait.Joined, wait.Stopped, out, e)
	ok := e == nil && decode == nil && wait.Joined && !wait.Stopped && meta.Status == "SCOPE_PREVIEW_METADATA_ONLY_NOT_GENERATION" && meta.ScopeSHA256 != "" && meta.AttemptDirectory != ""
	assertInventoryPrivate(t, "ASSERT_SIX_PREVIEW_CLI_CANONICAL_NONSPENDING", ok)
	if !ok {
		t.FailNow()
	}
	raw, e := os.ReadFile(filepath.Join(meta.AttemptDirectory, "scope.json"))
	if e != nil {
		t.Fatal(e)
	}
	if pilot.Digest(raw) != meta.ScopeSHA256 {
		t.Fatal("preview canonical bytes digest")
	}
	var report censusInventoryReportPrivate
	b, e := os.ReadFile(filepath.Join(meta.AttemptDirectory, "report.json"))
	if e != nil || json.Unmarshal(b, &report) != nil {
		t.Fatal("preview report", e)
	}
	if report.StopCalls != 0 || len(report.Origins) != 1 || report.Origins[0].Session.SessionID != "" || (len(report.Origins[0].Discovery) != 0 && string(report.Origins[0].Discovery) != "null") || report.ApplicationBinding.ClaimSHA256 != "" || report.Outcome != nil || report.Inventory != nil || report.Configuration.Automation != nil {
		t.Fatalf("preview started or minted runtime/model/claim authority stop=%d origins=%d session=%q discovery=%d claim=%q outcome=%t inventory=%t automation=%t", report.StopCalls, len(report.Origins), report.Origins[0].Session.SessionID, len(report.Origins[0].Discovery), report.ApplicationBinding.ClaimSHA256, report.Outcome != nil, report.Inventory != nil, report.Configuration.Automation != nil)
	}
	t.Logf("PREVIEW_SCOPE digest=%s bytes=%d path=%s plan=%s segment=%d no_claim=true no_session=true no_model=true", meta.ScopeSHA256, len(raw), filepath.Join(meta.AttemptDirectory, "scope.json"), report.ApplicationBinding.FullPlanSHA256, report.ApplicationBinding.Segment)
	return meta.ScopeSHA256, report.ApplicationBinding.FullPlanSHA256
}

// No operational dependency is supplied: reaching any effectful runner hook fails the test.
func TestLegacyPrivateInventoryLinuxDispatch(t *testing.T) {
	t.Setenv("LSP_TRACE_CALLER_FD", "")
	t.Setenv(censusDurableCallerEnv, "")
	// Positive controls: the refusal policy cannot swallow ordinary dispatch.
	deps := censusRunnerDependencies{
		privateInventoryCLIUnsupported: true,
		runOwnedInventory:              func(censusCLIOptions, io.Writer, io.Writer) int { return 17 },
		runOwnedOperation:              func([]string, io.Reader, io.Writer, io.Writer) int { return 23 },
	}
	if got := runCensusWithDependencies([]string{"/workspace"}, io.Discard, io.Discard, deps); got != 17 {
		t.Fatalf("ordinary folder dispatch: %d", got)
	}
	if got := runCensusWithDependencies([]string{"durable", "status"}, io.Discard, io.Discard, deps); got != 23 {
		t.Fatalf("durable operation dispatch: %d", got)
	}
	args := []string{"--workspace", "/workspace", "--server", "owned", "--publication-root", "/publication", "--machine", "--private-enumeration-projection", "--private-inventory-config", "/config.json"}
	for _, preview := range []bool{false, true} {
		argv := append([]string(nil), args...)
		if preview {
			argv = append(argv, "--private-inventory-scope-preview")
		}
		var out, diag bytes.Buffer
		code := runCensusWithDependencies(argv, &out, &diag, censusRunnerDependencies{privateInventoryCLIUnsupported: true})
		assertPrivatePlatformRefusal(t, code, out.Bytes(), diag.Bytes())
	}
}

func assertPrivatePlatformRefusal(t *testing.T, code int, out, diag []byte) {
	t.Helper()
	var d censusCLIDiagnostic
	if code != 1 || len(out) != 0 || json.Unmarshal(diag, &d) != nil || d.Stage != censusStageConfig || d.Code != censusCodeInvalidConfig || d.Detail != "PRIVATE_INVENTORY_UNSUPPORTED_PLATFORM: private inventory execution and scope preview require Darwin" {
		t.Fatalf("private platform refusal: exit=%d stdout=%q stderr=%q", code, out, diag)
	}
}

// Exercise the real CLI, but never give a regression a real provider to start.
func assertLinuxPrivateCLIRefusal(t *testing.T, x terminalProcessRunnerPrivate, preview bool) {
	t.Helper()
	server := filepath.Join(x.base, "provider-tripwire")
	marker := filepath.Join(x.base, "provider-started")
	if err := os.WriteFile(server, []byte("#!/bin/sh\n: > \"$PRIVATE_PROVIDER_MARKER\"\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	argv := append([]string{"census"}, x.args...)
	for i, arg := range argv {
		if arg == "--server" {
			argv[i+1] = server
		}
	}
	if preview {
		argv = append(argv, "--private-inventory-scope-preview")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, x.binary, argv...)
	cmd.Env = append(os.Environ(), "PRIVATE_PROVIDER_MARKER="+marker)
	out, err := cmd.Output()
	ex, ok := err.(*exec.ExitError)
	if !ok || ctx.Err() != nil {
		t.Fatalf("expected joined private CLI refusal: %v", err)
	}
	assertPrivatePlatformRefusal(t, ex.ExitCode(), out, ex.Stderr)
	if _, err := os.Lstat(marker); !os.IsNotExist(err) {
		t.Fatalf("provider tripwire: %v", err)
	}
	for _, dir := range []string{"publication", "application"} {
		entries, err := os.ReadDir(filepath.Join(x.base, dir))
		if err != nil || len(entries) != 0 {
			t.Fatalf("refusal changed %s: %v %v", dir, entries, err)
		}
	}
}

func TestCensusTerminalSixPreviewDriftPrivate(t *testing.T) {
	if runtime.GOOS == "linux" {
		// The four metadata-first cases have the same first operation; no drift occurs.
		// Prefix instead begins with a non-preview delivery control.
		for _, name := range []string{"preview-refused", "prefix-control-refused"} {
			t.Run(name, func(t *testing.T) {
				base, _, _, args := terminalApplicationFixturePrivate(t)
				assertLinuxPrivateCLIRefusal(t, newTerminalProcessRunnerPrivate(t, base, args), name == "preview-refused")
			})
		}
		return
	}
	for _, kind := range []string{"source", "config", "control", "runtime", "prefix"} {
		t.Run(kind, func(t *testing.T) {
			base, src, path, args := terminalApplicationFixturePrivate(t)
			if kind != "prefix" {
				for _, name := range []string{"a.go", "b.go"} {
					if e := os.Remove(filepath.Join(src, name)); e != nil {
						t.Fatal(e)
					}
				}
			}
			x := newTerminalProcessRunnerPrivate(t, base, args)
			if kind == "prefix" {
				r, code, pid := x.run()
				if code != 0 {
					t.Fatal("prefix control")
				}
				applicationHostObservationPrivate(t, r, code, pid, true, false)
			}
			terminalScopePreviewCLIPrivate(t, x)
			switch kind {
			case "source":
				if e := os.WriteFile(filepath.Join(src, "c.go"), []byte("package owned\n\nfunc Changed() {}\n"), 0600); e != nil {
					t.Fatal(e)
				}
			case "config":
				c, e := loadCensusInventoryConfigPrivate(path)
				if e != nil {
					t.Fatal(e)
				}
				c.Seeds = []uint64{44, 45}
				saveInventoryConfigPrivate(t, path, c)
			case "control":
				x.args = append(x.args, "--exclude", "never-matches")
			case "runtime":
				x.args = append(x.args, "--server-arg", "changed-runtime-control")
			case "prefix":
				c, e := loadCensusInventoryConfigPrivate(path)
				if e != nil {
					t.Fatal(e)
				}
				p := filepath.Join(c.Application.Directory, censusApplicationLeafPrivate(0, "host"))
				if e = os.Remove(p); e != nil {
					t.Fatal(e)
				}
			}
			r, code, _ := x.run()
			assertInventoryPrivate(t, "ASSERT_SIX_PREVIEW_DRIFT_"+kind, code == 1 && r.StopCalls == 0 && r.ApplicationBinding != nil && r.ApplicationBinding.ClaimSHA256 == "" && r.Outcome == nil && r.Inventory == nil)
		})
	}
}

func TestCensusTerminalSixPreviewFreshNormalPrivate(t *testing.T) {
	base, src, path, args := terminalApplicationFixturePrivate(t)
	for _, name := range []string{"a.go", "b.go"} {
		if e := os.Remove(filepath.Join(src, name)); e != nil {
			t.Fatal(e)
		}
	}
	x := newTerminalProcessRunnerPrivate(t, base, args)
	// Supported delivery control first, in a separate state, so no generation of
	// the fresh normal scope is spent merely to discover its approval locator.
	controlBase, _, _, controlArgs := terminalApplicationFixturePrivate(t)
	control := newTerminalProcessRunnerPrivate(t, controlBase, controlArgs)
	if runtime.GOOS == "linux" {
		assertLinuxPrivateCLIRefusal(t, control, false)
		return
	}
	r, code, _ := control.run()
	if code != 0 || r.Status != censusTerminalSegmentStatusPrivate {
		t.Fatal("delivery control")
	}
	t.Log("ASSERT_SIX_PREVIEW_DELIVERY_CONTROL PASS")
	hash, plan := terminalScopePreviewCLIPrivate(t, x)
	again, againPlan := terminalScopePreviewCLIPrivate(t, x)
	assertInventoryPrivate(t, "ASSERT_SIX_PREVIEW_IDEMPOTENT", hash == again && plan == againPlan)
	c, e := loadCensusInventoryConfigPrivate(path)
	if e != nil {
		t.Fatal(e)
	}
	names, e := os.ReadDir(c.Application.Directory)
	if e != nil {
		t.Fatal(e)
	}
	for _, n := range names {
		if len(n.Name()) >= 8 && n.Name()[:8] == "segment-" {
			t.Fatal("preview spent generation", n.Name())
		}
	}
	// Ordinary unapproved EXECUTION remains spent, but its scope must match the
	// exact preview. The actual approved successor is covered by the pipeline.
	normal, exit, _ := x.run()
	assertInventoryPrivate(t, "ASSERT_SIX_PREVIEW_EXECUTION_SCOPE_MATCH", exit == 1 && normal.ScopeSHA256 == hash && normal.ApplicationBinding.FullPlanSHA256 == plan && normal.ApplicationBinding.ClaimSHA256 != "")
}
