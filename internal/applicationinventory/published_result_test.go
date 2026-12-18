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

	"lsp-trace/internal/publication"
)

// The committed manifest, not an earlier estimate, determines which bytes a
// reader must verify. Each arm starts at its own unspent published head.
func TestPublishedResultExceedsForecast(t *testing.T) {
	for _, altered := range []bool{false, true} {
		t.Run(map[bool]string{false: "intact", true: "same-size-corruption"}[altered], func(t *testing.T) {
			ctx := context.Background()
			s := ownedTestStoreForScale(t)
			h := scaleDescribeHead(t, 1)
			h.Phase = "Published"
			h.InputPrefix = "inventory-catalog-"
			h.Sequence = 4
			h.CompletionCursor = 3
			h.Completion.StagedDescribe = false
			h.Completion.Inputs = []int{2000}
			h.Completion.Payloads = []uint64{6000}
			h.Completion.Adapters = []int{4096}
			h.Completion.Stages = []uint64{1, 1, 1, 1}
			h.Used, h.Work, h.Packets = 3, 96, 3
			dir := filepath.Join(s.Directory, "inventory-output-"+h.RunID)
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			report, err := json.Marshal(Report{Published: true, Completeness: "UNKNOWN"})
			if err != nil {
				t.Fatal(err)
			}
			manifest := PublicationManifestV3{Completeness: "UNKNOWN", Status: "PROVISIONAL"}
			inv := filepath.Join(dir, "inventory.json")
			for _, f := range []struct {
				name string
				data []byte
			}{{"catalog-base.json", []byte(`{"revision":"base"}`)}, {"catalog-proposed.json", []byte(`{"revision":"proposal"}`)}, {"catalog-corrected.json", []byte(`{"revision":"review"}`)}, {"report.json", report}, {"inventory.json", []byte(`{"items":[]}`)}} {
				if err = os.WriteFile(filepath.Join(dir, f.name), f.data, 0600); err != nil {
					t.Fatal(err)
				}
				id := fmt.Sprintf("%x", sha256.Sum256(f.data))
				ref := publication.StoredObject{ID: id, Bytes: len(f.data)}
				if f.name == "report.json" {
					h.Report = ref
				}
				if f.name == "catalog-corrected.json" {
					h.Input = ref
				}
				manifest.Artifacts = append(manifest.Artifacts, PublishedArtifactV3{Name: f.name, SHA256: "sha256:" + id, Bytes: len(f.data)})
				h.OutputBytes += uint64(len(f.data))
			}
			raw, err := json.Marshal(manifest)
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(dir, "manifest.json"), raw, 0600); err != nil {
				t.Fatal(err)
			}
			h.Manifest = publication.StoredObject{ID: fmt.Sprintf("%x", sha256.Sum256(raw)), Bytes: len(raw)}
			h.Acceptance = "inventory-accepted-" + h.RunID + "-" + h.TaskID
			invalid := h
			invalid.Completion.Adapters = nil
			if _, err = s.change(ctx, nil, invalid); err == nil {
				t.Fatal("malformed published plan sealed")
			}
			if _, err = s.change(ctx, nil, h); err != nil {
				t.Fatal(err)
			}
			if err = publication.PublishTimedCompletion(ctx, s.Root, h.Acceptance, inventoryAcceptance(h), time.Unix(0, h.AcceptanceDeadline)); err != nil {
				t.Fatal(err)
			}
			if altered {
				if err = os.WriteFile(inv, []byte(`{"items":{}}`), 0600); err != nil {
					t.Fatal(err)
				}
			}
			got, err := s.Result(ctx, h.RunID, h.TaskID)
			if altered {
				if err == nil || got.InventoryPath != "" {
					t.Fatal("altered inventory advertised")
				}
				return
			}
			if err != nil || got.InventoryPath != inv {
				t.Fatalf("result path %q, err %v", got.InventoryPath, err)
			}
		})
	}
}
