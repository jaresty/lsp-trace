//go:build darwin || linux

package applicationinventory

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	census "lsp-trace/internal/censusacquisition"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
)

func referenceV3SmallInputs(t *testing.T) (census.MixedSeal, census.RetainedWorkspaceGrouping, RetainedWorkspacePreparationConfig) {
	t.Helper()
	base := os.Getenv("LSP_TRACE_RETAINED_REFERENCE_CASE")
	if base == "" {
		t.Skip("offline synthetic retained fixture not supplied")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	raw, err := os.ReadFile(filepath.Join(base, "mixed-group-prep-evidence/controlled-delivery/mixed-collection.json"))
	if err != nil {
		t.Fatal(err)
	}
	seal, err := census.OpenMixedSeal(ctx, raw, "sha256:3303bf0cd39f34b9eaf6ab8066cd4064c4dc65b653a5accf6e1f81a38f9948f3")
	if err != nil {
		t.Fatal(err)
	}
	group, err := census.GroupRetainedWorkspaceMixedForVersion(ctx, seal, census.RetainedWorkspaceGroupingVersionV2)
	if err != nil {
		t.Fatal(err)
	}
	var config RetainedWorkspacePreparationConfig
	raw, err = os.ReadFile(filepath.Join(base, "offline-complete-pins.aFYK97/fixture-config.json"))
	if err != nil || json.Unmarshal(raw, &config) != nil {
		t.Fatal("config")
	}
	return seal, group, config
}

func referenceV3SmallFixture(t *testing.T) (DurableStore, DurableTask) {
	t.Helper()
	seal, group, config := referenceV3SmallInputs(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s := ownedTestStore(t)
	start, err := s.StartRetainedWorkspaceReferenceCandidateV3(ctx, seal, group, config)
	if err != nil {
		t.Fatal(err)
	}
	return s, start.Task
}

func TestRetainedReferenceV3ReopenUnavailable(t *testing.T) {
	s, task := referenceV3SmallFixture(t)
	ctx := context.Background()
	work, err := s.Work(ctx, task.RunID)
	if err != nil {
		t.Fatal(err)
	}
	binding := work.Records[0].Binding
	packet, err := s.RecordPacket(ctx, binding)
	if err != nil {
		t.Fatal(err)
	}
	m, err := sc.ParseRetainedWorkspaceReferenceEvidenceV3(packet.Evidence, binding.RunID, binding.LeadID)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := publication.ReadObject(s.Root, sc.RetainedWorkspaceIndexPrefixV3, m.SharedIndex)
	if err != nil {
		t.Fatal(err)
	}
	index, err := sc.ValidateRetainedWorkspaceIndexV3(raw, m)
	if err != nil {
		t.Fatal(err)
	}
	task, err = s.SubmitRecord(ctx, task.TaskID, binding, recordAnswer())
	if err != nil {
		t.Fatal(err)
	}
	work, err = s.Work(ctx, task.RunID)
	if err != nil {
		t.Fatal(err)
	}
	ref := work.Records[0].Description
	if ref == nil {
		t.Fatal("description absent")
	}
	budget, _ := cat.NewObservationalCallerBudgetV3(time.Now().Add(time.Minute), 0)
	if _, err = sc.ReopenInventoryDescriptionForRunV1(ctx, s.Root, *ref, budget, binding.RunID, binding.LeadID); err != nil {
		t.Fatal("valid reopen", err)
	}
	path := filepath.Join(s.Directory, sc.RetainedWorkspaceChunkPrefixV3+index.Chunks[0].ID+".json")
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err = sc.ReopenInventoryDescriptionForRunV1(ctx, s.Root, *ref, budget, binding.RunID, binding.LeadID); err == nil {
		t.Fatal("V3 description reopen must reject unavailable referenced chunk")
	}
}

func TestRetainedReferenceV3FiveArtifacts(t *testing.T) {
	s, task := referenceV3SmallFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	work, err := s.Work(ctx, task.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if len(work.Records) != 2 {
		t.Fatalf("synthetic fixture roots: %d", len(work.Records))
	}
	for _, r := range work.Records {
		// These are the two controlled fixture roots, NEVER the actual eight-root case.
		task, err = s.SubmitRecord(ctx, task.TaskID, r.Binding, recordAnswer())
		if err != nil {
			t.Fatalf("V3 normal synthetic completion must succeed: %v", err)
		}
	}
	for _, phase := range []string{"GroupDecision", "Reviewer"} {
		if task.Phase != phase {
			t.Fatalf("phase %s, want %s", task.Phase, phase)
		}
		page, readErr := s.RecordRead(ctx, task.TaskID, work.Records[0].Binding, "shared-context", 0, 32768)
		if readErr != nil || len(page.Data) == 0 {
			t.Fatalf("%s must retain normal shared-context retrieval: %v", phase, readErr)
		}
		currentWork, workErr := s.Work(ctx, task.RunID)
		if workErr != nil || len(currentWork.Records[0].Operations["record_read"]) == 0 {
			t.Fatalf("%s must advertise record_read: %v", phase, workErr)
		}
		if len(currentWork.Records[0].Operations["record_answer"]) != 0 {
			t.Fatal("completed record re-advertised for answers")
		}
		var input []byte
		for offset := 0; offset < task.Artifacts[0].Bytes; {
			page, e := s.Read(ctx, task.RunID, task.TaskID, "input", offset, 32768)
			if e != nil || page.Offset != offset || len(page.Data) == 0 {
				t.Fatal("decision input", e)
			}
			input = append(input, page.Data...)
			offset += len(page.Data)
		}
		var catalog struct {
			Revision string `json:"revision"`
		}
		if json.Unmarshal(input, &catalog) != nil || catalog.Revision == "" {
			t.Fatal("catalog revision")
		}
		answer, _ := json.Marshal(cat.NativeDecisionV3{Predecessor: catalog.Revision, Actor: task.Actor, Reason: "controlled reference V3 mechanics only", Affected: []string{}, Groups: []cat.NativeGroupV3{}})
		task, err = s.Submit(ctx, task.RunID, task.TaskID, task.Role, answer)
		if err != nil {
			t.Fatal(phase, err)
		}
	}
	report, err := s.Result(ctx, task.RunID, task.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(report)
	var status struct {
		Published, Accepted bool
		Authority           int
		Completeness        string
	}
	if json.Unmarshal(raw, &status) != nil || !status.Published || status.Accepted || status.Authority != 0 || status.Completeness != "UNKNOWN" {
		t.Fatalf("result: %s", raw)
	}
	root, err := publication.OpenRoot(filepath.Join(s.Directory, "inventory-output-"+task.RunID))
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	raw, err = publication.ReadVerifiedBoundFileChecked(root, "manifest.json", 65536)
	if err != nil {
		t.Fatal(err)
	}
	var manifest PublicationManifestV3
	if json.Unmarshal(raw, &manifest) != nil || len(manifest.Artifacts) != 5 {
		t.Fatal("five artifacts")
	}
	for _, a := range manifest.Artifacts {
		raw, err = publication.ReadVerifiedBoundFileChecked(root, a.Name, int64(a.Bytes))
		if err != nil || fmt.Sprintf("sha256:%x", sha256.Sum256(raw)) != a.SHA256 {
			t.Fatal("artifact", a.Name, err)
		}
	}
	page, readErr := s.RecordRead(ctx, task.TaskID, work.Records[0].Binding, "shared-context", 0, 32768)
	if readErr != nil || len(page.Data) == 0 {
		t.Fatalf("published task must retain read-only context availability: %v", readErr)
	}
	publishedWork, workErr := s.Work(ctx, task.RunID)
	if workErr != nil || len(publishedWork.Records[0].Operations["record_read"]) == 0 || len(publishedWork.Records[0].Operations["record_answer"]) != 0 {
		t.Fatal("published read-only operations", workErr)
	}
	t.Log("normal V3 synthetic Describe -> GroupDecision -> Reviewer -> five verified artifacts; reference reads in every phase; authority 0, Accepted false")
}
