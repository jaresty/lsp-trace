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

// V3-only capacity guard using the existing pure reservation scaffolding.
// Positive capacity coverage lives here; V2 creation-admission refusal is tested
// by TestRetainedOriginalsV2CreationAdmissionRefused.
func TestRetainedOriginalV3ExactCapacityPure(t *testing.T) {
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
			batch, allocation, ok := is.InventoryRetainedBatchQuoteForPolicyV3(16, &is.InventoryLinuxConfigV1{OriginalRetention: is.InventoryOriginalRetentionPolicyV3})
			if !ok {
				t.Fatal("batch quote")
			}
			policy := is.InventoryLinuxConfigV1{OriginalRetention: is.InventoryOriginalRetentionPolicyV3, Version: managedprocess.OrdinaryLinuxPolicyV1, Backend: managedprocess.OrdinaryLinuxBackendV1, Target: managedprocess.OrdinaryLinuxQualifiedTargetV1, ExportAttempts: 1, PreparationH: 8 << 20}
			preparation, _ := is.InventoryLinuxPreparationVectorV1(policy.PreparationH)
			limits := InventoryAcquisitionLimits{MaxQueriesPerOperation: 16, MaxOperations: 1}
			for i := range allocation {
				limits.Vector[i] = preparation[i] + allocation[i] + backend[i]
			}
			if coordinate >= 0 {
				if limits.Vector[coordinate] == 0 {
					t.Fatalf("capacity invariant: %s must be nonzero", nativeVectorName(coordinate))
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
