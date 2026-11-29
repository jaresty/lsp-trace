//go:build darwin || linux

package applicationinventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/managedprocess"
	"lsp-trace/internal/runtimeprofile"
	"lsp-trace/internal/scopejob"
	"lsp-trace/sessionruntime"
	"net/url"
	"path/filepath"
	"testing"
	"time"
)

// Exact caller capacities are fixed BEFORE Create. No post-CAS config mutation,
// underfunding by backend+one, or manufactured commit proof is used here.
// This test exercises the same funding functions used by real reservations.
// Its later-history balances are arithmetic fixtures, NOT stored evidence or
// fabricated live results; the controlled two-acquisition test supplies that edge.
func TestRetainedLinuxLaterHistoryFundingBoundaries(t *testing.T) {
	ctx := context.Background()
	s, st, op, c := linuxPreparationFixture(t, nil)
	c, e := op.Prepare(ctx, c, nil, nil)
	if e != nil {
		t.Fatal(e)
	}
	if _, _, e = op.ReserveNative(ctx); e != nil {
		t.Fatal(e)
	}
	h, _, e := s.headContext(ctx, st.RunID)
	if e != nil {
		t.Fatal(e)
	}
	config, e := s.ownedConfig(h)
	if e != nil {
		t.Fatal(e)
	}
	// Local arithmetic quote ceiling only; never written to the owner/config.
	h.Limit = 1 << 40
	config.BudgetBytes = 1 << 40
	a := *h.Acquisition
	l := *h.Linux
	h.Acquisition = &a
	h.Linux = &l
	a.Retained = 1
	a.HistoryBytes = 4096
	a.HistoryObjects = 1
	// A second explicit preparation is additional spending, never a reset.
	l.Preparations++
	l.PreparationH += config.LinuxPolicy.PreparationH
	h.Used += config.LinuxPolicy.PreparationH
	h.Work = 32 * h.Used
	type fund func(durableInventoryHead, OwnedInventoryConfig) (InventoryOperationBudget, [14]uint64, error)
	check := func(name string, f fund) {
		t.Run(name, func(t *testing.T) {
			budget, need, e := f(h, config)
			if e != nil {
				t.Fatal(e)
			}
			_, _, linux, ok := is.InventoryLinuxTotalsV1(h.Linux)
			if !ok {
				t.Fatal("totals")
			}
			cap := *config.AcquisitionLimits
			for i, n := range need {
				cap.Vector[i] = h.Acquisition.Charged[i] + linux[i] + n
			}
			exact := config
			exact.AcquisitionLimits = &cap
			exact.BudgetBytes = h.Used + budget.Required
			head := h
			head.Limit = exact.BudgetBytes
			if _, _, e = f(head, exact); e != nil {
				t.Fatal("exact later aggregate", e)
			}
			for coordinate := -1; coordinate < 14; coordinate++ {
				if coordinate >= 0 && need[coordinate] == 0 {
					continue
				}
				shortened := exact
				lc := cap
				shortened.AcquisitionLimits = &lc
				hh := head
				currency := "H_LOGICAL_BYTES"
				if coordinate == -1 {
					hh.Limit--
					shortened.BudgetBytes--
				} else {
					lc.Vector[coordinate]--
					currency = nativeVectorName(coordinate)
				}
				_, _, e = f(hh, shortened)
				var short *InventoryBudgetShortfall
				if !errors.As(e, &short) || short.Budget.Shortfall != 1 || short.Budget.Currency != currency {
					t.Fatal("later deficit not exact", coordinate, e)
				}
			}
		})
	}
	native := func(h durableInventoryHead, c OwnedInventoryConfig) (InventoryOperationBudget, [14]uint64, error) {
		b, v, backend, e := retainedLinuxNativeFunding(h, c)
		for i, n := range backend {
			v[i] += n
		}
		return b, v, e
	}
	check("second-native-with-history", native)
	// Model the second terminal balance, preserving both preparations and both
	// backend charges, plus the previous retained-history read. No CAS is minted.
	budget, allocation, backend, e := retainedLinuxNativeFunding(h, config)
	if e != nil {
		t.Fatal(e)
	}
	history, hv, ok := is.InventoryRetainedHistoryQuoteV1(1, 4096, 1)
	if !ok {
		t.Fatal("history quote")
	}
	h.Used += budget.Required
	h.Work = 32 * h.Used
	l.NativeH += c.OrdinaryLinuxPolicy.H
	for i, n := range backend {
		l.NativeVector[i] += n
		a.Charged[i] += allocation[i]
		a.HistoryVector[i] += hv[i]
	}
	a.HistoryH += history
	a.Batches = 2
	a.Retained = 2
	a.HistoryBytes = 8192
	a.HistoryObjects = 2
	check("inspection-after-two-acquisitions", retainedInspectionFunding)
}

func TestRetainedLinuxExactCreationCapacity(t *testing.T) {
	for coordinate := -2; coordinate < 14; coordinate++ {
		t.Run(fmt.Sprint(coordinate), func(t *testing.T) {
			ctx := context.Background()
			s := ownedTestStore(t)
			base := enumerationTestConfig(t, 1)
			workspace := base.Scope
			path := filepath.Join(workspace, "0000.go")
			selected, e := runtimeprofile.Validate(runtimeprofile.Selector{TrustDomain: "public-acquisition", Workspace: workspace, Profile: "gopls", EnvironmentReference: "cli"})
			if e != nil {
				t.Fatal(e)
			}
			end := time.Now().Add(10 * time.Second)
			c := sessionruntime.PrivateDiscoveryConstruction{CaptureOwnedMethods: true, CaptureCallDirections: sessionruntime.PrivateCallsIncoming | sessionruntime.PrivateCallsOutgoing, Members: []sessionruntime.PrivateDiscoveryMember{{Path: path, URI: (&url.URL{Scheme: "file", Path: path}).String(), LanguageID: "go"}}, Limits: is.NewInventoryNativeProfileV1().Limits, Deadline: end, Start: sessionruntime.StartRequest{Profile: runtimeprofile.Resolve(selected), LanguageID: "go", Deadline: end, Process: managedprocess.Spec{Path: "/not-executed/provider", Dir: workspace, Env: []string{}}}, NewStarter: func() (sessionruntime.Starter, error) {
				t.Fatal("budget test called factory")
				return nil, errors.New("forbidden")
			}}
			q, ok := is.OrdinaryLinuxConstructionQuoteV1(c, 1, managedprocess.PrivateProviderStderrReadLimit)
			if !ok {
				t.Fatal("construction quote")
			}
			backend, ok := is.InventoryLinuxBackendVectorV1(q)
			if !ok {
				t.Fatal("backend quote")
			}
			batch, allocation, ok := is.InventoryRetainedBatchQuoteV1(16)
			if !ok {
				t.Fatal("batch quote")
			}
			policy := is.InventoryLinuxConfigV1{Version: managedprocess.OrdinaryLinuxPolicyV1, Backend: managedprocess.OrdinaryLinuxBackendV1, Target: managedprocess.OrdinaryLinuxQualifiedTargetV1, ExportAttempts: 1, PreparationH: 8 << 20}
			preparation, _ := is.InventoryLinuxPreparationVectorV1(policy.PreparationH)
			limits := InventoryAcquisitionLimits{MaxQueriesPerOperation: 16, MaxOperations: 1}
			for i := range allocation {
				limits.Vector[i] = preparation[i] + allocation[i] + backend[i]
			}
			if coordinate >= 0 {
				if limits.Vector[coordinate] == 0 {
					t.Skip("zero coordinate")
				}
				limits.Vector[coordinate]--
			}
			config, e := RetainedLinuxAcquisitionConfig(*base.Enumeration, 1<<40, limits, policy)
			if e != nil {
				t.Fatal(e)
			}
			// Configuration size contributes to creation's existing quote. Resolve its
			// decimal-length fixed point, including the H-minus-one case, before publication.
			stable := false
			for range 8 {
				raw, e := json.Marshal(config)
				if e != nil {
					t.Fatal(e)
				}
				creation, e := ownedCreationQuote(len(raw))
				if e != nil {
					t.Fatal(e)
				}
				total := creation + enumerationFixed + scopejob.BatchBytes + policy.PreparationH + batch + q.H
				if coordinate == -1 {
					total--
				}
				if total == config.BudgetBytes {
					stable = true
					break
				}
				config.BudgetBytes = total
			}
			if !stable {
				t.Fatal("configuration quote did not converge")
			}
			_, status := enumerationRun(t, s, config)
			if coordinate == -2 {
				preview, e := s.NativeDiscoveryBatchV1(ctx, status.RunID, status.Head)
				if e != nil || !preview.Retained || preview.Ordinal != 0 || len(preview.Members) != 1 || preview.Members[0] != c.Members[0] {
					t.Fatal("ordinary CLI Linux batch preview", e)
				}
				unchanged, e := s.JobStatus(ctx, status.RunID)
				if e != nil || unchanged.Head != status.Head {
					t.Fatal("preview changed authority", e)
				}
			}
			op, e := s.BeginLinuxPreparation(ctx, status.RunID, status.Head, end)
			if e != nil {
				t.Fatal("preparation should fit", e)
			}
			frozen, e := op.PrepareConstructed(ctx, func(account *managedprocess.OrdinaryLinuxPreparationV1) (sessionruntime.PrivateDiscoveryConstruction, []string, error) {
				if cap, ok := account.ReserveProfileReadV1(); !ok || cap == 0 {
					t.Fatal("committed profile preparation not funded")
				}
				return c, nil, nil
			}, func() []string { t.Fatal("explicit empty inherited"); return nil })
			if e != nil {
				t.Fatal(e)
			}
			if frozen.OrdinaryLinuxPolicy != q {
				t.Fatal("fixture quote differs from actual funded freeze")
			}
			before, e := s.JobStatus(ctx, status.RunID)
			if e != nil {
				t.Fatal(e)
			}
			permit, _, e := op.ReserveNative(ctx)
			if coordinate == -2 {
				if e != nil || permit == (is.InventoryNativePermitV1{}) {
					t.Fatal("exact aggregate refused", e)
				}
				after, e := s.JobStatus(ctx, status.RunID)
				if e != nil || after.Used != config.BudgetBytes {
					t.Fatal("exact H not consumed", after, e)
				}
				return
			}
			var short *InventoryBudgetShortfall
			if !errors.As(e, &short) || short.Budget.Shortfall != 1 {
				t.Fatal("not an actual one-unit deficit", coordinate, e)
			}
			currency := "H_LOGICAL_BYTES"
			if coordinate >= 0 {
				currency = nativeVectorName(coordinate)
			}
			if short.Budget.Currency != currency {
				t.Fatal("wrong deficit currency", short.Budget)
			}
			if before.NextOperationBudget == nil || before.NextOperationBudget.Currency != currency || before.NextOperationBudget.Shortfall != 1 {
				t.Fatal("status does not use reservation aggregate", before.NextOperationBudget)
			}
			after, e := s.JobStatus(ctx, status.RunID)
			if e != nil || after.Head != before.Head || after.Used != before.Used || after.Linux.Preparation.Stage != "PREPARED" || !after.Enumeration.DenominatorComplete {
				t.Fatal("shortfall changed inspection or accounting", after, e)
			}
		})
	}
}
