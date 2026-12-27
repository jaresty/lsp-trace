package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	ac "lsp-trace/internal/acquisition"
	qt "lsp-trace/internal/adr0011querytarget"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/sourceobject"
	tp "lsp-trace/internal/targetpacket"
)

// These are controlled in-memory metadata/replay cases, not admitted provider
// captures. The external CLI workflow separately exercises ordinary reopen.
type reviewedObjectTrap struct{ gets, publishes int }

func (s *reviewedObjectTrap) Get(sourceobject.Identity) (sourceobject.Object, error) {
	s.gets++
	return sourceobject.Object{}, errors.New("Reviewed must not read source/global objects")
}
func (s *reviewedObjectTrap) Publish([]byte) (sourceobject.Identity, error) {
	s.publishes++
	return sourceobject.Identity{}, errors.New("Reviewed must not publish objects")
}

func reviewedReferenceFixture(t *testing.T, encoding string) (*Owner, ReviewedRequest, *reviewedObjectTrap) {
	t.Helper()
	whole := []byte("package fixture\n// π 😀\nfunc Shared() {}\nfunc Other() {}\n")
	object := sourceobject.Identity{Digest: digest(whole), ByteLength: uint64(len(whole))}
	ref := &SourceReference{
		Version: ReferenceVersion, Format: referenceFormatID(), Workspace: "/unavailable/workspace",
		Context:      ac.AcquisitionContext{SessionID: "retained-session", Generation: 17, PositionEncoding: encoding},
		RevisionKind: "CONTENT_SHA256", DocumentVersion: "NOT_REPORTED",
		Sources: []ReferenceSource{{URI: "file:///unavailable/a/shared.go", Object: object}, {URI: "file:///unavailable/b/shared.go", Object: object}},
		Members: []ReferenceMember{
			{ID: "a/Shared", URI: "file:///unavailable/a/shared.go", Source: &object, Status: "CONTENT_DEFERRED", RangeSource: "SERVER_REPORTED_DOCUMENT_SYMBOL", Range: graph.Range{Start: graph.Position{Line: 1, Character: 2}, End: graph.Position{Line: 3, Character: 5}}, SelectionRange: graph.Range{Start: graph.Position{Line: 2, Character: 5}, End: graph.Position{Line: 2, Character: 11}}},
			{ID: "b/Shared", URI: "file:///unavailable/b/shared.go", Source: &object, Status: "CONTENT_DEFERRED", RangeSource: "SERVER_REPORTED_DOCUMENT_SYMBOL", Range: graph.Range{Start: graph.Position{Line: 7, Character: 3}, End: graph.Position{Line: 9, Character: 6}}, SelectionRange: graph.Range{Start: graph.Position{Line: 8, Character: 5}, End: graph.Position{Line: 8, Character: 11}}},
		},
		Tasks: []ReferenceTask{{Ref: "evidence-a", Target: "target-a", Root: "a/Shared"}, {Ref: "evidence-b", Target: "target-b", Root: "b/Shared"}},
	}
	trap := &reviewedObjectTrap{}
	o := &Owner{path: filepath.Join(t.TempDir(), "inventory.json"), references: &ReferenceDependencies{Objects: trap}, state: snapshot{Version: 2, Origin: referenceOrigin, Run: "controlled-run", Scope: Scope{Roots: []string{"."}}, Status: "ready", Batch: Batch{Reference: ref}}}
	o.acquire = func(context.Context, Scope) (Batch, error) {
		t.Fatal("Reviewed invoked provider")
		return Batch{}, ErrInvalid
	}
	for _, selector := range ref.Tasks {
		appendReviewedSubmission(t, o, selector.Ref, Answer{Actor: "author", Description: []byte(` {"verdict":"COMPLETE","target_role":"Controlled fixture","consumer_need":{"status":"UNRESOLVED","value":""},"provided_behavior":{"value":"Controlled behavior","consumer_relative":false},"boundary_contribution":"Controlled boundary","limitations":["Not semantic acceptance"]} `)})
		items, err := replay(o.state)
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range items {
			if it.Evidence.Ref == selector.Ref {
				appendReviewedSubmission(t, o, selector.Ref, Answer{Actor: "reviewer", Review: &Decision{Candidate: it.Candidate.ID, Approve: true, Reason: "Controlled approval"}})
			}
		}
	}
	items, err := replay(o.state)
	if err != nil {
		t.Fatal(err)
	}
	c := items[0].Reviewed
	return o, ReviewedRequest{Evidence: items[0].Evidence.Ref, Candidate: c.ID, Revision: c.Revision}, trap
}

func appendReviewedSubmission(t *testing.T, o *Owner, ref EvidenceRef, answer Answer) {
	t.Helper()
	items, err := replay(o.state)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if it.Evidence.Ref == ref {
			r := submission{Task: it.Task.ID, Revision: it.Task.Revision, Answer: answer}
			if err := apply(o.state, items, r); err != nil {
				t.Fatal(err)
			}
			o.state.Submissions = append(o.state.Submissions, r)
			return
		}
	}
	t.Fatal("missing fixture evidence")
}

func TestReviewedReferenceSource(t *testing.T) {
	for _, encoding := range []string{"utf-8", "utf-16", "utf-32"} {
		t.Run(encoding, func(t *testing.T) {
			o, _, trap := reviewedReferenceFixture(t, encoding)
			items, err := replay(o.state)
			if err != nil {
				t.Fatal(err)
			}
			before, _ := json.Marshal(o.state)
			for i, it := range items {
				q := ReviewedRequest{Evidence: it.Evidence.Ref, Candidate: it.Reviewed.ID, Revision: it.Reviewed.Revision}
				v, err := o.ReadContext(context.Background(), o.state.Run, Selection{Reviewed: &q})
				if err != nil {
					t.Fatal(err)
				}
				ref := o.state.Batch.Reference
				root := ref.Members[i]
				want := ReviewedSourceLocator{Version: tp.PrivateSourceVersion, ID: string(q.Evidence), InputID: root.ID, URI: root.URI, SourceDigest: root.Source.Digest, Revision: root.Source.Digest, Workspace: ref.Workspace, SessionID: ref.Context.SessionID, Generation: ref.Context.Generation, PositionEncoding: encoding, SymbolID: root.ID, DocumentVersion: "NOT_REPORTED", ClaimCeiling: tp.PrivateSourceCeiling, DisplayRange: qt.Range{Start: qt.Position(root.Range.Start), End: qt.Position(root.Range.End)}, SelectionRange: qt.Range{Start: qt.Position(root.SelectionRange.Start), End: qt.Position(root.SelectionRange.End)}}
				if v.Reviewed.Source != want {
					t.Errorf("exact locator mismatch: got %+v want %+v", v.Reviewed.Source, want)
				}
				if v.Reviewed.Source.SourceDigest == digest([]byte("func Shared() {}")) || v.Reviewed.Source.SourceDigest == v.Reviewed.SHA256 {
					t.Error("source digest must identify the whole retained file, not fragment/description")
				}
				if v.ReferenceValidation != metadataValidation || len(v.ReferenceGlobalDependencies) != 0 || len(v.ReferenceContentVerified) != 0 || v.ReferenceEvidence != nil || v.Source != nil || len(v.Items) != 0 || v.Packet != nil {
					t.Error("Reviewed crossed metadata-only delivery boundary")
				}
				wire, _ := json.Marshal(v.Reviewed)
				var fields map[string]json.RawMessage
				_ = json.Unmarshal(wire, &fields)
				for _, name := range []string{"Body", "Trace", "Request"} {
					if _, ok := fields[name]; ok {
						t.Errorf("leaked %s", name)
					}
				}
				_ = json.Unmarshal(fields["Source"], &fields)
				for _, name := range []string{"Body", "Trace", "Request"} {
					if _, ok := fields[name]; ok {
						t.Errorf("source leaked %s", name)
					}
				}
			}
			after, _ := json.Marshal(o.state)
			if !bytes.Equal(before, after) || trap.gets != 0 || trap.publishes != 0 {
				t.Fatal("Reviewed mutated state or accessed objects")
			}
		})
	}
}

func TestReviewedReferenceMalformedBinding(t *testing.T) {
	o, q, trap := reviewedReferenceFixture(t, "utf-16")
	o.state.Batch.Reference.Members[0].Source = nil
	if _, err := o.ReadContext(context.Background(), o.state.Run, Selection{Reviewed: &q}); !errors.Is(err, ErrInvalid) || trap.gets != 0 {
		t.Fatalf("Reviewed must reject malformed metadata without object access: %v", err)
	}
	if _, err := reviewedReferenceLocator(nil, "evidence-a"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nil reference: %v", err)
	}
	cases := map[string]func(*SourceReference){
		"missing task":             func(r *SourceReference) { r.Tasks = r.Tasks[1:] },
		"ambiguous task":           func(r *SourceReference) { r.Tasks = append(r.Tasks, r.Tasks[0]) },
		"missing target":           func(r *SourceReference) { r.Tasks[0].Target = "" },
		"missing root ID":          func(r *SourceReference) { r.Tasks[0].Root = "" },
		"unknown root":             func(r *SourceReference) { r.Tasks[0].Root = "missing" },
		"missing member":           func(r *SourceReference) { r.Members = r.Members[1:] },
		"ambiguous member":         func(r *SourceReference) { r.Members = append(r.Members, r.Members[0]) },
		"missing source":           func(r *SourceReference) { r.Members[0].Source = nil },
		"missing URI":              func(r *SourceReference) { r.Members[0].URI = "" },
		"unknown URI":              func(r *SourceReference) { r.Members[0].URI = "file:///missing" },
		"missing source binding":   func(r *SourceReference) { r.Sources = r.Sources[1:] },
		"ambiguous source binding": func(r *SourceReference) { r.Sources = append(r.Sources, r.Sources[0]) },
		"inconsistent digest":      func(r *SourceReference) { r.Sources[0].Object.Digest = digest([]byte("other")) },
		"inconsistent size":        func(r *SourceReference) { r.Sources[0].Object.ByteLength++ },
		"invalid object digest": func(r *SourceReference) {
			r.Members[0].Source.Digest = "invalid"
			r.Sources[0].Object = *r.Members[0].Source
		},
		"empty object": func(r *SourceReference) {
			r.Members[0].Source.ByteLength = 0
			r.Sources[0].Object = *r.Members[0].Source
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			o, q, _ := reviewedReferenceFixture(t, "utf-16")
			mutate(o.state.Batch.Reference)
			got, err := reviewedReferenceLocator(o.state.Batch.Reference, q.Evidence)
			if !errors.Is(err, ErrInvalid) || got != (ReviewedSourceLocator{}) {
				t.Fatalf("malformed binding: got %+v, %v want zero, ErrInvalid", got, err)
			}
		})
	}
}

func TestReviewedReferenceSelectionAndCorrection(t *testing.T) {
	o, q, trap := reviewedReferenceFixture(t, "utf-16")
	initial, err := o.ReadContext(context.Background(), o.state.Run, Selection{Reviewed: &q})
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		q    ReviewedRequest
		want error
	}{
		"unknown":           {ReviewedRequest{Evidence: "unknown", Candidate: q.Candidate, Revision: q.Revision}, ErrInvalid},
		"stale candidate":   {ReviewedRequest{Evidence: q.Evidence, Candidate: "wrong", Revision: q.Revision}, ErrStale},
		"stale revision":    {ReviewedRequest{Evidence: q.Evidence, Candidate: q.Candidate, Revision: q.Revision + 1}, ErrStale},
		"missing candidate": {ReviewedRequest{Evidence: q.Evidence, Revision: q.Revision}, ErrInvalid},
		"zero revision":     {ReviewedRequest{Evidence: q.Evidence, Candidate: q.Candidate}, ErrInvalid},
	} {
		t.Run(name, func(t *testing.T) {
			// Invalid metadata must not mask selector errors: validate the selection first.
			old := o.state.Batch.Reference.Members
			o.state.Batch.Reference.Members = nil
			defer func() { o.state.Batch.Reference.Members = old }()
			_, err := o.ReadContext(context.Background(), o.state.Run, Selection{Reviewed: &c.q})
			if !errors.Is(err, c.want) {
				t.Fatalf("got %v want %v", err, c.want)
			}
		})
	}
	t.Run("unapproved", func(t *testing.T) {
		u, uq, _ := reviewedReferenceFixture(t, "utf-16")
		u.state.Submissions = nil
		_, err := u.ReadContext(context.Background(), u.state.Run, Selection{Reviewed: &uq})
		if !errors.Is(err, ErrInvalid) {
			t.Fatalf("got %v want ErrInvalid", err)
		}
	})
	correction := bytes.Replace(initial.Reviewed.Description, []byte("Controlled behavior"), []byte("Pending correction not yet approved"), 1)
	appendReviewedSubmission(t, o, q.Evidence, Answer{Actor: "correction-author", Description: correction})
	if err := o.save(context.Background(), o.state); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(o.path)
	if err != nil {
		t.Fatal(err)
	}
	stateBefore, _ := json.Marshal(o.state)
	items, err := replay(o.state)
	if err != nil {
		t.Fatal(err)
	}
	v, err := o.ReadContext(context.Background(), o.state.Run, Selection{Reviewed: &q})
	if err != nil {
		t.Fatal(err)
	}
	r := v.Reviewed
	pendingSelection := ReviewedRequest{Evidence: q.Evidence, Candidate: items[0].Candidate.ID, Revision: items[0].Candidate.Revision}
	if _, err := o.ReadContext(context.Background(), o.state.Run, Selection{Reviewed: &pendingSelection}); !errors.Is(err, ErrStale) {
		t.Fatalf("pending candidate substituted for last approval: %v", err)
	}
	if !r.Pending || r.Task != items[0].Task || v.Next == nil || *v.Next != r.Task {
		t.Error("pending correction task changed")
	}
	if !bytes.Equal(r.Description, initial.Reviewed.Description) || r.Bytes != len(initial.Reviewed.Description) || r.SHA256 != digest(initial.Reviewed.Description) || r.Candidate != q.Candidate || r.Revision != q.Revision || r.Source != initial.Reviewed.Source || !reflect.DeepEqual(r.AdditionalReading, Selection{Evidence: []EvidenceRef{q.Evidence}}) {
		t.Error("last approval changed during pending correction")
	}
	after, err := os.ReadFile(o.path)
	if err != nil {
		t.Fatal(err)
	}
	stateAfter, _ := json.Marshal(o.state)
	if !bytes.Equal(before, after) || !bytes.Equal(stateBefore, stateAfter) || trap.gets != 0 || trap.publishes != 0 {
		t.Fatal("Reviewed changed persisted/reference state or accessed objects")
	}
}
