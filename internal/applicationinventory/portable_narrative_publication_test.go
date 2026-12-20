//go:build darwin || linux

package applicationinventory

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
)

// This is authored disposable evidence and scripted judgments. It establishes
// transport/publication behavior, not semantic truth or provider acquisition.
func TestPortableNarrativeFinalPublicationReadback(t *testing.T) {
	ctx := v4Context(t)
	text := "first line\n\nsecond\r\nthird\tfourth\rlast"
	semantic, err := json.Marshal(map[string]any{
		"verdict": "COMPLETE", "target_role": text,
		"consumer_need":         map[string]string{"status": "UNRESOLVED", "value": ""},
		"provided_behavior":     map[string]any{"value": text, "consumer_relative": false},
		"boundary_contribution": text, "limitations": []string{text},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Interior JSON whitespace is also retained as submitted; never trim it.
	semantic = append([]byte("{\n\t"), semantic[1:]...)
	// Seed the exact-review precondition from authored source, without a seal or
	// external fixture. This does not qualify fresh V4 evidence preparation.
	s, task, retained := descriptionReviewTransitionFixture(t, semantic)
	if !bytes.Equal(retained, semantic) {
		t.Fatal("fixture changed original semantic bytes")
	}
	candidates := []publication.StoredObject{task.DescriptionCandidate.Raw}
	decision, err := json.Marshal(reviewDecisionFor(task, "APPROVE"))
	if err != nil {
		t.Fatal(err)
	}
	task, err = s.Submit(ctx, task.RunID, task.TaskID, "reviewer", decision)
	if err != nil {
		t.Fatal("exact approval", err)
	}
	if task.Phase != "GroupDecision" {
		t.Fatal("missing grouping barrier")
	}
	groupTask := task
	h, _, err := s.head(task.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if !h.Completion.PortableDiscovery {
		t.Fatal("fixture is not portable")
	}
	baseRaw, err := publication.ReadObject(s.Root, "inventory-catalog-", h.Input)
	var base cat.NativeCatalogWireV3
	if err != nil || json.Unmarshal(baseRaw, &base) != nil {
		t.Fatal("base", err)
	}
	members := make([]string, len(base.Evidence))
	for i, evidence := range base.Evidence {
		members[i] = evidence.ID
	}
	proposal := cat.NativeDecisionV3{Predecessor: base.Revision, Actor: task.Actor, Reason: text, Affected: []string{}, Groups: []cat.NativeGroupV3{{ID: "group-a", Label: "Fixture group", Reason: text, Members: members}}}
	raw, err := json.Marshal(proposal)
	if err != nil {
		t.Fatal(err)
	}
	task, err = s.Submit(ctx, task.RunID, task.TaskID, "interpreter", raw)
	if err != nil {
		t.Fatal("group decision", err)
	}
	reviewTask := task
	h, _, err = s.head(task.RunID)
	if err != nil {
		t.Fatal(err)
	}
	proposedRaw, err := publication.ReadObject(s.Root, "inventory-catalog-", h.Input)
	var proposed cat.NativeCatalogWireV3
	if err != nil || json.Unmarshal(proposedRaw, &proposed) != nil {
		t.Fatal("proposal", err)
	}
	review := cat.NativeDecisionV3{Predecessor: proposed.Revision, Actor: task.Actor, Reason: text, Affected: []string{}, Groups: proposed.Groups}
	raw, err = json.Marshal(review)
	if err != nil {
		t.Fatal(err)
	}
	verificationBudget, err := cat.NewCallerBudgetV3(time.Now().Add(time.Minute), 64<<20)
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := cat.ReopenStoredNativeV3(ctx, s.Root, h.Input, verificationBudget, base.Actor, false)
	if err != nil {
		t.Fatal(err)
	}
	expectedCatalog, err := applyInventoryDecision(ctx, verificationBudget, catalog, raw, true, review.Actor)
	if err != nil {
		t.Fatal(err)
	}
	expectedCorrected, err := expectedCatalog.Bytes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	expectedRef := publication.StoredObject{ID: strings.TrimPrefix(cat.NativeDigestV3(expectedCorrected), "sha256:"), Bytes: len(expectedCorrected)}
	task, err = s.Submit(ctx, task.RunID, task.TaskID, "reviewer", raw)
	if err != nil {
		spent, _, observeErr := s.head(reviewTask.RunID)
		stored, readErr := publication.ReadObject(s.Root, "inventory-catalog-", expectedRef)
		if observeErr != nil || readErr != nil || spent.Status != "CLAIMED" || spent.TaskID != reviewTask.TaskID || !bytes.Equal(stored, expectedCorrected) {
			t.Fatal("P8 failure did not retain exact spent claim/corrected cutpoint", observeErr, readErr)
		}
		if _, replayErr := s.Submit(ctx, reviewTask.RunID, reviewTask.TaskID, "reviewer", raw); replayErr == nil {
			t.Fatal("P8 spent Submit replay accepted")
		}
		t.Log("P8 old-exporter cutpoint: CLAIMED original Reviewer, exact corrected object retained, ordinary replay refused")
		t.Fatal("P8 final Reviewer publication failed", err)
	}
	if task.Phase != "Published" || task.PreviousTaskID != reviewTask.TaskID || task.Sequence != reviewTask.Sequence+1 {
		t.Fatal("P8 final successor lineage changed")
	}
	report, err := s.Result(ctx, task.RunID, task.TaskID)
	if err != nil || !report.Published || report.InventoryPath == "" {
		t.Fatal("P8 full Result readback failed", err)
	}
	output, err := os.ReadFile(report.InventoryPath)
	var inventory discoveryInventory
	if err != nil || json.Unmarshal(output, &inventory) != nil {
		t.Fatal("P8 portable readback", err)
	}
	if inventory.Authority != 0 || inventory.Accepted || inventory.Status != "PROVISIONAL" || inventory.Completeness != "UNKNOWN" || inventory.Absence != "PROHIBITED" || inventory.Feature != "UNRESOLVED" || inventory.Consumer != "UNRESOLVED" {
		t.Fatal("P8 provisional qualifications changed")
	}
	if len(inventory.DecisionSteps) != 2 || inventory.DecisionSteps[0].TaskID != groupTask.TaskID || inventory.DecisionSteps[0].Sequence != groupTask.Sequence || inventory.DecisionSteps[1].TaskID != reviewTask.TaskID || inventory.DecisionSteps[1].Sequence != reviewTask.Sequence {
		t.Fatal("P8 original decision context lost")
	}
	x := inventory.Explanation
	if x.ProposalReason != text || x.ReviewReason != text || len(x.ProposedGroups) != 1 || x.ProposedGroups[0].Description != text || len(inventory.Groups) != 1 || inventory.Groups[0].Description != text {
		t.Fatal("P8 grouping narrative bytes changed")
	}
	if len(x.Items) != len(members) {
		t.Fatal("P8 description count changed")
	}
	for _, item := range x.Items {
		j := item.Judgment
		if j.Role != text || j.Behavior != text || j.Boundary != text || len(j.Limitations) != 1 || j.Limitations[0] != text {
			t.Fatal("P8 description narrative bytes changed")
		}
	}
	for _, candidate := range candidates {
		got, err := publication.ReadObject(s.Root, descriptionRawPrefix, candidate)
		if err != nil || !bytes.Equal(got, semantic) {
			t.Fatal("P8 exact reviewed bytes changed", err)
		}
	}
	h, _, err = s.head(task.RunID)
	if err != nil {
		t.Fatal(err)
	}
	correctedRaw, err := publication.ReadObject(s.Root, "inventory-catalog-", h.Input)
	var corrected cat.NativeCatalogWireV3
	if err != nil || json.Unmarshal(correctedRaw, &corrected) != nil {
		t.Fatal(err)
	}
	before, _ := json.Marshal(proposed.Evidence)
	after, _ := json.Marshal(corrected.Evidence)
	if !bytes.Equal(before, after) {
		t.Fatal("P8 immutable evidence changed")
	}
	t.Log("P8 exact-reviewed narrative and grouping LF/CR/TAB publication, lineage, immutable evidence and full Result readback PASS")
}

func TestPortableNarrativeGroupingRestrictions(t *testing.T) {
	baselineProposal := cat.ProposalProjectionV3{Revision: "proposal", Reason: "plain", Groups: []cat.NativeGroupV3{{ID: "g", Label: "Group", Reason: "plain", Members: []string{}}}}
	baselineReview := cat.NativeCatalogWireV3{Predecessor: "proposal", Revision: "review", Reason: "plain", Groups: baselineProposal.Groups}
	baselineRaw, err := json.Marshal(baselineReview)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = projectReviewedInventory(Report{CatalogRevision: "review"}, "synthetic", baselineProposal, baselineRaw, nil, nil); err != nil {
		t.Fatal("P8 positive grouping baseline", err)
	}
	for _, field := range []string{"proposal-reason", "review-reason", "proposal-group-reason", "review-group-reason", "group-id", "group-label"} {
		for _, bad := range []string{"a\x00b", "a\x1bb", "a\vb", "a\fb", "a\u0085b", "a\x7fb", "see /Users/synthetic", "file:///synthetic/a", `C:\home\a`, strings.Repeat("x", 4097)} {
			p := cat.ProposalProjectionV3{Revision: "proposal", Reason: "plain", Groups: []cat.NativeGroupV3{{ID: "g", Label: "Group", Reason: "plain", Members: []string{}}}}
			c := cat.NativeCatalogWireV3{Predecessor: "proposal", Revision: "review", Reason: "plain", Groups: []cat.NativeGroupV3{{ID: "g", Label: "Group", Reason: "plain", Members: []string{}}}}
			switch field {
			case "proposal-reason":
				p.Reason = bad
			case "review-reason":
				c.Reason = bad
			case "proposal-group-reason":
				p.Groups[0].Reason = bad
			case "review-group-reason":
				c.Groups[0].Reason = bad
			case "group-id":
				c.Groups[0].ID = bad
			case "group-label":
				c.Groups[0].Label = bad
			}
			raw, err := json.Marshal(c)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := projectReviewedInventory(Report{CatalogRevision: "review"}, "synthetic", p, raw, nil, nil); err == nil {
				t.Fatalf("P8 restricted %s accepted", field)
			}
		}
	}
}
