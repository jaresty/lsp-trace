//go:build darwin || linux

package applicationinventory

import (
	"context"
	dw "lsp-trace/internal/describeworker"
	"lsp-trace/internal/publication"
	"strings"
	"testing"
	"time"
)

func scaleDescribeHead(t *testing.T, sequence int) durableInventoryHead {
	t.Helper()
	ref := publication.StoredObject{ID: strings.Repeat("a", 64), Bytes: 2000}
	refs := make([]publication.StoredObject, 115)
	for i := range refs {
		refs[i] = ref
	}
	limits := dw.SuppliedResponseLimits{MaxAdapterBytes: 4096, MaxSemanticBytes: 2048}
	p, e := firstDescribePlan(refs, 0, ref, 4096, limits)
	if e != nil {
		t.Fatal(e)
	}
	p.DurableWait = true
	p.Payloads = make([]uint64, len(refs))
	p.Adapters = make([]int, len(refs))
	for i := range refs {
		p.Payloads[i] = 6000
		p.Adapters[i] = 4096
		if i < sequence-1 {
			p.Adapters[i] = 500
		}
	}
	for len(p.Stages) < sequence {
		p.Stages = append(p.Stages, p.Stages[0])
	}
	spent := uint64(sequence-1) * p.Stages[0]
	return durableInventoryHead{Schema: discoveryInventoryHeadVersion, DiscoveryCompletion: "sha256:" + strings.Repeat("e", 64), RunID: strings.Repeat("b", 64), TaskID: strings.Repeat("c", 64), PreviousTaskID: strings.Repeat("d", 64), StepByteLimit: durableRunLimit, Status: "READY", Phase: "Describe", Role: "interpreter", Actor: "main", Sequence: sequence, CompletionCursor: sequence - 1, Completion: p, Input: ref, State: ref, InputPrefix: "inventory-evidence-", Window: int64(time.Second), Used: spent, Work: spent * 32, Packets: uint64(sequence - 1), AcceptanceDeadline: time.Now().Add(30 * time.Second).UnixNano()}
}
func TestStagedDescribeReopen103(t *testing.T) {
	ctx := context.Background()
	h := scaleDescribeHead(t, 103)
	s := ownedTestStoreForScale(t)
	h.Acceptance = "inventory-accepted-" + h.RunID + "-" + h.TaskID
	if _, e := s.change(ctx, nil, h); e != nil {
		t.Fatal("persist", e)
	}
	if e := publication.PublishTimedCompletion(ctx, s.Root, h.Acceptance, inventoryAcceptance(h), time.Unix(0, h.AcceptanceDeadline)); e != nil {
		t.Fatal(e)
	}
	r, e := publication.OpenRoot(s.Directory)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	got, e := (DurableStore{Root: r, Directory: s.Directory}).Task(ctx, h.RunID, "")
	if e != nil || got.Sequence != 103 || got.Status != "PENDING" || got.PreviousTaskID != h.PreviousTaskID {
		t.Fatal("reopen", got.Status, e)
	}
	h.CompletionCursor--
	if h.completionValid() {
		t.Fatal("stale cursor accepted")
	}
}
func ownedTestStoreForScale(t *testing.T) DurableStore {
	t.Helper()
	d := t.TempDir()
	r, e := publication.OpenRoot(d)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { r.Close() })
	return DurableStore{Root: r, Directory: d}
}
func TestFinalDescribeQuoteAboveSyntheticStep(t *testing.T) {
	h := scaleDescribeHead(t, 115)
	for i := range h.Completion.Inputs {
		h.Completion.Inputs[i] = 27082
		h.Completion.Payloads[i] = 12000
	}
	h.Input.Bytes = 27082
	h.Delivery.Index = publication.StoredObject{ID: strings.Repeat("f", 64), Bytes: 512}
	h.Delivery.Next = h.Input.Bytes // caller already read the final input
	p, _, _, err := submitPlan(h, 560)
	if err != nil || len(p.Stages) != 118 || p.StagedDescribe || p.BaseUpper < h.Input.Bytes {
		t.Fatal("bounded catalog transition refused", err)
	}
	s := ownedTestStoreForScale(t)
	ctx := context.Background()
	h.Acceptance = "inventory-accepted-" + h.RunID + "-" + h.TaskID
	old, err := s.change(ctx, nil, h)
	if err != nil {
		t.Fatal("ready", err)
	}
	if err = publication.PublishTimedCompletion(ctx, s.Root, h.Acceptance, inventoryAcceptance(h), time.Unix(0, h.AcceptanceDeadline)); err != nil {
		t.Fatal(err)
	}
	claimed, _, _, err := s.claimSubmit(ctx, h, old, 560)
	if err != nil || claimed.Status != "CLAIMED" || claimed.CompletionCursor != 115 {
		t.Fatal("large claim", err)
	}
	h.Limit = h.Used + 1000
	if _, _, _, err := submitPlan(h, 560); err == nil {
		t.Fatal("explicit quota ignored")
	}
}

func TestStagedDescribeCatalog115(t *testing.T) {
	h := scaleDescribeHead(t, 115)
	p, _, _, e := submitPlan(h, 500)
	if e != nil || len(p.Stages) != 118 || p.Adapters[114] != 500 || p.BaseUpper != 115*(2000+500+2048)+4096 {
		t.Fatal("terminal quote", p.BaseUpper, len(p.Stages), e)
	}
	h.Completion.Inputs[0] = 8 << 20
	if _, _, _, e := submitPlan(h, 500); e == nil {
		t.Fatal("oversized catalog accepted")
	}
}
