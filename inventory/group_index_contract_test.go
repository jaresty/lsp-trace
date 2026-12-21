package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	dr "lsp-trace/internal/describerequest"
)

func groupIndexRead(t *testing.T, o *Owner, run RunID, p PageRequest) View {
	t.Helper()
	v, err := o.Read(run, Selection{GroupIndex: &p})
	if err != nil {
		t.Fatal(err)
	}
	if v.GroupIndex == nil || v.Page == nil || v.Next != nil {
		t.Fatal("discovery missing or issued work", v)
	}
	if v.Grouping != nil || v.Reviewed != nil || v.Source != nil || v.Structure != nil || v.Packet != nil || v.Rejection != nil || len(v.Items)+len(v.Index)+len(v.CoverageDetails) != 0 {
		t.Fatal("discovery delivered another mode")
	}
	return v
}
func groupIndexGrouping(t *testing.T, o *Owner, run RunID) GroupingView {
	t.Helper()
	v, err := o.Read(run, Selection{Grouping: true})
	if err != nil {
		t.Fatal(err)
	}
	return *v.Grouping
}
func groupIndexSubmit(t *testing.T, o *Owner, run RunID, task Task, a Answer) {
	t.Helper()
	if _, err := o.Submit(t.Context(), run, task.ID, task.Revision, a); err != nil {
		t.Fatal(err)
	}
}
func groupIndexPropose(t *testing.T, o *Owner, run RunID, groups []Group) {
	t.Helper()
	raw, err := json.Marshal(GroupProposal{Groups: groups, RejectionConditions: []string{"PROPOSAL_SENTINEL"}, Uncertainty: "UNCERTAINTY_SENTINEL"})
	if err != nil {
		t.Fatal(err)
	}
	groupIndexSubmit(t, o, run, groupIndexGrouping(t, o, run).Task, Answer{Actor: "group-author", Grouping: raw})
}
func groupIndexDecide(t *testing.T, o *Owner, run RunID, approve bool) (Task, Answer) {
	t.Helper()
	g := groupIndexGrouping(t, o, run)
	a := Answer{Actor: "group-reviewer", Review: &Decision{Candidate: g.Candidate.ID, Approve: approve, Reason: "FEEDBACK_SENTINEL"}}
	groupIndexSubmit(t, o, run, g.Task, a)
	return g.Task, a
}
func groupIndexFixture(t *testing.T, n int) (*Owner, RunID, string, []ReviewedRequest) {
	t.Helper()
	b := sample(t)
	original := b.Evidence[0]
	b.Evidence = nil
	b.Coverage.PlanMembers = n
	b.Coverage.EligibleSources = n
	for i := 0; i < n; i++ {
		e := clone(original)
		e.Trace = []byte(fmt.Sprintf(`{"observation":"TRACE_SENTINEL_%d"}`, i))
		e.Unit.ID = digest(e.Trace)
		e.Ref = EvidenceRef(e.Unit.ID)
		e.Unit.Body = fmt.Sprintf("func BODY_SENTINEL_%d() {}", i)
		e.Unit.SourceDigest = digest([]byte(e.Unit.Body))
		var err error
		e.Request, err = dr.FormatMixedFolderRequest(e.Unit, []byte(`{"source":"REQUEST_SENTINEL"}`), 0, 1<<20)
		if err != nil {
			t.Fatal(err)
		}
		b.Evidence = append(b.Evidence, e)
	}
	path := filepath.Join(t.TempDir(), "run.json")
	o, err := New(path, func(context.Context, Scope) (Batch, error) { return b, nil })
	if err != nil {
		t.Fatal(err)
	}
	run, err := o.Start(t.Context(), Scope{Roots: []string{"controlled"}})
	if err != nil {
		t.Fatal(err)
	}
	ready(t, o, run)
	var bindings []ReviewedRequest
	for _, e := range b.Evidence {
		bindings = append(bindings, reviewedApprove(t, o, run, e.Ref, description("DESCRIPTION_SENTINEL")))
	}
	return o, run, path, bindings
}

func TestGroupIndexPagination(t *testing.T) {
	o, run, _, q := groupIndexFixture(t, 40)
	for _, large := range []bool{false, true} {
		t.Run(fmt.Sprint("large=", large), func(t *testing.T) {
			var groups []Group
			var expected []GroupIndexRow
			if large {
				g := Group{ID: "large", Label: "Large 雪", Reason: "REASON_SENTINEL"}
				expected = append(expected, GroupIndexRow{Kind: "group", GroupID: g.ID, Label: g.Label})
				for i := len(q) - 2; i >= 0; i-- {
					g.Members = append(g.Members, q[i].Candidate)
					expected = append(expected, GroupIndexRow{Kind: "member", GroupID: g.ID, Reviewed: &q[i]})
				}
				groups = append(groups, g)
			} else {
				for i := len(q) - 2; i >= 0; i-- {
					g := Group{ID: fmt.Sprintf("g%d", i), Label: fmt.Sprintf("Label %d", i), Reason: "REASON_SENTINEL", Members: []string{q[i].Candidate}}
					groups = append(groups, g)
					expected = append(expected, GroupIndexRow{Kind: "group", GroupID: g.ID, Label: g.Label}, GroupIndexRow{Kind: "member", GroupID: g.ID, Reviewed: &q[i]})
				}
			}
			expected = append(expected, GroupIndexRow{Kind: "unassigned", Reviewed: &q[len(q)-1]})
			groupIndexPropose(t, o, run, groups)
			groupIndexDecide(t, o, run, true)
			for _, sizes := range [][]int{{1}, {0}, {2, 1, 4, 3}, {1000000}} {
				var rows []GroupIndexRow
				after, revision := "", ""
				for page := 0; ; page++ {
					size := sizes[page%len(sizes)]
					v := groupIndexRead(t, o, run, PageRequest{Size: size, After: after})
					if v.Page.Total != len(expected) || revision != "" && revision != v.Page.Revision {
						t.Fatal("row total/revision changed")
					}
					if len(v.GroupIndex.Rows) > max(size, 1) {
						t.Fatal("size counts groups instead of rows")
					}
					revision = v.Page.Revision
					rows = append(rows, v.GroupIndex.Rows...)
					for _, r := range v.GroupIndex.Rows {
						if r.Reviewed != nil {
							selected := reviewedRead(t, o, run, *r.Reviewed)
							if selected.Reviewed.Candidate != r.Reviewed.Candidate || !bytes.Contains(selected.Reviewed.Description, []byte("DESCRIPTION_SENTINEL")) {
								t.Fatal("binding lost")
							}
						}
					}
					after = v.Page.Next
					if after == "" {
						break
					}
					if page > len(expected) {
						t.Fatal("pagination did not terminate")
					}
				}
				if !reflect.DeepEqual(rows, expected) {
					t.Fatalf("ordered stream changed\ngot %#v\nwant %#v", rows, expected)
				}
			}
		})
	}
}

func TestGroupIndexLifecycle(t *testing.T) {
	o, run, _, b := startReadContract(t)
	v := groupIndexRead(t, o, run, PageRequest{})
	if v.GroupIndex.LastApprovedGrouping != nil || !v.GroupIndex.Pending || v.GroupIndex.Stale || v.Page.Total != 0 || len(v.GroupIndex.Rows) != 0 {
		t.Fatal("initial discovery")
	}
	initialCandidate := reviewedSubmit(t, o, run, b.Evidence[0].Ref, description("UNAPPROVED_SENTINEL"))
	if pending := groupIndexRead(t, o, run, PageRequest{}); pending.Page.Total != 0 || pending.GroupIndex.LastApprovedGrouping != nil {
		t.Fatal("unapproved description became discoverable")
	}
	reviewedSubmit(t, o, run, b.Evidence[0].Ref, Answer{Actor: "reviewer", Review: &Decision{Candidate: initialCandidate.Candidate.ID, Reason: "not approved"}})
	if rejected := groupIndexRead(t, o, run, PageRequest{}); rejected.Page.Total != 0 {
		t.Fatal("rejected description became discoverable")
	}
	q := reviewedApprove(t, o, run, b.Evidence[0].Ref, description("DESCRIPTION_SENTINEL"))
	other := reviewedApprove(t, o, run, b.Evidence[1].Ref, description("OTHER_DESCRIPTION_SENTINEL"))
	v = groupIndexRead(t, o, run, PageRequest{Size: 20})
	if len(v.GroupIndex.Rows) != 2 || v.GroupIndex.Rows[0].Kind != "unassigned" || *v.GroupIndex.Rows[0].Reviewed != q || *v.GroupIndex.Rows[1].Reviewed != other {
		t.Fatal("unapproved all-unassigned discovery")
	}
	groups := []Group{{ID: "first", Label: "First", Reason: "REASON_SENTINEL", Members: []string{q.Candidate}}}
	groupIndexPropose(t, o, run, groups)
	v = groupIndexRead(t, o, run, PageRequest{Size: 20})
	if v.GroupIndex.LastApprovedGrouping != nil || !v.GroupIndex.Pending || len(v.GroupIndex.Rows) != 2 {
		t.Fatal("pending proposal leaked")
	}
	groupIndexDecide(t, o, run, false)
	v = groupIndexRead(t, o, run, PageRequest{Size: 20})
	if v.GroupIndex.LastApprovedGrouping != nil || !v.GroupIndex.Pending {
		t.Fatal("rejected proposal became approved")
	}
	groupIndexPropose(t, o, run, groups)
	groupIndexDecide(t, o, run, true)
	approved := groupIndexRead(t, o, run, PageRequest{Size: 20})
	old := *approved.GroupIndex.LastApprovedGrouping
	if approved.GroupIndex.Pending || approved.GroupIndex.Stale || len(approved.GroupIndex.Rows) != 3 || approved.GroupIndex.Rows[2].Kind != "unassigned" {
		t.Fatal("partial grouping")
	}
	// Group corrections retain the approved stream and binding until review.
	groupIndexPropose(t, o, run, []Group{})
	pending := groupIndexRead(t, o, run, PageRequest{Size: 20})
	if !pending.GroupIndex.Pending || *pending.GroupIndex.LastApprovedGrouping != old || !reflect.DeepEqual(pending.GroupIndex.Rows, approved.GroupIndex.Rows) {
		t.Fatal("pending group correction replaced approval")
	}
	groupIndexDecide(t, o, run, false)
	rejected := groupIndexRead(t, o, run, PageRequest{Size: 20})
	if !rejected.GroupIndex.Pending || *rejected.GroupIndex.LastApprovedGrouping != old || !reflect.DeepEqual(rejected.GroupIndex.Rows, approved.GroupIndex.Rows) {
		t.Fatal("rejected group correction replaced approval")
	}
	// A pending correction stales membership but keeps its approved predecessor discoverable.
	correction := reviewedSubmit(t, o, run, q.Evidence, description("CORRECTION_SENTINEL"))
	stale := groupIndexRead(t, o, run, PageRequest{Size: 20})
	if !stale.GroupIndex.Stale || !stale.GroupIndex.Pending || *stale.GroupIndex.LastApprovedGrouping != old || len(stale.GroupIndex.Rows) != 2 {
		t.Fatal("stale grouping suppression")
	}
	for _, r := range stale.GroupIndex.Rows {
		if r.Kind != "unassigned" || r.GroupID != "" {
			t.Fatal("historical member leaked")
		}
	}
	if *stale.GroupIndex.Rows[0].Reviewed != q {
		t.Fatal("pending correction hid predecessor")
	}
	reviewedRead(t, o, run, q)
	reviewedSubmit(t, o, run, q.Evidence, Answer{Actor: "reviewer", Review: &Decision{Candidate: correction.Candidate.ID, Reason: "rejected correction"}})
	if got := groupIndexRead(t, o, run, PageRequest{Size: 20}); !got.GroupIndex.Stale || *got.GroupIndex.Rows[0].Reviewed != q {
		t.Fatal("rejection lost predecessor")
	}
	replacement := reviewedApprove(t, o, run, q.Evidence, description("REPLACEMENT_SENTINEL"))
	if _, err := o.Read(run, Selection{Reviewed: &q}); !errors.Is(err, ErrStale) {
		t.Fatal("old binding did not stale", err)
	}
	stale = groupIndexRead(t, o, run, PageRequest{Size: 20})
	if !stale.GroupIndex.Stale || *stale.GroupIndex.Rows[0].Reviewed != replacement {
		t.Fatal("approved replacement not discovered")
	}
	groups[0].Members = []string{replacement.Candidate}
	groupIndexPropose(t, o, run, groups)
	groupIndexDecide(t, o, run, true)
	regrouped := groupIndexRead(t, o, run, PageRequest{Size: 20})
	if regrouped.GroupIndex.Stale || regrouped.GroupIndex.Pending || *regrouped.GroupIndex.LastApprovedGrouping == old || *regrouped.GroupIndex.Rows[1].Reviewed != replacement {
		t.Fatal("regroup did not restore current membership")
	}
	// Zero groups is valid; zero-member groups remain invalid.
	raw, _ := json.Marshal(GroupProposal{Groups: []Group{{ID: "empty", Label: "Empty", Reason: "not valid"}}, RejectionConditions: []string{"no members"}, Uncertainty: "unknown"})
	task := groupIndexGrouping(t, o, run).Task
	if _, err := o.Submit(t.Context(), run, task.ID, task.Revision, Answer{Actor: "group-author", Grouping: raw}); !errors.Is(err, ErrInvalid) {
		t.Fatal("empty group admitted", err)
	}
	groupIndexPropose(t, o, run, []Group{})
	groupIndexDecide(t, o, run, true)
	empty := groupIndexRead(t, o, run, PageRequest{Size: 20})
	if empty.GroupIndex.Pending || empty.GroupIndex.Stale || empty.GroupIndex.LastApprovedGrouping == nil || len(empty.GroupIndex.Rows) != 2 || empty.GroupIndex.Rows[0].Kind != "unassigned" {
		t.Fatal("approved zero groups")
	}
	if err := o.Cancel(run); err != nil {
		t.Fatal(err)
	}
	canceled := groupIndexRead(t, o, run, PageRequest{Size: 20})
	if canceled.Status != "canceled" || !reflect.DeepEqual(canceled.GroupIndex, empty.GroupIndex) {
		t.Fatal("cancellation discarded discovery")
	}
}

func TestGroupIndexCursorsAndIsolation(t *testing.T) {
	o, run, path, q := groupIndexFixture(t, 3)
	groups := []Group{{ID: "g", Label: "Allowed label", Reason: "REASON_SENTINEL", Members: []string{q[1].Candidate, q[0].Candidate}}}
	groupIndexPropose(t, o, run, groups)
	task, answer := groupIndexDecide(t, o, run, true)
	first := groupIndexRead(t, o, run, PageRequest{})
	if !strings.HasPrefix(first.Page.Next, "group-index/") || first.Page.Total != 4 {
		t.Fatal("mode or row total")
	}
	// Same state uses exactly the default index full-state digest.
	ordinary, err := o.Read(run, Selection{})
	if err != nil || ordinary.Page.Revision != first.Page.Revision || ordinary.GroupIndex != nil || len(ordinary.Index) != 1 {
		t.Fatal("default/digest changed", err)
	}
	if first.Run != ordinary.Run || first.Status != ordinary.Status || first.Failure != ordinary.Failure || !reflect.DeepEqual(first.Scope, ordinary.Scope) || !reflect.DeepEqual(first.Coverage, ordinary.Coverage) {
		t.Fatal("shared metadata changed")
	}
	if receipt, err := o.Submit(t.Context(), run, task.ID, task.Revision, answer); err != nil || !receipt.Duplicate {
		t.Fatal("retry", err)
	}
	if got := groupIndexRead(t, o, run, PageRequest{After: first.Page.Next}); got.Page.Revision != first.Page.Revision {
		t.Fatal("retry invalidated cursor")
	}
	o, err = Reopen(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := groupIndexRead(t, o, run, PageRequest{After: first.Page.Next}); got.GroupIndex.Rows[0].GroupID != "g" || got.GroupIndex.Rows[0].Kind != "member" || got.GroupIndex.Rows[0].Label != "" {
		t.Fatal("headerless member/reopen")
	}
	for _, p := range []PageRequest{{Size: -1}, {After: "bad"}, {After: "index/" + first.Page.Revision + "/1"}, {After: "coverage/" + first.Page.Revision + "/1"}, {After: "packet/" + first.Page.Revision + "/1"}, {After: "group-index/bad/1"}, {After: "group-index/" + first.Page.Revision + "/-1"}, {After: "group-index/" + first.Page.Revision + "/01"}, {After: "group-index/" + first.Page.Revision + "/5"}} {
		if _, err := o.Read(run, Selection{GroupIndex: &p}); !errors.Is(err, ErrInvalid) {
			t.Fatal("invalid cursor accepted", p, err)
		}
	}
	for _, s := range []Selection{{Index: &PageRequest{After: first.Page.Next}}, {Coverage: &PageRequest{After: first.Page.Next}}} {
		if _, err := o.Read(run, s); !errors.Is(err, ErrInvalid) {
			t.Fatal("cross-mode cursor accepted", err)
		}
	}
	end := groupIndexRead(t, o, run, PageRequest{After: "group-index/" + first.Page.Revision + "/4"})
	if len(end.GroupIndex.Rows) != 0 || end.Page.Next != "" {
		t.Fatal("terminal cursor")
	}
	// A change to an unassigned description still invalidates the full-state cursor,
	// even though the approved grouping itself remains current.
	reviewedSubmit(t, o, run, q[2].Evidence, description("UNRELATED_CORRECTION_SENTINEL"))
	if _, err := o.Read(run, Selection{GroupIndex: &PageRequest{After: first.Page.Next}}); !errors.Is(err, ErrStale) {
		t.Fatal("unrelated accepted change did not invalidate", err)
	}
	fresh := groupIndexRead(t, o, run, PageRequest{Size: 100})
	if fresh.GroupIndex.Stale {
		t.Fatal("unrelated correction redefined group dependency semantics")
	}
	raw, _ := json.Marshal(fresh)
	for _, forbidden := range []string{"BODY_SENTINEL", "TRACE_SENTINEL", "REQUEST_SENTINEL", "DESCRIPTION_SENTINEL", "REASON_SENTINEL", "PROPOSAL_SENTINEL", "UNCERTAINTY_SENTINEL", "FEEDBACK_SENTINEL", "UNRELATED_CORRECTION_SENTINEL", `"Description":`, `"Descriptions":`, `"History":`, `"Proposal":`, `"Feedback":`, `"Members":[`, `"Author":`, `"Reason":`, `"Content":`, `"Body":`, `"Trace":`, `"Request":`, `"Retained":`, `"SharedContext":`} {
		if bytes.Contains(raw, []byte(forbidden)) {
			t.Fatal("leaked", forbidden)
		}
	}
	if fresh.GroupIndex.Qualification != groupIndexQualification || fresh.GroupIndex.Delivery != groupIndexDelivery || !reflect.DeepEqual(fresh.GroupIndex.AdditionalReading, Selection{Grouping: true}) {
		t.Fatal("disclosures or deep route")
	}
	deep, err := o.Read(run, fresh.GroupIndex.AdditionalReading)
	if err != nil || deep.Grouping == nil || len(deep.Grouping.History) != 1 {
		t.Fatal("deep route lost original grouping", err)
	}
	before := clone(fresh)
	fresh.GroupIndex.Rows[0].Label = "caller mutation"
	fresh.GroupIndex.Rows[1].Reviewed.Candidate = "caller mutation"
	fresh.GroupIndex.LastApprovedGrouping.Candidate = "caller mutation"
	fresh.GroupIndex.AdditionalReading.Grouping = false
	fresh.Scope.Roots[0] = "caller mutation"
	if got := groupIndexRead(t, o, run, PageRequest{Size: 100}); !reflect.DeepEqual(got, before) {
		t.Fatal("view aliases owner")
	}
	for _, s := range []Selection{{Structure: true}, {Grouping: true}, {Evidence: []EvidenceRef{q[0].Evidence}}, {Rejection: &q[0].Evidence}, {Index: &PageRequest{}}, {Coverage: &PageRequest{}}, {Packet: &PacketRequest{}}, {Reviewed: &q[0]}} {
		s.GroupIndex = &PageRequest{}
		if _, err := o.Read(run, s); !errors.Is(err, ErrInvalid) {
			t.Fatal("ninth mode not exclusive", s, err)
		}
	}
	beforeCancel := groupIndexRead(t, o, run, PageRequest{})
	if err := o.Cancel(run); err != nil {
		t.Fatal(err)
	}
	if _, err := o.Read(run, Selection{GroupIndex: &PageRequest{After: beforeCancel.Page.Next}}); !errors.Is(err, ErrStale) {
		t.Fatal("cancel did not invalidate", err)
	}
	canceled := groupIndexRead(t, o, run, PageRequest{Size: 100})
	if canceled.Status != "canceled" || !reflect.DeepEqual(canceled.GroupIndex, before.GroupIndex) {
		t.Fatal("canceled projection changed")
	}
}

func TestGroupIndexMatchesExactMemberIDs(t *testing.T) {
	// Descriptions are deliberately shuffled: positional pairing is not the contract.
	g := GroupingView{Reviewed: &Candidate{ID: "approved", Revision: 7}, Groups: []ReadableGroup{{Group: Group{ID: "g", Label: "G", Members: []string{"a", "b"}}, Descriptions: []ReviewedDescription{{Evidence: "eb", Candidate: "b", Revision: 2}, {Evidence: "ea", Candidate: "a", Revision: 1}}}}}
	v, _, err := groupIndexView(snapshot{}, g, PageRequest{Size: 10})
	if err != nil {
		t.Fatal(err)
	}
	if *v.Rows[1].Reviewed != (ReviewedRequest{"ea", "a", 1}) || *v.Rows[2].Reviewed != (ReviewedRequest{"eb", "b", 2}) {
		t.Fatal("descriptions matched position instead of exact ID")
	}
}
