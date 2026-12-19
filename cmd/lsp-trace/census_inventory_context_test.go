//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	ai "lsp-trace/internal/applicationinventory"
	"lsp-trace/internal/inventoryview"
)

type contextReaderFixture struct {
	work    ai.WorkManifest
	current ai.DurableTask
	records map[int]censusContextRecord
	calls   []int
}

func (f *contextReaderFixture) Work(context.Context, string) (ai.WorkManifest, error) {
	return f.work, nil
}
func (f *contextReaderFixture) Task(context.Context, string, string) (ai.DurableTask, error) {
	return f.current, nil
}
func (f *contextReaderFixture) record(_ context.Context, _ ai.DurableTask, r ai.RecordWork) (censusContextRecord, error) {
	f.calls = append(f.calls, r.Binding.Index)
	v, ok := f.records[r.Binding.Index]
	if !ok {
		return v, errors.New("missing")
	}
	return v, nil
}
func contextFixture() (*contextReaderFixture, inventoryview.AttachmentSelection) {
	task := ai.DurableTask{RunID: strings.Repeat("a", 64), TaskID: "task", Phase: "Published", Status: "PUBLISHED"}
	f := &contextReaderFixture{work: ai.WorkManifest{Task: task}, current: task, records: map[int]censusContextRecord{}}
	for _, i := range []int{8, 2} {
		binding := ai.RecordBinding{Version: ai.RecordsVersionV1, RunID: task.RunID, Index: i, LeadID: "lead", SHA256: "sha256:" + strings.Repeat("b", 64), Bytes: 123}
		r := ai.RecordWork{Index: i, LeadID: "lead", Binding: binding}
		f.work.Records = append(f.work.Records, r)
		manifest := json.RawMessage(`{"Root":{"NodeID":"node"},"values":[1,2],"large":9007199254740993}`)
		if i == 8 {
			manifest = json.RawMessage(`{"Root":{"NodeID":"other"},"values":[2,1],"large":9007199254740993}`)
		}
		f.records[i] = censusContextRecord{Manifest: manifest, NodeID: "node", Binding: binding, Operations: map[string][]string{"record_root": {"lsp-trace", "census", "durable", "record-view", task.RunID, task.TaskID, "root", "-", "0", "text"}, "current_task": {"lsp-trace", "census", "durable", "task", task.RunID}, "submit": {"lsp-trace", "census", "durable", "submit", task.RunID}}}
	}
	return f, inventoryview.AttachmentSelection{Snapshot: strings.Repeat("c", 64), RunID: task.RunID, Anchor: "anchor", Manifest: f.records[2].Manifest}
}
func TestInventoryContextMatch(t *testing.T) {
	for _, tc := range []string{"exact", "reordered", "same-node-mismatch", "ambiguous", "large-number", "missing-null", "array-order"} {
		t.Run(tc, func(t *testing.T) {
			f, s := contextFixture()
			good := tc == "exact" || tc == "reordered"
			switch tc {
			case "reordered":
				f.work.Records[0], f.work.Records[1] = f.work.Records[1], f.work.Records[0]
			case "same-node-mismatch":
				s.Manifest = json.RawMessage(`{"Root":{"NodeID":"node"}}`)
			case "ambiguous":
				r := f.records[8]
				r.Manifest = s.Manifest
				f.records[8] = r
			case "large-number":
				s.Manifest = bytes.Replace(s.Manifest, []byte("9007199254740993"), []byte("9007199254740992"), 1)
			case "array-order":
				s.Manifest = bytes.Replace(s.Manifest, []byte("[1,2]"), []byte("[2,1]"), 1)
			case "missing-null":
				s.Manifest = append(append(json.RawMessage{}, s.Manifest[:len(s.Manifest)-1]...), []byte(`,"extra":null}`)...)
			}
			var out bytes.Buffer
			err := writeCensusInventoryContext(context.Background(), f, s, "/explicit/store", &out)
			if !good {
				if err == nil || out.Len() != 0 {
					t.Fatal("P2 accepted non-unique/full match", err, out.String())
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var h censusInventoryContextHandoff
			if err = json.Unmarshal(out.Bytes(), &h); err != nil {
				t.Fatal(err)
			}
			if h.Binding.Index != 2 || h.NodeID != "node" || len(f.calls) != 2 {
				t.Fatal("P2 used ordinal or skipped record", h, f.calls)
			}
			if h.CanSubmit || h.Operations["submit"] != nil {
				t.Fatal("P3 submission advertised")
			}
			for _, argv := range h.Operations {
				if len(argv) < 2 || argv[len(argv)-2] != "--store" || argv[len(argv)-1] != "/explicit/store" {
					t.Fatal("P1 unpinned", argv)
				}
			}
		})
	}
}
func TestInventoryContextTaskGuards(t *testing.T) {
	for _, tc := range []string{"pending", "phase", "run", "task-change", "phase-change", "status-change", "run-change", "cancel"} {
		t.Run(tc, func(t *testing.T) {
			f, s := contextFixture()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch tc {
			case "pending":
				f.work.Task.Status = "PENDING"
			case "phase":
				f.work.Task.Phase = "Describe"
			case "run":
				f.work.Task.RunID = "other"
			case "task-change":
				f.current.TaskID = "new"
			case "phase-change":
				f.current.Phase = "Describe"
			case "status-change":
				f.current.Status = "PENDING"
			case "run-change":
				f.current.RunID = "other"
			case "cancel":
				cancel()
			}
			if tc == "pending" || tc == "phase" || tc == "run" {
				// A stable but ineligible task must fail, not merely a changed task.
				f.current = f.work.Task
			}
			var out bytes.Buffer
			if err := writeCensusInventoryContext(ctx, f, s, "/explicit/store", &out); err == nil || out.Len() != 0 {
				t.Fatal("P3 accepted task change", err)
			}
		})
	}
}

type contextShortWriter struct{}

func (contextShortWriter) Write(b []byte) (int, error) { return len(b) - 1, nil }
func TestInventoryContextReadOnlyOperations(t *testing.T) {
	f, s := contextFixture()
	r := f.records[2]
	r.Operations["record_root"] = []string{"lsp-trace", "census", "durable", "submit", s.RunID}
	f.records[2] = r
	var out bytes.Buffer
	if err := writeCensusInventoryContext(context.Background(), f, s, "/store", &out); err == nil || out.Len() != 0 {
		t.Fatal("P3 accepted submission under read label")
	}
}

func TestInventoryContextOutputGuards(t *testing.T) {
	f, s := contextFixture()
	if err := writeCensusInventoryContext(context.Background(), f, s, "/store", contextShortWriter{}); !errors.Is(err, io.ErrShortWrite) {
		t.Fatal("short write", err)
	}
	var out bytes.Buffer
	if err := writeCensusInventoryContext(context.Background(), f, s, strings.Repeat("x", 48<<10), &out); err == nil || out.Len() != 0 {
		t.Fatal("P3 output bound", err)
	}
}
func TestInventoryContextExplicitArgs(t *testing.T) {
	good := []string{"file", "anchor", "--store", "/store", "--snapshot", strings.Repeat("a", 64)}
	if _, _, _, _, err := parseCensusInventoryContextArgs(good); err != nil {
		t.Fatal(err)
	}
	var out, diag bytes.Buffer
	missing := append([]string{}, good...)
	missing[0] = t.TempDir() + "/absent-inventory"
	if code := runCensusDurable(append([]string{"inventory-context"}, missing...), strings.NewReader(""), &out, &diag); code == 0 || out.Len() != 0 || !strings.Contains(diag.String(), "inventory-context:") || !strings.Contains(diag.String(), "absent-inventory") {
		t.Fatal("P4 early dispatch did not select local inventory before store", code, out.String(), diag.String())
	}
	for _, args := range [][]string{good[:2], good[:4], append(append([]string{}, good...), "extra"), append(append([]string{}, good...), "--store", "/other"), append(append([]string{}, good...), "--snapshot", strings.Repeat("b", 64)), {"file", "anchor", "--store", "", "--snapshot", "hash"}, {"file", "anchor", "--unknown", "x"}} {
		if _, _, _, _, err := parseCensusInventoryContextArgs(args); err == nil {
			t.Fatal("P1 accepted", args)
		}
		var out, diag bytes.Buffer
		if code := runCensusDurable(append([]string{"inventory-context"}, args...), strings.NewReader(""), &out, &diag); code == 0 || out.Len() != 0 {
			t.Fatal("P1 dispatch accepted", code, out.String())
		}
	}
}
