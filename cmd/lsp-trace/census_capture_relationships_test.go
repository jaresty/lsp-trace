package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"lsp-trace/census"
	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/capturegit"
	"lsp-trace/internal/fileuri"
)

func TestCaptureRelationshipsCLIArgs(t *testing.T) {
	t.Setenv("PATH", "")
	for _, route := range []string{"relationships", "relationship"} {
		var out, stderr bytes.Buffer
		if code := runContext(context.Background(), []string{"census", route, "--help"}, &out, &stderr); code != 0 || !strings.Contains(out.String(), "census "+route+" DIRECTORY") {
			t.Fatalf("P6 route help %d %s", code, stderr.String())
		}
		if code := runContext(context.Background(), []string{"census", route, "--help"}, readingFailWriter{}, &stderr); code == 0 {
			t.Fatal("P6 output error ignored")
		}
	}
	for _, args := range [][]string{{"relationships", "dir"}, {"relationships", "dir", "--method=incoming", "--attempt", "a"}, {"relationship", "dir", "--occurrence", "t"}} {
		if _, _, _, e := parseCaptureRelationshipsArgs(args); e != nil {
			t.Fatal("P6 valid args", e)
		}
	}
	for _, args := range [][]string{nil, {"relationships"}, {"relationship", "dir"}, {"relationships", "dir", "--method", "bogus"}, {"relationships", "dir", "--method", "incoming", "--method=outgoing"}, {"relationships", "dir", "--attempt=a", "--attempt=b"}, {"relationship", "dir", "--occurrence=t", "--occurrence=t"}, {"relationships", "dir", "--occurrence=t"}, {"relationship", "dir", "--method=incoming"}, {"relationships", "dir", "--attempt="}, {"relationships", "dir", "extra"}} {
		if _, _, _, e := parseCaptureRelationshipsArgs(args); e == nil {
			t.Fatal("P6 invalid args accepted", args)
		}
	}
	_, req, e := parseCaptureReadingArgs([]string{"dir", "--relationship-source", "t", "--size", "2"})
	if e != nil || req.Selection == nil || req.Selection.Relationship != "t" || req.Selection.Mode != "relationship" {
		t.Fatal("P6 reading selector", e)
	}
	for _, tail := range [][]string{{"--evidence"}, {"--symbol", "s"}, {"--source", "x.go"}, {"--encoding", "utf-16"}, {"--after", "c"}, {"--relationship-source=t"}, {"--size", "0"}, {"extra"}} {
		args := append([]string{"dir", "--relationship-source", "t"}, tail...)
		if _, _, e := parseCaptureReadingArgs(args); e == nil {
			t.Fatal("P6 mixed selectors accepted", args)
		}
	}
}
func TestCaptureRelationshipsCLIProcess(t *testing.T) {
	t.Run("selected", func(t *testing.T) { testCaptureRelationshipsCLIProcess(t, false) })
	t.Run("recursive-crossfile", func(t *testing.T) { testCaptureRelationshipsCLIProcess(t, true) })
}
func testCaptureRelationshipsCLIProcess(t *testing.T, recursive bool) {
	scope, dest, config := captureCLISetup(t)
	scope, e := filepath.EvalSymlinks(scope)
	if e != nil {
		t.Fatal(e)
	}
	body := strings.Repeat("package p // 😀\r\n", 2100)
	if e = os.WriteFile(filepath.Join(scope, "x.go"), []byte(body), 0600); e != nil {
		t.Fatal(e)
	}
	if recursive {
		if e = os.WriteFile(filepath.Join(scope, "y.go"), []byte(body), 0600); e != nil {
			t.Fatal(e)
		}
	}
	captureCommitFixture(t, scope)
	plan := provider.CapturePlan{Version: provider.CapturePlanVersion, DownDepth: 1, UpDepth: 1, Queries: []provider.CaptureQuery{{Path: "x.go", Digest: capturegit.Digest([]byte(body)), ByteLength: uint64(len(body)), Encoding: "utf-16", Definition: true}}}
	if recursive {
		plan.DownDepth = 2
		plan.UpDepth = 0
		plan.ExplorationRoots = []string{"."}
	}
	raw, _ := json.Marshal(plan)
	planPath := filepath.Join(t.TempDir(), "plan.json")
	if e = os.WriteFile(planPath, raw, 0600); e != nil {
		t.Fatal(e)
	}
	target, input, count := "x.go", scope, 1
	if recursive {
		target, input, count = "y.go", scope, 2
	}
	uri, _ := json.Marshal(fileuri.FromPath(filepath.Join(scope, target)))
	t.Setenv("CAPTURE_RELATIONSHIP_RESULT", `{"uri":`+string(uri)+`,"range":{"start":{"line":0,"character":0},"end":{"line":2100,"character":0}}}`)
	var out, stderr bytes.Buffer
	if code := runContext(context.Background(), []string{"census", "capture", input, dest, "--queries", planPath}, &out, &stderr); code != 0 {
		t.Fatal("controlled capture", code, stderr.String())
	}
	configRaw, e := os.ReadFile(config)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(config, []byte(strings.Split(string(configRaw), "\n")[0]+"\n"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.Remove(filepath.Join(scope, "x.go")); e != nil {
		t.Fatal(e)
	}
	if recursive {
		if e = os.Remove(filepath.Join(scope, "y.go")); e != nil {
			t.Fatal(e)
		}
	}
	call := func(args []string, into any) {
		t.Helper()
		out.Reset()
		stderr.Reset()
		if code := runContext(context.Background(), args, &out, &stderr); code != 0 {
			t.Fatal("offline CLI", code, stderr.String())
		}
		if e := json.Unmarshal(out.Bytes(), into); e != nil {
			t.Fatal(e)
		}
	}
	var all census.CaptureRelationships
	call([]string{"census", "relationships", dest}, &all)
	if len(all.Occurrences) != count {
		t.Fatalf("P6 relationship list: %+v", all)
	}
	row := all.Occurrences[count-1]
	c := row.Components[0]
	if recursive && (row.Locator.Path != "y.go" || c.SourceResolution != "verified-selected-source") {
		t.Fatal("P3 recursive cross-file provenance absent")
	}
	var inspected census.CaptureRelationshipInspection
	call([]string{"census", "relationship", dest, "--occurrence", row.Occurrence}, &inspected)
	if !reflect.DeepEqual(inspected.Relationship, row) {
		t.Fatal("P3 CLI occurrence changed")
	}
	var zero census.CaptureRelationships
	call([]string{"census", "relationships", dest, "--method", "incoming"}, &zero)
	if len(zero.Occurrences) != 0 || !reflect.DeepEqual(zero.Availability, all.Availability) {
		t.Fatal("P1 zero filter lost availability")
	}
	initial := []string{"census", "reading", dest, "--relationship-source", c.Token}
	var first census.CaptureReadingPage
	call(initial, &first)
	if first.Next == "" || first.Relationship == nil || first.Selection.Relationship != c.Token {
		t.Fatal("P4 initial continuation missing")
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
			t.Fatal("P4 fresh process", e, stderr.String())
		}
		var page census.CaptureReadingPage
		if e = json.Unmarshal(raw, &page); e != nil {
			t.Fatal(e)
		}
		return page
	}
	if replay := process(first.Replay, 1); !reflect.DeepEqual(replay, first) {
		t.Fatal("P4 first replay changed")
	}
	joined := ""
	page := first
	for {
		if page.Relationship == nil || !reflect.DeepEqual(page.Relationship, first.Relationship) || page.Revision != first.Revision || page.Selection.Relationship != c.Token {
			t.Fatal("P4 provenance downgrade")
		}
		for _, part := range page.Parts {
			joined += part.Text
		}
		if page.End {
			break
		}
		page = process(page.Next, 2)
		if replay := process(page.Replay, 2); !reflect.DeepEqual(replay, page) {
			t.Fatal("P4 later replay changed")
		}
	}
	if joined != body {
		t.Fatal("P4 fresh-process exact text reconstruction")
	}
	for _, args := range [][]string{{"census", "relationships", dest}, {"census", "relationship", dest, "--occurrence", row.Occurrence}, initial} {
		stderr.Reset()
		if code := runContext(context.Background(), args, readingFailWriter{}, &stderr); code == 0 || !strings.Contains(stderr.String(), "controlled output failure") {
			t.Fatal("P6 ignored output failure", stderr.String())
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		out.Reset()
		stderr.Reset()
		if code := runContext(ctx, args, &out, &stderr); code == 0 || out.Len() != 0 {
			t.Fatal("P6 canceled success")
		}
	}
	t.Setenv("PATH", "")
	var unavailable census.CaptureRelationships
	call([]string{"census", "relationships", dest}, &unavailable)
	if len(unavailable.Occurrences) != count || unavailable.Occurrences[count-1].Components[0].Readable {
		t.Fatal("P4 missing Git false authority")
	}
	out.Reset()
	stderr.Reset()
	if code := runContext(context.Background(), initial, &out, &stderr); code == 0 || out.Len() != 0 || !strings.Contains(stderr.String(), "git unavailable") {
		t.Fatal("P4 missing Git reading", stderr.String())
	}
	// Corrupt original evidence binding must fail globally, not return empty rows.
	manifestPath := filepath.Join(dest, "capture.json")
	raw, e = os.ReadFile(manifestPath)
	if e != nil {
		t.Fatal(e)
	}
	var manifest census.CaptureManifest
	if e = json.Unmarshal(raw, &manifest); e != nil {
		t.Fatal(e)
	}
	manifest.Evidence.Bytes++
	raw, _ = json.Marshal(manifest)
	if e = os.WriteFile(manifestPath, raw, 0600); e != nil {
		t.Fatal(e)
	}
	out.Reset()
	stderr.Reset()
	if code := runContext(context.Background(), []string{"census", "relationships", dest}, &out, &stderr); code == 0 || out.Len() != 0 {
		t.Fatal("P6 corrupt originals produced success")
	}
}
