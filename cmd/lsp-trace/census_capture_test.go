package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"lsp-trace/census"
	"lsp-trace/internal/jsonrpc"
	"lsp-trace/internal/server"
)

func TestCaptureCLIHelper(t *testing.T) {
	if os.Getenv("CAPTURE_SLICE01_HELPER") != "1" {
		return
	}
	r := bufio.NewReader(os.Stdin)
	for {
		n := 0
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				os.Exit(0)
			}
			if line == "\r\n" {
				break
			}
			if strings.HasPrefix(line, "Content-Length: ") {
				n, _ = strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "Content-Length: ")))
			}
		}
		raw := make([]byte, n)
		if _, err := io.ReadFull(r, raw); err != nil {
			os.Exit(2)
		}
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if json.Unmarshal(raw, &m) != nil {
			os.Exit(2)
		}
		if m.Method == "exit" {
			os.Exit(0)
		}
		if len(m.ID) == 0 {
			continue
		}
		result := "null"
		if m.Method == "initialize" {
			result = `{"capabilities":{"documentSymbolProvider":true,"definitionProvider":true,"referencesProvider":true,"callHierarchyProvider":true},"opaque":{"retain":1}}`
		} else if m.Method == "textDocument/documentSymbol" && os.Getenv("CAPTURE_SYMBOL_RESULT") != "" {
			result = os.Getenv("CAPTURE_SYMBOL_RESULT") // controlled fixture only
		} else if m.Method == "textDocument/definition" && os.Getenv("CAPTURE_RELATIONSHIP_RESULT") != "" {
			result = os.Getenv("CAPTURE_RELATIONSHIP_RESULT") // controlled fixture only
		}
		body := fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":%s}`, m.ID, result)
		fmt.Fprintf(os.Stdout, "Content-Length: %d\r\n\r\n%s", len(body), body)
	}
}
func captureCLISetup(t *testing.T) (scope, dest, config string) {
	t.Helper()
	scope = t.TempDir()
	store := t.TempDir()
	dest = filepath.Join(t.TempDir(), "capture")
	if err := os.WriteFile(filepath.Join(scope, "x.go"), []byte("package p\nfunc F() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	captureCommitFixture(t, scope)
	t.Setenv("CAPTURE_SLICE01_HELPER", "1")
	// Keep the controlled peer independent of the parent's race-runtime exit
	// behavior; the production CLI and owned transport remain race-instrumented.
	// No GORACE override, shared grace change, download or installation is used.
	binary := filepath.Join(t.TempDir(), "capture-peer.test.exe")
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	build := exec.Command(goTool, "test", "-c", "-o", binary, ".")
	for _, item := range os.Environ() {
		key, _, _ := strings.Cut(item, "=")
		switch key {
		case "GORACE", "GOOS", "GOARCH", "MINIMAL_LIVE_GOPLS", "GOENV", "GOPROXY", "GOSUMDB", "GOTOOLCHAIN", "GOWORK", "GOTELEMETRY", "GOPACKAGESDRIVER", "GOFLAGS":
			continue
		}
		build.Env = append(build.Env, item)
	}
	build.Env = append(build.Env, "GOENV=off", "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local", "GOWORK=off", "GOTELEMETRY=off", "GOPACKAGESDRIVER=off", "GOFLAGS=-mod=readonly")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("offline fixture build: %v\n%s", err, output)
	}
	config = fixtureConfig(t, "artifact_store = "+strconv.Quote(store)+"\ndefault_profile = \"fixture\"\n[profiles.fixture]\ncommand = "+strconv.Quote(binary)+"\nargs = [\"-test.run=^TestCaptureCLIHelper$\"]\n")
	return
}
func TestCaptureCLI(t *testing.T) {
	t.Run("capture-inspect-offline", func(t *testing.T) {
		scope, dest, config := captureCLISetup(t)
		var out, stderr bytes.Buffer
		code := run([]string{"census", "capture", scope, dest}, &out, &stderr)
		captureCheck(t, "P6-capture-exit", func() bool { return code == 0 })
		raw, err := os.ReadFile(filepath.Join(dest, "capture.json"))
		captureCheck(t, "P4-manifest-readable", func() bool { return err == nil })
		var m census.CaptureManifest
		decodeErr := json.Unmarshal(raw, &m)
		captureCheck(t, "P6-manifest-json", func() bool { return decodeErr == nil })
		captureCheck(t, "P4-manifest-completed", func() bool { return m.Status == "completed" })
		captureCheck(t, "P2-manifest-evidence", func() bool { return m.Evidence != nil })
		if err := os.RemoveAll(scope); err != nil {
			t.Fatal(err)
		}
		// Drop provider settings entirely; inspection must not try fallback startup.
		configRaw, err := os.ReadFile(config)
		if err != nil {
			t.Fatal(err)
		}
		first := strings.Split(string(configRaw), "\n")[0] + "\n"
		if err := os.WriteFile(config, []byte(first), 0600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", t.TempDir())
		out.Reset()
		stderr.Reset()
		inspectCode := run([]string{"census", "inspect", dest}, &out, &stderr)
		captureCheck(t, "P6-offline-inspect-exit", func() bool { return inspectCode == 0 })
		var view census.CaptureInspection
		viewErr := json.Unmarshal(out.Bytes(), &view)
		captureCheck(t, "P6-inspect-json", func() bool { return viewErr == nil })
		captureCheck(t, "P5-source-deferred", func() bool { return view.SourceVerification == "DEFERRED" })
		captureCheck(t, "P5-not-admitted", func() bool { return strings.Contains(view.ConsumerReadiness, "NOT_ADMITTED") })
		after, err := os.ReadFile(filepath.Join(dest, "capture.json"))
		captureCheck(t, "P4-inspect-readable", func() bool { return err == nil })
		captureCheck(t, "P4-inspect-immutable", func() bool { return bytes.Equal(after, raw) })
		// The old reader rejects this new carrier even if placed at its filename.
		if err := os.WriteFile(filepath.Join(dest, "census.json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
		out.Reset()
		stderr.Reset()
		oldCode := run([]string{"census", "read", dest}, &out, &stderr)
		captureCheck(t, "P6-old-consumer-rejection", func() bool { return oldCode != 0 })
	})
	t.Run("exclusive-destination", func(t *testing.T) {
		scope, dest, _ := captureCLISetup(t)
		if err := os.Mkdir(dest, 0700); err != nil {
			t.Fatal(err)
		}
		var out, stderr bytes.Buffer
		if code := run([]string{"census", "capture", scope, dest}, &out, &stderr); code == 0 {
			t.Fatal("existing destination overwritten")
		}
	})
	t.Run("forbid-traversal", func(t *testing.T) {
		for _, flag := range []string{"--down-depth", "--up-depth", "--explore-root"} {
			_, _, _, err := parseCaptureArgs([]string{"scope", "dest", flag, "1"})
			captureCheck(t, "P3-"+flag, func() bool { return err != nil })
		}
	})
	t.Run("help", func(t *testing.T) {
		var out, stderr bytes.Buffer
		code := run([]string{"census", "capture", "--help"}, &out, &stderr)
		captureCheck(t, "P6-help-exit", func() bool { return code == 0 })
		captureCheck(t, "P6-help-queries", func() bool { return strings.Contains(out.String(), "--queries PLAN.json") })
	})
	t.Run("cleanup-failure-not-success", func(t *testing.T) {
		scope, dest, _ := captureCLISetup(t)
		testHookOwnedTransportClosed = func(*server.Process, *jsonrpc.Conn) error { return errors.New("controlled cleanup failure") }
		defer func() { testHookOwnedTransportClosed = nil }()
		var out, stderr bytes.Buffer
		code := runContext(context.Background(), []string{"census", "capture", scope, dest}, &out, &stderr)
		captureCheck(t, "P4-cleanup-exit", func() bool { return code != 0 })
		raw, err := os.ReadFile(filepath.Join(dest, "capture.json"))
		captureCheck(t, "P4-cleanup-manifest-readable", func() bool { return err == nil })
		var m census.CaptureManifest
		decodeErr := json.Unmarshal(raw, &m)
		captureCheck(t, "P4-cleanup-manifest-json", func() bool { return decodeErr == nil })
		captureCheck(t, "P4-cleanup-status", func() bool { return m.Status == "failed" })
		captureCheck(t, "P2-cleanup-evidence", func() bool { return m.Evidence != nil })
	})
}
