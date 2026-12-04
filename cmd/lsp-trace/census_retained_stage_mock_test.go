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
	ordinary := filepath.Join(dir, "ordinary-owner")
	for _, args := range [][]string{{"build", "-mod=readonly", "-buildvcs=false", "-o", ordinary, "."}, {"build", "-mod=readonly", "-buildvcs=false", "-tags=lsp_trace_retained_stage", "-o", binary, "."}, {"build", "-mod=readonly", "-buildvcs=false", "-o", fake, "../fake-lsp"}} {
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
	// Each file selects one controlled documentSymbol outcome inside the query callback.
	const symbolResponder = `#!/usr/bin/python3
import json, sys, os
r, w = sys.stdin.buffer, sys.stdout.buffer
while True:
    header = r.readline(256)
    if not header.startswith(b'Content-Length: '): sys.exit(2)
    n = int(header.split(b':')[1])
    if not 0 < n <= 65536 or r.readline(256) != b'\r\n': sys.exit(2)
    msg = json.loads(r.read(n))
    if msg.get('method') == 'textDocument/documentSymbol':
        mode = os.path.basename(sys.argv[0])
        if mode == 'exit-at-symbols': sys.exit(77)
        reply = {'jsonrpc':'2.0','id':msg['id']}
        if mode == 'wrong-key-then-close':
            raw = json.dumps({'jsonrpc':'2.0','id':msg['id']+1,'error':{'code':-32603,'message':'private-fixture-canary'}}).encode()
            w.write(b'Content-Length: %d\r\n\r\n' % len(raw) + raw); w.flush(); sys.exit(77)
        if mode == 'keyed-symbol-error': reply['error'] = {'code':-32603,'message':'private-fixture-canary'}
        elif mode == 'empty-symbols': reply['result'] = []
        elif mode == 'wrong-symbol-shape': reply['result'] = {}
        else: sys.exit(2)
        raw = json.dumps(reply).encode()
        w.write(b'Content-Length: %d\r\n\r\n' % len(raw) + raw); w.flush()
    if msg.get('method') == 'shutdown':
        raw = json.dumps({'jsonrpc':'2.0','id':msg['id'],'result':None}).encode()
        w.write(b'Content-Length: %d\r\n\r\n' % len(raw) + raw); w.flush()
    if msg.get('method') == 'exit': sys.exit(0)
    if msg.get('method') == 'initialize':
        caps = {'positionEncoding':'utf-16', 'documentSymbolProvider':True}
        raw = json.dumps({'jsonrpc':'2.0', 'id':msg['id'], 'result':{'capabilities':caps}}).encode()
        w.write(b'Content-Length: %d\r\n\r\n' % len(raw) + raw); w.flush()
`
	for _, name := range []string{"exit-at-symbols", "keyed-symbol-error", "empty-symbols", "wrong-symbol-shape", "wrong-key-then-close"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(symbolResponder), 0700); err != nil {
			t.Fatal("fixture setup failed")
		}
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
		{"exit-at-symbols", late, "execute-query-callback-entered/consume/document-symbol-no-selected-response", 1},
		{"keyed-symbol-error", filepath.Join(dir, "keyed-symbol-error"), "execute-query-callback-entered/consume/document-symbol-selected-error", 1},
		{"wrong-symbol-shape", filepath.Join(dir, "wrong-symbol-shape"), "execute-query-callback-entered/consume/document-symbol-selected-non-error-call-failed", 1},
		{"wrong-key-then-close", filepath.Join(dir, "wrong-key-then-close"), "execute-query-callback-entered/consume/document-symbol-no-selected-response", 1},
		{"empty-symbols", filepath.Join(dir, "empty-symbols"), "batch-result-returned", 0},
		{"absent-channel", filepath.Join(dir, "keyed-symbol-error"), "unobserved", 1},
		{"ordinary-error", filepath.Join(dir, "keyed-symbol-error"), "unobserved", 1},
		{"ordinary-empty", filepath.Join(dir, "empty-symbols"), "unobserved", 0},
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
			owner := binary
			if strings.HasPrefix(tc.name, "ordinary-") {
				owner = ordinary
			}
			initial := decodeHostedRetainedOwner(t, runHostedRetainedCLI(t, ctx, owner, start), "", store)
			argv := requireHostedRetainedOperation(t, initial.Operations["acquire"], censusOwnerArgv(store, "acquire", initial.RunID, initial.Head))
			cmd := exec.CommandContext(ctx, owner, argv[1:]...)
			var f *os.File
			if owner == binary && tc.name != "absent-channel" {
				f = attachHostedRetainedStage(cmd)
				if f == nil {
					t.Fatal("stage channel unavailable")
				}
				defer f.Close()
			}
			switch tc.name {
			case "missing-switch":
				cmd.Env = os.Environ()
			case "mismatched-switch":
				cmd.Env = append(os.Environ(), "LSP_TRACE_QUALIFICATION_STAGE_BINDING="+strings.Repeat("00", 32))
			}
			var refusal hostedRefusalStatus
			cmd.Stderr = &refusal
			raw, _ := cmd.Output()
			if strings.Contains(string(raw), "private-fixture-canary") || strings.Contains(string(refusal.b[:refusal.n]), "private-fixture-canary") {
				t.Fatal("provider canary crossed public boundary")
			}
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
