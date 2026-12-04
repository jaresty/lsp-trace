//go:build darwin && lsp_trace_retained_native

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lsp-trace/internal/publication"
)

// Separate mock-only qualification of the side channel; never counted as the
// hosted native qualification. Each case starts a new run and acquires once.
func TestRetainedFirstAcquireStageMock(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	dir := t.TempDir()
	binary, fake, early := filepath.Join(dir, "owner"), filepath.Join(dir, "fake-lsp"), filepath.Join(dir, "early-exit")
	for _, args := range [][]string{{"build", "-mod=readonly", "-buildvcs=false", "-tags=lsp_trace_retained_stage", "-o", binary, "."}, {"build", "-mod=readonly", "-buildvcs=false", "-o", fake, "../fake-lsp"}} {
		if err := exec.CommandContext(ctx, "go", args...).Run(); err != nil {
			t.Fatal("fixture build failed", err)
		}
	}
	// The untrusted mock consumes an initialize header and exits. It must
	// not inherit the observation fd (nor have its stderr become evidence).
	if err := os.WriteFile(early, []byte("#!/bin/sh\nIFS= read -r header || exit 3\n(printf forged >&3) 2>/dev/null\nprintf secret-canary >&2\nexit 77\n"), 0700); err != nil {
		t.Fatal(err)
	}
	late := filepath.Join(dir, "exit-at-symbols")
	// The only successful request this mock answers is initialize. Exit at
	// documentSymbol inside the query callback, rather than during readiness.
	if err := os.WriteFile(late, []byte(`#!/usr/bin/python3
import json, sys
r, w = sys.stdin.buffer, sys.stdout.buffer
while True:
    header = r.readline(256)
    if not header.startswith(b'Content-Length: '): sys.exit(2)
    n = int(header.split(b':')[1])
    if not 0 < n <= 65536 or r.readline(256) != b'\r\n': sys.exit(2)
    msg = json.loads(r.read(n))
    if msg.get('method') == 'textDocument/documentSymbol': sys.exit(77)
    if msg.get('method') == 'initialize':
        caps = {'positionEncoding':'utf-16', 'documentSymbolProvider':True}
        raw = json.dumps({'jsonrpc':'2.0', 'id':msg['id'], 'result':{'capabilities':caps}}).encode()
        w.write(b'Content-Length: %d\r\n\r\n' % len(raw) + raw); w.flush()
`), 0700); err != nil {
		t.Fatal(err)
	}
	checked := filepath.Join(dir, "checked-success")
	if err := os.WriteFile(checked, []byte(`#!/usr/bin/python3
import os, stat, sys
if 'LSP_TRACE_QUALIFICATION_STAGE_BINDING' in os.environ: sys.exit(2)
for fd in range(3,128):
    try: info = os.fstat(fd)
    except OSError: continue
    if stat.S_ISREG(info.st_mode) and info.st_nlink == 0 and info.st_size == 32: sys.exit(2)
p = os.path.join(os.path.dirname(__file__), 'fake-lsp')
os.execv(p,[p])
`), 0700); err != nil {
		t.Fatal("fixture setup failed")
	}
	for _, tc := range []struct {
		name, command, stage string
		exit                 int
	}{
		{"missing-executable", filepath.Join(dir, "missing"), "unobserved", 1},
		{"exit-during-initialize", early, "execute-before-query-callback/unknown", 1},
		{"exit-at-symbols", late, "execute-query-callback-entered/consume", 1},
		{"missing-switch", checked, "unobserved", 0},
		{"mismatched-switch", checked, "unobserved", 0},
		{"mock-success", checked, "batch-result-returned", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("LSP_TRACE_RETAINED_GOPLS", tc.command)
			workspace, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(workspace, "a.go"), []byte("package fixture\nfunc One() {}\n"), 0600); err != nil {
				t.Fatal(err)
			}
			o := hostedRetainedFixtureOptions(t, workspace)
			store := hostedRetainedExpectedStore(o.PublicationRoot, publication.StorageDirectoryName)
			start := hostedRetainedStartArgv(o.Workspace, o.PublicationRoot, o.Profile, o.InventoryInterpreter, o.InventoryReviewer, o.StorageBytes, o.AcquisitionBytes, o.AcquisitionBatches, o.AcquisitionQueries, o.Sources)
			initial := decodeHostedRetainedOwner(t, runHostedRetainedCLI(t, ctx, binary, start), "", store)
			argv := requireHostedRetainedOperation(t, initial.Operations["acquire"], censusOwnerArgv(store, "acquire", initial.RunID, initial.Head))
			cmd := exec.CommandContext(ctx, binary, argv[1:]...)
			f := attachHostedRetainedStage(cmd)
			if f == nil {
				t.Fatal("stage channel unavailable")
			}
			defer f.Close()
			switch tc.name {
			case "missing-switch":
				cmd.Env = os.Environ()
			case "mismatched-switch":
				cmd.Env = append(os.Environ(), "LSP_TRACE_QUALIFICATION_STAGE_BINDING="+strings.Repeat("00", 32))
			}
			var refusal hostedRefusalStatus
			cmd.Stderr = &refusal
			raw, _ := cmd.Output()
			if tc.exit != 0 && refusal.label() != "REFUSED_OR_UNCERTAIN" {
				t.Fatal("public refusal changed")
			}
			if ctx.Err() != nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tc.exit {
				t.Fatal("unexpected outer receipt")
			}
			if got := hostedRetainedStage(f); got != tc.stage {
				t.Fatalf("retained_batch=%s want %s", got, tc.stage)
			}
			if tc.exit == 0 {
				v := decodeHostedRetainedOwner(t, raw, initial.RunID, store)
				if v.Acquisition == nil || v.Acquisition.Retained != 1 || !v.Acquisition.Prefix.Valid() {
					t.Fatal("missing retained prefix")
				}
			}
			t.Logf("exit=%d retained_batch=%s", tc.exit, tc.stage)
		})
	}
}
