package applicationinventory

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/scopejob"
)

// 3 regular files + root entry/EOF + 1,982 directory entries/EOFs.
// The last step is needed even if all selected files have already appeared.
func TestFolderEnumerationWindowCustody(t *testing.T) {
	ctx := context.Background()
	ec := *enumerationTestConfig(t, 2).Enumeration
	var e error
	ec.Selection, e = scopejob.FreezeSelection([]string{"go"}, nil)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(ec.Workspace, "go.mod"), []byte("module example\n"), 0600); e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 1982; i++ {
		if e = os.Mkdir(filepath.Join(ec.Workspace, fmt.Sprintf("d%04d", i)), 0700); e != nil {
			t.Fatal(e)
		}
	}
	_, v, _ := is.InventoryRetainedBatchQuoteV1(1)
	for _, arm := range []string{"packet-short", "spent-claim", "exact"} {
		t.Run(arm, func(t *testing.T) {
			s := ownedTestStore(t)
			c, e := RetainedAcquisitionConfig(ec, 64<<20, InventoryAcquisitionLimits{MaxOperations: 1, MaxQueriesPerOperation: 1, Vector: v})
			if e != nil {
				t.Fatal(e)
			}
			c, e = OrdinaryEnumerationFunding(c, false, false)
			if e != nil {
				t.Fatal(e)
			}
			c.EnumerationRequireGoRoot = true
			c.AcquisitionLimits.DefaultUnit = is.InventoryFirstUnitV1
			c.AcquisitionLimits.FirstFolder = true
			c.AcquisitionLimits.PartitionCursorV2 = true
			budget := ec.Budget
			budget.Packets = 66
			if arm == "packet-short" {
				budget.Packets--
			}
			c, e = BindFolderEnumerationFunding(c, budget)
			if e != nil {
				t.Fatal(e)
			}
			created, e := s.Create(ctx, c)
			if e != nil {
				t.Fatal(e)
			}
			issued := 0
			st, e := s.enumerate(ctx, created.RunID, created.Head, func(stage string) error {
				if stage == "after-claim" {
					issued++
					if arm == "spent-claim" && issued == 32 {
						return errors.New("after permanent claim 32")
					}
				}
				return nil
			})
			h, _, he := s.head(created.RunID)
			if he != nil {
				t.Fatal(he)
			}
			en := h.Enumeration
			wantClaims, wantBatches := 32, 32
			if arm == "packet-short" {
				wantClaims = 31
				wantBatches = 31
			}
			if arm == "spent-claim" {
				wantBatches = 31
			}
			if issued != wantClaims || en.Claims != wantClaims || en.Batches != wantBatches || h.Packets != uint64(2+2*wantClaims) || h.Used != created.Used+enumerationFixed+uint64(wantClaims)*(scopejob.BatchBytes+scopejob.SegmentBytes) || h.Work != 32*h.Used {
				t.Fatal("claim/segment ledger mismatch", en, h.Packets, h.Used)
			}
			if _, again := s.Enumerate(ctx, created.RunID, created.Head); again == nil {
				t.Fatal("replayed pristine owner")
			}
			switch arm {
			case "packet-short":
				if st.folderIndex != nil {
					t.Fatal("unfunded prefix escaped")
				}
				if e != nil || st.Enumeration.Closed || !st.Enumeration.UnknownRemainder || st.Enumeration.Reason != "BUDGET_EXHAUSTED" || st.Enumeration.DenominatorComplete {
					t.Fatal("closed unpaid prefix", st, e)
				}
			case "spent-claim":
				if st.folderIndex != nil {
					t.Fatal("spent prefix escaped")
				}
				if e == nil || st.Status != "PARTIAL_UNCERTAIN" || en.Closed {
					t.Fatal("lost spent claim", st, e)
				}
			case "exact":
				if e != nil || !st.Enumeration.DenominatorComplete || st.Enumeration.Counts.Selected != 2 {
					t.Fatal(st, e)
				}
				if e = os.Remove(filepath.Join(ec.Workspace, "0000.go")); e != nil {
					t.Fatal(e)
				}
				if e = os.WriteFile(filepath.Join(ec.Workspace, "later.go"), nil, 0600); e != nil {
					t.Fatal(e)
				}
				p, e := s.FirstFolderPreview(ctx, created.RunID, st.Head)
				if e != nil {
					t.Fatal(e)
				}
				names := map[string]bool{}
				for _, m := range p.Members() {
					names[filepath.Base(m.Path)] = true
				}
				if !names["0000.go"] || names["later.go"] {
					t.Fatal("preview rescanned workspace", names)
				}
				path := filepath.Join(s.Directory, enumerationName(created.RunID, 30))
				if e = os.WriteFile(path, []byte("{}"), 0600); e != nil {
					t.Fatal(e)
				}
				if _, e = s.FirstFolderPreview(ctx, created.RunID, st.Head); e == nil {
					t.Fatal("corrupt predecessor accepted")
				}
			}
			t.Logf("claims=%d segments=%d packets=%d used=%d closed=%v", en.Claims, en.Batches, h.Packets, h.Used, en.Closed)
		})
	}
}
