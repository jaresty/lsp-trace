//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"

	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	inv "lsp-trace/inventory"
)

// Two separately produced native assignments, each manifest/context/index-bound
// BEFORE creation. Neither filename nor cursor position defines an assignment.
func TestCommonAPISelectedNativeApproval(t *testing.T) {
	var evidence []inv.Evidence
	for _, root := range []string{"first", "second"} {
		f := consumerNative(t, sc.RetainedWorkspaceEvidenceVersionV4, "func "+root+"() {}", root)
		var original struct {
			Unit    inv.SourceUnit
			Request inv.Request
			Trace   json.RawMessage
		}
		if err := json.Unmarshal(f.packet.Evidence, &original); err != nil {
			t.Fatal(err)
		}
		evidence = append(evidence, inv.Evidence{Ref: inv.EvidenceRef(original.Unit.ID), Unit: original.Unit, Request: original.Request, Trace: original.Trace, Retained: &inv.RetainedInput{Manifest: original.Trace, SharedContext: f.backing, SharedIndex: f.sharedIndex}})
	}
	path := filepath.Join(t.TempDir(), "run.json")
	o, err := inv.New(path, func(context.Context, inv.Scope) (inv.Batch, error) {
		return inv.Batch{Evidence: evidence, Coverage: inv.SourceCoverage{Run: "two-native", Plan: "native-selected-roots", Denominator: "two-original-assignments", PlanMembers: 2, EligibleSources: 2}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	run, err := o.Start(t.Context(), inv.Scope{Roots: []string{"first", "second"}})
	if err != nil {
		t.Fatal(err)
	}
	until := time.Now().Add(5 * time.Second)
	for {
		v, err := o.Read(run, inv.Selection{})
		if err != nil {
			t.Fatal(err)
		}
		if v.Status == "ready" {
			break
		}
		if v.Status != "acquiring" || time.Now().After(until) {
			t.Fatal("native acquisition", v.Status, v.Failure)
		}
		runtime.Gosched()
	}
	o, err = inv.Reopen(path)
	if err != nil {
		t.Fatal(err)
	}
	// Discover only through run ID and paged index, then select the second item.
	first, err := o.Read(run, inv.Selection{})
	if err != nil || len(first.Index) != 1 || first.Page.Next == "" {
		t.Fatal("first discovery page", err)
	}
	second, err := o.Read(run, inv.Selection{Index: &inv.PageRequest{After: first.Page.Next}})
	if err != nil || len(second.Index) != 1 || second.Page.Next != "" {
		t.Fatal("second discovery page", err)
	}
	firstRef, secondRef := first.Index[0].Evidence, second.Index[0].Evidence
	if firstRef == secondRef {
		t.Fatal("distinct assignments collapsed")
	}
	item := func(ref inv.EvidenceRef) inv.Item {
		t.Helper()
		v, err := o.Read(run, inv.Selection{Evidence: []inv.EvidenceRef{ref}})
		if err != nil || len(v.Items) != 1 {
			t.Fatal("selected read", err)
		}
		return v.Items[0]
	}
	originalFirst := item(firstRef)
	answer := inv.Answer{Actor: "controlled-author", Description: []byte(` {"verdict":"COMPLETE","target_role":"selected second","consumer_need":{"status":"UNRESOLVED","value":""},"provided_behavior":{"value":"controlled fixture","consumer_relative":false},"boundary_contribution":"bounded observation","limitations":["protocol only"]} `)}
	author := second.Index[0].Task
	if _, err := o.Submit(t.Context(), run, author.ID, author.Revision, answer); err != nil {
		t.Fatal(err)
	}
	current := item(secondRef)
	review := current.Task
	decision := inv.Answer{Actor: "controlled-reviewer", Review: &inv.Decision{Candidate: current.Candidate.ID, Approve: true, Reason: "selected-item protocol witness only; not semantic acceptance"}}
	if _, err := o.Submit(t.Context(), run, review.ID, review.Revision, decision); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(item(firstRef), originalFirst) {
		t.Fatal("approving second changed or froze pending first assignment")
	}
	approved := item(secondRef)
	if approved.Reviewed == nil || !bytes.Equal(approved.Reviewed.Description, answer.Description) {
		t.Fatal("selected second not approved")
	}
	progress, err := o.Read(run, inv.Selection{})
	if err != nil || progress.Coverage.Pending != 1 || progress.Coverage.Reviewed != 1 || !progress.Index[0].Pending || progress.Next == nil || *progress.Next != originalFirst.Task {
		t.Fatal("selected approval changed first pending cursor", err)
	}
	// Approval is item-local; the untouched first assignment is still actionable.
	if _, err := o.Submit(t.Context(), run, originalFirst.Task.ID, originalFirst.Task.Revision, answer); err != nil {
		t.Fatal("cross-item freezing", err)
	}
	if !reflect.DeepEqual(item(secondRef), approved) {
		t.Fatal("first submission mutated approved second")
	}
	o, err = inv.Reopen(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, retry := range []struct {
		task   inv.Task
		answer inv.Answer
	}{{author, answer}, {review, decision}} {
		if receipt, err := o.Submit(t.Context(), run, retry.task.ID, retry.task.Revision, retry.answer); err != nil || !receipt.Duplicate {
			t.Fatal("idempotent accepted retry after reopen", err)
		}
	}
	conflicting := answer
	conflicting.Description = append(bytes.Clone(answer.Description), '\n')
	if _, err := o.Submit(t.Context(), run, author.ID, author.Revision, conflicting); !errors.Is(err, inv.ErrStale) {
		t.Fatal("conflicting retry accepted", err)
	}
	if !reflect.DeepEqual(item(secondRef), approved) {
		t.Fatal("retry changed approved second")
	}
}
