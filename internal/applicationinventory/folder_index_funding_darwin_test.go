package applicationinventory

import (
	"context"
	"encoding/json"
	"fmt"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/scopejob"
	"os"
	"path/filepath"
	"testing"
)

// One full v8 claim fits this explicit ceiling; one byte short must not create the job.
func TestIndexedEnumerationExplicitLifetime(t *testing.T) {
	ctx := context.Background()
	ec := *enumerationTestConfig(t, 9).Enumeration
	var e error
	ec.Selection, e = scopejob.FreezeSelection([]string{"go"}, nil)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(ec.Workspace, "go.mod"), []byte("module bounded\n"), 0600); e != nil {
		t.Fatal(e)
	}
	_, v, _ := is.InventoryRetainedBatchQuoteV1(1)
	for _, short := range []uint64{0, 1, 2} {
		t.Run(fmt.Sprint(short), func(t *testing.T) {
			twoBatch := short == 2
			if twoBatch {
				for i := 0; i < 70; i++ {
					if e := os.Mkdir(filepath.Join(ec.Workspace, fmt.Sprintf("d%04d", i)), 0700); e != nil {
						t.Fatal(e)
					}
				}
			}
			cfg := ec
			limit := uint64(62 << 20)
			var c OwnedInventoryConfig
			for range 4 {
				cfg.Budget.LogicalBytes = limit
				c, e = RetainedAcquisitionConfig(cfg, 64<<20, InventoryAcquisitionLimits{MaxOperations: 1, MaxQueriesPerOperation: 1, Vector: v})
				if e != nil {
					t.Fatal(e)
				}
				c, e = OrdinaryEnumerationFunding(c, true, false)
				if e != nil {
					t.Fatal(e)
				}
				c.AcquisitionLimits.FirstFolder = true
				c.AcquisitionLimits.PartitionCursorV2 = true
				c.AcquisitionLimits.DefaultUnit = is.InventoryFirstUnitV1
				c.EnumerationRequireGoRoot = true
				c, e = BindFolderEnumerationFunding(c, cfg.Budget)
				if e != nil {
					t.Fatal(e)
				}
				b, _ := json.Marshal(c)
				base, e := ownedCreationQuote(len(b))
				if e != nil {
					t.Fatal(e)
				}
				want := base + enumerationFixed + (scopejob.BatchBytes + scopejob.SegmentBytes) - short
				if twoBatch {
					want = 64 << 20
				}
				if want == limit {
					break
				}
				limit = want
			}
			s := ownedTestStore(t)
			created, e := s.Create(ctx, c)
			if short == 1 {
				if e == nil || created.RunID != "" {
					t.Fatal("created without fifth lane", created, e)
				}
				return
			}
			if e != nil {
				t.Fatal(e)
			}
			if !twoBatch && limit+short != created.Used+enumerationFixed+(scopejob.BatchBytes+scopejob.SegmentBytes) {
				t.Fatal("incorrect cap")
			}
			claims := 0
			st, e := s.enumerate(ctx, created.RunID, created.Head, func(event string) error {
				if event == "after-claim" {
					claims++
					h, _, e := s.head(created.RunID)
					if e != nil || h.Status != "CLAIMED" || h.Enumeration.Claims != claims || h.Enumeration.Batches != claims-1 || h.Enumeration.ReadbackReserved != uint64(claims)*scopejob.SegmentBytes || h.Used != created.Used+enumerationFixed+uint64(claims)*(scopejob.BatchBytes+scopejob.SegmentBytes) {
						t.Fatalf("readback was not prepaid in separate debit for batch %d: %v", claims, e)
					}
				}
				return nil
			})
			if e != nil {
				t.Fatal(e)
			}
			want := 1
			if claims != want || st.Used != created.Used+enumerationFixed+uint64(want)*(scopejob.BatchBytes+scopejob.SegmentBytes) || st.Packets != 2+2*uint64(want) {
				t.Fatal("wrong cumulative charge", claims, st.Used, st.Packets)
			}
			{
				if twoBatch {
					if st.Enumeration.Closed || st.folderIndex != nil || st.Enumeration.Reason != "BUDGET_EXHAUSTED" {
						t.Fatal("published unpaid prefix")
					}
					if _, _, e := s.IndexedFolderOwner(ctx, st); e == nil {
						t.Fatal("prefix owner")
					}
					t.Logf("explicit cap=%d used=%d claims=%d no second claim", limit, st.Used, claims)
					return
				}
				if !st.Enumeration.Closed || st.folderIndex == nil || st.Used != limit {
					t.Fatal("no exact fit")
				}
				status, e := s.JobStatus(ctx, st.RunID)
				if e != nil || status.Head != st.Head || status.folderIndex != nil {
					t.Fatal("status minted live index", e)
				}
				if _, _, e = s.IndexedFolderOwner(ctx, status); e == nil {
					t.Fatal("minted indexed replay from status")
				}
				if _, _, e = s.IndexedFolderOwner(ctx, st); e != nil {
					t.Fatal(e)
				}
				if _, _, e = s.IndexedFolderOwner(ctx, st); e == nil {
					t.Fatal("duplicate owner")
				}
			}
			t.Logf("limit=%d used=%d claims=%d closed=%v", limit, st.Used, claims, st.Enumeration.Closed)
		})
	}
}
