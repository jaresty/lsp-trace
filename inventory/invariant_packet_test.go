package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	dr "lsp-trace/internal/describerequest"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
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

// Direct semantic boundaries supplement, not replace, packet/CLI capture tests.
// In particular, JSON decoding may normalize invalid UTF-8 in a string; apply
// must reject the original bytes before accepting that normalized semantic value.
func TestInvariantSemanticApplyBoundary(t *testing.T) {
	for _, tc := range []struct {
		name      string
		raw       []byte
		parseErr  error
		applyGood bool
	}{
		{"controlled", bytes.Clone(controlledDescription), nil, true},
		{"trailing-whitespace", append(bytes.Clone(controlledDescription), ' ', '\n', '\t'), nil, true},
		{"replacement-character", bytes.Replace(controlledDescription, []byte("Controlled community"), []byte("\uFFFD"), 1), nil, true},
		{"empty", nil, dr.ErrSemanticSyntaxV2, false},
		{"malformed-json", []byte("{"), dr.ErrSemanticSyntaxV2, false},
		{"trailing-json", append(bytes.Clone(controlledDescription), []byte("{}")...), dr.ErrSemanticSyntaxV2, false},
		{"missing-fields", []byte("{}"), dr.ErrSemanticSchemaV2, false},
		{"invalid-verdict", bytes.Replace(controlledDescription, []byte("COMPLETE"), []byte("UNKNOWN"), 1), dr.ErrSemanticValueV2, false},
		{"invalid-utf8-json-string", bytes.Replace(controlledDescription, []byte("Controlled community"), []byte{0xff}, 1), nil, false},
		{"invalid-utf8-non-json", []byte{0xff}, dr.ErrSemanticSyntaxV2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			original := bytes.Clone(tc.raw)
			semantic, canonical, parseErr := dr.ParseSemanticResponseV2Unbounded(tc.raw)
			if !errors.Is(parseErr, tc.parseErr) {
				t.Fatalf("parser error = %v; want %v", parseErr, tc.parseErr)
			}
			if !utf8.Valid(tc.raw) && parseErr == nil && (semantic.TargetRole != "\uFFFD" || !utf8.Valid(canonical)) {
				t.Fatal("invalid-original control did not expose JSON string normalization")
			}
			if !bytes.Equal(tc.raw, original) {
				t.Fatal("parser changed original bytes")
			}
			o, selected, answer := submissionValidationFixture(t)
			answer.Description, answer.ReferenceMembers = tc.raw, nil
			items := initial(o.state)
			beforeItems, beforeState := clone(items), clone(o.state)
			r := submission{selected.ID, selected.Revision, answer}
			err := apply(o.state, items, r)
			if !bytes.Equal(tc.raw, original) || !reflect.DeepEqual(o.state, beforeState) {
				t.Fatal("apply changed original bytes or snapshot")
			}
			if !tc.applyGood {
				if !errors.Is(err, ErrInvalid) || !reflect.DeepEqual(items, beforeItems) {
					t.Fatalf("invalid semantic apply = %v; items=%+v", err, items)
				}
				if utf8.Valid(tc.raw) && parseErr != nil && !strings.Contains(err.Error(), parseErr.Error()) {
					t.Fatalf("parser diagnostic not adapted to ErrInvalid: %v", err)
				}
				return
			}
			if err != nil || len(items) != 1 || items[0].Candidate == nil {
				t.Fatalf("valid semantic apply = %v; items=%+v", err, items)
			}
			candidate := items[0].Candidate
			if !bytes.Equal(candidate.Description, original) || candidate.Author != answer.Actor || candidate.Revision != selected.Revision ||
				items[0].Task != task(o.state.Run, selected.Evidence, selected.Revision, "review") {
				t.Fatal("valid semantic transition rewrote bytes or mapped the wrong task")
			}
		})
	}
}

// This establishes a future CLI conflict representative without deleting any
// CLI case: equivalent semantic JSON remains a distinct byte-bearing response.
func TestInvariantSemanticWhitespaceIdentity(t *testing.T) {
	raws := [][]byte{bytes.Clone(controlledDescription), append(bytes.Clone(controlledDescription), ' ', '\n')}
	var semantics []dr.SemanticResponseV2
	var canonical [][]byte
	var candidates []Candidate
	for _, raw := range raws {
		semantic, encoded, err := dr.ParseSemanticResponseV2Unbounded(raw)
		if err != nil {
			t.Fatal(err)
		}
		semantics, canonical = append(semantics, semantic), append(canonical, encoded)
		o, selected, answer := submissionValidationFixture(t)
		answer.Description, answer.ReferenceMembers = raw, nil
		items := initial(o.state)
		if err := apply(o.state, items, submission{selected.ID, selected.Revision, answer}); err != nil {
			t.Fatal(err)
		}
		if items[0].Candidate == nil || !bytes.Equal(items[0].Candidate.Description, raw) {
			t.Fatal("semantic apply did not retain exact whitespace")
		}
		candidates = append(candidates, *items[0].Candidate)
	}
	if !reflect.DeepEqual(semantics[0], semantics[1]) || !bytes.Equal(canonical[0], canonical[1]) {
		t.Fatal("trailing whitespace changed semantic meaning")
	}
	if bytes.Equal(candidates[0].Description, candidates[1].Description) || candidates[0].ID == candidates[1].ID {
		t.Fatal("distinct domain bytes collapsed to one candidate")
	}
}
