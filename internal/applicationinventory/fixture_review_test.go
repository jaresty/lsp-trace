package applicationinventory

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	dw "lsp-trace/internal/describeworker"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
)

func TestLegacy24KiBReviewProjectionRefusal(t *testing.T) {
	// Repeated legal markup grows on JSON escaping. The legacy ceiling stays
	// authoritative for this control; no observed size sets a funding quote.
	raw := []byte(`"` + strings.Repeat("<", 3000) + `"`)
	model := discoveryInventory{MixedTraces: map[string]json.RawMessage{"first": raw, "second": raw}}
	stream := portableStream{model: model, upper: ordinaryV1SyntheticUpper, ordinaryV1: true}
	if _, _, err := stream.pass(context.Background(), io.Discard); err == nil {
		t.Fatal("ASSERT_LEGACY_24K_REFUSAL")
	}
	t.Log("ASSERT_LEGACY_24K_REFUSAL PASS")
}

func TestFixtureReviewReopened(t *testing.T) {
	ctx := context.Background()
	p := cat.NativeCatalogWireV3{Revision: "sha256:" + strings.Repeat("c", 64), Groups: []cat.NativeGroupV3{{ID: "local", Label: "proposed", Reason: "synthetic singleton to exercise provisional publication; no feature claim", Members: []string{"member<&\\\""}}}}
	q, e := bindFixtureReview(p, "reviewer")
	if e != nil {
		t.Fatal(e)
	}
	answer, e := fixtureReviewAnswer(p, "reviewer")
	if e != nil {
		t.Fatal(e)
	}
	var decoded cat.NativeDecisionV3
	if cat.DecodeNativeV3(answer, &decoded) != nil || decoded.Predecessor != p.Revision || decoded.Actor != "reviewer" || decoded.Reason != "separate review" || len(decoded.Affected) != 1 || decoded.Affected[0] != "local" || len(decoded.Groups) != 1 || decoded.Groups[0].Label != "reviewed" || len(decoded.Groups[0].Members) != 1 || decoded.Groups[0].Members[0] != p.Groups[0].Members[0] || decoded.Groups[0].Reason != p.Groups[0].Reason {
		t.Fatal("ASSERT_CANONICAL_SINGLETON")
	}
	wrong := bytes.Replace(answer, []byte("separate review"), []byte("Separate review"), 1)
	if bytes.Equal(answer, wrong) || len(answer) != len(wrong) {
		t.Fatal("wrong-answer control not same length")
	}
	for _, tc := range []struct {
		name  string
		raw   []byte
		short bool
		admit bool
	}{
		{"exact", answer, false, true}, {"wrong-text", wrong, false, false}, {"short-result", answer, true, true},
		{"wrong-length", answer[:len(answer)-1], false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, err := os.MkdirTemp(os.Getenv("GRAMMAR_RETENTION"), tc.name+"-")
			if err != nil {
				t.Fatal(err)
			}
			root, err := publication.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			store := DurableStore{Root: root, Directory: dir}
			input, err := publication.StoreObject(root, "inventory-catalog-", []byte(`{}`))
			if err != nil {
				t.Fatal(err)
			}
			state, err := publication.StoreObject(root, "inventory-state-", []byte(`{}`))
			if err != nil {
				t.Fatal(err)
			}
			now := time.Now()
			deadline := now.Add(30 * time.Second).UnixNano()
			stages := []uint64{1, 1, 1, 1, 1, 1, 1, 1, 1, 6 * localInventoryBytes, 8 * localInventoryBytes}
			plan := durableCompletionPlan{Version: durableQuoteVersion, PortableDiscovery: true, Stages: stages, Inputs: make([]int, 8), Payloads: make([]uint64, 8), Adapters: make([]int, 8), Limits: dw.SuppliedResponseLimits{MaxAdapterBytes: 65536, MaxSemanticBytes: 32768}, StateUpper: 4096, OrdinaryV1Review: q}
			// Sequence 10 means eight eligible descriptions precede grouping/review.
			for i := range plan.Inputs {
				plan.Inputs[i], plan.Payloads[i], plan.Adapters[i] = 1, 1, 1
			}
			const upper = 32 << 10 // mechanism control only, not issued whole-output evidence
			if err = plan.fundOrdinaryV1(upper); err != nil {
				t.Fatal(err)
			}
			plan.ReviewerFundingFixture = &reviewerFundingFixture{Reviewer: stages[9], Result: stages[10]}
			if tc.short {
				plan.ReviewerFundingFixture.Result++
			}
			h := durableInventoryHead{Schema: discoveryInventoryHeadVersion, RunID: strings.Repeat("a", 64), TaskID: strings.Repeat("b", 64), Input: input, State: state, InputPrefix: "inventory-catalog-", Role: "reviewer", Actor: "reviewer", Phase: "Reviewer", Status: "READY", Sequence: 10, CompletionCursor: 9, Used: 9, Work: 9 * 32, Packets: 9, StepByteLimit: durableRunLimit, Issued: now.UnixNano(), Deadline: deadline, RunDeadline: now.Add(180 * time.Second).UnixNano(), Window: int64(30 * time.Second), SemanticNS: int64(30 * time.Second), AcceptanceDeadline: deadline, Completion: plan}
			h.DiscoveryCompletion = "sha256:" + strings.Repeat("d", 64)
			h.Acceptance = "inventory-accepted-" + h.RunID + "-" + h.TaskID
			invalid := h
			invalid.Completion.Inputs = make([]int, 8)
			if _, err = store.change(ctx, nil, invalid); err == nil {
				t.Fatal("ineligible sequence sealed")
			}
			if _, err = store.change(ctx, nil, h); err != nil {
				t.Fatal("seal", err)
			}
			if err = publication.PublishTimedCompletion(ctx, root, h.Acceptance, inventoryAcceptance(h), time.Unix(0, deadline)); err != nil {
				t.Fatal(err)
			}
			root.Close()
			reopened, err := publication.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
			store.Root = reopened
			got, before, err := store.head(h.RunID)
			if err != nil {
				t.Fatal("ASSERT_REOPEN", err)
			}
			if got.Completion.OrdinaryV1Upper != upper || got.Completion.OrdinaryV1Review == nil || *got.Completion.OrdinaryV1Review != *q || got.Status != "READY" {
				t.Fatal("ASSERT_REOPEN_BINDING")
			}
			if err := store.accepted(got); err != nil {
				t.Fatal("ASSERT_ACCEPTANCE_REOPEN", err)
			}
			if tc.short {
				legacy := got
				legacy.OrdinaryReader = &ordinaryReader{}
				if fixtureReviewPreclaim(legacy, tc.raw) {
					t.Fatal("nonsemantic fixture pricing silently migrated")
				}
			}
			if got := fixtureReviewPreclaim(got, tc.raw); got != tc.admit {
				t.Fatalf("ASSERT_PRECLAIM got=%t want=%t", got, tc.admit)
			}
			if !tc.admit {
				if _, err = store.Submit(ctx, h.RunID, h.TaskID, h.Role, tc.raw); err != ErrDurableInventory {
					t.Fatal("ASSERT_REJECT", err)
				}
				after, raw, err := store.head(h.RunID)
				if err != nil || after.Status != "READY" || !bytes.Equal(raw, before) {
					t.Fatal("ASSERT_READY_UNCHANGED", err)
				}
				t.Logf("ASSERT_READY_UNCHANGED PASS %s", tc.name)
			}
			t.Logf("ASSERT_PRECLAIM PASS %s admit=%t reopened_upper=%d", tc.name, tc.admit, upper)
		})
	}
}
