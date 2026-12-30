package inventory

import (
	"context"
	"encoding/json"
	"lsp-trace/structure"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCaptureInventoryVertical(t *testing.T) {
	cd, ref, workspace, manifest := projectionFixture(t, projectionOptions{supportOnly: true})
	deps := ReferenceDependencies{Artifacts: cd.Artifacts, Objects: cd.Objects}
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "inventory.json")
	o, run, err := StartRetained(ctx, path, ref, nil, deps)
	if err != nil {
		t.Fatal(err)
	}
	if o.state.Status != "ready" || len(o.state.Partition.Tasks) != 2 {
		t.Fatalf("rooted tasks: %s %d", o.state.Status, len(o.state.Partition.Tasks))
	}
	if len(o.state.Partition.CaptureRoots) != 4 || len(o.state.Partition.Communities) != 3 {
		t.Fatal("seed/support accounting")
	}
	// Mutable public manifests and workspace source files are not continuation dependencies.
	if err = os.Remove(manifest); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"x.go", "y.go"} {
		if err = os.Remove(filepath.Join(workspace, name)); err != nil {
			t.Fatal(err)
		}
	}
	reopen := func() {
		t.Helper()
		o, err = ReopenReferenceContext(ctx, path, deps)
		if err != nil {
			t.Fatal(err)
		}
	}
	reopen()
	work, err := o.AcquireWork(ctx, run, "worker-a", "first")
	if err != nil || work.Assignment == nil {
		t.Fatal(work, err)
	}
	first := work.Assignment
	packet, parts := readWholePacket(t, o, run, first.Task)
	body, provenance := false, false
	for _, p := range parts {
		if p.Section == "member" && strings.Contains(string(p.Content), "func ") {
			body = true
		}
		if p.Section == "member-info" {
			provenance = true
		}
	}
	if !body || !provenance || len(packet.Roots) == 0 {
		t.Fatal("real packet missing bodies/provenance")
	}
	answer := Answer{Assignment: first.ID, Actor: "worker-a", Description: controlledDescription}
	receipt, err := o.Submit(ctx, run, first.Task.ID, first.Task.Revision, answer)
	if err != nil || receipt.Duplicate {
		t.Fatal(receipt, err)
	}
	reopen()
	retry, err := o.Submit(ctx, run, first.Task.ID, first.Task.Revision, answer)
	if err != nil || !retry.Duplicate {
		t.Fatal("exact retry", retry, err)
	}
	changed := answer
	changed.Description = append([]byte(" "), answer.Description...)
	if _, err = o.Submit(ctx, run, first.Task.ID, first.Task.Revision, changed); err == nil {
		t.Fatal("conflicting retry accepted")
	}
	completed, err := o.AcquireWork(ctx, run, "worker-a", "first")
	if err != nil || completed.Disposition != "completed" {
		t.Fatal(completed, err)
	}
	next, err := o.AcquireWork(ctx, run, "worker-a", "next")
	if err != nil || next.Assignment == nil || next.Assignment.Task.Kind != "describe" || next.Assignment.Task.ID == first.Task.ID {
		t.Fatal("self review/next", next, err)
	}
	reopen()
	reviewer, err := o.AcquireWork(ctx, run, "worker-b", "review")
	if err != nil || reviewer.Assignment == nil || reviewer.Assignment.Task.Kind != "review" {
		t.Fatal(reviewer, err)
	}
	candidate, _ := readWholePacket(t, o, run, reviewer.Assignment.Task)
	if candidate.Candidate == nil || candidate.Candidate.Author != "worker-a" {
		t.Fatal("candidate binding")
	}
	roots, err := o.ReadContext(ctx, run, Selection{StructureRead: &StructureRequest{Kind: "roots", Page: PageRequest{Size: 10}}})
	if err != nil || len(roots.Structure.CaptureRoots) != 4 {
		t.Fatal("ordinary root accounting", err)
	}
}

func TestCaptureInventorySubjectAndInsufficient(t *testing.T) {
	for _, conflict := range []bool{false, true} {
		t.Run(map[bool]string{false: "ordinary", true: "conflict"}[conflict], func(t *testing.T) {
			cd, ref, _, _ := projectionFixture(t, projectionOptions{noUnits: true, conflict: conflict})
			deps := ReferenceDependencies{Artifacts: cd.Artifacts, Objects: cd.Objects}
			ctx := context.Background()
			result, err := structure.DeriveCapture(ctx, ref, cd, structure.CaptureRequest{})
			if err != nil {
				t.Fatal(err)
			}
			o, _, err := StartRetained(ctx, filepath.Join(t.TempDir(), "insufficient.json"), ref, nil, deps)
			if err != nil || o.state.Status != "failed" || len(o.state.Partition.Tasks) != 0 {
				t.Fatal("fabricated work", err)
			}
			token := ""
			for _, occ := range result.Occurrences {
				if occ.Symbol.Name == "a" && occ.SelectedFile && occ.Symbol.Readable {
					token = occ.Symbol.Occurrence
					break
				}
			}
			q := structure.CaptureRequest{Mode: structure.CaptureSubjects, Occurrences: []string{token}}
			o, run, err := StartRetained(ctx, filepath.Join(t.TempDir(), "subject.json"), ref, &q, deps)
			if err != nil {
				t.Fatal(err)
			}
			var detail structure.CaptureResult
			if err = json.Unmarshal(o.state.Partition.Structure, &detail); err != nil {
				t.Fatal(err)
			}
			if detail.Numerical != nil || len(detail.Communities) != 0 || len(o.state.Partition.Tasks) != 1 {
				t.Fatal("subject numerical partition")
			}
			work, err := o.AcquireWork(ctx, run, "subject-worker", "first")
			if err != nil {
				t.Fatal(err)
			}
			packet, parts := readWholePacket(t, o, run, work.Assignment.Task)
			if strings.Contains(packet.Instructions, "Describe the provisional community") {
				t.Fatal("subject instructions claim community")
			}
			found := false
			for _, p := range parts {
				if p.Section == "member" && strings.Contains(string(p.Content), "func a") {
					found = true
				}
			}
			if !found {
				t.Fatal("chosen extent unavailable")
			}
			q.Occurrences = append(q.Occurrences, token)
			if _, _, err = StartRetained(ctx, filepath.Join(t.TempDir(), "duplicate.json"), ref, &q, deps); err == nil {
				t.Fatal("duplicate canonical selection admitted")
			}
		})
	}
}

func TestCaptureInventoryFreshSource(t *testing.T) {
	cd, ref, _, _ := projectionFixture(t, projectionOptions{})
	deps := ReferenceDependencies{Artifacts: cd.Artifacts, Objects: cd.Objects}
	ctx := context.Background()
	o, run, err := StartRetained(ctx, filepath.Join(t.TempDir(), "inventory.json"), ref, nil, deps)
	if err != nil {
		t.Fatal(err)
	}
	w, err := o.AcquireWork(ctx, run, "worker", "claim")
	if err != nil {
		t.Fatal(err)
	}
	q := PacketRequest{Task: w.Assignment.Task, Page: PageRequest{Size: 1}}
	page, err := o.ReadContext(ctx, run, Selection{Packet: &q})
	if err != nil || page.Page.Next == "" {
		t.Fatal(err)
	}
	q.Page.After = page.Page.Next
	q.Sections = []PacketSelection{{Section: "root", MemberID: "-"}}
	if _, err = o.ReadContext(ctx, run, Selection{Packet: &q}); err == nil {
		t.Fatal("cursor survived selector change")
	}
	gitdir := o.state.Partition.Members[0].Provenance.Repository.GitDir
	moved := gitdir + "-hidden"
	if err = os.Rename(gitdir, moved); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.Rename(moved, gitdir); err != nil {
			t.Error(err)
		}
	}()
	if _, err = o.ReadContext(ctx, run, Selection{Packet: &PacketRequest{Task: w.Assignment.Task}}); err == nil {
		t.Fatal("missing Git read succeeded")
	}
	if _, err = o.Submit(ctx, run, w.Assignment.Task.ID, w.Assignment.Task.Revision, Answer{Assignment: w.Assignment.ID, Actor: "worker", Description: controlledDescription}); err == nil {
		t.Fatal("missing Git submission succeeded")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = o.ReadContext(canceled, run, Selection{Index: &PageRequest{Size: 1}}); err == nil {
		t.Fatal("canceled output succeeded")
	}
}

func TestCaptureInventoryTamper(t *testing.T) {
	cd, ref, _, _ := projectionFixture(t, projectionOptions{})
	deps := ReferenceDependencies{Artifacts: cd.Artifacts, Objects: cd.Objects}
	ctx := context.Background()
	o, _, err := StartRetained(ctx, filepath.Join(t.TempDir(), "inventory.json"), ref, nil, deps)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"policy", "membership", "selector", "capture"} {
		t.Run(kind, func(t *testing.T) {
			state := clone(o.state)
			var detail structure.CaptureResult
			_ = json.Unmarshal(state.Partition.Structure, &detail)
			switch kind {
			case "policy":
				detail.Policy.CallSiteMass++
			case "membership":
				detail.Communities[0].Members = nil
			case "selector":
				state.Partition.Tasks[0].SelectorKind = "subject"
			case "capture":
				detail.Capture.Bytes++
			}
			if kind != "selector" {
				b, p, e := capturePreparation(detail)
				if e != nil {
					t.Fatal(e)
				}
				state.Batch = b
				state.Partition = &p
			} else {
				state.Partition.Structure, _ = json.Marshal(detail)
			}
			if err = retainPartition(ctx, state.Partition, deps); err != nil {
				t.Fatal(err)
			}
			if _, err = o.admitReference(ctx, state); err == nil {
				t.Fatal("resealed tamper admitted")
			}
		})
	}
}
