//go:build darwin || linux

package applicationinventory

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"

	"lsp-trace/internal/scopejob"
)

func TestOrdinaryEnumerationActivationControls(t *testing.T) {
	for _, tc := range []struct {
		name               string
		cap, legacy, spent bool
		packets            uint64
		claims             int
	}{{"legacy-selection", false, true, false, 64, 2}, {"explicit-scope", true, false, false, 64, 2}, {"packet-exhaustion", false, false, false, 6, 2}, {"spent-third", false, false, true, 64, 3}, {"uncapped", false, false, false, 64, 3}, {"stored-v3", false, false, false, 64, 2}, {"tiny-acquisition", false, false, false, 64, 3}} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			s := ownedTestStore(t)
			base := enumerationTestConfig(t, 300)
			p, err := scopejob.FreezeSelection([]string{"go"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			base.Enumeration.Selection = p
			base.Enumeration.Budget.Packets = tc.packets
			l := InventoryAcquisitionLimits{MaxQueriesPerOperation: 16, MaxOperations: 1}
			for i := range l.Vector {
				l.Vector[i] = 1 << 40
			}
			allowance := uint64(1 << 30)
			switch tc.name {
			case "stored-v3":
				allowance = 64 << 20
			case "tiny-acquisition":
				allowance = 1
			}
			c, err := RetainedAcquisitionConfig(*base.Enumeration, allowance, l)
			if err != nil {
				t.Fatal(err)
			}
			if !tc.legacy {
				c, err = OrdinaryEnumerationFunding(c, tc.cap, true)
				if err != nil {
					t.Fatal(err)
				}
			}
			if tc.name == "stored-v3" {
				c.ResourcePolicy = operationFundingPolicy
			}
			j, err := s.Create(ctx, c)
			if err != nil {
				t.Fatal(err)
			}
			count := 0
			st, err := s.enumerate(ctx, j.RunID, j.Head, func(stage string) error {
				if stage == "after-claim" {
					count++
					if tc.spent && count == 3 {
						return errors.New("interrupted")
					}
				}
				return nil
			})
			if (err != nil) != tc.spent {
				t.Fatal(st, err)
			}
			h, _, err := s.headContext(ctx, j.RunID)
			if err != nil {
				t.Fatal(err)
			}
			if h.Enumeration.Claims != tc.claims || h.Used != j.Used+enumerationFixed+uint64(tc.claims)*scopejob.BatchBytes || h.Work != 32*h.Used || h.Packets != j.Packets+1+2*uint64(tc.claims) {
				t.Fatalf("ledger: %+v", h)
			}
			cfg, err := s.enumerationConfig(ctx, h)
			if err != nil || (cfg.EnumerationLifetime != nil) != tc.cap || cfg.AcquisitionBytesExplicit != !tc.legacy || cfg.BudgetBytes != allowance {
				t.Fatal("intent", cfg, err)
			}
			reopened, err := s.JobStatus(ctx, j.RunID)
			if err != nil {
				t.Fatal(err)
			}
			if tc.name != "uncapped" && tc.name != "tiny-acquisition" {
				if reopened.Enumeration.Closed || !reopened.Enumeration.UnknownRemainder {
					t.Fatal("partial claimed closure")
				}
				if _, err = s.NativeDiscoveryBatchV1(ctx, j.RunID, reopened.Head); err == nil {
					t.Fatal("partial/spent admitted")
				}
				if _, err = s.Enumerate(ctx, j.RunID, reopened.Head); err == nil {
					t.Fatal("spent replay")
				}
				after, err := s.JobStatus(ctx, j.RunID)
				if err != nil || after.Head != reopened.Head {
					t.Fatal("refusal changed head", err)
				}
				return
			}
			if tc.name == "tiny-acquisition" && (h.acquisitionUsed() != 0 || reopened.NextOperationBudget == nil || reopened.NextOperationBudget.Remaining != 1 || reopened.NextOperationBudget.Shortfall == 0) {
				t.Fatal("enumeration consumed acquisition grant", reopened.NextOperationBudget)
			}
			if !reopened.Enumeration.Closed {
				t.Fatal(reopened)
			}
			if err = os.WriteFile(filepath.Join(s.Directory, enumerationName(j.RunID, 3)), []byte("{}"), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err = s.JobStatus(ctx, j.RunID); err == nil {
				t.Fatal("surplus segment accepted")
			}
		})
	}
}
func TestOrdinaryEnumerationDerivedWorkBoundary(t *testing.T) {
	const max = uint64(math.MaxUint64 / 32)
	used := max - scopejob.BatchBytes
	got, ok := enumerationCharge(operationFundingPolicy, 2, used, nil)
	if !ok || got != max {
		t.Fatal(got, ok)
	}
	if _, ok = enumerationCharge(operationFundingPolicy, 2, used+1, nil); ok {
		t.Fatal("wrapping Used*32 funded")
	}
}
