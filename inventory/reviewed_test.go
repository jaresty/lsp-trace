package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	qt "lsp-trace/internal/adr0011querytarget"
	dr "lsp-trace/internal/describerequest"
	"lsp-trace/internal/publication"
	rc "lsp-trace/internal/retainedcontext"
)

func reviewedItem(t *testing.T, o *Owner, run RunID, ref EvidenceRef) Item {
	t.Helper()
	v, err := o.Read(run, Selection{Evidence: []EvidenceRef{ref}})
	if err != nil || len(v.Items) != 1 {
		t.Fatalf("item: %v", err)
	}
	return v.Items[0]
}

func reviewedSubmit(t *testing.T, o *Owner, run RunID, ref EvidenceRef, a Answer) Item {
	t.Helper()
	it := reviewedItem(t, o, run, ref)
	if _, err := o.Submit(t.Context(), run, it.Task.ID, it.Task.Revision, a); err != nil {
		t.Fatal(err)
	}
	return reviewedItem(t, o, run, ref)
}

func reviewedApprove(t *testing.T, o *Owner, run RunID, ref EvidenceRef, a Answer) ReviewedRequest {
	t.Helper()
	it := reviewedSubmit(t, o, run, ref, a)
	c := it.Candidate
	reviewedSubmit(t, o, run, ref, Answer{Actor: "reviewer", Review: &Decision{Candidate: c.ID, Approve: true, Reason: "controlled mechanics only"}})
	return ReviewedRequest{Evidence: ref, Candidate: c.ID, Revision: c.Revision}
}

func reviewedRead(t *testing.T, o *Owner, run RunID, q ReviewedRequest) View {
	t.Helper()
	v, err := o.Read(run, Selection{Reviewed: &q})
	if err != nil || v.Reviewed == nil {
		t.Fatalf("reviewed read: %v", err)
	}
	return v
}

func TestReviewedBinding(t *testing.T) {
	o, run, _, b := startReadContract(t)
	ref, other := b.Evidence[0].Ref, b.Evidence[1].Ref
	q := ReviewedRequest{Evidence: ref, Candidate: "not-approved", Revision: 1}
	expect := func(q ReviewedRequest, want error) {
		t.Helper()
		if _, err := o.Read(run, Selection{Reviewed: &q}); !errors.Is(err, want) {
			t.Fatalf("binding %v: got %v want %v", q, err, want)
		}
	}
	expect(q, ErrInvalid)
	pending := reviewedSubmit(t, o, run, ref, description("same content"))
	expect(ReviewedRequest{ref, pending.Candidate.ID, pending.Candidate.Revision}, ErrInvalid)
	reviewedSubmit(t, o, run, ref, Answer{Actor: "reviewer", Review: &Decision{Candidate: pending.Candidate.ID, Approve: true, Reason: "protocol only"}})
	q = ReviewedRequest{ref, pending.Candidate.ID, pending.Candidate.Revision}
	reviewedRead(t, o, run, q)
	qOther := reviewedApprove(t, o, run, other, description("same content"))
	if qOther.Candidate == q.Candidate {
		t.Fatal("fixture must have distinct candidate identities")
	}
	expect(ReviewedRequest{ref, qOther.Candidate, qOther.Revision}, ErrStale)
	expect(ReviewedRequest{other, q.Candidate, q.Revision}, ErrStale)
	expect(ReviewedRequest{ref, digest(pending.Candidate.Description), q.Revision}, ErrStale)
	expect(ReviewedRequest{ref, q.Candidate, q.Revision + 1}, ErrStale)
	for _, bad := range []ReviewedRequest{{}, {ref, "", 1}, {ref, " \t", 1}, {ref, string([]byte{0xff}), 1}, {"", q.Candidate, 1}, {" \t", q.Candidate, 1}, {EvidenceRef(string([]byte{0xff})), q.Candidate, 1}, {ref, q.Candidate, 0}, {"unknown", q.Candidate, 1}} {
		expect(bad, ErrInvalid)
	}
	// Identical description bytes do not identify a fresh authored attempt.
	replacement := reviewedApprove(t, o, run, ref, description("same content"))
	if replacement.Candidate == q.Candidate || replacement.Revision <= q.Revision {
		t.Fatal("replacement identity not fresh")
	}
	expect(q, ErrStale)
	reviewedRead(t, o, run, replacement)
}

func TestReviewedPayload(t *testing.T) {
	b, _, _ := retainedSample(t, dr.RetainedDescribeContractV4)
	e := &b.Evidence[0]
	var m rc.RetainedWorkspaceRootManifestV3
	var shared rc.RetainedWorkspaceSharedContextV3
	if err := json.Unmarshal(e.Trace, &m); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(e.Retained.SharedContext, &shared); err != nil {
		t.Fatal(err)
	}
	shared.Members[1].Unit.Body = strings.Repeat("UNDISPATCHED_SHARED_BODY_雪\n", 100000)
	raw, err := json.Marshal(shared)
	if err != nil {
		t.Fatal(err)
	}
	object := func(b []byte) publication.StoredObject {
		return publication.StoredObject{ID: strings.TrimPrefix(digest(b), "sha256:"), Bytes: len(b)}
	}
	m.SharedContext = object(raw)
	var index rc.RetainedWorkspaceSharedIndexV3
	if err := json.Unmarshal(e.Retained.SharedIndex, &index); err != nil {
		t.Fatal(err)
	}
	index.Original, index.Chunks = m.SharedContext, nil
	for at := 0; at < len(raw); at += index.ChunkBytes {
		index.Chunks = append(index.Chunks, object(raw[at:min(at+index.ChunkBytes, len(raw))]))
	}
	ir, err := json.Marshal(index)
	if err != nil {
		t.Fatal(err)
	}
	m.SharedIndex = object(ir)
	e.Retained.SharedContext = raw
	rebindRetained(t, e, m, ir, dr.RetainedDescribeContractV4)
	if err := validateBatch(b); err != nil {
		t.Fatal(err)
	}
	o, err := New(filepath.Join(t.TempDir(), "run.json"), func(context.Context, Scope) (Batch, error) { return b, nil })
	if err != nil {
		t.Fatal(err)
	}
	run, err := o.Start(t.Context(), Scope{Roots: []string{"controlled"}})
	if err != nil {
		t.Fatal(err)
	}
	ready(t, o, run)
	a := description("雪 — café")
	a.Description = append(append([]byte(" \n\t"), a.Description...), '\n', ' ')
	q := reviewedApprove(t, o, run, e.Ref, a)
	v := reviewedRead(t, o, run, q)
	r := v.Reviewed
	if !bytes.Equal(r.Description, a.Description) || r.Bytes != len(a.Description) || r.SHA256 != digest(a.Description) || r.Candidate != q.Candidate || r.Revision != q.Revision || r.Evidence != e.Ref {
		t.Fatal("exact reviewed payload or binding changed")
	}
	if !reflect.DeepEqual(r.AdditionalReading, Selection{Evidence: []EvidenceRef{e.Ref}}) {
		t.Fatal("deep reading selection changed")
	}
	if len(v.Items) != 0 || len(v.Index) != 0 || v.Page != nil || v.Packet != nil || v.Grouping != nil || v.Structure != nil || v.Source != nil || v.Rejection != nil || len(v.CoverageDetails) != 0 {
		t.Fatal("compact view delivered another mode")
	}
	encoded, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	for _, marker := range []string{"UNDISPATCHED_SHARED_BODY", `"Body":`, `"SharedContext":`, `"Trace":`, `"Request":`, `"Retained":`} {
		if bytes.Contains(encoded, []byte(marker)) {
			t.Fatalf("leaked %s", marker)
		}
	}
	if len(encoded) >= len(raw)/10 {
		t.Fatal("retained context scale leaked into compact delivery")
	}
	deep, err := o.Read(run, r.AdditionalReading)
	if err != nil || !reflect.DeepEqual(deep.Items[0].Evidence, *e) || !bytes.Equal(deep.Items[0].Evidence.Retained.SharedContext, raw) {
		t.Fatal("deep route lost original large shared context", err)
	}
	// Reflective schema comparison is a guard, never the production projection.
	unitJSON, _ := json.Marshal(e.Unit)
	locatorJSON, _ := json.Marshal(r.Source)
	var want, got map[string]json.RawMessage
	_ = json.Unmarshal(unitJSON, &want)
	_ = json.Unmarshal(locatorJSON, &got)
	delete(want, "Body")
	if !reflect.DeepEqual(want, got) {
		t.Fatal("locator differs from explicit source allowlist")
	}
	r.Description[0] = '!'
	r.Source.URI = "caller mutation"
	r.AdditionalReading.Evidence[0] = "changed"
	v.Scope.Roots[0] = "changed"
	again := reviewedRead(t, o, run, q)
	if !bytes.Equal(again.Reviewed.Description, a.Description) || again.Reviewed.Source.URI != e.Unit.URI || again.Reviewed.AdditionalReading.Evidence[0] != e.Ref || again.Scope.Roots[0] != "controlled" {
		t.Fatal("reviewed view aliases owner")
	}
	// Populate every allowlisted scalar/range to ensure projection is not a zero-value accident.
	u := SourceUnit{Version: "v", ID: "id", InputID: "input", URI: "uri", SourceDigest: "digest", Revision: "rev", Privacy: "private", Workspace: "workspace", SessionID: "session", DocumentVersion: "17", PositionEncoding: "utf-16", SymbolID: "symbol", Generation: 23, DisplayRange: qt.Range{Start: qt.Position{Line: 1, Character: 2}, End: qt.Position{Line: 3, Character: 4}}, SelectionRange: qt.Range{Start: qt.Position{Line: 5, Character: 6}, End: qt.Position{Line: 7, Character: 8}}, Body: "FORBIDDEN", ClaimCeiling: "ceiling"}
	projected, _, err := reviewedView([]Item{{Evidence: Evidence{Ref: q.Evidence, Unit: u}, Reviewed: &Candidate{ID: q.Candidate, Revision: q.Revision}}}, q)
	if err != nil {
		t.Fatal(err)
	}
	unitJSON, _ = json.Marshal(u)
	locatorJSON, _ = json.Marshal(projected.Source)
	_ = json.Unmarshal(unitJSON, &want)
	_ = json.Unmarshal(locatorJSON, &got)
	delete(want, "Body")
	if !reflect.DeepEqual(want, got) {
		t.Fatal("nonzero source provenance lost")
	}
}

func TestReviewedState(t *testing.T) {
	o, run, path := startSample(t)
	initial, err := firstItemRead(o, run)
	if err != nil {
		t.Fatal(err)
	}
	ref := initial.Items[0].Evidence.Ref
	q := reviewedApprove(t, o, run, ref, description("approved predecessor"))
	check := func(wantPending bool) View {
		t.Helper()
		v := reviewedRead(t, o, run, q)
		it := reviewedItem(t, o, run, ref)
		r := v.Reviewed
		if r.Pending != wantPending || r.Task != it.Task || r.Revision != q.Revision || !bytes.Equal(r.Description, it.Reviewed.Description) {
			t.Fatal("last approval/current work separation lost")
		}
		if r.Disposition != "LAST_APPROVED_DESCRIPTION;NOT_GROUP_MEMBERSHIP" {
			t.Fatal("missing last-approved disposition")
		}
		for _, s := range []string{"PROVISIONAL", "authority=0", "accepted=false", "completeness=UNKNOWN", "absence=PROHIBITED", "ANALYZED_VERSION_UNVERIFIED", "Review is not semantic acceptance"} {
			if !strings.Contains(r.Qualification, s) {
				t.Fatal("missing qualification", s)
			}
		}
		for _, s := range []string{"Source bodies", "request transport", "trace", "shared context", "detailed gaps", "facet observations", "NOT DELIVERED, not absent or unavailable"} {
			if !strings.Contains(r.Delivery, s) {
				t.Fatal("missing non-delivery disclosure", s)
			}
		}
		if wantPending && v.Status == "ready" {
			if v.Next == nil || *v.Next != it.Task {
				t.Fatal("pending selected work missing")
			}
		} else if v.Next != nil {
			t.Fatal("unexpected next work")
		}
		return v
	}
	check(false)
	correction := reviewedSubmit(t, o, run, ref, description("pending correction"))
	check(true)
	if _, err := o.Read(run, Selection{Reviewed: &ReviewedRequest{ref, correction.Candidate.ID, correction.Candidate.Revision}}); !errors.Is(err, ErrStale) {
		t.Fatal("unapproved correction selected", err)
	}
	reviewedSubmit(t, o, run, ref, Answer{Actor: "reviewer", Review: &Decision{Candidate: correction.Candidate.ID, Reason: "rejected correction"}})
	before := check(true)
	o, err = Reopen(path)
	if err != nil {
		t.Fatal(err)
	}
	if after := check(true); !reflect.DeepEqual(before, after) {
		t.Fatal("reopen changed compact view")
	}
	if err := o.Cancel(run); err != nil {
		t.Fatal(err)
	}
	o, err = Reopen(path)
	if err != nil {
		t.Fatal(err)
	}
	v := check(true)
	if v.Status != "canceled" || v.Next != nil {
		t.Fatal("canceled compact view issued work")
	}
}

func TestReviewedIntegration(t *testing.T) {
	o, run, _, b := startReadContract(t)
	ref := b.Evidence[0].Ref
	// More than historical formatter/packet chunk bounds, with no new consumer cap.
	a := description(strings.Repeat("large reviewed description 雪 ", 100000))
	q := reviewedApprove(t, o, run, ref, a)
	v := reviewedRead(t, o, run, q)
	if !bytes.Equal(v.Reviewed.Description, a.Description) || v.Page != nil || v.Reviewed.Bytes != len(a.Description) {
		t.Fatal("large description capped or paginated")
	}
	baseline, err := o.Read(run, Selection{})
	if err != nil {
		t.Fatal(err)
	}
	if v.Run != baseline.Run || v.Status != baseline.Status || v.Failure != baseline.Failure || !reflect.DeepEqual(v.Scope, baseline.Scope) || !reflect.DeepEqual(v.Coverage, baseline.Coverage) {
		t.Fatal("shared metadata changed")
	}
	if v.Next != nil || baseline.Next != nil || v.Coverage.Pending != 1 {
		t.Fatal("compact selection issued unrelated work")
	}
	for _, mixed := range []Selection{{Reviewed: &q, Structure: true}, {Reviewed: &q, Grouping: true}, {Reviewed: &q, Evidence: []EvidenceRef{ref}}, {Reviewed: &q, Rejection: &ref}, {Reviewed: &q, Index: &PageRequest{}}, {Reviewed: &q, Coverage: &PageRequest{}}, {Reviewed: &q, Packet: &PacketRequest{}}} {
		if _, err := o.Read(run, mixed); !errors.Is(err, ErrInvalid) {
			t.Fatal("mixed Reviewed selection admitted", err)
		}
	}
	for _, selection := range []Selection{{}, {Grouping: true}, {Evidence: []EvidenceRef{ref}}, {Rejection: &ref}, {Index: &PageRequest{}}, {Coverage: &PageRequest{}}, {Structure: true}} {
		existing, err := o.Read(run, selection)
		if err != nil || existing.Reviewed != nil {
			t.Fatal("existing mode changed", err)
		}
	}
}

// JSON keeps this baseline assertion executable before the additive API exists.
func TestReviewedSelectionExplicit(t *testing.T) {
	o, run, _ := startSample(t)
	v, err := firstItemRead(o, run)
	if err != nil {
		t.Fatal(err)
	}
	it := v.Items[0]
	if _, err = o.Submit(t.Context(), run, it.Task.ID, it.Task.Revision, description("approved")); err != nil {
		t.Fatal(err)
	}
	v, err = firstItemRead(o, run)
	if err != nil {
		t.Fatal(err)
	}
	it = v.Items[0]
	c := it.Candidate
	if _, err = o.Submit(t.Context(), run, it.Task.ID, it.Task.Revision, Answer{Actor: "reviewer", Review: &Decision{Candidate: c.ID, Approve: true, Reason: "controlled mechanics only"}}); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(struct{ Reviewed any }{struct {
		Evidence  EvidenceRef
		Candidate string
		Revision  Revision
	}{it.Evidence.Ref, c.ID, c.Revision}})
	if err != nil {
		t.Fatal(err)
	}
	var q Selection
	if err = json.Unmarshal(raw, &q); err != nil {
		t.Fatal(err)
	}
	got, err := o.Read(run, q)
	if err != nil {
		t.Fatal(err)
	}
	raw, err = json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	if len(fields["Reviewed"]) == 0 || string(fields["Reviewed"]) == "null" {
		t.Fatal("P4 explicit Reviewed selection must deliver Reviewed, not default index")
	}
}
