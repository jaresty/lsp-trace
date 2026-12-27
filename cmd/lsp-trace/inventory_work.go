package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	inv "lsp-trace/inventory"
)

// A durable claim is acknowledged even when its selected native packet cannot
// be presented. Retrying the same request recovers it; release is explicit.
type inventoryWorkResult struct {
	inv.Work
	Directory           string
	Run                 inv.RunID
	View                *inv.View `json:",omitempty"`
	PostAssignmentError string    `json:",omitempty"`
}

func renderInventoryWork(ctx context.Context, owner interface {
	ReadContext(context.Context, inv.RunID, inv.Selection) (inv.View, error)
}, directory string, run inv.RunID, work inv.Work, out, stderr io.Writer) int {
	result := inventoryWorkResult{Work: work, Directory: directory, Run: run}
	var presentationErr error
	if work.Selection != nil {
		var view inv.View
		view, presentationErr = owner.ReadContext(ctx, run, *work.Selection)
		if presentationErr == nil {
			presentationErr = ctx.Err()
		}
		if presentationErr == nil {
			result.View = &view
		} else {
			result.PostAssignmentError = presentationErr.Error()
		}
	}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(result); err != nil {
		fmt.Fprintln(stderr, "inventory: work disposition committed; output failed:", err)
		return 1
	}
	if presentationErr != nil {
		fmt.Fprintln(stderr, "inventory: assignment committed; presentation failed:", presentationErr)
		return 1
	}
	return 0
}
