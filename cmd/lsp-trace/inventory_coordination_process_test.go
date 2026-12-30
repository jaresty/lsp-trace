package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	inv "lsp-trace/inventory"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

func TestInventoryCoordinationChild(t *testing.T) {
	if os.Getenv("LSP_INVENTORY_COORDINATION_CHILD") != "1" {
		return
	}
	var out io.Writer = os.Stdout
	if os.Getenv("LSP_INVENTORY_COORDINATION_LOST_ACK") == "1" {
		out = triageFailWriter{}
	}
	for i, a := range os.Args {
		if a == "--" {
			os.Exit(runInventoryWithQuestion(context.Background(), os.Args[i+1:], nil, out, os.Stderr, nil))
		}
	}
	os.Exit(2)
}
func TestInventoryCoordinationProcesses(t *testing.T) {
	dir, run := workCLIFixture(t)
	binary, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	command := func(ok, lost bool, args ...string) []byte {
		t.Helper()
		cmd := exec.Command(binary, append([]string{"-test.run=^TestInventoryCoordinationChild$", "--"}, args...)...)
		cmd.Env = append(os.Environ(), "LSP_INVENTORY_COORDINATION_CHILD=1")
		if lost {
			cmd.Env = append(cmd.Env, "LSP_INVENTORY_COORDINATION_LOST_ACK=1")
		}
		var out, errout bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &errout
		e := cmd.Run()
		if (e == nil) != ok {
			t.Fatalf("%v: %v %s", args, e, errout.String())
		}
		return out.Bytes()
	}
	claim := func(worker, request string) inventoryWorkResult {
		t.Helper()
		var w inventoryWorkResult
		if e := json.Unmarshal(command(true, false, "read", dir, "--worker", worker, "--request", request, "--size", "1"), &w); e != nil || w.Assignment == nil {
			t.Fatal("claim", e)
		}
		return w
	}
	a := claim("A", "A1")
	if a.View == nil || a.View.Page.Next == "" {
		t.Fatal("missing paginated evidence")
	}
	b := claim("B", "B1")
	if a.Assignment.Task == b.Assignment.Task {
		t.Fatal("active assignment reused")
	}
	replay := claim("A", "A1")
	if !reflect.DeepEqual(a, replay) {
		t.Fatal("independent-process replay differs")
	}
	command(false, false, "read", dir, "--worker", "B", "--request", "A1")
	selection := inv.Selection{Packet: &inv.PacketRequest{Task: a.Assignment.Task, Page: inv.PageRequest{Size: 1, After: a.View.Page.Next}}}
	selected, e := json.Marshal(selection)
	if e != nil {
		t.Fatal(e)
	}
	var view inv.View
	if e = json.Unmarshal(command(true, false, "read", dir, string(selected)), &view); e != nil || view.Packet == nil {
		t.Fatal("fresh-process resume", e)
	}
	command(true, false, "release", dir, string(run), b.Assignment.ID, "B")
	answer := inv.Answer{Assignment: a.Assignment.ID, Actor: "A", Description: []byte(`{"verdict":"COMPLETE","target_role":"Controlled process fixture","consumer_need":{"status":"UNRESOLVED","value":""},"provided_behavior":{"value":"Controlled behavior","consumer_relative":false},"boundary_contribution":"Controlled boundary","limitations":["Not semantic acceptance"]}`)}
	raw, e := json.Marshal(answer)
	if e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(t.TempDir(), "answer.json")
	if e = os.WriteFile(path, raw, 0600); e != nil {
		t.Fatal(e)
	}
	args := []string{"submit", dir, string(run), string(a.Assignment.Task.ID), fmt.Sprint(a.Assignment.Task.Revision), "A", path}
	command(false, true, args...)
	var receipt inventorySubmissionResult
	if e = json.Unmarshal(command(true, false, args...), &receipt); e != nil || !receipt.Accepted || !receipt.Receipt.Duplicate {
		t.Fatal("fresh-process lost acknowledgement recovery", e)
	}
	old := claim("A", "A1")
	if old.Disposition != "completed" {
		t.Fatal("completed request reallocated")
	}
	more := claim("A", "A2")
	if more.Assignment.Task != b.Assignment.Task {
		t.Fatal("new request failed to obtain released second task")
	}
}
