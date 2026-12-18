package applicationinventory

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	cat "lsp-trace/internal/provisionalfeaturecatalog"

	dw "lsp-trace/internal/describeworker"
	pa "lsp-trace/internal/partitionaccounting"
	"lsp-trace/internal/publication"
)

func TestFixtureSizingEncodingBeyondBufferedLimit(t *testing.T) {
	t.Setenv("V6_REVIEW_FUNDING_FIXTURE", "exact")
	t.Setenv("ORDINARY_V1_SYNTHETIC_STREAM", "grammar")
	const n, inputBytes, adapter, answerBytes, baseBytes = 8, 4096, 2048, 512, 60000
	id := strings.Repeat("a", 64)
	refs := make([]publication.StoredObject, n)
	adapters := make([]int, n)
	payloads := make([]uint64, n)
	for i := range refs {
		refs[i] = publication.StoredObject{ID: id, Bytes: inputBytes}
		adapters[i] = adapter
		payloads[i] = 8192
	}
	p, err := completionBounds(refs, 4096, 32768, dw.SuppliedResponseLimits{MaxAdapterBytes: 4096, MaxSemanticBytes: 2048}, payloads, adapters, true)
	if err != nil {
		t.Fatal(err)
	}
	if err = p.fundDiscoveryView(true, p.ProposedUpper, 0); err != nil {
		t.Fatal(err)
	}
	h := durableInventoryHead{Schema: discoveryInventoryHeadVersion, DiscoveryCompletion: "sha256:" + id, Phase: "GroupDecision", Completion: p, CompletionCursor: n, Input: publication.StoredObject{ID: id, Bytes: baseBytes}, StepByteLimit: 64 << 20}
	// Preserve the earlier parity specimen's escaping shape, with only 120 ranges.
	d := discoveryInventory{Schema: "lsp-trace.ordinary-discovery-inventory.v1", MixedTraces: map[string]json.RawMessage{"trace": json.RawMessage(" { \"text\" : \"<>&\" } ")}, PartitionAccounting: &pa.Coverage{}}
	for i := range 120 {
		d.PartitionAccounting.Ranges = append(d.PartitionAccounting.Ranges, pa.Range{Ordinal: i, SelectionPartial: i%2 == 0, Selections: []pa.Selection{}, Members: []pa.Member{{File: strings.Repeat("<&", 105) + fmt.Sprint(i), EligibleSource: true}}})
	}
	want, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	upper, quote, err := fixtureSizingPrepay(h, answerBytes)
	if err != nil {
		t.Fatalf("fixture prepay: %v", err)
	}
	// Independent frozen-plan quote arithmetic, not the production quote helpers.
	proposed := uint64(min(p.ProposedUpper, baseBytes+18*answerBytes+4096))
	view, ok := decisionViewUpper(answerBytes)
	if !ok {
		t.Fatal("view fixture")
	}
	a := uint64(fixtureReviewAnswerLimit)
	corrected := proposed + 18*a + 4096
	fixed := 41*proposed + 25*corrected + 22*uint64(view) + 38*a + n*(8*(inputBytes+adapter+2048)+32768+24*1024+16384+32*8192+4096+2*1024+192) + 95234
	expectedUpper := min(6*proposed, (h.StepByteLimit-p.Stages[n]-fixed-4*(32<<10))/10)
	if uint64(upper) != expectedUpper || quote != fixed+4*(32<<10)+10*expectedUpper || quote+p.Stages[n] > h.StepByteLimit {
		t.Fatalf("sizing quote disagreement: upper=%d expected=%d quote=%d", upper, expectedUpper, quote)
	}
	for _, tc := range []struct {
		name  string
		upper int
		pass  bool
	}{{"buffered-control", 131072, false}, {"plan-funded", upper, true}} {
		t.Run(tc.name, func(t *testing.T) {
			var got bytes.Buffer
			s := portableStream{ctx: context.Background(), upper: tc.upper, ordinaryV1: true}
			err := encodeOrdinaryFixtureParity(&s, d, &got)
			if !tc.pass {
				if err == nil {
					t.Fatal("buffered control unexpectedly encoded entire specimen")
				}
				t.Logf("sizing encoding refused: upper=%d oracle_bytes=%d", tc.upper, len(want))
				return
			}
			if err != nil || got.Len() <= 131072 || s.bytes != got.Len() || !bytes.Equal(got.Bytes(), want) || s.digest != fmt.Sprintf("sha256:%x", sha256.Sum256(want)) {
				t.Fatalf("sizing encoding parity FAIL: bytes=%d oracle=%d upper=%d err=%v", got.Len(), len(want), tc.upper, err)
			}
			t.Logf("sizing encoding parity PASS: bytes=%d upper=%d quote=%d digest=%s", s.bytes, tc.upper, quote, s.digest)
			if s.bytes != 167555 {
				t.Fatal("specimen length drift")
			}
			witnessFixtureStageReopen(t, h, got.Bytes(), upper)
		})
	}
}

func witnessFixtureStageReopen(t *testing.T, h durableInventoryHead, specimen []byte, allowance int) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := publication.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { root.Close() }()
	store := DurableStore{Root: root, Directory: dir}
	input, err := publication.StoreObject(root, "inventory-catalog-", []byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	state, err := publication.StoreObject(root, "inventory-state-", []byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	frozen := cat.NativeCatalogWireV3{Revision: h.DiscoveryCompletion, Groups: []cat.NativeGroupV3{{ID: "local", Label: "proposed", Reason: "synthetic singleton to exercise provisional publication; no feature claim", Members: []string{"member"}}}}
	binding, err := bindFixtureReview(frozen, "reviewer")
	if err != nil {
		t.Fatal(err)
	}
	answer, err := fixtureReviewAnswer(frozen, "reviewer")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Completion.fundOrdinaryV1(ordinaryV1SyntheticUpper); err != nil {
		t.Fatal(err)
	}
	h.Phase, h.Status, h.Role, h.Actor = "Reviewer", "READY", "reviewer", "reviewer"
	h.RunID, h.TaskID = strings.Repeat("a", 64), strings.Repeat("b", 64)
	h.Input, h.State, h.InputPrefix = input, state, "inventory-catalog-"
	h.Sequence, h.CompletionCursor, h.Packets = 10, 9, 9
	h.Used = pastCharges(h)
	h.Work = 32 * h.Used
	h.Limit = durableRunLimit
	now := time.Now()
	h.Issued, h.Deadline, h.RunDeadline = now.UnixNano(), now.Add(30*time.Second).UnixNano(), now.Add(180*time.Second).UnixNano()
	h.Window, h.SemanticNS, h.AcceptanceDeadline = int64(30*time.Second), int64(30*time.Second), h.Deadline
	h.Acceptance = "inventory-accepted-" + h.RunID + "-" + h.TaskID
	h.Completion.OrdinaryV1Review = binding
	oldReview, oldResult := h.Completion.Stages[9], h.Completion.Stages[10]
	beforeUpdate, err := encodeInventoryHead(h)
	if err != nil {
		t.Fatal(err)
	}
	if err := updateFixtureUpper(&h, len(specimen), len(specimen)-1); err == nil {
		t.Fatal("ASSERT_ONE_BYTE_OVER_ALLOWANCE")
	}
	if after, err := encodeInventoryHead(h); err != nil || !bytes.Equal(beforeUpdate, after) {
		t.Fatal("ASSERT_STAGE_REFUSAL_UNCHANGED", err)
	}
	t.Log("ASSERT_ONE_BYTE_OVER_ALLOWANCE PASS: actual specimen refused; candidate head unchanged")
	boundary := h
	if err := updateFixtureUpper(&boundary, len(specimen), len(specimen)); err != nil {
		t.Fatal("ASSERT_EQUAL_ALLOWANCE", err)
	}
	if err := updateFixtureUpper(&h, len(specimen), allowance); err != nil {
		t.Fatalf("ASSERT_STAGE_ACTUAL_SPECIMEN refused: bytes=%d allowance=%d: %v", len(specimen), allowance, err)
	}
	if delta := uint64(len(specimen) - ordinaryV1SyntheticUpper); h.Completion.Stages[9] != oldReview+delta || h.Completion.Stages[10] != oldResult+8*delta {
		t.Fatal("ASSERT_STAGE_QUOTES")
	}
	p, _, _, err := submitPlan(h, 0)
	if err != nil {
		t.Fatalf("ASSERT_REQUOTE: %v", err)
	}
	h.Completion.Stages[10] = p.Stages[10]
	h.Completion.ReviewerFundingFixture = &reviewerFundingFixture{Reviewer: p.Stages[9], Result: p.Stages[10]}
	if err := fixtureStageFit(h); err != nil {
		t.Fatal(err)
	}
	sealed, err := store.change(ctx, nil, h)
	if err != nil {
		t.Fatal("ASSERT_SEAL", err)
	}
	if err := publication.PublishTimedCompletion(ctx, root, h.Acceptance, inventoryAcceptance(h), time.Unix(0, h.Deadline)); err != nil {
		t.Fatal(err)
	}
	root.Close()
	root, err = publication.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	store.Root = root
	got, raw, err := store.head(h.RunID)
	if err != nil || !bytes.Equal(sealed, raw) || got.Status != "READY" || got.Completion.OrdinaryV1Upper != len(specimen) || got.Completion.OrdinaryV1Review == nil || got.Completion.OrdinaryV1Review.SizingAllowance != allowance || store.accepted(got) != nil || !fixtureReviewPreclaim(got, answer) {
		t.Fatalf("ASSERT_EXACT_REOPEN: %v", err)
	}
	t.Logf("ASSERT_EXACT_REOPEN PASS bytes=%d allowance=%d reviewer=%d result=%d", len(specimen), allowance, got.Completion.Stages[9], got.Completion.Stages[10])
	short := got
	short.RunID = strings.Repeat("c", 64)
	short.Acceptance = "inventory-accepted-" + short.RunID + "-" + short.TaskID
	shortFunding := *got.Completion.ReviewerFundingFixture
	shortFunding.Result++
	short.Completion.ReviewerFundingFixture = &shortFunding
	shortRaw, err := store.change(ctx, nil, short)
	if err != nil {
		t.Fatal("ASSERT_ONE_SHORT_SEAL", err)
	}
	shortReady, shortBefore, err := store.head(short.RunID)
	if err != nil || !bytes.Equal(shortRaw, shortBefore) || shortReady.Status != "READY" || !fixtureReviewPreclaim(shortReady, answer) {
		t.Fatal("ASSERT_ONE_SHORT", err)
	}
	_, shortAfter, err := store.head(short.RunID)
	if err != nil || !bytes.Equal(shortBefore, shortAfter) {
		t.Fatal("ASSERT_ONE_SHORT_UNCHANGED", err)
	}
	t.Logf("ASSERT_SHORT_QUOTE_OBSERVATIONAL PASS: exact review admitted, READY unchanged; historical_required=%d historical_available=%d", shortFunding.Result, shortReady.Completion.Stages[10])
	over := got
	over.Completion.OrdinaryV1Upper = allowance + 1
	if _, _, _, err := submitPlan(over, 0); err == nil {
		t.Fatal("ASSERT_REPLAN_OVER_ALLOWANCE")
	}
	// submitPlan remains a legacy pricing calculator. Its allowance refusal is
	// not a semantic sealing rule: observational heads retain the stored quote.
	overRaw, err := store.change(ctx, sealed, over)
	if err != nil {
		t.Fatal("ASSERT_OBSERVATIONAL_SEAL_OVER_QUOTE", err)
	}
	after, raw, err := store.head(h.RunID)
	if err != nil || after.Status != "READY" || !bytes.Equal(overRaw, raw) || after.Completion.OrdinaryV1Upper != allowance+1 || !fixtureReviewPreclaim(after, answer) {
		t.Fatal("ASSERT_OBSERVATIONAL_REOPEN", err)
	}
	invalid := after
	invalid.Completion.Payloads = nil
	if _, err := store.change(ctx, raw, invalid); err == nil {
		t.Fatal("ASSERT_MALFORMED_PLAN_REFUSED")
	}
	if _, unchanged, err := store.head(h.RunID); err != nil || !bytes.Equal(raw, unchanged) {
		t.Fatal("ASSERT_MALFORMED_REFUSAL_UNCHANGED", err)
	}
	wrong := append([]byte(nil), answer...)
	wrong[len(wrong)-2] ^= 1
	if fixtureReviewPreclaim(after, wrong) || fixtureReviewPreclaim(after, answer[:len(answer)-1]) {
		t.Fatal("ASSERT_REVIEW_INTEGRITY")
	}
	t.Log("ASSERT_OBSERVATIONAL_QUOTE_AND_INTEGRITY PASS: legacy calculator isolated; malformed shape and altered review refused")
}
