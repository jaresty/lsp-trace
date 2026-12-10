package applicationinventory

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	dw "lsp-trace/internal/describeworker"
	"lsp-trace/internal/publication"
)

func TestExactReadyWholeSizingPrepay(t *testing.T) {
	t.Setenv("V6_REVIEW_FUNDING_FIXTURE", "exact")
	t.Setenv("ORDINARY_V1_SYNTHETIC_STREAM", "grammar")
	t.Setenv("LSP_TRACE_FIXTURE_FRESH_TERMINAL", "1")
	const answerBytes = 512
	const inputBytes = 4096
	const adapter = 2048
	const n = 8
	id := strings.Repeat("a", 64)
	refs := make([]publication.StoredObject, n)
	payloads := make([]uint64, n)
	adapters := make([]int, n)
	for i := range refs {
		refs[i] = publication.StoredObject{ID: id, Bytes: inputBytes}
		payloads[i] = 8192
		adapters[i] = adapter
	}
	plan, err := completionBounds(refs, 4096, 32768, dw.SuppliedResponseLimits{MaxAdapterBytes: 4096, MaxSemanticBytes: 2048}, payloads, adapters, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := plan.fundDiscoveryView(true, plan.ProposedUpper, 0); err != nil {
		t.Fatal(err)
	}
	const baseBytes = 60000
	// Independent ledger oracle for the synthetic inputs. Do not use the
	// production quote function or the historical Reviewer quote as authority.
	p := uint64(min(plan.ProposedUpper, baseBytes+18*answerBytes+4096))
	view, ok := decisionViewUpper(answerBytes)
	if !ok {
		t.Fatal("view fixture")
	}
	m, a, d := uint64(view), uint64(fixtureReviewAnswerLimit), uint64(inputBytes+adapter+2048)
	corrected := p + 18*a + 4096
	expectedSizing := 41*p + 25*corrected + 22*m + 38*a + n*(8*d+32768+24*1024+16384+32*8192+4096+2*1024+192) + 95234 + 4*(32<<10) + 10*(6*p)
	// Fixed debit sum: 16384+1+4096+20480+16384+1024+4096+8192+1+4096+4096+16384.
	base := plan.Stages[n]
	payment := base + expectedSizing
	now := time.Now()
	deadline := now.Add(25 * time.Second)
	ctx := context.Background()
	for _, name := range []string{"one-short", "exact-first-CAS", "full-claim", "cancelled"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			root, e := publication.OpenRoot(dir)
			if e != nil {
				t.Fatal(e)
			}
			defer root.Close()
			s := DurableStore{Root: root, Directory: dir}
			h := durableInventoryHead{Schema: discoveryInventoryHeadVersion, DiscoveryCompletion: "sha256:" + id, RunID: id, TaskID: strings.Repeat("b", 64), Phase: "GroupDecision", Role: "interpreter", InputPrefix: "inventory-catalog-", Status: "READY", Sequence: n + 1, CompletionCursor: n, Completion: plan, State: publication.StoredObject{ID: id, Bytes: 4096}, Input: publication.StoredObject{ID: id, Bytes: baseBytes}, StepByteLimit: durableRunLimit, Issued: now.UnixNano(), Deadline: deadline.UnixNano(), RunDeadline: deadline.UnixNano(), Acceptance: "ready-control-acceptance", AcceptanceDeadline: deadline.UnixNano(), Window: int64(25 * time.Second), Packets: n, Delivery: inventoryDelivery{Index: publication.StoredObject{ID: id, Bytes: 1024}, Next: baseBytes}}
			h.Used = pastCharges(h)
			h.Work = h.Used * 32
			switch name {
			case "one-short":
				h.Limit = h.Used + payment - 1
			case "exact-first-CAS", "cancelled":
				h.Limit = h.Used + payment
			}
			if e := publication.PublishTimedCompletion(ctx, root, h.Acceptance, inventoryAcceptance(h), deadline); e != nil {
				t.Fatal(e)
			}
			old, e := s.change(ctx, nil, h)
			if e != nil {
				t.Fatal(e)
			}
			ready, exact, e := s.head(id)
			if e != nil || !bytes.Equal(old, exact) {
				t.Fatalf("READY identity: %v", e)
			}
			useCtx := ctx
			if name == "cancelled" {
				c, cancel := context.WithCancel(ctx)
				cancel()
				useCtx = c
			}
			out, _, alloc, err := s.claimSubmit(useCtx, ready, exact, answerBytes)
			got, raw, e := s.head(id)
			if e != nil {
				t.Fatalf("read exact successor: %v", e)
			}
			check := func(ok bool, assertion string, details string) {
				t.Helper()
				if !ok {
					t.Errorf("%s A-fail %s", assertion, details)
				} else {
					t.Logf("%s A-pass %s", assertion, details)
				}
			}
			switch name {
			case "one-short", "cancelled":
				check(errors.Is(err, ErrDurableInventory) && bytes.Equal(exact, raw) && got.Status == "READY" && got.Used == h.Used && got.Work == h.Work && got.Packets == h.Packets && got.CompletionCursor == n, "ASSERT_READY_UNCHANGED", fmt.Sprintf("case=%s status=%s delta=%d quote=%d", name, got.Status, got.Used-h.Used, expectedSizing))
			case "exact-first-CAS":
				// No successor budget at this boundary: only the initial CAS can commit.
				check(errors.Is(err, ErrDurableInventory) && got.Status == "CLAIMED" && got.CompletionCursor == n+1 && got.Used == h.Used+payment && got.Work == h.Work+payment*32 && got.Packets == h.Packets+1 && got.Completion.Stages[n] == payment && slices.Equal(got.Completion.Stages[n+1:], h.Completion.Stages[n+1:]), "ASSERT_FIRST_CAS_PREPAID", fmt.Sprintf("status=%s paid=%d want=%d", got.Status, got.Used-h.Used, payment))
			case "full-claim":
				want, _, _, e := submitPlan(ready, answerBytes)
				if e != nil {
					t.Fatal(e)
				}
				check(err == nil && out.CompletionCursor == n+1 && got.Used == h.Used+alloc && got.Packets == h.Packets+1 && got.Work == h.Work+alloc*32 && alloc == want.Stages[n]+expectedSizing && got.Completion.Stages[n] == alloc && slices.Equal(got.Completion.Stages[n+1:], want.Stages[n+1:]) && got.SuccessorReserve == 0 && got.SuccessorPackets == 0, "ASSERT_SIZING_PAID_ONCE", fmt.Sprintf("allocation=%d want=%d err=%v", alloc, want.Stages[n]+expectedSizing, err))
				_, _, _, replay := s.claimSubmit(ctx, ready, exact, answerBytes)
				_, after, e := s.head(id)
				check(errors.Is(replay, ErrDurableInventory) && e == nil && bytes.Equal(raw, after), "ASSERT_EXACT_NO_REPLAY", fmt.Sprintf("err=%v", replay))
			}
		})
	}
}
