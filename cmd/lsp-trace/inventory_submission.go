package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	inv "lsp-trace/inventory"
)

// The narrow interface permits failures immediately after the persistence boundary
// without adding production hooks or weakening the owner's admission checks.
type inventorySubmissionOwner interface {
	Submit(context.Context, inv.RunID, inv.TaskID, inv.Revision, inv.Answer) (inv.Receipt, error)
}

// Both respond and submit acknowledge only the durable submission. Reading any
// subsequent context is a separate, explicit operation.
type inventorySubmissionResult struct {
	Accepted  bool
	Receipt   inv.Receipt
	Directory string
}

func runInventorySubmission(ctx context.Context, owner inventorySubmissionOwner, directory string, run inv.RunID, task inv.TaskID, revision inv.Revision, answer inv.Answer, out, stderr io.Writer) int {
	receipt, err := owner.Submit(ctx, run, task, revision, answer)
	if err != nil {
		fmt.Fprintln(stderr, "inventory: submission failed:", err)
		return 1
	}
	result := inventorySubmissionResult{Accepted: true, Receipt: receipt, Directory: directory}
	// Exactly one output attempt. Cancellation cannot erase a successful Submit;
	// an output-device failure can still prevent delivery and must not trigger retry.
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	err = encoder.Encode(result)
	if err != nil {
		fmt.Fprintln(stderr, "inventory: submission accepted; receipt output failed (delivery not guaranteed):", err)
		return 1
	}
	if err := ctx.Err(); err != nil {
		fmt.Fprintln(stderr, "inventory: submission accepted; post-submission context failed:", err)
		return 1
	}
	return 0
}
