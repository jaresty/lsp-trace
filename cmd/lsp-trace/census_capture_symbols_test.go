package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"lsp-trace/census"
)

func TestCaptureSymbolsRoutes(t *testing.T) {
	t.Setenv("PATH", "")
	for _, route := range []string{"symbols", "symbol"} {
		t.Run(route, func(t *testing.T) {
			var out, stderr bytes.Buffer
			code := runContext(context.Background(), []string{"census", route, "--help"}, &out, &stderr)
			if code != 0 || !strings.Contains(out.String(), "census "+route+" DIRECTORY") {
				t.Fatalf("P4 public route missing: code=%d out=%s stderr=%s", code, out.String(), stderr.String())
			}
			if code = runContext(context.Background(), []string{"census", route, "--help"}, readingFailWriter{}, &stderr); code == 0 {
				t.Fatal("P4 help output error ignored")
			}
		})
	}
}
func TestCaptureSymbolReadingArgs(t *testing.T) {
	_, req, err := parseCaptureReadingArgs([]string{"capture", "--symbol", "occurrence", "--size", "2"})
	if err != nil || req.Selection == nil || req.Selection.Mode != "symbol" || req.Selection.Symbol != "occurrence" {
		t.Fatalf("P4 symbol reading selector missing: %+v %v", req, err)
	}
	for _, args := range [][]string{
		{"capture", "--symbol"}, {"capture", "--symbol", ""}, {"capture", "--symbol", "t", "extra"}, {"capture", "--symbol", "t", "--symbol=t"},
		{"capture", "--symbol", "t", "--evidence"}, {"capture", "--symbol", "t", "--source", "x.go"}, {"capture", "--symbol", "t", "--encoding", "utf-16"}, {"capture", "--symbol", "t", "--after", "t"},
		{"capture", "--symbol", "t", "--size", "0"}, {"capture", "--symbol", "t", "--size", "2", "--size=3"},
	} {
		if _, _, e := parseCaptureReadingArgs(args); e == nil {
			t.Fatal("P4 mixed/duplicate symbol selector accepted", args)
		}
	}
	for _, args := range [][]string{{"symbols", "dir"}, {"symbols", "dir", "--path=x.go", "--name", "main"}, {"symbol", "dir", "--occurrence", "token"}} {
		if _, _, _, e := parseCaptureSymbolsArgs(args); e != nil {
			t.Fatal("P4 valid symbol args", args, e)
		}
	}
	for _, args := range [][]string{
		nil, {"symbols"}, {"symbols", ""}, {"symbol", "dir"}, {"symbols", "dir", "extra"}, {"symbols", "dir", "--occurrence", "token"}, {"symbol", "dir", "--path", "x.go"},
		{"symbol", "dir", "--occurrence", "t", "--occurrence=t"}, {"symbols", "dir", "--name", "main", "--name=main"}, {"symbols", "dir", "--path", "x.go", "--path=x.go"},
		{"symbols", "dir", "--name="}, {"symbols", "dir", "--path", "--name"}, {"symbols", "dir", "--fallback"},
	} {
		if _, _, _, e := parseCaptureSymbolsArgs(args); e == nil {
			t.Fatal("P4 invalid symbol args accepted", args)
		}
	}
}

type captureClosedWriter struct {
	closed *bool
	bytes.Buffer
}

func (w *captureClosedWriter) Write(p []byte) (int, error) {
	if !*w.closed {
		return 0, errors.New("write before close")
	}
	return w.Buffer.Write(p)
}
func TestCaptureSymbolCloseBeforeOutput(t *testing.T) {
	for _, mode := range []string{"success", "read-error", "close-error", "both-errors", "write-error"} {
		t.Run(mode, func(t *testing.T) {
			closed := false
			w := &captureClosedWriter{closed: &closed}
			var out io.Writer = w
			readErr := error(nil)
			if mode == "read-error" || mode == "both-errors" {
				readErr = errors.New("controlled read failure")
			}
			closeErr := error(nil)
			if mode == "close-error" || mode == "both-errors" {
				closeErr = errors.New("controlled close failure")
			}
			if mode == "write-error" {
				out = readingFailWriter{}
			}
			err := finishCaptureOffline(out, func() error { closed = true; return closeErr }, map[string]string{"status": "selected"}, readErr)
			if !closed {
				t.Fatal("P4 offline store was not closed")
			}
			if mode == "success" {
				if err != nil || w.Len() == 0 {
					t.Fatal("P4 close-before-output success", err)
				}
				return
			}
			if err == nil {
				t.Fatal("P4 failure returned success")
			}
			if mode != "write-error" && w.Len() != 0 {
				t.Fatal("P4 read/close failure emitted partial success")
			}
			for _, cause := range []error{readErr, closeErr} {
				if cause != nil && !errors.Is(err, cause) {
					t.Fatal("P4 lost read/close cause", err)
				}
			}
			if mode == "write-error" && !strings.Contains(err.Error(), "controlled output failure") {
				t.Fatal("P4 output cause lost", err)
			}
		})
	}
}

func TestCaptureSymbolsCLIProcess(t *testing.T) {
	scope, dest, config := captureCLISetup(t)
	body := strings.Repeat("package p // 😀\r\n", 2100)
	if e := os.WriteFile(filepath.Join(scope, "x.go"), []byte(body), 0600); e != nil {
		t.Fatal(e)
	}
	captureCommitFixture(t, scope)
	t.Setenv("CAPTURE_SYMBOL_RESULT", `[{"name":"whole","kind":12,"range":{"start":{"line":0,"character":0},"end":{"line":2100,"character":0}},"selectionRange":{"start":{"line":0,"character":0},"end":{"line":0,"character":7}},"extension":{"opaque":true}}]`)
	var out, stderr bytes.Buffer
	if code := runContext(context.Background(), []string{"census", "capture", scope, dest}, &out, &stderr); code != 0 {
		t.Fatal("controlled capture", code, stderr.String())
	}
	configRaw, e := os.ReadFile(config)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(config, []byte(strings.Split(string(configRaw), "\n")[0]+"\n"), 0600); e != nil {
		t.Fatal(e)
	} // provider settings absent
	if e = os.Remove(filepath.Join(scope, "x.go")); e != nil {
		t.Fatal(e)
	}
	call := func(args []string, into any) {
		t.Helper()
		out.Reset()
		stderr.Reset()
		if code := runContext(context.Background(), args, &out, &stderr); code != 0 {
			t.Fatal("offline CLI", args, code, stderr.String())
		}
		if e := json.Unmarshal(out.Bytes(), into); e != nil {
			t.Fatal(e)
		}
	}
	var symbols census.CaptureSymbols
	call([]string{"census", "symbols", dest, "--path", "x.go", "--name", "whole"}, &symbols)
	if len(symbols.Occurrences) != 1 || !symbols.Occurrences[0].Readable {
		t.Fatalf("P4 symbols route: %+v", symbols)
	}
	row := symbols.Occurrences[0]
	var inspected census.CaptureSymbolInspection
	call([]string{"census", "symbol", dest, "--occurrence", row.Occurrence}, &inspected)
	if !reflect.DeepEqual(row, inspected.Symbol) {
		t.Fatal("P4 inspect changed selected occurrence")
	}
	var zero census.CaptureSymbols
	call([]string{"census", "symbols", dest, "--name", "WHOLE"}, &zero)
	if len(zero.Occurrences) != 0 || !reflect.DeepEqual(zero.Availability, symbols.Availability) {
		t.Fatal("P4 filtered-zero availability")
	}
	initial := []string{"census", "reading", dest, "--symbol", row.Occurrence}
	var first census.CaptureReadingPage
	call(initial, &first)
	if first.Next == "" || first.Symbol == nil || first.Symbol.Subject != row.Subject {
		t.Fatal("P3 initial symbol continuation missing")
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
			t.Fatal("P3 fresh process continuation", e, stderr.String())
		}
		var page census.CaptureReadingPage
		if e = json.Unmarshal(raw, &page); e != nil {
			t.Fatal(e)
		}
		return page
	}
	if replay := process(first.Replay, 1); !reflect.DeepEqual(replay, first) {
		t.Fatal("P3 fresh process initial provenance/replay changed")
	}
	joined := ""
	page := first
	for {
		if page.Selection.Symbol != row.Occurrence || page.Symbol == nil || !reflect.DeepEqual(page.Symbol, first.Symbol) || page.Revision != first.Revision {
			t.Fatal("P3 fresh process downgraded symbol provenance")
		}
		for _, part := range page.Parts {
			joined += part.Text
		}
		if page.End {
			break
		}
		page = process(page.Next, 2)
		if replay := process(page.Replay, 2); !reflect.DeepEqual(replay, page) {
			t.Fatal("P3 fresh process later replay changed")
		}
	}
	if joined != body {
		t.Fatal("P3 fresh process exact reconstruction")
	}
	for _, args := range [][]string{{"census", "symbols", dest}, {"census", "symbol", dest, "--occurrence", row.Occurrence}, initial} {
		stderr.Reset()
		if code := runContext(context.Background(), args, readingFailWriter{}, &stderr); code == 0 || !strings.Contains(stderr.String(), "controlled output failure") {
			t.Fatal("P4 route ignored output failure", args, code, stderr.String())
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		out.Reset()
		stderr.Reset()
		if code := runContext(ctx, args, &out, &stderr); code == 0 || out.Len() != 0 {
			t.Fatal("P4 canceled route emitted success", args)
		}
	}
	t.Setenv("PATH", "")
	var unavailable census.CaptureSymbols
	call([]string{"census", "symbols", dest}, &unavailable)
	if len(unavailable.Occurrences) != 1 || unavailable.Occurrences[0].Readable || !strings.Contains(strings.Join(unavailable.Occurrences[0].Limitations, ";"), "git unavailable") {
		t.Fatal("P4 missing Git listing qualification")
	}
	out.Reset()
	stderr.Reset()
	if code := runContext(context.Background(), initial, &out, &stderr); code == 0 || out.Len() != 0 || !strings.Contains(stderr.String(), "git unavailable") {
		t.Fatal("P4 missing Git source read false success", code, stderr.String())
	}
	var evidence census.CaptureReadingPage
	call([]string{"census", "reading", dest, "--evidence"}, &evidence)
	if evidence.Source != nil || evidence.SourceVerification != "DEFERRED" {
		t.Fatal("P4 evidence gained Git dependency")
	}
}
