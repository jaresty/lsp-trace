package main

import (
	"bytes"
	"context"
	"io"
	ai "lsp-trace/internal/applicationinventory"
	is "lsp-trace/internal/inventorysuccessor"
	product "lsp-trace/internal/privatehostproductv3"
	"time"
)

func firstFolderStart(ctx context.Context, o censusCLIOptions, s ai.DurableStore, st ai.InventoryJobStatus, construct censusInventoryConstruction, out, diag io.Writer) (bool, int) {
	return firstFolderWithController(ctx, o, s, st, construct, out, diag, startCensusDurableInventoryObserved)
}

type firstFolderController func(context.Context, censusCLIOptions, product.InventoryNativeInputsV3, []product.InventoryTargetV3, []ai.Lead, io.Writer, is.DiscoveryProducer, is.DiscoveryCompletion, *ai.DurableTask) error

func firstFolderWithController(ctx context.Context, o censusCLIOptions, s ai.DurableStore, st ai.InventoryJobStatus, construct censusInventoryConstruction, out, diag io.Writer, start firstFolderController) (bool, int) {
	if st.Enumeration == nil || st.Enumeration.Counts.Selected == 0 || st.Enumeration.Counts.Selected > 16 || st.Enumeration.UnknownRemainder {
		return false, 0
	}
	p, e := s.FirstFolderPreview(ctx, st.RunID, st.Head)
	if e != nil {
		return false, 0
	}
	fail := func(stage censusFailureStage, e error) int { return writeCensusFailure(diag, stage, true, e) }
	end := time.Now().Add(min(o.RequestTimeout, 15*time.Second))
	c, e := construct(ai.InventoryNativeBatchV1{Workspace: o.Workspace, Members: p.Members(), FirstFolder: true}, end, nil)
	if e != nil {
		return true, fail(censusStageConfig, e)
	}
	permit, e := s.ReserveFirstFolder(ctx, st.RunID, st.Head, p, c)
	if e != nil {
		return true, fail(censusStageAcquisition, e)
	}
	child, cancel := context.WithDeadline(ctx, end)
	defer cancel()
	op, root, e := permit.Open(child, c)
	if e != nil {
		return true, fail(censusStageAcquisition, e)
	}
	// Keep successor bytes in the same storage quota. Public operations use
	// the existing --publication-root BASE => BASE/durable selection rule.
	o.durablePublicRoot = s.Directory
	o.durableStorePath, e = censusOwnedDirectory(s.Directory, "durable", false)
	if e != nil {
		root.Close()
		return true, fail(censusStageConfig, e)
	}
	o.PublicationRoot, e = censusOwnedDirectory(s.Directory, "first-folder-"+st.RunID, true)
	if e != nil {
		root.Close()
		return true, fail(censusStageConfig, e)
	}
	if !o.TimeoutExplicit {
		o.Timeout = 180 * time.Second
	}
	o.durableDeadline = time.Now().Add(min(o.Timeout, 180*time.Second))
	var task ai.DurableTask
	var response bytes.Buffer
	code := executeFirstFolder(child, o, p.Files(), op, root, c, &response, func(ctx context.Context, o censusCLIOptions, inputs product.InventoryNativeInputsV3, targets []product.InventoryTargetV3, leads []ai.Lead, out io.Writer, _ product.ApplicationGrant, _ string, expected is.DiscoveryProducer, proof is.DiscoveryCompletion) error {
		return start(ctx, o, inputs, targets, leads, out, expected, proof, &task)
	}, fail)
	if code != 0 {
		return true, code
	}
	if e = s.LinkFirstFolder(child, permit, op, task); e != nil {
		return true, fail(censusStageAssembly, e)
	}
	if _, e = response.WriteTo(out); e != nil {
		return true, fail(censusStageAssembly, e)
	}
	return true, 0
}
