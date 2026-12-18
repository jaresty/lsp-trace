//go:build darwin || linux

package applicationinventory

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	census "lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/publication"
)

type retainedV3Reader interface {
	RecordRead(context.Context, string, RecordBinding, string, int, int) (RecordReferencePage, error)
}

type retainedV3Starter interface {
	StartRetainedWorkspaceReferenceCandidateV3(context.Context, census.MixedSeal, census.RetainedWorkspaceGrouping, RetainedWorkspacePreparationConfig) (RetainedWorkspaceStart, error)
}

func TestRetainedReferenceV3NormalOwner(t *testing.T) {
	var candidate any = DurableStore{}
	if _, ok := candidate.(retainedV3Starter); !ok {
		t.Fatal("explicit V3 fresh-start entry is required")
	}
	base := os.Getenv("LSP_TRACE_RETAINED_REFERENCE_CASE")
	if base == "" {
		t.Skip("offline retained case not supplied")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
	defer cancel()
	raw, err := os.ReadFile(filepath.Join(base, "record-cli-three-observed.6ny_as15/mixed-collection.json"))
	if err != nil {
		t.Fatal(err)
	}
	seal, err := census.OpenMixedSeal(ctx, raw, "sha256:c2fe8b0131bc38a3c916410ed68b3361c01d553d00dd70bc3d131c76f835eb25")
	if err != nil {
		t.Fatal(err)
	}
	raw, err = os.ReadFile(filepath.Join(base, "offline-complete-pins.aFYK97/candidate-grouping-v2.json"))
	if err != nil {
		t.Fatal(err)
	}
	group, err := census.OpenRetainedWorkspaceGrouping(ctx, seal, raw, "sha256:923895118cf873347240a0e81510747ed23fba5366b714ef5ed66bde9b2ebb0c")
	if err != nil {
		t.Fatal(err)
	}
	var collection census.MixedCollection
	if json.Unmarshal(seal.Bytes(), &collection) != nil || collection.Version != census.MixedCollectionVersionV4 {
		t.Fatal("acquisition V4 identity")
	}
	sources := map[string]bool{}
	for _, source := range collection.AllSources() {
		sources[source.Supply.URI] = true
	}
	groupDocument := group.Document()
	if len(sources) != 150 || groupDocument.Version != census.RetainedWorkspaceGroupingVersionV2 || len(groupDocument.Input.Nodes) != 348 || len(groupDocument.Input.Roots) != 8 || len(groupDocument.Input.Occurrences.Occurrences) != 1496 {
		t.Fatal("retained source/grouping cardinalities changed")
	}
	var config RetainedWorkspacePreparationConfig
	raw, err = os.ReadFile(filepath.Join(base, "offline-complete-pins.aFYK97/fixture-config.json"))
	if err != nil || json.Unmarshal(raw, &config) != nil {
		t.Fatal("fixture config")
	}
	dir := t.TempDir()
	if out := os.Getenv("LSP_TRACE_V3_HANDOFF"); out != "" {
		dir = filepath.Join(out, "fresh-store")
		if err = os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	root, err := publication.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	s := DurableStore{Root: root, Directory: dir}
	start, err := any(s).(retainedV3Starter).StartRetainedWorkspaceReferenceCandidateV3(ctx, seal, group, config)
	if err != nil {
		t.Fatal(err)
	}
	if start.Task.Phase != "Describe" || start.Task.Status != "PENDING" {
		t.Fatalf("pending Describe required: %+v", start.Task)
	}
	work, err := s.Work(ctx, start.Task.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if len(work.Records) != 8 {
		t.Fatalf("eight roots required: %d", len(work.Records))
	}
	for _, r := range work.Records {
		if r.Status != "PENDING" {
			t.Fatalf("root %s: %s", r.LeadID, r.Status)
		}
		if _, err := s.RecordPacket(ctx, r.Binding); err != nil {
			t.Errorf("V3 RecordPacket must be available: %v", err)
		}
		if len(r.Operations["record_read"]) == 0 {
			t.Error("Work must advertise record_read")
		}
	}
	reader, ok := any(s).(retainedV3Reader)
	if !ok {
		t.Fatal("task-bound bounded RecordRead is required")
	}
	page, err := reader.RecordRead(ctx, start.Task.TaskID, work.Records[0].Binding, "shared-context", 0, 32768)
	if err != nil || len(page.Data) != 32768 || page.Next != 32768 || page.Binding != work.Records[0].Binding {
		t.Fatalf("bounded reference page: %+v %v", page, err)
	}
	if out := os.Getenv("LSP_TRACE_V3_HANDOFF"); out != "" {
		for name, value := range map[string]any{"start.json": start, "work.json": work} {
			raw, err = json.MarshalIndent(value, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(out, name), raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}
