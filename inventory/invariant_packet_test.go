package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	dr "lsp-trace/internal/describerequest"
	"strings"
	"testing"
)

func invariantDescription(t *testing.T, fields string) []byte {
	t.Helper()
	// Preserve deliberately noncanonical whitespace through submission and review.
	return []byte(strings.TrimSuffix(strings.TrimSpace(string(controlledDescription)), "}") + "," + fields + "} \n")
}

func TestInvariantSemanticCompatibility(t *testing.T) {
	if _, _, err := dr.ParseSemanticResponseV2Unbounded(controlledDescription); err != nil {
		t.Fatal("legacy candidate", err)
	}
	for _, tc := range []struct {
		name, fields string
		valid        bool
	}{
		{"observed", `"invariants":[{"statement":"Fixture observation","kind":"observed","evidence":["selected.go:1"]}]`, true},
		{"intended-and-question", `"invariants":[{"statement":"Fixture intent","kind":"intended","evidence":["contract.md:1"]}],"questions":["Is this deployed?"]`, true},
		{"empty-optional", `"invariants":[],"questions":[]`, true},
		{"invalid-kind", `"invariants":[{"statement":"Claim","kind":"proven","evidence":["selected.go:1"]}]`, false},
		{"missing-statement", `"invariants":[{"kind":"observed","evidence":["selected.go:1"]}]`, false},
		{"missing-evidence", `"invariants":[{"statement":"Claim","kind":"observed"}]`, false},
		{"empty-evidence", `"invariants":[{"statement":"Claim","kind":"observed","evidence":[]}]`, false},
		{"empty-locator", `"invariants":[{"statement":"Claim","kind":"observed","evidence":[""]}]`, false},
		{"extra-field", `"invariants":[{"statement":"Claim","kind":"observed","evidence":["x"],"proof":true}]`, false},
		{"null-invariants", `"invariants":null`, false},
		{"null-questions", `"questions":null`, false},
		{"question-type", `"questions":[{}]`, false},
		{"empty-question", `"questions":[""]`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := dr.ParseSemanticResponseV2Unbounded(invariantDescription(t, tc.fields))
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v err=%v", tc.valid, err)
			}
		})
	}
	var required map[string]json.RawMessage
	if err := json.Unmarshal(controlledDescription, &required); err != nil {
		t.Fatal(err)
	}
	for key := range required {
		t.Run("required-"+key, func(t *testing.T) {
			original := required[key]
			delete(required, key)
			raw, _ := json.Marshal(required)
			required[key] = original
			if _, _, err := dr.ParseSemanticResponseV2Unbounded(raw); err == nil {
				t.Fatal("missing required field accepted")
			}
		})
	}
	raw := invariantDescription(t, `"invariants":[{"statement":"Claim","kind":"observed","evidence":["x"]}],"questions":["Why?"]`)
	s, _, err := dr.ParseSemanticResponseV2Unbounded(raw)
	if err != nil {
		t.Fatal(err)
	}
	clone := s.Clone()
	clone.Invariants[0].Evidence[0] = "changed"
	clone.Questions[0] = "changed"
	if s.Invariants[0].Evidence[0] != "x" || s.Questions[0] != "Why?" {
		t.Fatal("clone aliases optional fields")
	}
}

func TestInvariantPacketRoundTrip(t *testing.T) {
	b, deps, _ := sourceBatch(t)
	o, run, v := startGroupFixture(t, b, deps, nil)
	task := v.Index[0].Task
	p, parts := readWholePacket(t, o, run, task)
	var active string
	for _, part := range parts {
		if part.Section == "instructions" {
			active += string(part.Content)
		}
	}
	for _, want := range []string{`"invariants"`, `"questions"`, "no count cap", "already inspected", "documented contract", "not universal proof"} {
		if !strings.Contains(active, want) {
			t.Errorf("missing active instruction %q", want)
		}
	}
	if p.Presentation != "root-first-packet-only-v4" {
		t.Fatal(p.Presentation)
	}
	// The immediately previous presentation cursor must be stale too.
	state, _ := json.Marshal(persistedSnapshot(o.state))
	selection, _ := json.Marshal(struct {
		Task     Task
		Members  []string
		Sections []PacketSelection
	}{task, nil, nil})
	oldRevision := digest(append(append(state, selection...), []byte("\x00source-first-v1")...))
	reader, err := o.referenceReader(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	items, err := replay(o.state)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := packetView(o.state, items, PacketRequest{Task: task, Page: PageRequest{After: "packet/" + oldRevision + "/1"}}, reader); !errors.Is(err, ErrStale) {
		t.Fatalf("previous cursor: %v", err)
	}
	raw := invariantDescription(t, `"invariants":[{"statement":"Controlled observation","kind":"observed","evidence":["selected.go:1"]},{"statement":"Controlled intent","kind":"intended","evidence":["fixture-contract.md:1"]}],"questions":["Unverified deployment?"]`)
	if _, err := fixtureSubmit(t, o, context.Background(), run, task.ID, task.Revision, Answer{Actor: "fixture-author", Description: raw}); err != nil {
		t.Fatal(err)
	}
	items, err = replay(o.state)
	if err != nil {
		t.Fatal(err)
	}
	review := items[0]
	_, parts = readWholePacket(t, o, run, review.Task)
	var candidate []byte
	for _, part := range parts {
		if part.Section == "candidate" {
			candidate = append(candidate, part.Content...)
		}
		if part.Section == "review-instructions" && !strings.Contains(string(part.Content), "Check each invariant") {
			t.Fatal("missing invariant review instruction")
		}
	}
	if !bytes.Equal(candidate, raw) || !bytes.Equal(review.Candidate.Description, raw) {
		t.Fatal("candidate bytes rewritten")
	}
	if _, err := fixtureSubmit(t, o, context.Background(), run, review.Task.ID, review.Task.Revision, Answer{Actor: "fixture-reviewer", Review: &Decision{Candidate: review.Candidate.ID, Approve: true, Reason: "Controlled protocol check only; not semantic acceptance"}}); err != nil {
		t.Fatal(err)
	}
	reopened, err := ReopenReferenceContext(context.Background(), o.path, deps)
	if err != nil {
		t.Fatal(err)
	}
	items, err = replay(reopened.state)
	if err != nil {
		t.Fatal(err)
	}
	if items[0].Reviewed == nil || !bytes.Equal(items[0].Reviewed.Description, raw) {
		t.Fatal("reopened bytes changed")
	}
}
