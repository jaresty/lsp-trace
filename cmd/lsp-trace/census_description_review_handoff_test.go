//go:build darwin || linux

package main

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	ai "lsp-trace/internal/applicationinventory"
)

// Consume the actual advertised reviewer operation, not a reconstructed command
// or an author assignment. The fixture qualifies transport/custody, not judgment.
func descriptionReviewHandoffForTest(t *testing.T, task ai.DurableTask, argv []string, raw []byte, cli func([]string, []byte, any)) {
	t.Helper()
	if task.Phase != "DescriptionReview" || task.Role != "reviewer" || task.Actor != "scripted-reviewer" || task.DescriptionCandidate == nil || task.Contract.RetainedDescribeContract != "" {
		t.Fatal("native reviewer identity/contract")
	}
	if len(argv) < 4 || argv[0] != "lsp-trace" || argv[1] != "census" || argv[2] != "durable" || argv[3] != "record-packet" {
		t.Fatalf("missing advertised reviewer handoff: %q", argv)
	}
	_, parent := readingRequestForTest(t, task.TaskID, task.DescriptionCandidate.Binding)
	// Exercise documented defaults as well as the required empty Members array.
	request, err := json.Marshal(map[string]any{"TaskID": task.TaskID, "Binding": task.DescriptionCandidate.Binding, "Members": []string{}})
	if err != nil {
		t.Fatal(err)
	}
	op := append([]string(nil), argv...)
	replaced := false
	for i, arg := range op {
		if arg == "PRIVATE_PARENT" {
			op[i] = parent
			replaced = true
		}
	}
	if !replaced {
		t.Fatal("review handoff did not advertise private parent")
	}
	var receipt censusReadingReceipt
	cli(op, request, &receipt)
	manifest, sections := readingContents(t, receipt)
	if receipt.TaskID != task.TaskID || receipt.Role != task.Role || receipt.Binding != task.DescriptionCandidate.Binding || receipt.Candidate == nil || *receipt.Candidate != *task.DescriptionCandidate || manifest.TaskID != task.TaskID || manifest.Role != task.Role || manifest.Actor != task.Actor || manifest.Candidate == nil || *manifest.Candidate != *task.DescriptionCandidate {
		t.Fatal("review handoff identity differs from native task")
	}
	if !bytes.Equal(sections["candidate:"], raw) {
		t.Fatal("review handoff candidate bytes changed")
	}
	var candidate ai.DescriptionCandidate
	if json.Unmarshal(sections["candidate-descriptor:"], &candidate) != nil || candidate != *task.DescriptionCandidate {
		t.Fatal("review handoff candidate descriptor changed")
	}
	var instructions struct {
		Task                           ai.DurableTask
		RetainedInstructions, Coverage string
	}
	if json.Unmarshal(sections["review-instructions:"], &instructions) != nil {
		t.Fatal("review handoff instructions decode")
	}
	got := instructions.Task
	if got.TaskID != task.TaskID || got.Actor != task.Actor || got.Role != task.Role || got.Phase != task.Phase || got.Prompt != task.Prompt || got.Contract.Rules != task.Contract.Rules || got.Contract.RetainedDescribeContract != "" || !reflect.DeepEqual(got.DescriptionCandidate, task.DescriptionCandidate) || instructions.RetainedInstructions == "" {
		t.Fatal("review handoff did not preserve original reviewer contract")
	}
	for _, forbidden := range []string{censusRecordReturnRules, "ResponseTemplate", "record_answer"} {
		if strings.Contains(string(sections["review-instructions:"]), forbidden) {
			t.Fatal("author-only contract leaked to reviewer", forbidden)
		}
	}
	if _, ok := sections["assignment:"]; ok {
		t.Fatal("review handoff exposed author assignment")
	}
	t.Logf("native advertised reviewer handoff PASS task=%s candidate=%s bytes=%d", task.TaskID, candidate.ID, len(raw))
}
