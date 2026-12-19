//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	ai "lsp-trace/internal/applicationinventory"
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
