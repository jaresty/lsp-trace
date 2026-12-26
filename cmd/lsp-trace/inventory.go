package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"unicode/utf8"

	"lsp-trace/internal/sourceobject"
	"lsp-trace/internal/strictjson"
	inv "lsp-trace/inventory"
)

const inventoryUsage = "inventory read DIRECTORY | read DIRECTORY RUN [SELECTION_JSON|-] | browse DIRECTORY RUN [list] [--size N] [--after TOKEN] | browse DIRECTORY RUN show EVIDENCE CANDIDATE REV | assignment DIRECTORY RUN TASK REV EVIDENCE KIND [--size N] [--after TOKEN] [--member ID ...] [--section SECTION MEMBER ...] | respond DIRECTORY RUN TASK REV ACTOR describe CONTENT_FILE|- | respond DIRECTORY RUN TASK REV ACTOR approve|revise CANDIDATE REASON_FILE|- | submit DIRECTORY RUN TASK REV ACTOR [ANSWER_JSON] | cancel DIRECTORY RUN"

// runInventory is the production dispatcher. Caller input is parsed before
// admission. The exclusive guard then spans state opening, validation, commit
// and receipt output. Reads participate too: Reopen may persist interruption of
// an acquiring snapshot. No owner loaded before admission is reused afterward.
func runInventory(ctx context.Context, args []string, in io.Reader, out, stderr io.Writer) (code int) {
	if ctx == nil {
		fmt.Fprintln(stderr, inv.ErrInvalid)
		return 1
	}
	defer func() {
		if code == 0 && ctx.Err() != nil {
			fmt.Fprintln(stderr, ctx.Err())
			code = 1
		}
	}()
	// Host options precede the command; none is read from persisted state.
	var carrierLimit, objectLimit, readLimit *uint64
	seenOptions := map[string]bool{}
	for len(args) > 0 && (args[0] == "--source-object-max-bytes" || args[0] == "--source-read-max-bytes" || args[0] == "--carrier-max-bytes") {
		key := args[0]
		if len(args) < 2 || seenOptions[key] {
			fmt.Fprintln(stderr, inv.ErrInvalid)
			return 1
		}
		seenOptions[key] = true
		{
			n, err := strconv.ParseUint(args[1], 10, 64)
			if err != nil || n == 0 {
				fmt.Fprintln(stderr, inv.ErrReferenceLimit)
				return 1
			}
			switch key {
			case "--carrier-max-bytes":
				carrierLimit = &n
			case "--source-object-max-bytes":
				objectLimit = &n
			case "--source-read-max-bytes":
				readLimit = &n
			}
		}
		args = args[2:]
	}
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(out, "usage: lsp-trace inventory [--carrier-max-bytes N] [--source-object-max-bytes N] [--source-read-max-bytes N] COMMAND ...")
		fmt.Fprintln(out, "commands: "+inventoryUsage)
		fmt.Fprintln(out, "Prepare with census SCOPE DIRECTORY using the existing source provider owner. New directory layout: inventory.json only. Provider-reference evidence resolves from absolute artifact_store in normal user TOML; no separate --artifact-store is accepted. No provider or profile is required for continuation. read DIRECTORY returns the saved Run and one metadata entry with actual task ID/revision/evidence, Index/Next and Page.Next; Next is page-local. It includes grouping only when run-wide pending descriptions are zero; explicit selections remain lossless. Optional host flags before the subcommand set positive byte limits; omitted limits impose no application quota. Limits refuse, never truncate. No memory/storage-capacity guarantee. Metadata reopen admits the parent/reference shape, not semantic replay. Validated export/Structure, packets and new submissions check global semantic correspondence; source content is checked when selected. export-references returns provider-reference bindings, not a native wire carrier or public mixed V5. No legacy envelope reconstruction or workspace fallback. Declare claim-critical context through ReferenceMembers in submit ANSWER_JSON; respond describe is root-only.")
		fmt.Fprintln(out, "The common owner saves inventory.json before acquisition and records ready, failed or canceled state after cleanup. Read existing state rather than overwriting or automatically reacquiring. No preparation-start/import or preparation.json is needed for new runs. Keep the snapshot plus global evidence; moving the directory alone is not portable. CLI guards serialize reads as well as writes; assignments can be worked on independently, then exact-revision submissions are coordinated. Busy/stale refusals never auto-merge or retry. Actor strings do not establish independent review.")
		fmt.Fprintln(out, "browse: list defaults to 20 rows (explicit --size 0 means one); show binds an exact last-approved authored revision. Presentation only; use read for lossless JSON.")
		fmt.Fprintln(out, "assignment: KIND describe|review is exact, never inferred; default size 8 native parts, no hard output byte bound. Follow Page.Next explicitly with unchanged selections. respond: host supplies actual execution ACTOR; content/reason bytes are not trimmed. NEEDS_EVIDENCE/BLOCKED go to the parent without submission.")
		return 0
	}
	browse := len(args) > 0 && args[0] == "browse"
	assignment := len(args) > 0 && args[0] == "assignment"
	respond := len(args) > 0 && args[0] == "respond"
	presentation := browse || assignment || respond
	fail := func(err error) int {
		if presentation {
			fmt.Fprintln(stderr, inventoryBrowseQuote(err.Error()))
		} else {
			fmt.Fprintln(stderr, err)
		}
		return 1
	}
	if len(args) < 2 {
		return fail(fmt.Errorf("usage: lsp-trace %s", inventoryUsage))
	}
	switch args[0] {
	case "read", "assignment", "respond", "submit", "browse", "cancel", "export-references":
	default:
		return fail(fmt.Errorf("unsupported inventory command; use census SCOPE DIRECTORY to prepare"))
	}
	layout, layoutErr := resolveInventoryDirectory(args[1])
	if layoutErr != nil {
		return fail(layoutErr)
	}
	directory, path := layout.Directory, layout.Snapshot
	var o *inv.Owner
	var references *inv.ReferenceDependencies
	var run inv.RunID
	var task inv.TaskID
	var revision inv.Revision
	var answer inv.Answer
	var receipt *inv.Receipt
	var err error
	selection := inv.Selection{Grouping: true}
	discoverRun := args[0] == "read" && len(args) == 2
	directoryRead := args[0] == "read" && len(args) <= 3
	if directoryRead {
		selection = inv.Selection{}
	}
	decode := func(path string, v any) error {
		r := in
		if path != "" {
			f, e := os.Open(path)
			if e != nil {
				return e
			}
			defer f.Close()
			r = f
		}
		raw, e := io.ReadAll(r)
		if e != nil {
			return e
		}
		if len(bytes.TrimSpace(raw)) == 0 {
			return io.EOF
		}
		if !utf8.Valid(raw) || !json.Valid(raw) || strictjson.RejectDuplicates(raw) != nil {
			return inv.ErrInvalid
		}
		d := json.NewDecoder(bytes.NewReader(raw))
		d.DisallowUnknownFields()
		return d.Decode(v)
	}
	// No state is opened and no admission held while waiting on an answer file or
	// stdin. Source configuration parsing does not read the destination state.
	switch args[0] {
	case "assignment":
		run, selection, err = parseInventoryAssignment(args)
		if err != nil {
			return fail(err)
		}
	case "respond":
		r, e := parseInventoryResponse(args)
		if e != nil {
			return fail(e)
		}
		if e = ctx.Err(); e != nil {
			return fail(e)
		}
		run, task, revision = r.run, r.task, r.revision
		answer, err = r.answer(in)
		if err != nil {
			return fail(err)
		}
		selection = inv.Selection{} // Metadata only; never grouping or history.
	case "browse":
		run, selection, err = parseInventoryBrowse(args)
		if err != nil {
			return fail(err)
		}
	case "export-references":
		if len(args) < 3 {
			return fail(inv.ErrInvalid)
		}
		run = inv.RunID(args[2])
		selection = inv.Selection{Export: &inv.ReferenceExportRequest{}}
		if len(args) > 3 {
			selection.Export.Members = append([]string(nil), args[3:]...)
		}
	case "read":
		if !discoverRun && (len(args) < 3 || len(args) > 4) {
			return fail(inv.ErrInvalid)
		}
		if !discoverRun {
			run = inv.RunID(args[2])
		}
		if len(args) == 4 {
			file := args[3]
			if file == "-" {
				file = ""
			}
			selection = inv.Selection{}
			if e := decode(file, &selection); e != nil {
				return fail(e)
			}
		}
	case "submit":
		if len(args) != 6 && len(args) != 7 {
			return fail(inv.ErrInvalid)
		}
		run, task = inv.RunID(args[2]), inv.TaskID(args[3])
		rev, e := strconv.ParseUint(args[4], 10, 64)
		if e != nil {
			return fail(e)
		}
		revision = inv.Revision(rev)
		file := ""
		if len(args) == 7 {
			file = args[6]
		}
		if e = decode(file, &answer); e != nil {
			return fail(e)
		}
		if answer.Actor != "" && answer.Actor != args[5] {
			return fail(inv.ErrInvalid)
		}
		answer.Actor = args[5]
	case "cancel":
		if len(args) != 3 {
			return fail(inv.ErrInvalid)
		}
		run = inv.RunID(args[2])
	default:
		return fail(inv.ErrInvalid)
	}
	if err = ctx.Err(); err != nil {
		return fail(err)
	}
	{
		root, e := openConfiguredArtifactStore("")
		if e != nil {
			return fail(e)
		}
		defer root.Close()
		// The reference owner applies any explicit object quota. The backing
		// store adds no default policy; legacy bounded constructors are unchanged.
		objects, e := sourceobject.NewUnbounded(root)
		if e != nil {
			return fail(e)
		}
		references = &inv.ReferenceDependencies{Artifacts: root, Objects: objects, MaxCarrierBytes: carrierLimit, MaxObjectBytes: objectLimit, MaxReadBytes: readLimit}
	}
	var release func() error
	path, release, err = inventoryAdmit(path)
	if err != nil {
		return fail(err)
	}
	defer func() {
		if e := release(); e != nil {
			if presentation {
				fmt.Fprintf(stderr, "inventory: writer guard release failed; state may already be committed: %s\n", inventoryBrowseQuote(e.Error()))
			} else {
				fmt.Fprintf(stderr, "inventory: writer guard release failed; state may already be committed: %v\n", e)
			}
			code = 1
		}
	}()
	if err = ctx.Err(); err != nil {
		return fail(err)
	}
	{
		o, err = inv.ReopenReferenceContext(ctx, path, *references)
		if err != nil {
			return fail(err)
		}
		if discoverRun {
			run = o.CurrentRun()
		}
		switch args[0] {
		case "submit", "respond":
			r, e := o.Submit(ctx, run, task, revision, answer)
			if e != nil {
				return fail(e)
			}
			receipt = &r
		case "cancel":
			if err = o.Cancel(run); err != nil {
				return fail(err)
			}
		}
	}
	v, err := o.ReadContext(ctx, run, selection)
	if err != nil {
		return fail(err)
	}
	if directoryRead && v.Coverage.Pending == 0 {
		groups, e := o.ReadContext(ctx, run, inv.Selection{Grouping: true})
		if e != nil {
			return fail(e)
		}
		v.Grouping, v.Next, v.Status = groups.Grouping, groups.Next, groups.Status
	}
	if err = ctx.Err(); err != nil {
		return fail(err)
	}
	if assignment {
		if err = renderInventoryAssignment(out, selection, v); err != nil {
			return fail(err)
		}
		return 0
	}
	if respond {
		if err = renderInventoryResponse(out, run, v.Status, receipt); err != nil {
			return fail(err)
		}
		return 0
	}
	if browse {
		if err = renderInventoryBrowse(out, directory, selection, v); err != nil {
			return fail(err)
		}
		return 0
	}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	if err = encoder.Encode(struct {
		inv.View
		Receipt   *inv.Receipt `json:",omitempty"`
		Directory string       `json:",omitempty"`
	}{v, receipt, directory}); err != nil {
		return fail(err)
	}
	return 0
}
