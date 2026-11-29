//go:build darwin || linux

package main

import (
	"context"
	ai "lsp-trace/internal/applicationinventory"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/managedprocess"
	"lsp-trace/sessionruntime"
	"time"
)

// Finite policy declarations, not extra caller funding. Existing total H and
// vector capacities never grow; inadequate capacity pauses in the same owner.
func censusOrdinaryLinuxPolicyV1() is.InventoryLinuxConfigV1 {
	return is.InventoryLinuxConfigV1{Version: managedprocess.OrdinaryLinuxPolicyV1, Backend: managedprocess.OrdinaryLinuxBackendV1, Target: managedprocess.OrdinaryLinuxQualifiedTargetV1, PreparationH: 8 << 20, ExportAttempts: 4}
}
func censusOrdinaryLinuxStarterV1() (sessionruntime.Starter, error) {
	m, e := managedprocess.NewOrdinaryLinuxSupervisorV1(managedprocess.Options{StderrLimit: managedprocess.PrivateProviderStderrReadLimit, GracePeriod: 100 * time.Millisecond})
	if e != nil {
		return nil, e
	}
	return sessionruntime.ManagedStarter{Manager: m}, nil
}
func censusAcquireOrdinaryLinuxV1(ctx context.Context, s ai.DurableStore, run, expected string, batch ai.InventoryNativeBatchV1, end time.Time, construct censusInventoryConstruction) error {
	if !managedprocess.OrdinaryLinuxSupportedV1() {
		return ai.ErrDurableInventory
	}
	// Commit explicit preparation before construction, profile additions or ambient.
	op, e := s.BeginLinuxPreparation(ctx, run, expected, end)
	if e != nil {
		return e
	}
	c, e := op.PrepareConstructed(ctx, func(account *managedprocess.OrdinaryLinuxPreparationV1) (sessionruntime.PrivateDiscoveryConstruction, []string, error) {
		c, e := construct(batch, end, account)
		return c, nil, e
	}, nil)
	if e != nil {
		return e
	}
	permit, c, e := op.ReserveNative(ctx)
	if e != nil {
		return e
	}
	discovery, e := is.OpenInventoryFundedDiscoveryV1(ctx, permit, c)
	if e != nil {
		return e
	}
	result, e := is.AcquireRetainedInventoryBatchV1(ctx, discovery, c)
	if e != nil {
		return e
	}
	st, e := s.JobStatus(ctx, run)
	if e != nil {
		return e
	}
	_, e = s.CompleteRetainedAcquisition(ctx, run, st.Head, result)
	return e
}
