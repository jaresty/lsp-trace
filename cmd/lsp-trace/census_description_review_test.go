//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	ai "lsp-trace/internal/applicationinventory"
	dw "lsp-trace/internal/describeworker"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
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
	rawSeal, err := os.ReadFile("testdata/description-review/mixed-collection.json")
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
	request, _ := json.Marshal(map[string]any{"pinned_seal": map[string]any{"path": sealPath, "digest": censusReadingDigest(rawSeal), "byte_length": len(rawSeal)}, "interpreter": "scripted-author", "reviewer": "scripted-reviewer", "review_mode": "SUBAGENTS", "description_review": ai.DescriptionReviewExactCandidateV1})
	var start ai.DurableTask
	cli([]string{"start-retained"}, request, &start, true)
	run := start.RunID
	var work ai.WorkManifest
	cli([]string{"work", run}, nil, &work, true)
	if len(work.Records) < 2 {
		t.Fatal("synthetic fixture needs at least two bindings")
	}
	binding := work.Records[1].Binding // Exercise non-cursor selection.
	bindingJSON, _ := json.Marshal(binding)
	var packet censusRecordPacket
	readPacket := func() {
		var current ai.WorkManifest
		cli([]string{"work", run}, nil, &current, true)
		request, parent := readingRequestForTest(t, current.Task.TaskID, current.Records[1].Binding)
		var receipt censusReadingReceipt
		cli([]string{"record-packet", run, "1", "--reading-dir", parent}, request, &receipt, true)
		packet = readingAssignmentForTest(t, receipt)
	}
	readPacket()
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
	cli([]string{"task", run}, nil, &observed, true)
	descriptionReviewHandoffForTest(t, observed, observed.Contract.Operations["record_packet"], raw, func(argv []string, input []byte, result any) {
		cli(argv[3:], input, result, true)
	})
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
	readPacket()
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
	readPacket()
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

// Every durable operation below starts an ordinary binary and waits for exit.
// Scripted fixture labels are deliberately not genuine semantic review.
func TestDescriptionReviewCLIProcesses(t *testing.T) {
	rawSeal, err := os.ReadFile("testdata/description-review/mixed-collection.json")
	if err != nil {
		t.Fatal(err)
	}
	binary := buildStartupSinkCLI(t) // Not the startup sink/server helper.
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
	store := filepath.Join(parent, "store")
	starts, waits, discarded, recoveries := 0, 0, 0, 0
	cli := func(argv []string, input []byte, result any, success, discard bool) {
		t.Helper()
		if len(argv) < 4 || argv[0] != "lsp-trace" || argv[1] != "census" || argv[2] != "durable" {
			t.Fatalf("P2 invalid native argv: %v", argv)
		}
		args := append([]string(nil), argv[1:]...)
		pinned := false
		for i, arg := range args {
			if arg == "--store" {
				if i+1 >= len(args) || args[i+1] != store {
					t.Fatal("P4 wrong store pin")
				}
				pinned = true
			}
		}
		if !pinned {
			args = append(args, "--store", store)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binary, args...)
		cmd.Stdin = bytes.NewReader(input)
		var out, diagnostic bytes.Buffer
		cmd.Stderr = &diagnostic
		if discard {
			if result != nil {
				t.Fatal("P3 discarded stdout must have no destination")
			}
			cmd.Stdout = io.Discard
		} else {
			cmd.Stdout = &out
		}
		if e := cmd.Start(); e != nil {
			t.Fatalf("P2 start %v: %v", args, e)
		}
		starts++
		pid := cmd.Process.Pid
		t.Logf("PROCESS start=%d pid=%d argv=%q discard_stdout=%t", starts, pid, args, discard)
		e := cmd.Wait()
		waits++
		code := cmd.ProcessState.ExitCode()
		t.Logf("PROCESS wait=%d pid=%d exit=%d stderr=%q", waits, pid, code, diagnostic.String())
		if (e == nil && code == 0) != success || ctx.Err() != nil {
			t.Fatalf("P2 operation %v exit=%d err=%v context=%v stderr=%s", args, code, e, ctx.Err(), diagnostic.String())
		}
		if discard {
			if !success || code != 0 {
				t.Fatal("P3 lost-output submit must exit successfully")
			}
			discarded++
		}
		if success && result != nil {
			v := reflect.ValueOf(result).Elem()
			v.Set(reflect.Zero(v.Type()))
			if e := json.Unmarshal(out.Bytes(), result); e != nil {
				t.Fatalf("P2 decode %v: %v stdout=%s", args, e, out.String())
			}
		}
	}
	request, err := json.Marshal(map[string]any{"pinned_seal": map[string]any{"path": sealPath, "digest": censusReadingDigest(rawSeal), "byte_length": len(rawSeal)}, "interpreter": "scripted-author", "reviewer": "scripted-reviewer", "review_mode": "SUBAGENTS", "description_review": ai.DescriptionReviewExactCandidateV1})
	if err != nil {
		t.Fatal(err)
	}
	var task ai.DurableTask
	cli([]string{"lsp-trace", "census", "durable", "start-retained"}, request, &task, true, false)
	run := task.RunID
	var work ai.WorkManifest
	cli([]string{"lsp-trace", "census", "durable", "work", run}, nil, &work, true, false)
	if len(work.Records) < 2 {
		t.Fatal("fixture needs two actual bindings")
	}
	a, b := work.Records[1].Binding, work.Records[0].Binding
	readingPacket := func(binding ai.RecordBinding) censusRecordPacket {
		request, parent := readingRequestForTest(t, work.Task.TaskID, binding)
		argv := append([]string(nil), work.Records[binding.Index].Operations["record_packet"]...)
		for i, arg := range argv {
			if arg == "PRIVATE_PARENT" {
				argv[i] = parent
			}
		}
		var receipt censusReadingReceipt
		cli(argv, request, &receipt, true, false)
		return readingAssignmentForTest(t, receipt)
	}
	initial := readingPacket(a)
	workOp := append([]string(nil), initial.Assignment.Operations["work"]...)
	currentOp := append([]string(nil), initial.Assignment.Operations["current_task"]...)
	raw := []byte("{\n \"verdict\":\"COMPLETE\",\"target_role\":\"A\",\"consumer_need\":{\"status\":\"UNRESOLVED\",\"value\":\"\"},\"provided_behavior\":{\"value\":\"A\",\"consumer_relative\":false},\"boundary_contribution\":\"A\",\"limitations\":[\"é <>&\u2028\"]\n}")
	changed := bytes.ReplaceAll(raw, []byte(`"A"`), []byte(`"revised"`))
	bindingBytes := func(binding ai.RecordBinding) []byte {
		data, e := json.Marshal(binding)
		if e != nil {
			t.Fatal(e)
		}
		return data
	}
	envelope := func(binding ai.RecordBinding, answer []byte) []byte {
		return []byte(fmt.Sprintf("{\"Binding\":%s,\"Answer\": %s }\n", bindingBytes(binding), answer))
	}
	latest := map[int]ai.DescriptionCandidate{}
	feedback := map[int]ai.DescriptionReviewDecision{}
	answers := map[string][]byte{}
	completed := map[int]ai.DescriptionCandidate{}
	observeWork := func() { t.Helper(); cli(workOp, nil, &work, true, false) }
	packetFor := func(binding ai.RecordBinding) censusRecordPacket {
		t.Helper()
		observeWork()
		packet := readingPacket(binding)
		if packet.Binding != binding {
			t.Fatal("P1 packet binding")
		}
		return packet
	}
	check := func(label string) {
		t.Helper()
		observeWork()
		if work.Task.TaskID != task.TaskID || work.Task.Authority != 0 || work.Task.Accepted || work.Task.Completeness != "UNKNOWN" {
			t.Fatalf("P4 task/authority %s", label)
		}
		for _, r := range work.Records {
			if c, done := completed[r.Index]; done {
				if r.Status != "COMPLETED" || r.Description == nil || *r.Description != c.Description {
					t.Fatalf("P1 selected completion %s", label)
				}
			} else if r.Status != "PENDING" || r.Description != nil {
				t.Fatalf("P1 premature completion %s record=%d", label, r.Index)
			}
			c, rejected := latest[r.Index]
			if rejected {
				if r.RejectedCandidate == nil || *r.RejectedCandidate != c || r.RevisionFeedback == nil || *r.RevisionFeedback != feedback[r.Index] {
					t.Fatalf("P1 latest own Work feedback %s record=%d", label, r.Index)
				}
				packet := readingPacket(r.Binding)
				if !packet.Assignment.CanSubmit || packet.Assignment.RejectedCandidate == nil || *packet.Assignment.RejectedCandidate != c || packet.Assignment.RevisionFeedback == nil || *packet.Assignment.RevisionFeedback != feedback[r.Index] {
					t.Fatalf("P1 latest own packet feedback %s record=%d", label, r.Index)
				}
				viewOp := append([]string(nil), packet.Assignment.Operations["record_root"]...)
				for i, arg := range viewOp {
					if arg == "text" {
						viewOp[i] = "json"
					}
				}
				var view censusRecordViewPage
				cli(viewOp, bindingBytes(r.Binding), &view, true, false)
				if view.Assignment.RejectedCandidate == nil || *view.Assignment.RejectedCandidate != c || view.Assignment.RevisionFeedback == nil || *view.Assignment.RevisionFeedback != feedback[r.Index] {
					t.Fatalf("P1 latest own view feedback %s record=%d", label, r.Index)
				}
				readOp := append([]string(nil), packet.Assignment.Operations["read_rejected_candidate"]...)
				for i, arg := range readOp {
					if arg == "OFFSET" {
						readOp[i] = "0"
					}
					if arg == "LIMIT" {
						readOp[i] = "32768"
					}
				}
				var page ai.RecordReferencePage
				cli(readOp, bindingBytes(r.Binding), &page, true, false)
				if page.TaskID != task.TaskID || page.Binding != r.Binding || page.Original != c.Raw || !bytes.Equal(page.Data, answers[c.ID]) {
					t.Fatalf("P1 exact rejected bytes %s record=%d", label, r.Index)
				}
			} else if r.RevisionFeedback != nil || r.RejectedCandidate != nil {
				t.Fatalf("P1 unexpected feedback %s record=%d", label, r.Index)
			}
		}
		t.Logf("P1 checkpoint %s completed=%d latest_rejections=%d", label, len(completed), len(latest))
	}
	// Saved current_task is captured BEFORE submission. No submit output buffer,
	// result object, or replay participates in discovering the successor.
	recoverSubmit := func(submit, current []string, input []byte, phase string) {
		t.Helper()
		saved := append([]string(nil), current...)
		old := task.TaskID
		t.Logf("RECOVERY saved current_task before submit predecessor=%s argv=%q", old, saved)
		cli(submit, input, nil, true, true)
		cli(saved, nil, &task, true, false)
		if task.TaskID == old || task.Phase != phase || task.Status != "PENDING" {
			t.Fatal("P3 current_task did not reveal successor")
		}
		recoveries++
		t.Logf("P3 recovery=%d exclusively saved current_task predecessor=%s successor=%s phase=%s", recoveries, old, task.TaskID, task.Phase)
	}
	author := func(binding ai.RecordBinding, answer []byte, lose bool) ai.DurableTask {
		t.Helper()
		packet := packetFor(binding)
		if !packet.Assignment.CanSubmit {
			t.Fatal("P1 no author assignment")
		}
		old := task.TaskID
		if lose {
			recoverSubmit(packet.Assignment.Operations["record_answer"], packet.Assignment.Operations["current_task"], envelope(binding, answer), "DescriptionReview")
		} else {
			var response censusRecordResponse
			cli(packet.Assignment.Operations["record_answer"], envelope(binding, answer), &response, true, false)
			task = response.Task
		}
		if task.Phase != "DescriptionReview" || task.DescriptionCandidate == nil || task.DescriptionCandidate.AuthorTask != old || task.DescriptionCandidate.Binding != binding {
			t.Fatal("P1 fresh review identity")
		}
		c := *task.DescriptionCandidate
		answers[c.ID] = append([]byte(nil), answer...)
		readOp := append([]string(nil), task.Contract.Operations["read"]...)
		if len(readOp) < 9 || readOp[6] != "input" {
			t.Fatal("P2 missing native read operation")
		}
		readOp[6] = "candidate"
		var page struct{ Data []byte }
		cli(readOp, nil, &page, true, false)
		if !bytes.Equal(page.Data, answer) {
			t.Fatal("P1 raw Answer not exact")
		}
		observeWork()
		descriptionReviewHandoffForTest(t, work.Task, work.Records[binding.Index].Operations["record_packet"], answer, func(argv []string, input []byte, result any) {
			cli(argv, input, result, true, false)
		})
		for _, r := range work.Records {
			if r.Index == binding.Index {
				if r.Status != "AWAITING_REVIEW" || r.Description != nil || r.RevisionFeedback != nil {
					t.Fatal("P1 review candidate completed early or obsolete feedback")
				}
			} else if _, done := completed[r.Index]; !done && (r.Status != "PENDING" || r.Description != nil) {
				t.Fatal("P1 unrelated completion")
			}
		}
		return task
	}
	decision := func(review ai.DurableTask, verdict, reason string) []byte {
		c := review.DescriptionCandidate
		data, e := json.Marshal(ai.DescriptionReviewDecision{CandidateID: c.ID, Binding: c.Binding, SHA256: "sha256:" + c.Raw.ID, Bytes: c.Raw.Bytes, Reviewer: review.Actor, Decision: verdict, Reason: reason})
		if e != nil {
			t.Fatal(e)
		}
		return data
	}
	decide := func(review ai.DurableTask, verdict, reason string, lose bool) []byte {
		t.Helper()
		data := decision(review, verdict, reason)
		if lose {
			recoverSubmit(review.Contract.Operations["submit"], review.Contract.Operations["current_task"], data, "Describe")
		} else {
			cli(review.Contract.Operations["submit"], data, &task, true, false)
		}
		c := *review.DescriptionCandidate
		if verdict == "REJECT" {
			var d ai.DescriptionReviewDecision
			if json.Unmarshal(data, &d) != nil {
				t.Fatal("decision")
			}
			latest[c.Binding.Index] = c
			feedback[c.Binding.Index] = d
		} else {
			completed[c.Binding.Index] = c
			delete(latest, c.Binding.Index)
			delete(feedback, c.Binding.Index)
		}
		check(reason)
		return data
	}
	refuse := func(label string, op []string, input []byte) {
		t.Helper()
		var before, after ai.WorkManifest
		cli(workOp, nil, &before, true, false)
		cli(op, input, nil, false, false)
		cli(workOp, nil, &after, true, false)
		if !reflect.DeepEqual(before, after) {
			t.Fatalf("P1 refusal %s changed native task/candidate/completions", label)
		}
		t.Logf("P1 refusal %s preserved native state", label)
	}
	staleAuthor := append([]string(nil), initial.Assignment.Operations["record_answer"]...)
	invalid := bytes.Replace(raw, []byte(`"target_role":"A"`), []byte{'"', 't', 'a', 'r', 'g', 'e', 't', '_', 'r', 'o', 'l', 'e', '"', ':', '"', 0xff, '"'}, 1)
	refuse("invalid original UTF8", staleAuthor, envelope(a, invalid))
	first := author(a, raw, true)
	firstDecision := decide(first, "REJECT", "A1 needs revision", true)
	second := author(b, raw, false)
	decide(second, "REJECT", "B1 distinct feedback", false)
	third := author(a, raw, false)
	if third.DescriptionCandidate.ID == first.DescriptionCandidate.ID || third.DescriptionCandidate.AuthorTask == first.DescriptionCandidate.AuthorTask || third.DescriptionCandidate.Raw != first.DescriptionCandidate.Raw {
		t.Fatal("P1 identical-byte fresh identity")
	}
	refuse("old candidate current task", third.Contract.Operations["submit"], firstDecision)
	thirdDecision := decide(third, "REJECT", "A2 replaces only A1", false)
	// These are deliberate refusal tests, not attempts to recover lost output.
	refuse("duplicate rejection", third.Contract.Operations["submit"], thirdDecision)
	refuse("stale author", staleAuthor, envelope(a, changed))
	fourth := author(a, changed, false)
	if fourth.DescriptionCandidate.ID == third.DescriptionCandidate.ID || fourth.DescriptionCandidate.Raw == third.DescriptionCandidate.Raw {
		t.Fatal("P1 changed revision identity")
	}
	approval := decide(fourth, "APPROVE", "approve only latest A", false)
	refuse("duplicate approval", fourth.Contract.Operations["submit"], approval)
	fifth := author(b, changed, false)
	if fifth.DescriptionCandidate.ID == second.DescriptionCandidate.ID || fifth.DescriptionCandidate.Raw == second.DescriptionCandidate.Raw {
		t.Fatal("P1 changed B revision identity")
	}
	decide(fifth, "APPROVE", "approve only latest B", false)
	cli(currentOp, nil, &task, true, false)
	if len(work.Records) == 2 {
		if task.Phase != "GroupDecision" {
			t.Fatal("P1 final group barrier")
		}
	} else if task.Phase != "Describe" {
		t.Fatal("P1 remaining records must stay pending")
	}
	if starts != waits || starts < 20 || discarded != 2 || recoveries != 2 {
		t.Fatalf("P2/P3 process/recovery counts starts=%d waits=%d discarded=%d recoveries=%d", starts, waits, discarded, recoveries)
	}
	t.Logf("P1/P2/P3/P4 PASS starts=%d waits=%d discarded=%d recoveries=%d remaining=%d phase=%s; PID uniqueness not assumed; no publication", starts, waits, discarded, recoveries, len(work.Records)-2, task.Phase)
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
