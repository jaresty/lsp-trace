package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lsp-trace/census"
	"lsp-trace/internal/jsonrpc"
	"lsp-trace/internal/server"
)

func TestCaptureSourceCLI(t *testing.T) {
	t.Run("provider-free-read", func(t *testing.T) {
		scope, dest, config := captureCLISetup(t)
		var out, stderr bytes.Buffer
		if code := runContext(context.Background(), []string{"census", "capture", scope, dest}, &out, &stderr); code != 0 {
			t.Fatal("fixture capture", code, stderr.String())
		}
		raw, e := os.ReadFile(config)
		if e != nil {
			t.Fatal(e)
		}
		os.WriteFile(config, []byte(strings.Split(string(raw), "\n")[0]+"\n"), 0600)
		os.Remove(filepath.Join(scope, "x.go"))
		out.Reset()
		stderr.Reset()
		code := runContext(context.Background(), []string{"census", "source", dest, "--path", "x.go", "--start", "0:0", "--end", "1:0", "--encoding", "utf-16"}, &out, &stderr)
		var result census.CaptureSourceRange
		decode := json.Unmarshal(out.Bytes(), &result)
		if code != 0 || decode != nil || result.Text != "package p\n" {
			t.Fatalf("P5.cli: code=%d decode=%v text=%q stderr=%s", code, decode, result.Text, stderr.String())
		}
	})
	for _, kind := range []string{"dirty-pre", "dirty-cleanup", "head-cleanup"} {
		t.Run(kind, func(t *testing.T) {
			scope, dest, _ := captureCLISetup(t)
			calls := 0
			previous := testHookOwnedTransportClosed
			defer func() { testHookOwnedTransportClosed = previous }()
			if kind == "dirty-pre" {
				os.WriteFile(filepath.Join(scope, "x.go"), []byte("dirty before launch"), 0600)
			}
			testHookOwnedTransportClosed = func(*server.Process, *jsonrpc.Conn) error {
				calls++
				if kind == "dirty-cleanup" {
					return os.WriteFile(filepath.Join(scope, "x.go"), []byte("dirty after cleanup"), 0600)
				}
				if kind == "head-cleanup" {
					captureFixtureGit(t, scope, "commit", "--allow-empty", "-qm", "HEAD moved after cleanup")
				}
				return nil
			}
			var out, stderr bytes.Buffer
			code := runContext(context.Background(), []string{"census", "capture", scope, dest}, &out, &stderr)
			raw, e := os.ReadFile(filepath.Join(dest, "capture.json"))
			if e != nil {
				t.Fatal("fixture manifest", e)
			}
			var m census.CaptureManifest
			if e = json.Unmarshal(raw, &m); e != nil {
				t.Fatal(e)
			}
			if kind == "dirty-pre" {
				if code == 0 || calls != 0 {
					t.Fatal("P1.pre: dirty repository launched provider", code, calls)
				}
				return
			}
			out.Reset()
			stderr.Reset()
			inspectCode := runContext(context.Background(), []string{"census", "inspect", dest}, &out, &stderr)
			var view census.CaptureInspection
			decode := json.Unmarshal(out.Bytes(), &view)
			if code == 0 || calls != 1 || m.Evidence == nil || inspectCode != 0 || decode != nil || view.State == nil || view.State.GitAfter.Status != "failed" || len(view.State.Initialization.Result) == 0 {
				t.Fatalf("P4.post: missing failed retained post-cleanup evidence code=%d calls=%d manifest=%+v inspect=%d decode=%v", code, calls, m, inspectCode, decode)
			}
		})
	}
}
func TestCaptureSourceArguments(t *testing.T) {
	valid := []string{"dir", "--path", "x.go", "--start", "0:0", "--end", "1:0", "--encoding", "utf-16"}
	for _, kind := range []string{"valid", "missing", "duplicate", "negative", "overflow", "malformed", "encoding", "escape", "extra"} {
		t.Run(kind, func(t *testing.T) {
			args := append([]string(nil), valid...)
			switch kind {
			case "missing":
				args = args[:7]
			case "duplicate":
				args = append(args, "--path", "x.go")
			case "negative":
				args[4] = "-1:0"
			case "overflow":
				args[4] = "4294967296:0"
			case "malformed":
				args[4] = "1:+2"
			case "encoding":
				args[8] = "guess"
			case "escape":
				args[2] = "../x.go"
			case "extra":
				args = append(args, "other")
			}
			_, _, e := parseCaptureSourceArgs(args)
			if (e == nil) != (kind == "valid") {
				t.Fatal("P5.arguments: wrong strict parsing disposition", kind, e)
			}
		})
	}
}
