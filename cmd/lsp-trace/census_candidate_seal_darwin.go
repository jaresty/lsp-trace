package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	ai "lsp-trace/internal/applicationinventory"
	is "lsp-trace/internal/inventorysuccessor"
	pa "lsp-trace/internal/partitionaccounting"
)

func sealCandidateRange(ctx context.Context, s ai.DurableStore, run, expected string, out io.Writer, fail func(error) int) (bool, int) {
	ok, opts, expiry, proof, e := s.ClaimCandidateSeal(ctx, run, expected)
	if !ok {
		return false, 0
	}
	if e != nil {
		return true, fail(e)
	}
	ctx, cancel := context.WithDeadline(ctx, expiry)
	defer cancel()
	var o censusCLIOptions
	if json.Unmarshal(opts, &o) != nil {
		return true, fail(ai.ErrDurableInventory)
	}
	o.durableDeadline = expiry
	o.durablePublicRoot = s.Directory
	o.durableStorePath, e = censusOwnedDirectory(s.Directory, "durable", false)
	if e != nil {
		return true, fail(e)
	}
	r, e := s.Root.OpenPrivateChild("durable", false)
	if e != nil {
		return true, fail(e)
	}
	defer r.Close()
	w, e := s.Root.OpenPrivateChild("first-folder-"+run, false)
	if e != nil {
		return true, fail(e)
	}
	defer w.Close()
	ctrl, e := w.OpenPrivateChild("folder-controller", false)
	if e != nil {
		return true, fail(e)
	}
	defer ctrl.Close()
	var task ai.DurableTask
	var buf bytes.Buffer
	e = is.ConsumeCandidateSeal(ctx, proof, ctrl, func(ctx context.Context, c is.RangeCapture, plan string, rows []pa.Candidate) (int64, error) {
		return ai.CandidateOriginals(ctx, r, run, plan, c, rows)
	}, func(prod is.DiscoveryProducer, completion is.DiscoveryCompletion, coverage []string) error {
		return startFolderInventoryWithCoverage(ctx, o, nil, nil, nil, &buf, prod, completion, &task, coverage)
	})
	if e != nil {
		return true, fail(e)
	}
	if e = s.LinkPartitionTask(ctx, run, task); e != nil {
		return true, fail(e)
	}
	_, e = buf.WriteTo(out)
	if e != nil {
		return true, fail(e)
	}
	return true, 0
}
