package main

import (
	"bytes"
	"context"
	"errors"
	"runtime/trace"

	"io"
	"time"

	ai "lsp-trace/internal/applicationinventory"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/publication"
)

// The global controller seals complete membership; source custody has already
// been transferred by each range and is never reconstructed here.
func partitionController(ctx context.Context, o censusCLIOptions, s ai.DurableStore, run string, p is.FolderPartitionsV2, done []is.PartitionExecutionV2, out io.Writer, linkedPrep ...*ai.DurableTask) error {
	defer trace.StartRegion(ctx, "folder.complete-handoff").End()
	var e error
	o.durablePublicRoot = s.Directory
	o.durableStorePath, e = censusOwnedDirectory(s.Directory, "durable", false)
	if e != nil {
		return e
	}
	o.PublicationRoot, e = censusOwnedDirectory(s.Directory, "first-folder-"+run, true)
	if e != nil {
		return e
	}
	if !o.TimeoutExplicit {
		o.Timeout = 180 * time.Second
	}
	if o.durableDeadline.IsZero() {
		o.durableDeadline = time.Now().Add(min(180*time.Second, o.Timeout))
	}
	// The partition callback transfers custody into one durable head; it does not
	// execute the fixed-plan application protocol or reserve semantic calls.
	// Each subsequent task is admitted and permanently claimed by that head.
	b := applicationCoordinatorQuote(1, 0)
	bounds := [14]uint64{b.LogicalBytes, b.ReadHashBytes, b.WriteBytes, b.Records, b.ParserBytes, b.ProviderRequests, b.ProviderMessages, b.Work, b.ActiveNS, b.Calls, b.RequestBytes, b.ResponseBytes, b.WireBytes, b.OutputBytes}
	path, e := censusOwnedDirectory(o.PublicationRoot, "folder-controller", true)
	if e != nil {
		return e
	}
	root, e := publication.OpenRoot(path)
	if e != nil {
		return e
	}
	var response bytes.Buffer
	var issued ai.DurableTask
	e = p.WithController(ctx, root, done, bounds, func(producer is.DiscoveryProducer, proof is.DiscoveryCompletion, coverage []string) error {
		return startFolderInventoryWithCoverage(ctx, o, nil, nil, nil, &response, producer, proof, &issued, coverage)
	})
	if e = errors.Join(e, root.Close()); e != nil {
		return e
	}
	if e = s.LinkPartitionTask(ctx, run, issued); e != nil {
		return e
	}
	if issued.Phase == "PrepareInputs" && len(linkedPrep) == 1 && linkedPrep[0] != nil {
		*linkedPrep[0] = issued
		return nil
	}
	_, e = response.WriteTo(out)
	return e
}
