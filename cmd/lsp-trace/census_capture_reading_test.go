package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"lsp-trace/census"
)

func TestCaptureReadingArguments(t *testing.T) {
	valid := []string{"dir", "--source", "x.go", "--start", "0:0", "--end", "2:0", "--encoding", "utf-16"}
	for _, args := range [][]string{valid, {"dir", "--evidence"}, {"dir", "--after", "token", "--size", "2"}, append(append([]string{}, valid...), "--after=token", "--size=3")} {
		if _, _, e := parseCaptureReadingArgs(args); e != nil {
			t.Fatal("P1 valid reading arguments", args, e)
		}
	}
	for _, args := range [][]string{nil, {""}, {"dir"}, {"dir", "--source", "x.go"}, {"dir", "--after", "token", "--start", "0:0"}, {"dir", "--evidence", "--source", "x.go"}, {"dir", "--evidence=true"}, {"dir", "--evidence", "--evidence"}, {"dir", "--after", ""}, {"dir", "--after"}, {"dir", "--after", "--evidence"}, {"dir", "--evidence", "--size", "0"}, {"dir", "--evidence", "--size", "-1"}, {"dir", "--evidence", "--size", "+1"}, {"dir", "--evidence", "--size", "18446744073709551616"}, {"dir", "--evidence", "--size", "2", "--size", "3"}, {"dir", "--evidence", "extra"}, {"dir", "--unknown"}, append(append([]string{}, valid...), "--encoding", "utf-8")} {
		if _, _, e := parseCaptureReadingArgs(args); e == nil {
			t.Fatal("P1 invalid reading arguments accepted", args)
		}
	}
}

// Re-exec the normal dispatch in a fresh process; no reader state is inherited.
func TestCaptureReadingProcess(t *testing.T) {
	raw := os.Getenv("CAPTURE_READING_ARGS")
	if raw == "" {
		return
	}
	var args []string
	if json.Unmarshal([]byte(raw), &args) != nil {
		os.Exit(2)
	}
	os.Exit(runContext(context.Background(), args, os.Stdout, os.Stderr))
}

type readingFailWriter struct{}

func (readingFailWriter) Write([]byte) (int, error) {
	return 0, errors.New("controlled output failure")
}
func TestCaptureReadingCLI(t *testing.T) {
	scope, dest, config := captureCLISetup(t)
	body := strings.Repeat("package p // 😀\r\n", 2100)
	if e := os.WriteFile(filepath.Join(scope, "x.go"), []byte(body), 0600); e != nil {
		t.Fatal(e)
	}
	captureCommitFixture(t, scope)
	var out, stderr bytes.Buffer
	if code := runContext(context.Background(), []string{"census", "capture", scope, dest}, &out, &stderr); code != 0 {
		t.Fatal("fixture capture", code, stderr.String())
	}
	raw, e := os.ReadFile(config)
	if e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(config, []byte(strings.Split(string(raw), "\n")[0]+"\n"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.Remove(filepath.Join(scope, "x.go")); e != nil {
		t.Fatal(e)
	}
	initial := []string{"census", "reading", dest, "--source", "x.go", "--start", "0:0", "--end", "2100:0", "--encoding", "utf-16"}
	call := func(args []string) census.CaptureReadingPage {
		t.Helper()
		out.Reset()
		stderr.Reset()
		if code := runContext(context.Background(), args, &out, &stderr); code != 0 {
			t.Fatal("reading", code, stderr.String())
		}
		var p census.CaptureReadingPage
		if e := json.Unmarshal(out.Bytes(), &p); e != nil {
			t.Fatal(e)
		}
		return p
	}
	first := call(initial)
	if first.Next == "" || first.Replay == "" {
		t.Fatal("P2 CLI missing replay/continuation")
	}
	binary, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	process := func(token string, size int) census.CaptureReadingPage {
		t.Helper()
		args, _ := json.Marshal([]string{"census", "reading", dest, "--after", token, "--size", strconv.Itoa(size)})
		cmd := exec.Command(binary, "-test.run=^TestCaptureReadingProcess$")
		cmd.Env = append(os.Environ(), "CAPTURE_READING_ARGS="+string(args))
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		raw, e := cmd.Output()
		if e != nil {
			t.Fatal("P3 fresh-process replay", e, stderr.String())
		}
		var p census.CaptureReadingPage
		if e := json.Unmarshal(raw, &p); e != nil {
			t.Fatal(e)
		}
		return p
	}
	replay := process(first.Replay, 1)
	if !reflect.DeepEqual(replay, first) {
		t.Fatal("P3 fresh initial replay mismatch")
	}
	later := process(first.Next, 2)
	if later.Position != 1 || !later.End || later.Next != "" {
		t.Fatal("P3 continuation size/position")
	}
	if !reflect.DeepEqual(later, process(later.Replay, 2)) {
		t.Fatal("P3 fresh later replay mismatch")
	}
	text := ""
	for _, p := range append(first.Parts, later.Parts...) {
		text += p.Text
	}
	if text != body {
		t.Fatal("P2 CLI exact reconstruction")
	}
	for _, args := range [][]string{append(append([]string{}, initial...), "--after", first.Replay), {"census", "reading", dest, "--after", first.Replay, "--evidence"}} {
		out.Reset()
		stderr.Reset()
		code := runContext(context.Background(), args, &out, &stderr)
		matching := args[len(args)-1] != "--evidence"
		if (code == 0) != matching {
			t.Fatal("P1 explicit cursor selection matching", code, stderr.String())
		}
		if !matching && out.Len() != 0 {
			t.Fatal("P3 conflict emitted partial page")
		}
	}
	stderr.Reset()
	if code := runContext(context.Background(), initial, readingFailWriter{}, &stderr); code == 0 || !strings.Contains(stderr.String(), "controlled output failure") {
		t.Fatal("P4 output failure ignored")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	out.Reset()
	stderr.Reset()
	if code := runContext(ctx, initial, &out, &stderr); code == 0 || out.Len() != 0 {
		t.Fatal("P4 canceled read emitted page")
	}
	// Evidence reading is independent of both Git and provider configuration.
	t.Setenv("PATH", t.TempDir())
	if e := os.RemoveAll(scope); e != nil {
		t.Fatal(e)
	}
	evidence := call([]string{"census", "reading", dest, "--evidence"})
	if evidence.Source != nil || evidence.SourceVerification != "DEFERRED" {
		t.Fatal("P4 evidence requires/upgrades source")
	}
	// The existing legacy read route must not be redirected to capture reading.
	out.Reset()
	stderr.Reset()
	if code := runContext(context.Background(), []string{"census", "read", dest}, &out, &stderr); code == 0 || strings.Contains(stderr.String(), "reading:") {
		t.Fatal("P1 legacy read was overloaded")
	}
	entries, e := os.ReadDir(dest)
	if e != nil || len(entries) != 1 || entries[0].Name() != "capture.json" {
		t.Fatal("P4 reading created durable state", e)
	}
}
