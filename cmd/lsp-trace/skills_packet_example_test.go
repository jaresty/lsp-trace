package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Exercise the documented snippet itself, using native exports rather than a
// hand-written packet envelope. Python is an optional local reading tool, not a
// product dependency; this subtest explicitly skips where it is unavailable.
func testSkillSavedPacketExample(t *testing.T, skill []byte) {
	const start = "python3 - \"$BUNDLE/packet.json\" <<'PY'\n"
	_, rest, ok := strings.Cut(string(skill), start)
	if !ok {
		t.Fatal("missing saved packet example")
	}
	script, _, ok := strings.Cut(rest, "\nPY\n")
	if !ok {
		t.Fatal("unterminated saved packet example")
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("saved packet example requires an existing python3")
	}
	dir, run := workCLIFixture(t)
	orientation := filepath.Join(t.TempDir(), "orientation")
	code, raw, stderr := invokeWorkCLI(t, []string{"read", dir, "--worker", "example-author", "--request", "example", "--out", orientation}, "")
	var work inventoryWorkResult
	if code != 0 || json.Unmarshal(raw, &work) != nil || work.View == nil || work.View.Packet == nil {
		t.Fatal("native claim export failed", code, stderr)
	}
	task := work.View.Packet.Task
	selected := filepath.Join(t.TempDir(), "selected")
	code, _, stderr = invokeWorkCLI(t, []string{"assignment", dir, string(run), string(task.ID), fmt.Sprint(task.Revision), string(task.Evidence), task.Kind, "--member", work.View.Packet.Members[0], "--out", selected}, "")
	if code != 0 {
		t.Fatal("native selected export failed", code, stderr)
	}
	execute := func(path string) ([]byte, []byte, error) {
		t.Helper()
		cmd := exec.Command(python, "-", path)
		cmd.Stdin = strings.NewReader(script)
		var out, diagnostic bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &diagnostic
		err := cmd.Run()
		return out.Bytes(), diagnostic.Bytes(), err
	}
	for _, bundle := range []string{orientation, selected} {
		t.Run(filepath.Base(bundle), func(t *testing.T) {
			path := filepath.Join(bundle, "packet.json")
			packet, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var saved map[string]any
			if err := json.Unmarshal(packet, &saved); err != nil {
				t.Fatal(err)
			}
			p := saved["Packet"].(map[string]any)
			want := map[string]any{"Run": saved["Run"], "Status": saved["Status"], "Task": p["Task"], "Next": saved["Page"].(map[string]any)["Next"]}
			out, diagnostic, err := execute(path)
			var got map[string]any
			if err != nil || len(diagnostic) != 0 || json.Unmarshal(out, &got) != nil || !reflect.DeepEqual(got, want) {
				t.Fatal("metadata-only extraction differs (possible payload spill)", err)
			}
		})
	}
	for _, name := range []string{"claim.json", "request.json"} {
		t.Run("wrong-envelope-"+name, func(t *testing.T) {
			out, diagnostic, err := execute(filepath.Join(orientation, name))
			if err == nil || len(out) != 0 || !bytes.Contains(diagnostic, []byte("expected packet.json")) {
				t.Fatal("wrong envelope not rejected cleanly")
			}
		})
	}
	t.Run("mismatched-task", func(t *testing.T) {
		raw, err := os.ReadFile(filepath.Join(orientation, "packet.json"))
		if err != nil {
			t.Fatal(err)
		}
		var packet map[string]any
		if err := json.Unmarshal(raw, &packet); err != nil {
			t.Fatal(err)
		}
		packet["Packet"].(map[string]any)["Task"].(map[string]any)["ID"] = "wrong-task"
		raw, err = json.Marshal(packet)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "packet.json")
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		out, diagnostic, err := execute(path)
		if err == nil || len(out) != 0 || !bytes.Contains(diagnostic, []byte("expected packet.json")) {
			t.Fatal("mismatched task not rejected cleanly")
		}
	})
	for _, malformed := range []string{"{", "{}", `{"Packet":null,"Selection":{},"Page":{}}`} {
		path := filepath.Join(t.TempDir(), "packet.json")
		if err := os.WriteFile(path, []byte(malformed), 0600); err != nil {
			t.Fatal(err)
		}
		out, diagnostic, err := execute(path)
		if err == nil || len(out) != 0 || !bytes.Contains(diagnostic, []byte("expected packet.json")) {
			t.Fatal("malformed envelope not rejected cleanly")
		}
	}
}
