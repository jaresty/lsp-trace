package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	ai "lsp-trace/internal/applicationinventory"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/publication"
	"time"
)

func preparedTerminalAction(ctx context.Context, s ai.DurableStore, run, h string) string {
	return s.PreparedTerminalAction(ctx, run, h)
}
func writePreparedTerminal(out io.Writer, dir, run, h, action string) int {
	ops := map[string][]string{"status": censusOwnerArgv(dir, "status", run)}
	if action != "" {
		ops[action] = censusOwnerArgv(dir, action, run, h)
	}
	if json.NewEncoder(out).Encode(struct {
		RunID, Head, Status string
		Operations          map[string][]string
	}{run, h, "PREPARED_TERMINAL_BOUNDARY", ops}) != nil {
		return 1
	}
	return 0
}
func consumePreparedTerminal(ctx context.Context, s ai.DurableStore, run, head, action string, construct censusInventoryConstruction, out io.Writer, fail func(error) int) int {
	if action == "prepare-describe" {
		var response bytes.Buffer
		e := s.ConsumeDescribeHandoff(ctx, run, head, func(ctx context.Context, raw []byte, expiry time.Time, producer is.DiscoveryProducer, completion is.DiscoveryCompletion, coverage []string) (ai.DurableTask, error) {
			var o censusCLIOptions
			var task ai.DurableTask
			if json.Unmarshal(raw, &o) != nil {
				return task, ai.ErrDurableInventory
			}
			var e error
			o.durablePublicRoot = s.Directory
			o.durableStorePath, e = censusOwnedDirectory(s.Directory, "durable", false)
			if e != nil {
				return task, e
			}
			o.durableDeadline = expiry
			e = startFolderInventoryWithCoverage(ctx, o, nil, nil, nil, &response, producer, completion, &task, coverage)
			return task, e
		})
		if e != nil {
			return fail(e)
		}
		if _, e = response.WriteTo(out); e != nil {
			return fail(e)
		}
		return 0
	}
	if action == "verify-prepared" {
		h, next, e := s.VerifyPreparedWindow(ctx, run, head)
		if e != nil {
			return fail(e)
		}
		return writePreparedTerminal(out, s.Directory, run, h, next)
	}
	owner, e := s.ClaimTerminalPrepared(ctx, run, head)
	if e != nil {
		return fail(e)
	}
	raw, end := owner.Options()
	var o censusCLIOptions
	if json.Unmarshal(raw, &o) != nil {
		return fail(ai.ErrDurableInventory)
	}
	o.durableDeadline = end
	if provider, selection := owner.FrozenProvider(); provider != nil {
		construct = bindFolderProvider(construct, provider, selection)
	}
	mk, svc := folderRangeCallbacks(o, run, construct, end)
	if o.RangeDirectCleanup {
		mk = indexedCheckpointRange(mk)
	}
	receiptHead, _, e := owner.Execute(mk, svc)
	if e != nil {
		return fail(e)
	}
	work, e := censusOwnedDirectory(s.Directory, "first-folder-"+run, true)
	if e != nil {
		return fail(e)
	}
	path, e := censusOwnedDirectory(work, "folder-controller", true)
	if e != nil {
		return fail(e)
	}
	controller, e := publication.OpenRoot(path)
	if e != nil {
		return fail(e)
	}
	defer controller.Close()
	b := applicationCoordinatorQuote(1, 0)
	b.ActiveNS = 0
	bounds := [14]uint64{b.LogicalBytes, b.ReadHashBytes, b.WriteBytes, b.Records, b.ParserBytes, b.ProviderRequests, b.ProviderMessages, b.Work, b.ActiveNS, b.Calls, b.RequestBytes, b.ResponseBytes, b.WireBytes, b.OutputBytes}
	ready, e := owner.CommitDescribeHandoff(controller, receiptHead, bounds, true, nil)
	if e != nil {
		return fail(e)
	}
	return writePreparedTerminal(out, s.Directory, run, ready, "prepare-describe")
}
