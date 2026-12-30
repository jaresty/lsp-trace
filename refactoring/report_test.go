package refactoring

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"lsp-trace/census"
	"lsp-trace/structure"
)

func TestCaptureReportReferenceReading(t *testing.T) {
	r, d, root, manifest := analyzeFixture(t, captureOptions{conflict: true})
	ctx := context.Background()
	raw, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeReport(raw)
	if err != nil {
		t.Fatal("P3 whitespace", err)
	}
	if !reflect.DeepEqual(decoded, r) {
		t.Fatal("P3 report roundtrip")
	}
	if err := RevalidateReport(ctx, decoded, d); err != nil {
		t.Fatal("P3 fresh report", err)
	}
	if err := os.Remove(manifest); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"x.go", "y.go"} {
		if err := os.Remove(filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
	a := named(t, r, "a")
	var selected, support string
	for _, o := range a.Symbol.Occurrences {
		selected = o.Occurrence
		break
	}
	for _, n := range a.Neighbors {
		if n.SupportSource {
			support = n.Occurrences[0].Occurrence
		}
	}
	for _, tc := range []struct{ token, verification string }{{selected, "VERIFIED_SELECTED_SOURCE_ONLY"}, {support, "VERIFIED_SUPPORT_SOURCE_ONLY"}} {
		page, err := ReadOccurrence(ctx, r, d, tc.token, "", 1)
		if err != nil {
			t.Fatal("P4 exact-reference source after manifest/workspace deletion", err)
		}
		if page.SourceVerification != tc.verification || page.Source == nil || len(page.Parts) == 0 || page.ConsumerRevision == nil || *page.ConsumerRevision != r.Revision {
			t.Fatal("P4 role/source metadata", page.SourceVerification)
		}
		replay, err := ReadOccurrence(ctx, r, d, tc.token, page.Replay, 3)
		if err != nil || replay.Revision != page.Revision || replay.Replay != page.Replay {
			t.Fatal("P4 size-independent replay", err)
		}
		if tc.token == selected {
			incoming, err := Analyze(ctx, r.Census, "incoming", nil, d)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ReadOccurrence(ctx, incoming, d, tc.token, page.Replay, 1); err == nil {
				t.Fatal("P4 foreign report revision cursor accepted")
			}
		}
		other := support
		if other == tc.token {
			other = selected
		}
		if _, err := ReadOccurrence(ctx, r, d, other, page.Replay, 1); err == nil {
			t.Fatal("P4 foreign selection cursor accepted")
		}
	}
	if _, err := ReadOccurrence(ctx, r, d, "not-an-occurrence", "", 1); err == nil {
		t.Fatal("P4 foreign token accepted")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := ReadOccurrence(canceled, r, d, selected, "", 1); !errors.Is(err, context.Canceled) {
		t.Fatal("P4 cancellation", err)
	}
	if err := os.Rename(filepath.Join(root, ".git"), filepath.Join(root, "git-unavailable")); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadOccurrence(ctx, r, d, selected, "", 1); err == nil {
		t.Fatal("P4 missing Git silently fell back")
	}
}
func TestCaptureReportTamperAndStrictAdmission(t *testing.T) {
	r, d, _, _ := analyzeFixture(t, captureOptions{})
	raw := reportBytes(r)
	for _, tc := range []struct {
		name   string
		mutate func(*Report)
	}{
		{"length", func(r *Report) { r.Revision.ByteLength++ }},
		{"direction", func(r *Report) { r.Direction = "incoming" }},
		{"qualification", func(r *Report) { r.Qualification = "trusted" }},
		{"old-version", func(r *Report) { r.Version = "lsp-trace.refactoring.v1" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var changed Report
			_ = json.Unmarshal(raw, &changed)
			tc.mutate(&changed)
			if _, err := DecodeReport(reportBytes(changed)); err == nil {
				t.Fatal("P3 tamper admitted")
			}
		})
	}
	for _, bad := range [][]byte{
		bytes.Replace(raw, []byte(`"Authority":0,`), nil, 1),
		bytes.Replace(raw, []byte(`"Authority":0`), []byte(`"Authority":null`), 1),
		append([]byte(`{"Version":"duplicate",`), raw[1:]...),
		append([]byte(`{"Unexpected":true,`), raw[1:]...),
		bytes.Replace(raw, []byte(`"Version":`), []byte(`"version":`), 1),
		append(append([]byte{}, raw...), []byte(` {}`)...),
	} {
		if _, err := DecodeReport(bad); err == nil {
			t.Fatal("P3 strict schema bypass")
		}
	}
	var forged Report
	_ = json.Unmarshal(raw, &forged)
	forged.Limitations = append(forged.Limitations, "fabricated qualification")
	sealReport(&forged)
	if err := ValidateReport(forged); err != nil {
		t.Fatal("self-bound diagnostic fixture", err)
	}
	if err := RevalidateReport(context.Background(), forged, d); err == nil {
		t.Fatal("P3 rehash substituted for fresh recomputation")
	}
	length := r
	length.Census.Bytes++
	sealReport(&length)
	if err := RevalidateReport(context.Background(), length, d); err == nil {
		t.Fatal("P3 capture length tamper")
	}
}
func TestCaptureStructureContext(t *testing.T) {
	r, d, _, _ := analyzeFixture(t, captureOptions{siteMass: true})
	part, err := structure.DeriveCapture(context.Background(), r.Census, d, structure.CaptureRequest{Mode: structure.CaptureCommunities})
	if err != nil {
		t.Fatal(err)
	}
	actual, err := Analyze(context.Background(), r.Census, "outgoing", &part, d)
	if err != nil {
		t.Fatal("P2 matching optional context", err)
	}
	if actual.Scope != "CROSS_COMMUNITY" || actual.Structure == nil {
		t.Fatal("P2 optional context lost")
	}
	for _, tc := range []struct {
		name   string
		mutate func(*structure.CaptureResult)
	}{
		{"foreign", func(p *structure.CaptureResult) { p.Capture.Bytes++ }},
		{"legacy", func(p *structure.CaptureResult) { p.Version = "legacy" }},
		{"mode", func(p *structure.CaptureResult) { p.Request.Mode = structure.CaptureSubjects }},
		{"missing", func(p *structure.CaptureResult) { p.Communities = nil }},
		{"duplicate", func(p *structure.CaptureResult) { p.Communities = append(p.Communities, p.Communities[0]) }},
		{"tamper", func(p *structure.CaptureResult) { p.Revision.ByteLength++ }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, _ := json.Marshal(part)
			var p structure.CaptureResult
			_ = json.Unmarshal(raw, &p)
			tc.mutate(&p)
			if _, err := Analyze(context.Background(), r.Census, "outgoing", &p, d); err == nil {
				t.Fatal("P2 invalid optional context admitted")
			}
		})
	}
}
func TestCaptureReportTriageAndLegacyRefusal(t *testing.T) {
	r, _, _, _ := analyzeFixture(t, captureOptions{})
	source := filepath.Join(t.TempDir(), "report.json")
	raw := reportBytes(r)
	if err := os.WriteFile(source, raw, 0600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "job")
	job, err := StartTriage(context.Background(), source, dir, []int{0})
	if err != nil {
		t.Fatal("P5 new report triage", err)
	}
	work, err := job.Claim(context.Background(), "worker", "request")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := job.Read(context.Background(), work.Assignment.Task.ID, "", 1); err != nil {
		t.Fatal("P5 report-content read", err)
	}
	replay, err := job.Claim(context.Background(), "worker", "request")
	if err != nil || !reflect.DeepEqual(work, replay) {
		t.Fatal("P5 claim replay", err)
	}
	// Legacy refusal must neither modify the existing job nor the source report.
	before, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	legacy := bytes.Replace(before, []byte(Version), []byte("lsp-trace.refactoring.v1"), 1)
	old := filepath.Join(t.TempDir(), "legacy.json")
	if err := os.WriteFile(old, legacy, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := StartTriage(context.Background(), old, filepath.Join(t.TempDir(), "rejected"), []int{0}); err == nil {
		t.Fatal("P5 legacy report admitted")
	}
	after, _ := os.ReadFile(old)
	if !bytes.Equal(after, legacy) {
		t.Fatal("P5 historical report rewritten")
	}
	original, _ := os.ReadFile(source)
	if !bytes.Equal(before, original) {
		t.Fatal("P5 original report changed")
	}
	if _, err := OpenTriage(dir); err != nil {
		t.Fatal("P5 existing job changed", err)
	}
}

func TestLegacyTriageMarkerRefusedWithoutRewrite(t *testing.T) {
	source, dir := triageFixture(t)
	if _, err := StartTriage(context.Background(), source, dir, []int{0}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "triage.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var envelope triageEnvelope
	if err := json.Unmarshal(raw, &envelope); err != nil {
		t.Fatal(err)
	}
	// A self-bound old marker must be refused before any claim can mutate it.
	envelope.State.Version = "lsp-trace.pair-triage.v1"
	envelope.Digest = triageIdentity(envelope.State)
	legacy, _ := json.Marshal(envelope)
	if err := os.WriteFile(path, legacy, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenTriage(dir); err == nil {
		t.Fatal("P5 historical job remained mutable")
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(after, legacy) {
		t.Fatal("P5 historical job rewritten")
	}
}

func TestCaptureContradictorySets(t *testing.T) {
	// Start with genuine projection. This unit counterfactual tests only set merge,
	// not admission or custody: public Analyze always freshly reopens retained bytes.
	r, d, _, _ := analyzeFixture(t, captureOptions{})
	p, err := census.ProjectCaptureReference(context.Background(), r.Census, d)
	if err != nil {
		t.Fatal(err)
	}
	for _, call := range p.Calls {
		if call.Query.Item != nil && call.Query.Item.Name == "a" && strings.HasSuffix(call.Attempt.Locator.Method, "outgoingCalls") {
			other := call
			other.Attempt.Locator.ID += "-controlled-unit-counterfactual"
			other.Attempt.RawResult = "empty-array"
			other.Attempt.Outcome = "empty"
			other.Relationships = []string{}
			p.Calls = append(p.Calls, other)
			break
		}
	}
	cs, _, err := observeCapture(context.Background(), "outgoing", p)
	if err != nil {
		t.Fatal(err)
	}
	probe := Report{Candidates: cs}
	a := named(t, probe, "a")
	if a.State != "CONTRADICTORY" || len(a.Neighbors) != 2 {
		t.Fatal("P1 complete sets silently unioned", a.State)
	}
}
