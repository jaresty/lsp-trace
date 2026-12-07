package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	ai "lsp-trace/internal/applicationinventory"
	is "lsp-trace/internal/inventorysuccessor"
	product "lsp-trace/internal/privatehostproductv3"
	"lsp-trace/internal/publication"
	"time"
)

// Keep original range capabilities and their selected roots live until the
// single review controller consumes the combined admitted leads. Never reuse
// an original from a different range to stand in for an unavailable transfer.
func partitionController(ctx context.Context, o censusCLIOptions, s ai.DurableStore, run string, p is.FolderPartitionsV2, done []is.PartitionExecutionV2, scoped bool, out io.Writer) error {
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
	o.durableDeadline = time.Now().Add(min(180*time.Second, o.Timeout))
	inputs := product.InventoryNativeInputsV3{}
	var targets []product.InventoryTargetV3
	var leads []ai.Lead
	missing := map[string]bool{}
	var collect func(int) error
	collect = func(i int) error {
		if i == len(done) {
			grant, e := product.InventoryLocalGrantV3(o.durableDeadline, uint64(len(leads)+2), applicationCoordinatorQuote(1, 16))
			if e != nil {
				return e
			}
			b := grant.Ceiling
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
				return startFolderInventoryWithCoverage(ctx, o, inputs, targets, leads, &response, producer, proof, &issued, coverage, missing)
			})
			if e = errors.Join(e, root.Close()); e != nil {
				return e
			}
			if e = s.LinkPartitionTask(ctx, run, issued); e != nil {
				return e
			}
			_, e = response.WriteTo(out)
			return e
		}
		part := done[i]
		op := part.Operation
		if owner := op.OwnedMethods(); owner.HasFolderMixed() {
			ids, _, ok := owner.FolderSelections()
			if !ok {
				return is.ErrDiscoveryProvenance
			}
			for _, id := range ids {
				leads = append(leads, ai.Lead{ID: is.PartitionLeadID(i, id), Provenance: fmt.Sprintf("selected by frozen range %d", i)})
			}
			return collect(i + 1)
		}
		if scoped { // A completed range with no selected symbols has no mixed batch. Do not ask native preparation to invent one.
			return collect(i + 1)
		}
		local := o
		local.PublicationRoot, e = censusOwnedDirectory(o.PublicationRoot, fmt.Sprintf("range-%06d", i), true)
		if e != nil {
			return e
		}
		var natives []is.PrivateRetainedNativeCallsV1
		for j := 0; j < op.OwnedMethods().NativeCallCount(); j++ {
			if !op.OwnedMethods().NativeCallsSourceClosedV2(ctx, j) {
				continue
			} // no local original for every returned endpoint
			path, e := censusOwnedDirectory(local.PublicationRoot, fmt.Sprintf("native-%03d", j), true)
			if e != nil {
				return e
			}
			root, e := publication.OpenRoot(path)
			if e != nil {
				return e
			}
			n, e := is.TransferLocalFolderNativeCallsV1(ctx, root, op, j)
			if e = errors.Join(e, root.Close()); e != nil {
				return fmt.Errorf("range %d native transfer %d: %w", i, j, e)
			}
			natives = append(natives, n)
		}
		if op.OwnedMethods().GroupingQueryCount() == 0 {
			return collect(i + 1)
		}
		return withCensusPartitionRetained(ctx, local, op, natives, func(index int, uri string) {
			id := digestCatalog(fmt.Sprintf("%s/unavailable/%d/%d", run, i, index))
			leads = append(leads, ai.Lead{ID: id, Provenance: fmt.Sprintf("range %d: observed query, source-closed native conversion unavailable", i)})
			missing[id] = true
		}, func(in product.InventoryNativeInputsV3, ts []product.InventoryTargetV3, ls []ai.Lead) error {
			for k, v := range in {
				if _, ok := inputs[k]; ok {
					return ai.ErrDurableInventory
				}
				inputs[k] = v
			}
			targets = append(targets, ts...)
			leads = append(leads, ls...)
			return collect(i + 1)
		})
	}
	return collect(0)
}
