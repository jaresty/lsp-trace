package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	inv "lsp-trace/inventory"
	"os"
	"path/filepath"
)

// A durable claim is acknowledged even when its selected native packet cannot
// be presented. Retrying the same request recovers it; release is explicit.
type inventoryWorkResult struct {
	inv.Work
	Directory           string
	Run                 inv.RunID
	View                *inv.View `json:",omitempty"`
	PostAssignmentError string    `json:",omitempty"`
	BundleError         string    `json:",omitempty"`
}

func renderInventoryWork(ctx context.Context, owner interface {
	ReadContext(context.Context, inv.RunID, inv.Selection) (inv.View, error)
}, directory string, run inv.RunID, work inv.Work, out, stderr io.Writer) int {
	return renderInventoryWorkBundle(ctx, owner, directory, run, work, nil, "", "", nil, out, stderr)
}

func renderInventoryWorkBundle(ctx context.Context, owner interface {
	ReadContext(context.Context, inv.RunID, inv.Selection) (inv.View, error)
}, directory string, run inv.RunID, work inv.Work, bundle *inventoryOutput, worker, request string, target *inv.Task, out, stderr io.Writer) int {
	return renderInventoryWorkBundleSize(ctx, owner, directory, run, work, bundle, worker, request, target, 0, out, stderr)
}

// size is a prevalidated delivery preference, never an acquisition binding.
// Copy both pointer levels before changing the selection; callers retain their
// original default. Grouping and inactive/no-work dispositions remain untouched.
func renderInventoryWorkBundleSize(ctx context.Context, owner interface {
	ReadContext(context.Context, inv.RunID, inv.Selection) (inv.View, error)
}, directory string, run inv.RunID, work inv.Work, bundle *inventoryOutput, worker, request string, target *inv.Task, size int, out, stderr io.Writer) int {
	if size > 0 && work.Selection != nil && work.Selection.Packet != nil {
		selection := *work.Selection
		packet := *selection.Packet
		packet.Page.Size = size
		selection.Packet = &packet
		work.Selection = &selection
	}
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
	if bundle != nil {
		if err := writeInventoryClaim(ctx, bundle, worker, request, target, result); err != nil {
			result.BundleError = err.Error()
			fmt.Fprintln(stderr, "inventory: work disposition committed; bundle publication failed (retry the same worker/request/target with an unused output directory):", err)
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
	if result.BundleError != "" {
		return 1
	}
	if err := ctx.Err(); err != nil {
		fmt.Fprintln(stderr, "inventory: work disposition committed; delivery canceled:", err)
		return 1
	}
	return 0
}

// Replay bindings only: no environment, credentials, or new durable journal.
type inventoryClaimRequest struct {
	Schema    string
	Directory string
	Binary    string
	Worker    string
	Request   string
	Target    *inv.Task `json:",omitempty"`
}

func writeInventoryClaim(ctx context.Context, bundle *inventoryOutput, worker, request string, target *inv.Task, result inventoryWorkResult) error {
	write := func(name string, raw []byte) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(bundle.temporary, name), raw, 0600)
	}
	writeJSON := func(name string, value any) error {
		raw, err := json.MarshalIndent(value, "", "  ")
		if err != nil {
			return err
		}
		return write(name, append(raw, '\n'))
	}
	binary, err := os.Executable()
	if err != nil {
		return err
	}
	if err := writeJSON("request.json", inventoryClaimRequest{"lsp-trace.inventory-claim-request.v1", result.Directory, binary, worker, request, target}); err != nil {
		return err
	}
	if err := writeJSON("claim.json", result); err != nil {
		return err
	}
	switch {
	case result.Selection != nil && result.Selection.Packet != nil && result.View != nil && result.View.Packet != nil:
		if err := writeInventoryAssignment(ctx, result.Directory, bundle.temporary, bundle.output, *result.Selection, *result.View); err != nil {
			return err
		}
		if result.Assignment != nil {
			f, err := os.OpenFile(filepath.Join(bundle.temporary, "brief.md"), os.O_APPEND|os.O_WRONLY, 0600)
			if err != nil {
				return err
			}
			_, writeErr := fmt.Fprintf(f, "\n## Claim binding\n\nWorker (Actor): %s\nAssignment.ID: %s\n\nclaim.json is the full native work response; use its exact bindings with respond. Save the exact answer before submitting, then retain the Accepted/Receipt/Directory acknowledgement. request.json records replay bindings only, not a journal or proof of reading.\n", result.Assignment.Worker, result.Assignment.ID)
			closeErr := f.Close()
			if writeErr != nil {
				return writeErr
			}
			if closeErr != nil {
				return closeErr
			}
		}
	case result.Selection != nil && result.Selection.Grouping && result.View != nil:
		if err := writeJSON("grouping.json", result.View); err != nil {
			return err
		}
		if err := write("brief.md", []byte("# Inventory grouping claim\n\nclaim.json is the authoritative native response. Read grouping.json for the unchanged returned View.Grouping, including readable description Content, current Proposal, exact candidate bindings, qualifications and history. Grouping is unpaginated: consume the complete current input and exact candidate for review, or stop with the precise limit. Do not treat historical membership as current or prior judgments as evidence.\n\nFor group-propose, save proposal JSON with Groups (id, label, reason, members), RejectionConditions, and Uncertainty. Members are exact reviewed Candidate IDs; unassigned candidates are allowed, with no desired group count. For group-review, save Decision JSON (Candidate, Approve, Reason), never force approval. Use existing native selections for further context and submit the native Answer with the claimed Worker as Actor and Assignment.ID; Grouping contains base64 of exact proposal bytes, Review contains the Decision object. Save the answer before submitting and retain the receipt.\n\nclaim.json remains authoritative. No packet or candidate files are invented. Delivered is not read or sufficient; worker labels alone do not establish independence.\n")); err != nil {
			return err
		}
	default:
		brief := fmt.Sprintf("# Inventory work disposition\n\nDisposition: %s\n\nclaim.json is authoritative. No packet was delivered (including inactive replay or failed presentation); no packet files are invented. Inspect PostAssignmentError if present. Retry the same worker/request/target to recover this disposition, not a new claim. A later poll requires a new request.\n", result.Disposition)
		if err := write("brief.md", []byte(brief)); err != nil {
			return err
		}
	}
	return bundle.publish(ctx)
}
