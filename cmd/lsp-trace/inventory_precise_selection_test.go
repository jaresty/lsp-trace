package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	inv "lsp-trace/inventory"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestInventoryPreciseSelection(t *testing.T) {
	dir, run := workCLIFixture(t)
	code, raw, stderr := invokeWorkCLI(t, []string{"read", dir, "--worker", "fixture-author", "--request", "precise"}, "")
	var work inventoryWorkResult
	if code != 0 || json.Unmarshal(raw, &work) != nil || work.View == nil || work.View.Packet == nil {
		t.Fatal(code, stderr, string(raw))
	}
	task := work.View.Packet.Task
	id := work.View.Packet.Members[0]
	base := []string{"assignment", dir, string(run), string(task.ID), fmt.Sprint(task.Revision), string(task.Evidence), task.Kind}
	read := func(s inv.Selection) inv.View {
		t.Helper()
		raw, e := json.Marshal(s)
		if e != nil {
			t.Fatal(e)
		}
		code, out, stderr := invokeWorkCLI(t, []string{"read", dir, string(run), "-"}, string(raw))
		var v inv.View
		if code != 0 || json.Unmarshal(out, &v) != nil {
			t.Fatal(code, stderr, string(out))
		}
		return v
	}
	t.Run("native-json-presence", func(t *testing.T) {
		orientation := read(inv.Selection{Packet: &inv.PacketRequest{Task: task}})
		for _, form := range []string{`{}`, `{"Members":null,"Sections":null}`, `{"Members":[]}`, `{"Sections":[]}`} {
			var q inv.PacketRequest
			if err := json.Unmarshal([]byte(form), &q); err != nil {
				t.Fatal(err)
			}
			q.Task = task
			v := read(inv.Selection{Packet: &q})
			if q.Members != nil || q.Sections != nil {
				if len(v.Packet.Parts) != 0 || v.Packet.Instructions != "" {
					t.Fatal("explicit empty broadened")
				}
			} else if !reflect.DeepEqual(v, orientation) {
				t.Fatal("omitted/null differ")
			}
		}
		bad := fmt.Sprintf(`{"Packet":{"Task":%s,"Members":[],"Members":null}}`, mustTaskJSON(t, task))
		if code, _, _ := invokeWorkCLI(t, []string{"read", dir, string(run), "-"}, bad); code == 0 {
			t.Fatal("duplicate JSON field accepted")
		}
	})
	t.Run("terminal-render-and-bundle", func(t *testing.T) {
		for _, flags := range [][]string{{"--member", id}, {"--section", "root", "-"}} {
			args := append(append([]string{}, base...), flags...)
			_, s, e := parseInventoryAssignment(args)
			if e != nil {
				t.Fatal(e)
			}
			v := read(s)
			if v.Page.Next != "" || len(v.Packet.Parts) != 1 || v.Packet.Instructions != "" {
				t.Fatal("not terminal selected evidence", v.Page)
			}
			code, text, stderr := invokeWorkCLI(t, args, "")
			if code != 0 {
				t.Fatal(stderr)
			}
			// Use the actual captured native part, not a reserialized or invented View.
			part := v.Packet.Parts[0]
			if len(part.Content) == 0 || !bytes.Contains(text, []byte(inventoryBrowseBody(string(part.Content)))) {
				t.Fatal("terminal omitted or altered exact captured part")
			}
			for _, falsePromise := range []string{"later manifest section", "full metadata follows the source sections", "default reaches the first small member body"} {
				if bytes.Contains(text, []byte(falsePromise)) {
					t.Fatal("false promise", falsePromise)
				}
			}
			out := filepath.Join(t.TempDir(), "selected")
			code, _, stderr = invokeWorkCLI(t, append(args, "--out", out), "")
			if code != 0 {
				t.Fatal(stderr)
			}
			var saved struct {
				Selection inv.Selection
				inv.View
			}
			raw, e := os.ReadFile(filepath.Join(out, "packet.json"))
			if e != nil || json.Unmarshal(raw, &saved) != nil || !reflect.DeepEqual(saved.Selection, s) || !reflect.DeepEqual(saved.View, v) {
				t.Fatal("saved binding changed", e)
			}
			body, e := os.ReadFile(filepath.Join(out, "part-0001.bin"))
			if e != nil || !bytes.Equal(body, v.Packet.Parts[0].Content) {
				t.Fatal("selected bytes changed", e)
			}
			if _, e := os.Stat(filepath.Join(out, "candidate.json")); !os.IsNotExist(e) {
				t.Fatal("fabricated candidate", e)
			}
		}
	})
	t.Run("executable-continuation", func(t *testing.T) {
		args := append(append([]string{}, base...), "--member", id, "--section", "member-info", id, "--section", "root", "-", "--size", "1")
		_, s, e := parseInventoryAssignment(args)
		if e != nil {
			t.Fatal(e)
		}
		v := read(s)
		out := filepath.Join(t.TempDir(), "selected")
		code, _, stderr := invokeWorkCLI(t, append(args, "--out", out), "")
		if code != 0 {
			t.Fatal(stderr)
		}
		raw, e := os.ReadFile(filepath.Join(out, "brief.md"))
		if e != nil {
			t.Fatal(e)
		}
		chunks := strings.Split(string(raw), "```sh\n")
		if len(chunks) != 2 {
			t.Fatal("missing continuation")
		}
		line := strings.Split(chunks[1], "\n")[0]
		// Controlled paths have no quotes. Every shell argument is individually quoted.
		argv := strings.Split(strings.Trim(line, "'"), "' '")
		exe, e := os.Executable()
		if e != nil || argv[0] != exe || argv[1] != "inventory" {
			t.Fatal("executable binding", e)
		}
		_, next, nextOut, e := parseInventoryAssignmentOutput(argv[2:])
		if e != nil {
			t.Fatal(e)
		}
		want := s
		q := *s.Packet
		q.Page.After = v.Page.Next
		want.Packet = &q
		if !reflect.DeepEqual(next, want) {
			t.Fatal("continuation selection changed")
		}
		expected := read(next)
		code, _, stderr = invokeWorkCLI(t, argv[2:], "")
		if code != 0 {
			t.Fatal("continuation refused", stderr)
		}
		var saved struct {
			Selection inv.Selection
			inv.View
		}
		raw, e = os.ReadFile(filepath.Join(nextOut, "packet.json"))
		if e != nil || json.Unmarshal(raw, &saved) != nil || !reflect.DeepEqual(saved.Selection, next) || !reflect.DeepEqual(saved.View, expected) {
			t.Fatal("continuation output changed", e)
		}
	})
	t.Run("consumer-contracts", func(t *testing.T) {
		code, help, stderr := invokeWorkCLI(t, []string{"--help"}, "")
		if code != 0 {
			t.Fatal(stderr)
		}
		for _, path := range []string{"../../README.md", "../../docs/inventory-harness-workflow.md"} {
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			for _, phrase := range []string{"stable union", "nil versus empty", "precise-selection-v1", "no-selector", "two parts"} {
				if !bytes.Contains(raw, []byte(phrase)) {
					t.Errorf("%s lacks %q", path, phrase)
				}
			}
		}
		for _, phrase := range []string{"stable union", "nil versus empty", "precise-selection-v1", "no-selector", "two parts"} {
			if !bytes.Contains(help, []byte(phrase)) {
				t.Errorf("help lacks %q", phrase)
			}
		}
	})
	t.Run("empty-companion-export-refusal", func(t *testing.T) {
		if len(work.View.Packet.Members) < 2 {
			t.Fatal("fixture requires two members")
		}
		for _, q := range []inv.PacketRequest{{Task: task, Members: []string{}, Sections: []inv.PacketSelection{{Section: "root", MemberID: "-"}, {Section: "manifest", MemberID: "-"}}}, {Task: task, Members: work.View.Packet.Members[:2], Sections: []inv.PacketSelection{}}} {
			q.Page.Size = 1
			s := inv.Selection{Packet: &q}
			v := read(s)
			if v.Page.Next == "" {
				t.Fatal("fixture must exercise an unrepresentable continuation")
			}
			out := filepath.Join(t.TempDir(), "refused")
			e := exportInventoryAssignment(context.Background(), dir, out, s, v)
			if !errors.Is(e, inv.ErrInvalid) || !strings.Contains(e.Error(), "empty selector") {
				t.Fatal("unrepresentable export not clearly refused", e)
			}
			if _, e := os.Stat(out); !os.IsNotExist(e) {
				t.Fatal("refused export published", e)
			}
		}
	})
	t.Run("review-selected-and-orientation", func(t *testing.T) {
		description := `{"verdict":"COMPLETE","target_role":"Controlled community","consumer_need":{"status":"UNRESOLVED","value":""},"provided_behavior":{"value":"Controlled behavior","consumer_relative":false},"boundary_contribution":"Controlled boundary","limitations":["` + strings.Repeat("Controlled fixture, not semantic acceptance. ", 1000) + `"]}`
		args := []string{"respond", dir, string(run), string(task.ID), fmt.Sprint(task.Revision), "fixture-author", "describe", "-", "--assignment", work.Assignment.ID}
		if code, _, stderr := invokeWorkCLI(t, args, description); code != 0 {
			t.Fatal(stderr)
		}
		code, raw, stderr := invokeWorkCLI(t, []string{"read", dir, "--worker", "fixture-reviewer", "--request", "precise-review"}, "")
		var review inventoryWorkResult
		if code != 0 || json.Unmarshal(raw, &review) != nil || review.View == nil {
			t.Fatal(code, stderr)
		}
		q := inv.PacketRequest{Task: review.View.Packet.Task, Members: []string{id}}
		selection := inv.Selection{Packet: &q}
		selected := read(selection)
		if selected.Packet.Candidate == nil || selected.Packet.Instructions != "" || len(selected.Packet.Parts) != 1 || selected.Packet.Parts[0].Section != "member" {
			t.Fatal("selected review broadened")
		}
		out := filepath.Join(t.TempDir(), "review-selected")
		if err := exportInventoryAssignment(context.Background(), dir, out, selection, selected); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(out, "candidate.json")); !os.IsNotExist(err) {
			t.Fatal("candidate fabricated from binding", err)
		}
		brief, err := os.ReadFile(filepath.Join(out, "brief.md"))
		if err != nil || !bytes.Contains(brief, []byte("fresh no-selector")) {
			t.Fatal("missing candidate orientation guidance", err)
		}
		q.Members = nil
		q.Page.Size = 1
		var candidate []byte
		fragments := 0
		for {
			v := read(inv.Selection{Packet: &q})
			if v.Packet.Instructions == "" {
				t.Fatal("orientation lacks schema/instructions")
			}
			for _, p := range v.Packet.Parts {
				if p.Section == "candidate" {
					if p.Offset != len(candidate) {
						t.Fatal("candidate offset")
					}
					candidate = append(candidate, p.Content...)
					fragments++
				}
			}
			if v.Page.Next == "" {
				break
			}
			q.Page.After = v.Page.Next
		}
		if fragments < 2 || string(candidate) != description {
			t.Fatal("complete candidate not recovered via separate orientation")
		}
	})
}

func mustTaskJSON(t *testing.T, task inv.Task) string {
	t.Helper()
	raw, e := json.Marshal(task)
	if e != nil {
		t.Fatal(e)
	}
	return string(raw)
}
