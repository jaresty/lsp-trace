package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	inv "lsp-trace/inventory"
)

// Keep all native selectors and their validation; --out is a presentation option.
func parseInventoryAssignmentOutput(args []string) (inv.RunID, inv.Selection, string, error) {
	if len(args) < 7 {
		return "", inv.Selection{}, "", inv.ErrInvalid
	}
	native := append([]string(nil), args[:7]...)
	output := ""
	for rest := args[7:]; len(rest) > 0; {
		n := 2
		if rest[0] == "--section" {
			n = 3
		}
		if len(rest) < n {
			return "", inv.Selection{}, "", inv.ErrInvalid
		}
		if rest[0] == "--out" {
			if output != "" || !inventoryArgument(rest[1]) {
				return "", inv.Selection{}, "", inv.ErrInvalid
			}
			output = rest[1]
		} else {
			native = append(native, rest[:n]...)
		}
		rest = rest[n:]
	}
	run, selection, err := parseInventoryAssignment(native)
	return run, selection, output, err
}

// This is a file map for one native view, not another evidence codec. packet.json
// remains authoritative; no member body or continuation is resolved here.
type inventoryHandoffPart struct {
	Path                                   string
	Section, MemberID, ContentPath, Status string
	Offset, Total                          int
	SHA256                                 string // native whole-section digest, not a fragment digest
}

func exportInventoryAssignment(ctx context.Context, directory, output string, selection inv.Selection, view inv.View) error {
	if ctx == nil || selection.Packet == nil || view.Packet == nil || view.Page == nil {
		return inv.ErrInvalid
	}
	bundle, err := prepareInventoryOutput(ctx, output)
	if err != nil {
		return err
	}
	defer bundle.cleanup()
	if err := writeInventoryAssignment(ctx, directory, bundle.temporary, bundle.output, selection, view); err != nil {
		return err
	}
	return bundle.publish(ctx)
}

// Preparation is intentionally separate: claim callers do this before Acquire.
// No filesystem output is an inventory ledger or rollback mechanism.
type inventoryOutput struct{ temporary, output string }

func prepareInventoryOutput(ctx context.Context, output string) (*inventoryOutput, error) {
	if ctx == nil {
		return nil, inv.ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	output = filepath.Clean(output)
	if _, err := os.Lstat(output); err == nil {
		return nil, fmt.Errorf("inventory output already exists: %w", os.ErrExist)
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	temporary, err := os.MkdirTemp(filepath.Dir(output), ".inventory-handoff-")
	if err != nil {
		return nil, err
	}
	return &inventoryOutput{temporary: temporary, output: output}, nil
}

func (b *inventoryOutput) cleanup() { _ = os.RemoveAll(b.temporary) }

func writeInventoryAssignment(ctx context.Context, directory, temporary, output string, selection inv.Selection, view inv.View) error {
	if selection.Packet == nil || view.Packet == nil || view.Page == nil {
		return inv.ErrInvalid
	}
	// Assignment flags cannot represent non-nil empty arrays. Never publish a
	// bundle whose generated continuation silently changes cursor identity.
	if q := selection.Packet; (q.Members != nil && len(q.Members) == 0) || (q.Sections != nil && len(q.Sections) == 0) {
		return fmt.Errorf("assignment export cannot represent an explicit empty selector; use native inventory read JSON (no bundle output): %w", inv.ErrInvalid)
	}
	write := func(name string, raw []byte) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(temporary, name), raw, 0600)
	}
	writeJSON := func(name string, value any) error {
		raw, err := json.MarshalIndent(value, "", "  ")
		if err != nil {
			return err
		}
		return write(name, append(raw, '\n'))
	}
	// An ordinary Selection and View, unchanged, with all native parts/cursors.
	if err := writeJSON("packet.json", struct {
		Selection inv.Selection
		inv.View
	}{selection, view}); err != nil {
		return err
	}
	packet := view.Packet
	var parts []inventoryHandoffPart
	var candidate bytes.Buffer
	candidateOffset := 0
	candidateComplete := packet.Candidate != nil
	candidateDelivered := false
	var brief strings.Builder
	fmt.Fprintln(&brief, "# Inventory assignment — PARTIAL selected page\n\npacket.json is authoritative. Other files are derived reading views, not another evidence format. Delivered is not read; no claim of full source/body/inventory coverage. No later page was fetched.")
	fmt.Fprintf(&brief, "\nRole: %s\nRun: %s\nTask: %s\nRevision: %d\nEvidence: %s\nNative parts: %d of %d; members: %d.\n", packet.Task.Kind, view.Run, packet.Task.ID, packet.Task.Revision, packet.Evidence, len(packet.Parts), view.Page.Total, len(packet.Members))
	fmt.Fprintf(&brief, "\nRoots: %s\n\n## Handoff\n", strings.Join(packet.Roots, ", "))
	if packet.Task.Kind == "review" {
		fmt.Fprintln(&brief, "Read brief.md and packet.json. Independently review the exact candidate against code evidence only in packets, exported parts and native selections. Disclose unread scope and precise missing context; do not use outside-source fallback. Write the native Decision JSON to response.json. Do not repair the candidate or force approval.")
		if packet.Candidate != nil {
			fmt.Fprintf(&brief, "Candidate binding: ID=%s Revision=%d Bytes=%d SHA256=%s\n", packet.Candidate.ID, packet.Candidate.Revision, packet.Candidate.Bytes, packet.Candidate.SHA256)
		}
	} else {
		fmt.Fprintln(&brief, "Read brief.md and packet.json. Describe the provisional community using code evidence only in packets, exported parts and native selections; disclose unread scope, narrow unsupported claims and report precise missing context. Write exact semantic JSON to response.json.")
	}
	fmt.Fprintln(&brief, "\nPackets and native selections are the sole code-evidence environment; exported parts are permitted. URIs and source paths are locators, not permission to read the filesystem. No checkout, direct source-file access, raw artifact store or prior semantic conclusions may supply fallback evidence. Navigate missing context through existing native selections; if insufficient, narrow the claim or report precise missing context, never invent a full body from an identifier-only capture. Native CLI readers may internally read retained source objects; this is an agent evidence-use contract, not a security sandbox. Bundle export does not establish evidence sufficiency.")
	fmt.Fprintf(&brief, "\n%s\n\n%s\n\n%s\n\n## Selected files\n", packet.Instructions, packet.Coverage, packet.Delivery)
	for i, part := range packet.Parts {
		name := fmt.Sprintf("part-%04d.bin", i+1)
		if err := write(name, part.Content); err != nil {
			return err
		}
		parts = append(parts, inventoryHandoffPart{name, part.Section, part.MemberID, part.ContentPath, part.Status, part.Offset, part.Total, part.SHA256})
		extent := "complete selected section (not necessarily a complete source body)"
		if part.Offset != 0 || len(part.Content) != part.Total {
			extent = "FRAGMENT — not a complete section or body"
		}
		fmt.Fprintf(&brief, "- %s: %s member=%q status=%s bytes=[%d,%d)/%d; %s; locator=%q\n", name, part.Section, part.MemberID, part.Status, part.Offset, part.Offset+len(part.Content), part.Total, extent, part.ContentPath)
		if part.Section == "candidate" {
			candidateDelivered = true
			if part.Offset != candidateOffset || packet.Candidate == nil || part.Total != packet.Candidate.Bytes {
				candidateComplete = false
			}
			candidate.Write(part.Content)
			candidateOffset += len(part.Content)
		}
	}
	if packet.Candidate != nil {
		if candidateDelivered && candidateComplete && candidateOffset == packet.Candidate.Bytes {
			if err := write("candidate.json", candidate.Bytes()); err != nil {
				return err
			}
			fmt.Fprintln(&brief, "\nExact complete candidate: candidate.json (unchanged submitted bytes).")
		} else {
			fmt.Fprintln(&brief, "\nCandidate is absent or PARTIAL on this page. No candidate.json is published. For the complete candidate and active instructions, start a fresh no-selector Packet for the same Task with an empty cursor and follow that orientation's own Page.Next before deciding. Candidate part files are fragments; concatenate their Content bytes in Offset order without separators.")
		}
	}
	fmt.Fprintln(&brief, "\n## Remaining reading\n\nPacket.Members preserves full ordered membership. Compare member IDs and offsets above against it; members absent here are NOT_DELIVERED, not unavailable. Follow Page.Next for remaining selected sections. Select claim-critical members/sections without fetching all metadata. Packet.AdditionalReading, SourceReading and (author only) RejectionReading are exact native read selectors; use inventory read with that selector. Inspect metadata dictionary/schema/occurrence context only when needed for a claim. Source ranges may be identifiers rather than full definitions; retain rangeSource/status qualifications.")
	if view.Page.Next != "" {
		binary, err := os.Executable()
		if err != nil {
			return err
		}
		args := []string{binary, "inventory", "assignment", directory, string(view.Run), string(packet.Task.ID), fmt.Sprint(packet.Task.Revision), string(packet.Task.Evidence), packet.Task.Kind}
		if selection.Packet.Page.Size != 0 {
			args = append(args, "--size", fmt.Sprint(selection.Packet.Page.Size))
		}
		for _, m := range selection.Packet.Members {
			args = append(args, "--member", m)
		}
		for _, s := range selection.Packet.Sections {
			args = append(args, "--section", s.Section, s.MemberID)
		}
		args = append(args, "--after", view.Page.Next, "--out", output+"-next")
		for i := range args {
			args[i] = "'" + strings.ReplaceAll(args[i], "'", "'\"'\"'") + "'"
		}
		fmt.Fprintf(&brief, "\nContinuation (choose an unused output directory):\n\n```sh\n%s\n```\n", strings.Join(args, " "))
	} else {
		fmt.Fprintln(&brief, "\nPage.Next is empty: no more parts in this selection, not proof of complete evidence or source.")
	}
	fmt.Fprintln(&brief, "\nUse the stable claimed Worker as Actor and the exact Assignment.ID when responding. Distinct worker labels alone do not establish independent review. If evidence is insufficient, report exact missing locators without forcing a submission; NEEDS_EVIDENCE and BLOCKED are not persisted Answer variants.")
	if err := writeJSON("manifest.json", struct {
		Run       inv.RunID
		Task      inv.Task
		Evidence  inv.EvidenceRef
		Candidate *inv.PacketCandidate `json:",omitempty"`
		Page      *inv.PageInfo
		Parts     []inventoryHandoffPart
	}{view.Run, packet.Task, packet.Evidence, packet.Candidate, view.Page, parts}); err != nil {
		return err
	}
	if err := write("brief.md", []byte(brief.String())); err != nil {
		return err
	}
	return nil
}

func (b *inventoryOutput) publish(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	// Recheck for ordinary competing publication; hostile filesystem races are
	// outside this local export contract. Never overwrite a known destination.
	if _, err := os.Lstat(b.output); err == nil {
		return os.ErrExist
	} else if !os.IsNotExist(err) {
		return err
	}
	return os.Rename(b.temporary, b.output)
}
