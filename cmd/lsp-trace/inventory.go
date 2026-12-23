package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"time"
	"unicode/utf8"

	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceobject"
	"lsp-trace/internal/strictjson"
	inv "lsp-trace/inventory"
)

const inventoryUsage = "inventory source-start SNAPSHOT SOURCE_JSON | retained-start SNAPSHOT RETAINED_JSON | read SNAPSHOT RUN [SELECTION_JSON|-] | browse SNAPSHOT RUN [list] [--size N] [--after TOKEN] | browse SNAPSHOT RUN show EVIDENCE CANDIDATE REV | assignment SNAPSHOT RUN TASK REV EVIDENCE KIND [--size N] [--after TOKEN] [--member ID ...] [--section SECTION MEMBER ...] | respond SNAPSHOT RUN TASK REV ACTOR describe CONTENT_FILE|- | respond SNAPSHOT RUN TASK REV ACTOR approve|revise CANDIDATE REASON_FILE|- | submit SNAPSHOT RUN TASK REV ACTOR [ANSWER_JSON] | cancel SNAPSHOT RUN"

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
	artifactStore := ""
	var carrierLimit, objectLimit, readLimit *uint64
	seenOptions := map[string]bool{}
	for len(args) > 0 && (args[0] == "--artifact-store" || args[0] == "--source-object-max-bytes" || args[0] == "--source-read-max-bytes" || args[0] == "--carrier-max-bytes") {
		key := args[0]
		if len(args) < 2 || seenOptions[key] {
			fmt.Fprintln(stderr, inv.ErrInvalid)
			return 1
		}
		seenOptions[key] = true
		if key == "--artifact-store" {
			artifactStore = args[1]
		} else {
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
	if len(seenOptions) != 0 && artifactStore == "" {
		fmt.Fprintln(stderr, inv.ErrReferenceDependency)
		return 1
	}
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(out, "usage: lsp-trace inventory [--artifact-store ROOT] [--carrier-max-bytes N] [--source-object-max-bytes N] [--source-read-max-bytes N] COMMAND ...")
		fmt.Fprintln(out, "commands: "+inventoryUsage)
		fmt.Fprintln(out, "export-references SNAPSHOT RUN [MEMBER ...]: provider-record reference view only; no public mixed V5 export. --artifact-store opts source-start into reference persistence and must be supplied on subsequent commands. Byte limits are optional: omitted carrier/object/read limits select no application quota. Supplied limits must be positive and refuse, never truncate. Unbounded is not a memory-safety or storage-capacity guarantee. Metadata reopens defer semantic/content validation. Validated export checks global correspondence but defers source content; packets and new submissions additionally verify selected source dependencies. No record reconstruction or workspace fallback. Declare claim-critical context through ReferenceMembers in submit ANSWER_JSON; respond describe is root-only.")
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
	path := args[1]
	var o *inv.Owner
	var references *inv.ReferenceDependencies
	var run inv.RunID
	var task inv.TaskID
	var revision inv.Revision
	var answer inv.Answer
	var scope inv.Scope
	var sourceConfig inventorySourceConfig
	var acquire inv.Acquire
	var receipt *inv.Receipt
	var err error
	selection := inv.Selection{Grouping: true}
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
	case "retained-start":
		if len(args) != 3 || artifactStore != "" {
			return fail(inv.ErrInvalid)
		}
		if err = ctx.Err(); err != nil {
			return fail(err)
		}
		raw, e := os.ReadFile(args[2])
		if e != nil {
			return fail(e)
		}
		var batch inv.Batch
		scope, batch, err = inv.RetainedBatch(ctx, raw)
		if err != nil {
			return fail(err)
		}
		acquire = func(ctx context.Context, _ inv.Scope) (inv.Batch, error) {
			return batch, ctx.Err()
		}
	case "source-start":
		if len(args) != 3 {
			return fail(inv.ErrInvalid)
		}
		if err = decode(args[2], &sourceConfig); err != nil {
			return fail(err)
		}
		if err = sourceConfig.validate(); err != nil {
			return fail(err)
		}
		scope = inv.Scope{Roots: sourceConfig.Roots}
		acquire = func(ctx context.Context, _ inv.Scope) (inv.Batch, error) {
			if references != nil {
				return inventorySourceAcquire(ctx, sourceConfig, *references)
			}
			return inventorySourceAcquire(ctx, sourceConfig)
		}
	case "read":
		if len(args) < 3 || len(args) > 4 {
			return fail(inv.ErrInvalid)
		}
		run = inv.RunID(args[2])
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
	if artifactStore != "" {
		root, e := publication.OpenRoot(artifactStore)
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
	if args[0] == "source-start" || args[0] == "retained-start" {
		if args[0] == "retained-start" {
			o, err = inv.NewRetained(path, acquire)
		} else if references != nil {
			o, err = inv.NewReference(path, acquire, *references)
		} else {
			o, err = inv.New(path, acquire)
		}
		if err != nil {
			return fail(err)
		}
		run, err = o.Start(ctx, scope)
		if err != nil {
			return fail(err)
		}
		ticker := time.NewTicker(time.Millisecond)
		defer ticker.Stop()
		for {
			pollCtx := ctx
			// Cancellation still drains the existing asynchronous acquisition before
			// releasing roots/admission. This metadata-only cleanup cannot deliver success.
			if ctx.Err() != nil {
				pollCtx = context.WithoutCancel(ctx)
			}
			v, e := o.ReadContext(pollCtx, run, inv.Selection{})
			if e != nil {
				if ctx.Err() != nil {
					continue
				}
				_ = o.Cancel(run)
				return fail(e)
			}
			if v.Status != "acquiring" {
				if v.Status == "failed" || v.Status == "canceled" {
					return fail(fmt.Errorf("%s", v.Failure))
				}
				break
			}
			select {
			case <-ctx.Done():
				// Retire asynchronous acquisition before dropping process admission. Cancel
				// sets terminal in-memory state even if persistence fails; the worker cannot
				// subsequently write a completion over another invocation's state.
				// Caller cancellation already reaches the worker. Retain admission
				// until it has reaped the provider and persisted its terminal result.
				<-ticker.C
				continue
			case <-ticker.C:
			}
		}
	} else {
		if references != nil {
			o, err = inv.ReopenReferenceContext(ctx, path, *references)
		} else {
			o, err = inv.ReopenContext(ctx, path)
		}
		if err != nil {
			return fail(err)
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
		if err = renderInventoryBrowse(out, args[1], selection, v); err != nil {
			return fail(err)
		}
		return 0
	}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	if err = encoder.Encode(struct {
		inv.View
		Receipt *inv.Receipt `json:",omitempty"`
	}{v, receipt}); err != nil {
		return fail(err)
	}
	return 0
}
