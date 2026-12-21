//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"

	inv "lsp-trace/inventory"
)

func TestCommonAPICapturedLifecycle(t *testing.T) { commonHandoffSmallOwner(t, "api") }

// A separate actual process inspects the exact candidate and original evidence.
// This is a protocol fixture, NOT an independent model's semantic acceptance.
func TestCommonAPIReviewerProcess(t *testing.T) {
	if os.Getenv("COMMON_API_REVIEWER") != "1" {
		return
	}
	var p inv.Packet
	if json.NewDecoder(os.Stdin).Decode(&p) != nil || p.Task.Kind != "review" || p.Candidate == nil {
		os.Exit(2)
	}
	var candidate []byte
	rootRead, instructionsRead := false, false
	for _, part := range p.Parts {
		switch part.Section {
		case "instructions", "assignment", "rejected-candidate":
			os.Exit(5)
		case "candidate":
			candidate = append(candidate, part.Content...)
		case "root":
			rootRead = rootRead || len(part.Content) > 0
		case "review-instructions":
			instructionsRead = instructionsRead || len(part.Content) > 0
		}
	}
	if !rootRead || !instructionsRead || len(candidate) != p.Candidate.Bytes || fmt.Sprintf("sha256:%x", sha256.Sum256(candidate)) != p.Candidate.SHA256 || p.RequestID == "" || p.Candidate.Author == fmt.Sprintf("pid:%d", os.Getpid()) {
		os.Exit(3)
	}
	if json.NewEncoder(os.Stdout).Encode(inv.Decision{Candidate: p.Candidate.ID, Approve: true, Reason: "separate controlled process inspected exact candidate and selected evidence parts; protocol-only"}) != nil {
		os.Exit(4)
	}
	os.Exit(0)
}
func commonAPICapturedLifecycle(t *testing.T, ctx context.Context, ws string, originals map[string]commonHandoffOriginal, coverage inv.SourceCoverage) {
	t.Helper()
	keys := make([]string, 0, len(originals))
	for k := range originals {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	b := inv.Batch{Coverage: coverage}
	for _, k := range keys {
		v := originals[k]
		b.Evidence = append(b.Evidence, inv.Evidence{Ref: inv.EvidenceRef(v.Unit.ID), Unit: v.Unit, Request: v.Request, Trace: v.Trace})
	}
	path := filepath.Join(t.TempDir(), "common.json")
	calls := 0
	o, err := inv.New(path, func(_ context.Context, s inv.Scope) (inv.Batch, error) {
		calls++
		if !reflect.DeepEqual(s.Roots, []string{ws}) {
			return inv.Batch{}, fmt.Errorf("scope changed")
		}
		return b, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	run, err := o.Start(ctx, inv.Scope{Roots: []string{ws}})
	if err != nil {
		t.Fatal(err)
	}
	var view inv.View
	for {
		view, err = o.Read(run, inv.Selection{})
		if err != nil {
			t.Fatal(err)
		}
		if view.Status != "acquiring" {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(time.Millisecond):
		}
	}
	if view.Status != "ready" || len(view.Items) != 0 || len(view.Index) != 1 || view.Page.Total != 2 || view.Coverage.Source.Run != coverage.Run || view.Coverage.Source.Plan != coverage.Plan || view.Coverage.Source.Denominator != coverage.Denominator {
		t.Fatal("capture reader summary/discovery", view.Status, err)
	}
	// Retire the acquisition owner. Navigation now starts with only the run ID.
	o, err = inv.Reopen(path)
	if err != nil {
		t.Fatal(err)
	}
	discover := func() []inv.IndexEntry {
		t.Helper()
		var entries []inv.IndexEntry
		seen := map[inv.EvidenceRef]bool{}
		after := ""
		for {
			page, e := o.Read(run, inv.Selection{Index: &inv.PageRequest{Size: 1, After: after}})
			if e != nil {
				t.Fatal(e)
			}
			if len(page.Items) != 0 || len(page.CoverageDetails) != 0 || len(page.Index) != 1 {
				t.Fatal("index disclosed bodies or accounting detail")
			}
			entry := page.Index[0]
			if seen[entry.Evidence] {
				t.Fatal("duplicate discovery reference")
			}
			seen[entry.Evidence] = true
			entries = append(entries, entry)
			after = page.Page.Next
			if after == "" {
				if len(entries) != page.Page.Total {
					t.Fatal("discovery omitted records")
				}
				break
			}
		}
		return entries
	}
	// Originals are only a comparison oracle, not the source of navigation refs.
	expected := map[inv.EvidenceRef]inv.Evidence{}
	for _, e := range b.Evidence {
		expected[e.Ref] = e
	}
	detail, err := o.Read(run, inv.Selection{Coverage: &inv.PageRequest{Size: 1}})
	if err != nil || !reflect.DeepEqual(detail.CoverageDetails, coverage.Ranges) || len(detail.Items) != 0 {
		t.Fatal("explicit actual one-range accounting changed", err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	check := func(v inv.View, want inv.Evidence) {
		t.Helper()
		if len(v.Items) != 1 || len(v.Index) != 0 || len(v.CoverageDetails) != 0 || !reflect.DeepEqual(v.Items[0].Evidence, want) {
			t.Fatal("source/trace/request changed at reader or review boundary")
		}
	}
	review := func(ref inv.EvidenceRef, want inv.Evidence) {
		t.Helper()
		v, e := o.Read(run, inv.Selection{Evidence: []inv.EvidenceRef{ref}})
		if e != nil {
			t.Fatal(e)
		}
		check(v, want)
		commonCheckNativePacket(t, o, run, v.Items[0].Task, want)
		packet := commonCollectPacket(t, o, run, v.Items[0].Task)
		var candidate []byte
		for _, part := range packet.Parts {
			if part.Section == "candidate" {
				candidate = append(candidate, part.Content...)
			}
		}
		if !bytes.Equal(candidate, v.Items[0].Candidate.Description) {
			t.Fatal("review packet changed exact candidate bytes")
		}
		raw, e := json.Marshal(packet)
		if e != nil {
			t.Fatal(e)
		}
		cmd := exec.CommandContext(ctx, exe, "-test.run=^TestCommonAPIReviewerProcess$")
		cmd.Env = append(os.Environ(), "COMMON_API_REVIEWER=1")
		cmd.Stdin = bytes.NewReader(raw)
		var out, diag bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &diag
		if e = cmd.Run(); e != nil {
			t.Fatal(e, diag.String())
		}
		var decision inv.Decision
		if e = json.Unmarshal(out.Bytes(), &decision); e != nil {
			t.Fatal(e, out.String())
		}
		actor := fmt.Sprintf("pid:%d", cmd.ProcessState.Pid())
		if actor == v.Items[0].Candidate.Author {
			t.Fatal("not independent")
		}
		if _, e = o.Submit(ctx, run, v.Next.ID, v.Next.Revision, inv.Answer{Actor: actor, Review: &decision}); e != nil {
			t.Fatal(e)
		}
		t.Logf("SEPARATE_REVIEW author=%s reviewer=%s candidate=%s revision=%d", v.Items[0].Candidate.Author, actor, decision.Candidate, v.Next.Revision)
	}
	for _, entry := range discover() {
		want, ok := expected[entry.Evidence]
		if !ok {
			t.Fatal("discovered non-original reference")
		}
		for revision := 1; revision <= 2; revision++ {
			v, e := o.Read(run, inv.Selection{Evidence: []inv.EvidenceRef{entry.Evidence}})
			if e != nil {
				t.Fatal(e)
			}
			check(v, want)
			commonCheckNativePacket(t, o, run, v.Items[0].Task, want)
			answer := inv.Answer{Actor: fmt.Sprintf("pid:%d", os.Getpid()), Description: []byte(fmt.Sprintf(`{"verdict":"COMPLETE","target_role":"controlled revision %d","consumer_need":{"status":"UNRESOLVED","value":""},"provided_behavior":{"value":"source-bounded behavior","consumer_relative":false},"boundary_contribution":"fixture protocol only","limitations":["not semantic acceptance"]}`, revision))}
			task := v.Items[0].Task
			if _, e = o.Submit(ctx, run, task.ID, task.Revision, answer); e != nil {
				t.Fatal(e)
			}
			if retry, e := o.Submit(ctx, run, task.ID, task.Revision, answer); e != nil || !retry.Duplicate {
				t.Fatal("duplicate", e)
			}
			review(entry.Evidence, want)
		}
	}
	// No more operations use the original owner after this handoff.
	o, err = inv.Reopen(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range discover() {
		want, ok := expected[entry.Evidence]
		if !ok {
			t.Fatal("reopened discovery changed identity")
		}
		v, e := o.Read(run, inv.Selection{Evidence: []inv.EvidenceRef{entry.Evidence}})
		if e != nil {
			t.Fatal(e)
		}
		check(v, want)
		if v.Items[0].Reviewed == nil || v.Items[0].Reviewed.Revision != 2 {
			t.Fatal("reviewed correction lost")
		}
	}
	// Description completion is no longer whole-inventory completion: the same
	// common lifecycle still requires an independently reviewed group proposal.
	view, err = o.Read(run, inv.Selection{Grouping: true})
	if err != nil || view.Status != "ready" || view.Coverage.Reviewed != 2 || calls != 1 || view.Next == nil || view.Next.Kind != "group-propose" {
		t.Fatal("final bounded description outcome; grouping remains", err)
	}
	t.Log("GREEN_COMMON_API_CAPTURE: RunID-only reopen -> paged metadata discovery -> explicit selected originals -> describe/separate-process-review/correct/review -> reopen/discovery; 3 planned files, 1 actual range, 2 unchanged source/trace/request identities")
}
