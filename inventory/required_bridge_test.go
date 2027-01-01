package inventory

import (
	"bytes"
	"context"
	"lsp-trace/census"
	"lsp-trace/internal/capturegit"
	"os"
	"reflect"
	"testing"
)

func TestRequiredBridgeAtomic(t *testing.T) {
	owner, run, deps, task, answer, _ := submissionFixture(t)
	ctx := context.Background()
	r, err := owner.referenceReader(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var members []ReferenceMember
	seen := map[capturegit.Binding]bool{}
	for _, m := range r.ref.Members {
		if m.Source == nil || m.Provenance == nil || m.Provenance.Repository == nil || m.Provenance.Source == nil {
			continue
		}
		b := capturegit.Binding{Repository: *m.Provenance.Repository, Source: *m.Provenance.Source}
		if seen[b] {
			continue
		}
		seen[b] = true
		members = append(members, m)
	}
	if len(members) < 2 {
		t.Fatal("fixture needs distinct bindings")
	}
	vector := make([]census.CaptureRequiredOccurrence, len(members))
	for i, m := range members {
		vector[i] = census.CaptureRequiredOccurrence{Occurrence: m.Occurrence, Support: m.Support}
	}
	for _, index := range []int{0, len(members) - 1} {
		t.Run(members[index].ID, func(t *testing.T) {
			scope := capturegit.NewReadScope(ctx)
			defer scope.Close()
			local := *r
			local.bodyScope = scope
			admitted, operation, err := ReopenReferenceSubmissionContext(ctx, owner.path, deps)
			if err != nil {
				t.Fatal(err)
			}
			restore := captureSourceFault(t, members[index], "missing")
			defer restore()
			tracker := &bodyScopeObjects{ReferenceObjects: deps.Objects}
			local.deps.Objects = tracker
			if _, err := local.captureBodyRequired(members[0], vector); err == nil {
				t.Fatal("batch fault accepted")
			}
			if scope.Stats() != (capturegit.ReadStats{}) || tracker.calls != 1 {
				t.Fatal("failed first bridge published or replayed twice", scope.Stats(), tracker.calls)
			}
			disk, err := os.ReadFile(owner.path)
			if err != nil {
				t.Fatal(err)
			}
			state := clone(owner.state)
			for _, m := range members {
				answer.ReferenceMembers = append(answer.ReferenceMembers, m.ID)
			}
			// New ordinary submission must refuse without a receipt or disk/state mutation.
			receipt, err := operation.Submit(ctx, run, task.ID, task.Revision, answer)
			after, e := os.ReadFile(owner.path)
			if err == nil || !reflect.DeepEqual(receipt, Receipt{Task: task.ID, Revision: task.Revision, Assignment: answer.Assignment}) || e != nil || !bytes.Equal(disk, after) || (!reflect.DeepEqual(state, owner.state) || !reflect.DeepEqual(state, admitted.state)) {
				t.Fatal("batch refusal changed receipt/state/disk", err, e)
			}
			answer.ReferenceMembers = nil
		})
	}
	scope := capturegit.NewReadScope(ctx)
	defer scope.Close()
	local := *r
	local.bodyScope = scope
	tracker := &bodyScopeObjects{ReferenceObjects: deps.Objects}
	local.deps.Objects = tracker
	if _, err := local.captureBodyRequired(members[0], vector); err != nil {
		t.Fatal(err)
	}
	if tracker.calls != 1 || scope.Stats().Bindings != uint64(len(members)) {
		t.Fatal("first bridge wrong replay or binding count")
	}
	for _, m := range members[1:] {
		if _, err := local.captureBody(m); err != nil {
			t.Fatal(err)
		}
	}
	if tracker.calls != len(members) {
		t.Fatal("later replay omitted")
	}
	// Byte hits must still compare the complete returned provenance and ranges.
	bad := clone(members[0])
	bad.PositionEncoding = "unsupported"
	if _, err := local.captureBody(bad); err == nil {
		t.Fatal("hit bypassed provenance")
	}
	t.Log("ASSERT P2 same inspection first body and later replay")
	t.Log("ASSERT P3 first/last bridge failure leaves scope and owner unchanged")
}

func TestRequiredDispositions(t *testing.T) {
	owner, _, _, task, _, _ := submissionFixture(t)
	ctx := context.Background()
	r, err := owner.referenceReader(ctx)
	if err != nil {
		t.Fatal(err)
	}
	scope := capturegit.NewReadScope(ctx)
	defer scope.Close()
	r.bodyScope = scope
	if err := r.validateGroupSources(task.Evidence, []string{"unknown"}); err == nil {
		t.Fatal("unknown accepted")
	}
	if scope.Stats() != (capturegit.ReadStats{}) {
		t.Fatal("unknown caused acquisition")
	}
	selector, err := r.groupSelector(task.Evidence)
	if err != nil {
		t.Fatal(err)
	}
	roots := map[string]bool{}
	for _, id := range selector.Roots {
		roots[id] = true
	}
	r.ref = clone(r.ref)
	var extra string
	for i := range r.ref.Members {
		m := &r.ref.Members[i]
		if !roots[m.ID] {
			m.Status = "UNAVAILABLE"
			m.Source = nil
			extra = m.ID
			break
		}
	}
	if extra == "" {
		t.Fatal("no unavailable candidate")
	}
	if err := r.validateGroupSources(task.Evidence, []string{extra}); err != nil {
		t.Fatal("unavailable disposition refused", err)
	}
	t.Log("ASSERT P2 unknown versus unavailable disposition")
}
