//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	ai "lsp-trace/internal/applicationinventory"
	dw "lsp-trace/internal/describeworker"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type rawRecordReviewFake struct {
	raw      []byte
	adapters int
}

func (f *rawRecordReviewFake) SubmitRecord(_ context.Context, _ string, _ ai.RecordBinding, _ []byte) (ai.DurableTask, error) {
	f.adapters++
	return ai.DurableTask{}, nil
}
func (f *rawRecordReviewFake) SubmitRecordSemantic(_ context.Context, _ string, _ ai.RecordBinding, raw []byte) (ai.DurableTask, error) {
	f.raw = append([]byte(nil), raw...)
	return ai.DurableTask{Phase: "DescriptionReview", Status: "PENDING"}, nil
}
func TestDescriptionReviewCLIStartPolicy(t *testing.T) {
	for _, value := range []string{`""`, `null`, `"unknown"`, `false`, `1`} {
		t.Run(value, func(t *testing.T) {
			input := `{"pinned_seal":{"path":"/not-opened","digest":"sha256:` + strings.Repeat("0", 64) + `","byte_length":1},"interpreter":"i","reviewer":"r","review_mode":"SUBAGENTS","description_review":` + value + `}`
			var out, diagnostic bytes.Buffer
			if runCensusStartRetainedContext(context.Background(), []string{"--store", t.TempDir() + "/not-created"}, strings.NewReader(input), &out, &diagnostic) == 0 || !bytes.Contains(diagnostic.Bytes(), []byte(`"stage":"input"`)) {
				t.Fatal("P1 invalid policy passed input admission", diagnostic.String())
			}
		})
	}
}

func TestDescriptionReviewCLIExactValue(t *testing.T) {
	f := &rawRecordReviewFake{}
	// The transport whitespace is not part of Answer, its interior whitespace is.
	raw := []byte("{\n \"verdict\" : \"COMPLETE\", \"target_role\":\"scripted fixture\",\"consumer_need\":{\"status\":\"UNRESOLVED\",\"value\":\"\"},\"provided_behavior\":{\"value\":\"scripted behavior\",\"consumer_relative\":false},\"boundary_contribution\":\"scripted boundary\",\"limitations\":[]\n}")
	binding, _ := json.Marshal(ai.RecordBinding{RunID: "run"})
	envelope := append(append(append([]byte(`{"Binding":`), binding...), []byte(`,"Answer": `)...), raw...)
	envelope = append(envelope, []byte(" }\n")...)
	out, err := censusRecordAnswer(context.Background(), f, "run", "task", envelope)
	if err != nil || f.adapters != 0 || !bytes.Equal(f.raw, raw) || out.Task.Phase != "DescriptionReview" {
		t.Fatalf("P2 exact semantic ingress: %v raw=%q", err, f.raw)
	}
}
func TestDescriptionReviewRecordAssignmentRawBounds(t *testing.T) {
	binding := ai.RecordBinding{RunID: "run", Index: 1}
	task := ai.DurableTask{RunID: "run", TaskID: "task", Phase: "Describe", Status: "PENDING", DescriptionReview: ai.DescriptionReviewExactCandidateV1}
	record := ai.RecordWork{Binding: binding, Index: 1, Status: "PENDING"}
	evidence, _ := json.Marshal(struct{ Limits dw.SuppliedResponseLimits }{dw.SuppliedResponseLimits{MaxSemanticBytes: 2048, MaxAdapterBytes: 4096}})
	packet, err := censusAssignRecord(task, record, ai.RecordEvidencePacket{Binding: binding, Evidence: evidence})
	if err != nil {
		t.Fatal(err)
	}
	text := packet.Assignment.Rules + packet.Assignment.Encoding
	for _, want := range []string{"original Answer", "interior whitespace", "2048", "4096", "escaping", "LF", "transport", "no separate byte cap"} {
		if !strings.Contains(text, want) {
			t.Errorf("P1 selected raw contract missing %q", want)
		}
	}
	task.DescriptionReview = ""
	legacy, err := censusAssignRecord(task, record, ai.RecordEvidencePacket{Binding: binding, Evidence: evidence})
	if err != nil || legacy.Assignment.Rules != censusRecordReturnRules {
		t.Fatal("P1 legacy rules changed", err)
	}
}

// Native CLI start and subsequent dispatcher calls. No candidate is seeded.
// Identifier-only fixture judgments qualify mechanics, not semantic truth.
func TestDescriptionReviewCLIFreshRevision(t *testing.T) {
	base := os.Getenv("LSP_TRACE_RETAINED_REFERENCE_CASE")
	if base == "" {
		t.Skip("offline synthetic retained fixture not supplied")
	}
	rawSeal, err := os.ReadFile(filepath.Join(base, "mixed-group-prep-evidence/controlled-delivery/mixed-collection.json"))
	if err != nil {
		t.Fatal(err)
	}
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(parent, 0700); err != nil {
		t.Fatal(err)
	}
	inputDir := filepath.Join(parent, "input")
	if err = os.Mkdir(inputDir, 0700); err != nil {
		t.Fatal(err)
	}
	sealPath := filepath.Join(inputDir, "mixed-collection.json")
	if err = os.WriteFile(sealPath, rawSeal, 0600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(parent, "store")
	cli := func(args []string, input []byte, result any, success bool) {
		t.Helper()
		var out, diag bytes.Buffer
		hasStore := false
		for _, arg := range args {
			if arg == "--store" {
				hasStore = true
			}
		}
		if !hasStore {
			args = append(args, "--store", dir)
		}
		code := runCensusDurable(args, bytes.NewReader(input), &out, &diag)
		if (code == 0) != success {
			t.Fatalf("CLI %v code=%d: %s", args, code, diag.String())
		}
		if success && result != nil {
			// Each response is a new observation; omitted fields must not retain
			// prior values and nested pointers must not mutate saved descriptors.
			v := reflect.ValueOf(result).Elem()
			v.Set(reflect.Zero(v.Type()))
			if json.Unmarshal(out.Bytes(), result) != nil {
				t.Fatalf("CLI decode %v: %s", args, out.String())
			}
		}
	}
	request, _ := json.Marshal(map[string]any{"pinned_seal": map[string]any{"path": sealPath, "digest": "sha256:3303bf0cd39f34b9eaf6ab8066cd4064c4dc65b653a5accf6e1f81a38f9948f3", "byte_length": len(rawSeal)}, "interpreter": "scripted-author", "reviewer": "scripted-reviewer", "review_mode": "SUBAGENTS", "description_review": ai.DescriptionReviewExactCandidateV1})
	var start ai.DurableTask
	cli([]string{"start-retained"}, request, &start, true)
	run := start.RunID
	var work ai.WorkManifest
	cli([]string{"work", run}, nil, &work, true)
	binding := work.Records[1].Binding // Exercise non-cursor selection.
	bindingJSON, _ := json.Marshal(binding)
	var packet censusRecordPacket
	cli([]string{"record-packet", run, "1"}, nil, &packet, true)
	if !packet.Assignment.CanSubmit {
		t.Fatal("P5 fresh assignment unavailable")
	}
	raw := []byte("{\n \"verdict\":\"COMPLETE\",\"target_role\":\"A\",\"consumer_need\":{\"status\":\"UNRESOLVED\",\"value\":\"\"},\"provided_behavior\":{\"value\":\"A\",\"consumer_relative\":false},\"boundary_contribution\":\"A\",\"limitations\":[\"é <>&\u2028\"]\n}")
	envelope := func(answer []byte) []byte {
		return []byte(fmt.Sprintf("{\"Binding\":%s,\"Answer\":%s}", bindingJSON, answer))
	}
	// Invalid original UTF-8 is refused before the author claim. Observe, do not replay blindly.
	invalid := bytes.Replace(raw, []byte(`"target_role":"A"`), []byte{'"', 't', 'a', 'r', 'g', 'e', 't', '_', 'r', 'o', 'l', 'e', '"', ':', '"', 0xff, '"'}, 1)
	cli([]string{"record-answer", run, work.Task.TaskID}, envelope(invalid), nil, false)
	var observed ai.DurableTask
	cli([]string{"task", run}, nil, &observed, true)
	if observed.TaskID != work.Task.TaskID || observed.Status != "PENDING" {
		t.Fatal("P2 invalid UTF-8 spent author")
	}
	var response censusRecordResponse
	cli([]string{"record-answer", run, observed.TaskID}, envelope(raw), &response, true)
	review := response.Task
	if review.Phase != "DescriptionReview" || review.DescriptionCandidate == nil {
		t.Fatal("P5 no review barrier")
	}
	first := *review.DescriptionCandidate
	decision := func(task ai.DurableTask, verdict string) []byte {
		c := task.DescriptionCandidate
		b, _ := json.Marshal(ai.DescriptionReviewDecision{CandidateID: c.ID, Binding: c.Binding, SHA256: "sha256:" + c.Raw.ID, Bytes: c.Raw.Bytes, Reviewer: task.Actor, Decision: verdict, Reason: "scripted fixture feedback"})
		return b
	}
	var page struct{ Data []byte }
	cli([]string{"read", run, review.TaskID, "candidate", "0", "32768"}, nil, &page, true)
	if !bytes.Equal(page.Data, raw) {
		t.Fatal("P2 exact raw roundtrip")
	}
	cli([]string{"work", run}, nil, &work, true)
	if work.Records[1].Status != "AWAITING_REVIEW" || work.Records[1].Description != nil {
		t.Fatal("P5 premature completion")
	}
	cli([]string{"answer", run, review.TaskID}, decision(review, "REJECT"), &observed, true)
	cli([]string{"record-packet", run, "1"}, nil, &packet, true)
	encoded, _ := json.Marshal(packet.Assignment)
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(encoded, &fields)
	if len(fields["RevisionFeedback"]) == 0 || len(fields["RejectedCandidate"]) == 0 {
		t.Fatal("P3 revision assignment omitted feedback/candidate")
	}
	var prior ai.DescriptionCandidate
	_ = json.Unmarshal(fields["RejectedCandidate"], &prior)
	if prior != first {
		t.Fatal("P3 prior descriptor mismatch")
	}
	var view censusRecordViewPage
	cli([]string{"record-view", run, observed.TaskID, "root", "-", "0", "json"}, bindingJSON, &view, true)
	if view.Assignment.RevisionFeedback == nil || view.Assignment.RejectedCandidate == nil || *view.Assignment.RejectedCandidate != first {
		t.Fatal("P3 record-view revision assignment mismatch")
	}
	argv := packet.Assignment.Operations["read_rejected_candidate"]
	if len(argv) < 9 {
		t.Fatal("P3 no native rejected-candidate read operation")
	}
	// Use native assignment operation, not caller reconstruction of an object key.
	argv = append([]string(nil), argv[3:]...)
	argv[4] = "0"
	argv[5] = "32768"
	var rejected ai.RecordReferencePage
	cli(argv, bindingJSON, &rejected, true)
	if !bytes.Equal(rejected.Data, raw) || rejected.Original != first.Raw || rejected.Binding != binding {
		t.Fatal("P3 rejected bytes mismatch")
	}
	cli([]string{"record-read", run, review.TaskID, "rejected-candidate", "0", "32768"}, bindingJSON, nil, false)
	other, _ := json.Marshal(work.Records[0].Binding)
	cli(argv, other, nil, false)
	// Same bytes still constitute a new author attempt and a fresh review.
	cli([]string{"record-answer", run, observed.TaskID}, envelope(raw), &response, true)
	secondReview := response.Task
	if secondReview.DescriptionCandidate.ID == first.ID || secondReview.DescriptionCandidate.Raw != first.Raw {
		t.Fatal("P5 identical-byte attempt identity")
	}
	cli([]string{"answer", run, review.TaskID}, decision(review, "APPROVE"), nil, false)
	cli([]string{"record-read", run, secondReview.TaskID, "rejected-candidate", "0", "32768"}, bindingJSON, nil, false)
	cli([]string{"work", run}, nil, &work, true)
	if work.Records[1].RevisionFeedback != nil {
		t.Fatal("P3 obsolete feedback retained")
	}
	cli([]string{"answer", run, secondReview.TaskID}, decision(secondReview, "REJECT"), &observed, true)
	cli([]string{"record-packet", run, "1"}, nil, &packet, true)
	if packet.Assignment.RejectedCandidate == nil || packet.Assignment.RejectedCandidate.ID != secondReview.DescriptionCandidate.ID {
		t.Fatal("P3 latest rejection not selected")
	}
	revised := bytes.ReplaceAll(raw, []byte(`"A"`), []byte(`"B"`))
	cli([]string{"record-answer", run, observed.TaskID}, envelope(revised), &response, true)
	if response.Task.DescriptionCandidate.ID == secondReview.DescriptionCandidate.ID || response.Task.DescriptionCandidate.Raw == first.Raw {
		t.Fatal("P5 changed revision identity")
	}
	secondReview = response.Task
	cli([]string{"read", run, secondReview.TaskID, "candidate", "0", "32768"}, nil, &page, true)
	if !bytes.Equal(page.Data, revised) {
		t.Fatal("P2 revised raw roundtrip")
	}
	cli([]string{"answer", run, secondReview.TaskID}, decision(secondReview, "APPROVE"), &observed, true)
	if observed.Phase != "Describe" || observed.Authority != 0 || observed.Accepted || observed.Completeness != "UNKNOWN" {
		t.Fatal("P5 successor/authority")
	}
	cli([]string{"work", run}, nil, &work, true)
	if work.Records[1].Status != "COMPLETED" || work.Records[0].Status != "PENDING" || work.Records[1].Description == nil || *work.Records[1].Description != secondReview.DescriptionCandidate.Description {
		t.Fatal("P5 frozen selected completion")
	}
	cli([]string{"answer", run, secondReview.TaskID}, decision(secondReview, "APPROVE"), nil, false)
	t.Log("P2/P3/P5 fresh CLI start -> rejection -> identical-byte revision -> rejection -> changed revision -> fresh review -> approval PASS; no publication")
}

func TestDescriptionReviewCLIGenericBypass(t *testing.T) {
	f := semanticFixture()
	f.t.DescriptionReview = ai.DescriptionReviewExactCandidateV1
	if _, err := censusSemanticAnswer(context.Background(), f, "run", "exact", func() ([]byte, error) { t.Fatal("P3 read bypass input"); return nil, nil }); err == nil || f.submits != 0 {
		t.Fatal("P3 generic answer bypass")
	}
	f.t.Phase = "DescriptionReview"
	f.t.Role = "reviewer"
	raw := []byte(`{"Decision":"REJECT"}`)
	if _, err := censusSemanticAnswer(context.Background(), f, "run", "exact", func() ([]byte, error) { return raw, nil }); err != nil || !bytes.Equal(f.answer, raw) {
		t.Fatal("P3 review answer transport", err)
	}
}
