package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"

	"lsp-trace/internal/sourceobject"
	"lsp-trace/internal/strictjson"
	inv "lsp-trace/inventory"
)

const inventoryUsage = "inventory start CAPTURE_DIRECTORY INVENTORY_DIRECTORY [--subject OCCURRENCE_TOKEN ...] | read DIRECTORY --worker WORKER --request REQUEST [--task TASK_JSON] [--size N] [--out NEW_DIRECTORY] | release DIRECTORY RUN ASSIGNMENT WORKER | read DIRECTORY [RUN [SELECTION_FILE|-]] | read DIRECTORY SELECTION_JSON | assignment DIRECTORY RUN TASK REV EVIDENCE KIND [--size N] [--after TOKEN] [--member ID] [--section SECTION MEMBER] [--out NEW_DIRECTORY] | respond DIRECTORY RUN TASK REV WORKER describe CONTENT_FILE|- --assignment ID | respond DIRECTORY RUN TASK REV WORKER approve|revise CANDIDATE REASON_FILE|- --assignment ID | submit DIRECTORY RUN TASK REV ACTOR [ANSWER_FILE|-] | browse DIRECTORY RUN [list|show EVIDENCE CANDIDATE REV] | export-references DIRECTORY RUN [MEMBER...] | cancel DIRECTORY RUN"

const inventoryStructureHelp = `Structure is bounded partition inspection, not full hydrated evidence. Structure:true returns the first community page.
Use inline JSON or a selection file, for example:
  lsp-trace inventory read DIRECTORY '{"StructureRead":{"Kind":"communities","Page":{"Size":8}}}'
  lsp-trace inventory read DIRECTORY '{"StructureRead":{"Kind":"roots","Page":{"Size":8}}}'
  lsp-trace inventory read DIRECTORY '{"StructureRead":{"Kind":"members","Community":"EXACT_COMMUNITY_ID","Page":{"Size":8}}}'
  lsp-trace inventory read DIRECTORY '{"StructureRead":{"Kind":"detail","Page":{"Size":4}}}'
  lsp-trace inventory read DIRECTORY '{"StructureRead":{"Kind":"evidence","Page":{"Size":4}}}'
Kinds are communities, roots, members, detail, evidence. Community is optional for roots/members only. Follow Page.Next as Page.After with the identical selector; partition inspection cursors bind the actual partition; evidence cursors bind retained acquisition/content/selector. Explicit evidence remains available for valid failed/canceled runs without a partition; other kinds still require one. Detail/evidence return exact byte parts, not omitted evidence or summaries. Concatenate Content bytes without separators for each section; their digests cover the whole section.
Packet metadata/dependencies and explicit detail/evidence use lsp-trace.readable-json.v2: homogeneous ordered object arrays use ["t",schema,...rows], with structural value rows and schema columns; singleton tables retain array identity. Packet metadata is row-formatted before splitting; Record headers identify section-local paths, schemas, byte spans and continuation. Selective provisional authoring and independent spot review are permitted; central claims need inspected source and necessary context, with unread scope disclosed. When relying on metadata, inspect relevant dictionary/schema/shared values with their occurrence and role context; fragments alone do not establish a claim. Only byte-identical canonical Sources objects share; executions and observations retain their identities/order. Member bodies remain original source bytes. Request metadata contains section bindings, not duplicate bodies. Integrity/digests are not comprehension; mandatory members are freshly validated at submission/review. No hard byte/context bound or semantic acceptance is implied.
Optional invariants contain statement, kind (observed|intended), and nonempty evidence locators; include all useful distinct supported invariants without a count cap. Observed is analyzed-version bounded; intended requires a cited documented contract. Keep unverified questions in optional questions, separate from invariants; no mandatory extra exploration. Omitted/null Members and Sections retain orientation presentation root-first-packet-only-v4: active instructions, exact review candidate, overview, root-first member bodies with locators (not a project-ownership claim), qualified relationship preview, then full root/manifest/dependencies/member-info. Orientation default pages are three author or four review parts; --size overrides the part count. Follow its Page.Next for remaining bodies/full metadata. Explicit non-null selectors, including empty arrays, deliver only their stable union: Members bodies first, then Sections in caller order, deduplicated before resolution. Duplicate Members are invalid; duplicate Sections/overlap deliver once. Supported Sections: root, manifest, dependencies with member sentinel -; member, member-info with exact IDs. No implicit instructions, candidate, member-info or default prefix; selected pages default to two parts. Request member-info for range provenance. NOT_DELIVERED is not EMPTY or UNAVAILABLE; never reconstruct identifier-only captures. For active instructions/schema and complete candidate start a fresh no-selector orientation with the same Task and empty cursor, then follow its own Next. Keep selector order, duplicates and nil versus empty exactly: arrays remain identity-bearing. Explicit presentation precise-selection-v1 invalidates old additive cursors; no-selector bytes/cursors remain compatible. Fresh admission is unchanged. Assignment flags cannot express empty arrays; bundle helpers refuse those exports before publication. Use native JSON inventory read instead (no bundle output). AdditionalReading retrieves archival original task evidence, SourceReading retrieves paginated acquisition evidence. Original archived prompts are not current exhaustive-reading requirements. COMPLETE does not mean all evidence was read. Packet cursors bind selected task/evidence/selectors/presentation, not unrelated claims, descriptions or reviews; global index/grouping cursors retain their existing bindings. Presentation revision invalidates old packet cursors without changing retained acquisition identity. Snapshot format 6 binds exact capture references and persisted assignments; older formats are rejected without migration.`

// Parse input before admission. Mutations hold the writer guard across reopen,
// operation and output. Readers fully admit one published snapshot without the
// guard; no provider or workspace capability enters continuation.
func runInventoryWithQuestion(ctx context.Context, args []string, in io.Reader, out, stderr io.Writer, question *relationshipQuestion) (code int) {
	fail := func(err error) int { fmt.Fprintln(stderr, err); return 1 }
	usage := func() int { fmt.Fprintln(stderr, "usage: lsp-trace "+inventoryUsage); return 2 }
	if ctx == nil {
		return fail(inv.ErrInvalid)
	}
	if len(args) > 0 && args[0] == "start" {
		return runRetained(ctx, "inventory", args, out, stderr)
	}
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(out, "usage: lsp-trace "+inventoryUsage)
		if _, err := io.WriteString(out, inventoryRelationshipsHelp+"\n"); err != nil {
			return fail(err)
		}
		fmt.Fprintln(out, "Reference-origin offline continuation only. Exact task/revision bindings; page sizes are navigation, not quotas. Actor labels do not establish independent review. respond describe covers the exact community or explicit subject selector; submit ReferenceMembers declares additional claim-critical context. Only inventory snapshot format 6 is supported; older formats are unsupported, never migrated. Grouping uses submit Grouping or Review and read Grouping. No automatic approval or provider fallback. Start admits capture v3 and derives actual numerical communities; repeatable --subject selects exact selected-source occurrences without a numerical partition. --structure is unsupported. Every seed is accounted in StructureRead roots; support-only communities are taskless.")
		fmt.Fprintln(out, "Pull loop: read DIRECTORY --worker WORKER --request REQUEST commits one claim before returning Selection/View. Request IDs are run-wide; exact worker/request retries return the original disposition, never another task. Successful waiting/blocked/complete results are persisted: retry returns the original result; a later poll requires a new request. New requests return assignment, waiting, complete (including grouping), or blocked. Optional --task TASK_JSON deliberately claims an exact describe/review/group-propose/group-review Task (ID/Kind/Revision/Evidence). For grouping, first use the nonallocating inventory read DIRECTORY '{\"Grouping\":true}'. This read returns a flattened View: use Grouping.Task and Grouping.Candidate.ID; grouping.json uses the same paths. Acquisition responses and claim.json wrap View: use View.Grouping.Task and View.Grouping.Candidate.ID. Copy the complete Grouping.Task object from the saved ordinary read into --task, preserving all four Task fields: ID, Kind, Revision and Evidence. Do not acquire a claim merely to obtain pre-claim metadata; ordinary acquisition remains supported. Targeted grouping uses the same current eligibility: it does not bypass pending record work and does not reopen approved grouping. Group review must bind the current candidate ID from the appropriate envelope, never a historical proposal. Record targeting still permits deliberate post-approval correction; ordinary acquisition never reopens approved records. For both modes, native admission excludes only the current candidate author; reviewers must additionally remain independent of all contributors under explicit worker launch constraints. Conflicting target or targeting-mode reuse fails. Description transitions supersede obsolete active grouping claims. Claims have no timeout. release DIRECTORY RUN ASSIGNMENT WORKER requires the exact active fence. respond requires trailing --assignment ID; submit requires Answer.Assignment. Actor must match Worker. PostAssignmentError retains a committed claim when packet delivery fails. Ordinary read/assignment selectors never allocate and fully admit one coherent published snapshot without the writer guard. Only mutations, including worker/request reads and waiting outcomes, hold the guard before reopen through output. Busy is retryable after the writer guard is released; no automatic stale-guard recovery.")
		fmt.Fprintln(out, "Claim bundle: add --out NEW_DIRECTORY to worker/request read. Preflight prepares a temporary sibling before acquisition; existing destinations are refused. The same single native View supplies request.json, claim.json, brief.md and packet/manifest/exact part files (candidate.json only when complete); grouping uses grouping.json, no-work/inactive replay invents no packet. Stdout remains one native work JSON. BundleError reports postcommit publication failure separately from PostAssignmentError; neither rolls back work. Retry the same worker/request/optional target with an unused output directory, not a new claim. --out and --size are not request identity. Optional --size N selects a positive native part count (platform int range, not a byte quota) for describe/review delivery; omission retains three author/four review parts. Invalid sizes fail before admission. Grouping, no-work and inactive replay ignore valid size without inventing packets. Retry may change size without acquiring another task; returned Selection and exported continuations use that size. Persist request bindings before invocation: bundle request.json is not a precommit journal. Read brief/files, continue only if needed, save answer, respond, retain receipt. Delivered is not read or sufficient. Continuations use the actual executable with quoted selectors, not PATH.")
		fmt.Fprintln(out, inventoryStructureHelp)
		fmt.Fprintln(out, "Handoff: inventory assignment DIRECTORY RUN TASK REV EVIDENCE KIND --out NEW_DIRECTORY exports exactly one selected native page (packet.json authoritative; brief.md, manifest.json and raw part files derived). Existing destinations are refused. No model is invoked; see docs/inventory-harness-workflow.md. Receipt.Current is the submitted record at response time, including retries, not global Next. respond and submit both emit JSON: Accepted, Receipt, Directory only; no implicit context read. Post-submit cancellation or receipt delivery failure exits 1 without undoing acceptance. The host starts independent workers once, not per assignment; preserve explicit launch constraints for staged grouping, independence and evidence limits.")
		fmt.Fprintln(out, skillsRoles)
		return 0
	}
	if len(args) < 2 {
		return usage()
	}
	var run inv.RunID
	var task inv.TaskID
	var revision inv.Revision
	var answer inv.Answer
	var assignmentOutput, claimOutput string
	var worker, request, releaseID string
	var claimSize int
	var target *inv.Task
	selection := inv.Selection{Grouping: true}
	var err error
	discover, summary := false, false
	decode := func(raw []byte, value any) error {
		if !utf8.Valid(raw) || !json.Valid(raw) || strictjson.RejectDuplicates(raw) != nil {
			return inv.ErrInvalid
		}
		d := json.NewDecoder(bytes.NewReader(raw))
		d.DisallowUnknownFields()
		return d.Decode(value)
	}
	input := func(file string, value any) error {
		var raw []byte
		var e error
		if file == "" || file == "-" {
			if in == nil {
				return inv.ErrInvalid
			}
			raw, e = io.ReadAll(in)
		} else {
			raw, e = os.ReadFile(file)
		}
		if e != nil {
			return e
		}
		return decode(raw, value)
	}
	switch args[0] {
	case "read":
		selection = inv.Selection{}
		if len(args) > 2 && strings.HasPrefix(args[2], "--") {
			seen := map[string]bool{}
			for rest := args[2:]; len(rest) > 0; rest = rest[2:] {
				if len(rest) < 2 || seen[rest[0]] || !inventoryArgument(rest[1]) || strings.HasPrefix(rest[1], "--") {
					return fail(inv.ErrInvalid)
				}
				seen[rest[0]] = true
				switch rest[0] {
				case "--worker":
					worker = rest[1]
				case "--request":
					request = rest[1]
				case "--out":
					claimOutput = rest[1]
				case "--size":
					claimSize, err = parseInventoryPartCount(rest[1])
					if err != nil || claimSize == 0 {
						return fail(inv.ErrInvalid)
					}
				case "--task":
					target = &inv.Task{}
					if err = decode([]byte(rest[1]), target); err != nil {
						return fail(err)
					}
				default:
					return fail(inv.ErrInvalid)
				}
			}
			if worker == "" || request == "" {
				return fail(inv.ErrInvalid)
			}
			discover = true
			break
		}
		if len(args) > 4 {
			return usage()
		}
		discover = len(args) == 2 || len(args) == 3 && strings.HasPrefix(strings.TrimSpace(args[2]), "{")
		summary = len(args) == 2 || len(args) == 3 && !discover
		if discover && len(args) == 3 {
			err = decode([]byte(args[2]), &selection)
		}
		if !discover {
			run = inv.RunID(args[2])
		}
		if len(args) == 4 {
			err = input(args[3], &selection)
		}
	case "assignment":
		run, selection, assignmentOutput, err = parseInventoryAssignmentOutput(args)
	case "respond":
		selection = inv.Selection{}
		var response inventoryResponse
		response, err = parseInventoryResponse(args)
		if err == nil {
			run, task, revision = response.run, response.task, response.revision
			answer, err = response.answer(in)
		}
	case "submit":
		if len(args) != 6 && len(args) != 7 {
			return usage()
		}
		run, task = inv.RunID(args[2]), inv.TaskID(args[3])
		var n uint64
		n, err = strconv.ParseUint(args[4], 10, 64)
		revision = inv.Revision(n)
		if err == nil {
			file := ""
			if len(args) == 7 {
				file = args[6]
			}
			err = input(file, &answer)
		}
		if err == nil && answer.Actor != "" && answer.Actor != args[5] {
			err = inv.ErrInvalid
		}
		answer.Actor = args[5]
	case "browse":
		run, selection, err = parseInventoryBrowse(args)
	case "export-references":
		if len(args) < 3 {
			return usage()
		}
		run = inv.RunID(args[2])
		selection = inv.Selection{Export: &inv.ReferenceExportRequest{}}
		if len(args) > 3 {
			selection.Export.Members = append([]string(nil), args[3:]...)
		}
	case "release":
		if len(args) != 5 {
			return usage()
		}
		run, releaseID, worker = inv.RunID(args[2]), args[3], args[4]
	case "cancel":
		if len(args) != 3 {
			return usage()
		}
		run = inv.RunID(args[2])
	default:
		return usage()
	}
	if err != nil {
		return fail(err)
	}
	if err = ctx.Err(); err != nil {
		return fail(err)
	}
	layout, err := resolveInventoryDirectory(args[1])
	if err != nil {
		return fail(err)
	}
	var bundle *inventoryOutput
	if claimOutput != "" {
		bundle, err = prepareInventoryOutput(ctx, claimOutput)
		if err != nil {
			return fail(err)
		}
		defer bundle.cleanup()
	}
	root, err := openConfiguredArtifactStore("")
	if err != nil {
		return fail(err)
	}
	defer func() {
		if e := root.Close(); e != nil {
			fmt.Fprintln(stderr, "inventory: store close:", e)
			code = 1
		}
	}()
	objects, err := sourceobject.NewUnbounded(root)
	if err != nil {
		return fail(err)
	}
	var path string
	if request != "" || args[0] == "release" || args[0] == "respond" || args[0] == "submit" || args[0] == "cancel" {
		var release func() error
		path, release, err = inventoryAdmit(layout.Snapshot)
		if err != nil {
			return fail(err)
		}
		defer func() {
			if e := release(); e != nil {
				fmt.Fprintln(stderr, "inventory: guard release; state may already be committed:", e)
				code = 1
			}
		}()
	} else {
		path, err = inventorySnapshotPath(layout.Snapshot)
		if err != nil {
			return fail(err)
		}
	}
	var owner *inv.Owner
	var readOperation *inv.ReadOperation
	var submitter inventorySubmissionOwner
	var reader interface {
		ReadContext(context.Context, inv.RunID, inv.Selection) (inv.View, error)
	}
	dependencies := inv.ReferenceDependencies{Artifacts: root, Objects: objects}
	if question == nil && (args[0] == "read" || args[0] == "assignment" || args[0] == "browse" || args[0] == "export-references") {
		// One explicit delivery, possibly after committing a claim. The handle
		// rechecks dependencies and replays current state; it is not Owner cache.
		owner, readOperation, err = inv.ReopenReferenceReadContext(ctx, path, dependencies)
		reader = readOperation
		if readOperation != nil {
			defer readOperation.Close()
		}
	} else if args[0] == "submit" || args[0] == "respond" {
		owner, submitter, err = inv.ReopenReferenceSubmissionContext(ctx, path, dependencies)
	} else {
		owner, err = inv.ReopenReferenceContext(ctx, path, dependencies)
		reader = owner
	}
	if err != nil {
		return fail(err)
	}
	if discover {
		run = owner.CurrentRun()
	}
	if request != "" {
		var work inv.Work
		var e error
		if target != nil {
			work, e = owner.AcquireTask(ctx, run, worker, request, *target)
		} else {
			work, e = owner.AcquireWork(ctx, run, worker, request)
		}
		if e != nil {
			readOperation.Close()
			return fail(e)
		}
		if work.Selection == nil {
			readOperation.Close()
		}
		return renderInventoryWorkBundleSize(ctx, reader, layout.Directory, run, work, bundle, worker, request, target, claimSize, out, stderr)
	}
	if args[0] == "release" {
		work, e := owner.ReleaseWork(ctx, run, releaseID, worker)
		if e != nil {
			return fail(e)
		}
		return renderInventoryWork(ctx, owner, layout.Directory, run, work, out, stderr)
	}
	switch args[0] {
	case "submit", "respond":
		return runInventorySubmission(ctx, submitter, layout.Directory, run, task, revision, answer, out, stderr)
	case "cancel":
		if err = owner.Cancel(run); err != nil {
			return fail(err)
		}
	}
	if question != nil {
		if err = answerRelationshipQuestion(ctx, owner, run, *question, out); err != nil {
			return fail(err)
		}
		return 0
	}
	view, err := reader.ReadContext(ctx, run, selection)
	if err != nil {
		return fail(err)
	}
	if summary && view.Coverage.Pending == 0 {
		groups, e := owner.ReadContext(ctx, run, inv.Selection{Grouping: true})
		if e != nil {
			return fail(e)
		}
		view.Grouping, view.Next, view.Status = groups.Grouping, groups.Next, groups.Status
	}
	if err = ctx.Err(); err != nil {
		return fail(err)
	}
	switch args[0] {
	case "assignment":
		if assignmentOutput != "" {
			err = exportInventoryAssignment(ctx, layout.Directory, assignmentOutput, selection, view)
			if err == nil {
				_, err = fmt.Fprintln(out, "Assignment saved; read brief.md and packet.json in", inventoryBrowseQuote(assignmentOutput))
			}
		} else {
			err = renderInventoryAssignment(out, selection, view)
		}
	case "browse":
		err = renderInventoryBrowse(out, layout.Directory, selection, view)
	default:
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		err = encoder.Encode(struct {
			inv.View
			Directory string
		}{view, layout.Directory})
	}
	if err != nil {
		return fail(err)
	}
	if err = ctx.Err(); err != nil {
		return fail(err)
	}
	return 0
}
