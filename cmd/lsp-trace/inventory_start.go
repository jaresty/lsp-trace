package main

import (
	"context"
	"fmt"
	"time"

	inv "lsp-trace/inventory"
)

// Shared CLI start/drain: cancellation does not release admission or artifacts
// while the existing asynchronous owner is still completing its callback.
func startInventoryOwner(ctx context.Context, o *inv.Owner, scope inv.Scope) (inv.RunID, error) {
	run, err := o.Start(ctx, scope)
	if err != nil {
		return run, err
	}
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		pollCtx := ctx
		if ctx.Err() != nil {
			pollCtx = context.WithoutCancel(ctx)
		}
		v, e := o.ReadContext(pollCtx, run, inv.Selection{})
		if e != nil {
			if ctx.Err() != nil {
				continue
			}
			_ = o.Cancel(run)
			return run, e
		}
		if v.Status != "acquiring" {
			if v.Status == "failed" || v.Status == "canceled" {
				return run, fmt.Errorf("%s", v.Failure)
			}
			return run, ctx.Err()
		}
		select {
		case <-ctx.Done():
			<-ticker.C
		case <-ticker.C:
		}
	}
}
