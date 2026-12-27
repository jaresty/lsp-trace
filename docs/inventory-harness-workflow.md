# Inventory harness workflow

The harness owns model invocation, execution identity and independent review. The
CLI reads native selections, optionally exports selected pages, and accepts native
answers. No model SDK, autostart, batch API or autonomous orchestration is provided
by this increment. Global `next`, `respond --next`, and parallel assignment allocation
are not implemented; their continuation design is separate from this handoff checkpoint.

**Packets and native selections ARE the sole code-evidence environment** for both
author and reviewer. Exported packet parts are permitted reading views. There is no
separate repository-access prerequisite, and exporting a bundle does not establish
evidence sufficiency or full coverage. URIs and source paths are locators, not
permission to read the filesystem. Do not fall back to a checkout, direct source
files, the raw artifact store, or prior semantic conclusions. This restricts agent
evidence access, not the native CLI reader's internal access to retained source
objects. It is an operating contract, not an agent security sandbox.

## 1. Select an existing task

Use the existing index for progress, not an invented queue:

```sh
lsp-trace inventory read DIRECTORY '{"Index":{"Size":8}}'
```

Use the returned Run and exact entry Task.ID, Revision, Evidence and Kind. Follow
Page.Next in the same index selector as Page.After when needed. Page-local Next is
not global completion. Do not launch census again to continue an existing run.

## 2. Read a bounded author assignment (optional export)

The harness may consume native Selection/View packets directly with `inventory read`,
or use `inventory assignment` without `--out` for display-escaped text. Bundle export
is an existing optional convenience, not a prerequisite or a new lifecycle. The
examples below choose exported files for worker handoff; a packet-native harness
can pass the same selected evidence and active instructions without creating bundles.

```sh
lsp-trace inventory assignment DIRECTORY RUN TASK REV EVIDENCE describe --out author-001
```

`--size N`, `--after TOKEN`, `--member ID` and `--section SECTION MEMBER` retain their
native meanings. Size counts parts, not bytes. The default page reaches the first
small root source section; large sections can remain fragments. Root-first is not
a project-ownership claim. RangeSource and range locators qualify what was captured:
a seven-byte identifier is not evidence that its enclosing definition was read.

The output directory must not exist; its parent must exist. Export writes a temporary
sibling and renames only after all files succeed. On ordinary failure there is no
complete-looking destination. Existing directories are never merged or overwritten.
No source bytes are echoed to stdout when saving.

- `packet.json`: the unchanged native Selection plus View, including Task, candidate
  binding, member identities, selected parts and cursors. **Authoritative.**
- `brief.md`: role instructions and output schema from the native Packet, bindings,
  source overview, partial-page warning and exact continuation command.
- `part-0001.bin`, etc.: exact original Content bytes in native part order. Despite
  the suffix, source parts are normally readable text. No display escaping or newline
  insertion occurs. Offset/Total describe section fragments, not complete files.
- `manifest.json`: native bindings and relative part paths/section/member/offset/total/
  status and whole-section digest. It is a file map, not a second evidence codec.
- `candidate.json`: only when this page contains the complete exact candidate. If the
  candidate is absent or fragmented, the brief says so; never treat one candidate
  fragment as an independently reviewable candidate.

The short author prompt is:

> Read brief.md and packet.json. Describe the provisional community using code
> evidence only in packets, exported parts and native selections; disclose unread
> scope, narrow unsupported claims and report precise missing context. Write exact
> semantic JSON to response.json.

Pass the bundle filesystem location to the author. The native instructions carry the
schema; do not create a separate prompt-specific semantic envelope. Keep useful
supported invariants and questions within that schema.

## 3. Retrieve only claim-critical context

Every bundle is labeled **PARTIAL selected page**, even a terminal page: exhausting
one selection does not establish full evidence or semantic completeness. Packet.Members
retains full native ordered membership. Bodies absent from the page are NOT_DELIVERED,
not empty or unavailable. Follow the brief's continuation command into a fresh output
directory when needed; it preserves selections and uses the current Page.Next cursor.
Do not reuse a cursor after a task transition or presentation revision.

Retrieve code evidence only through the existing native selections and their exported
parts; a source URI is a locator, not a filesystem-reading instruction. Use
Packet.AdditionalReading, SourceReading and author-only RejectionReading as native
Selection JSON with `inventory read DIRECTORY RUN selection.json`. Do not automatically
copy/read all metadata or all pages. Inspect dictionary/schema/occurrence context when
a claim depends on reversible metadata. Use the existing native consumer to reassemble
metadata; there is no new decoding format. Source or candidate fragments concatenate
in Offset order without separators. A review requires the entire exact candidate,
including invariants and questions, but not exhaustive reading of unrelated evidence.

If critical evidence is missing, narrow the claim to what the packet supports or
return NEEDS_EVIDENCE with the precise missing context/locators, or BLOCKED, to the
parent; these are host reports, not accepted Answer variants or approvals. Do not
invent a full body from an identifier-only capture or compensate with checkout,
raw artifact store, direct source-file or prior-semantic-conclusion access. The exact
candidate and author-only correction feedback are objects to assess, not independent
code evidence. No new context selector or source capture is introduced here.

## 4. Submit and use the current-record receipt

The parent supplies AUTHOR_EXECUTION_ID from the actual author execution:

```sh
lsp-trace inventory respond DIRECTORY RUN TASK REV AUTHOR_EXECUTION_ID describe author-001/response.json
```

Both `respond` and `submit` emit the same JSON acknowledgement, including
`Accepted: true` and Receipt.Current with the exact current Task and CandidateID.
`respond` accepts the convenient description/reason inputs shown above; `submit`
accepts a native Answer JSON file:
Answer.Description is a JSON-encoded byte slice (base64 in Go's native JSON encoding),
not an invented wrapper for semantic output. Set Actor to the actual execution ID,
or omit it and supply it as the CLI actor argument. The parent can construct that
native Answer using the existing inventory API/JSON encoder.

```sh
lsp-trace inventory submit DIRECTORY RUN TASK REV AUTHOR_EXECUTION_ID answer.json
```

On success, use Receipt.Current directly for the next assignment; no extra index read
is required. Current is the **submitted record at response time**, not global Next
and not a historical transition receipt. Exact retries can therefore return a later
binding, including a correction task or reviewed marker. Failed persistence returns
no accepted receipt or Current binding. Grouping submissions omit Current because this is a record entry.

Submission and presentation have distinct outcomes. A failed submission exits 1 with
`submission failed` on stderr and no acknowledgement on stdout. After successful
submission, both commands attempt exactly one JSON object:

- `Accepted: true`, `Receipt`, and `Directory` always identify acceptance.
- `View` contains the subsequent native grouping view when that read and context
  check succeed. This is not a global next-task selector.
- `PostSubmissionError` replaces `View` when the read/context check fails; no partial
  view is exposed. Stderr explicitly says submission was accepted and post-submission
  presentation failed, and the command exits 1.

Normal success exits 0. There is no legacy text response or compatibility output mode;
`respond` and `submit` differ in input convenience, not acknowledgement format.
A cancellation after output also exits 1 without emitting another acknowledgement.
Store-close or guard-release errors can likewise make the final exit nonzero after
acceptance. A nonzero exit therefore does not by itself mean the answer was rejected.

Receipt output is attempted once, not retried on a broken pipe or other output-device
failure. Delivery cannot be guaranteed in that case; stderr identifies acceptance
and the delivery failure when writable. Do not submit a changed answer after ambiguous
output. An exact retry retains existing replay semantics and may return a later Current.

## 5. Independently review the exact candidate

Use Current.Task.ID, Current.Task.Revision and Current.Evidence:

```sh
lsp-trace inventory assignment DIRECTORY RUN REVIEW_TASK REV EVIDENCE review --out review-001
```

Dispatch a separate reviewer execution with this short prompt:

> Read brief.md and packet.json. Independently review the exact candidate against
> code evidence only in packets, exported parts and native selections. Disclose
> unread scope and precise missing context; do not use outside-source fallback.
> Write the native Decision JSON to response.json. Do not repair the candidate or
> force approval.

Read complete candidate.json when present; otherwise retrieve and concatenate all
candidate native parts before deciding. Verify the Candidate ID against the packet
and receipt. The response is native `Decision` JSON:

```json
{"Candidate":"EXACT_CANDIDATE_ID","Approve":false,"Reason":"Source-qualified findings, actual coverage and unread limits"}
```

The parent wraps this object as Answer.Review, sets the actual reviewer execution ID
as Actor, and submits with the exact review Task/Revision. Alternatively, extract the
exact Reason string into a file and use the convenient `respond` input command:

```sh
lsp-trace inventory respond DIRECTORY RUN REVIEW_TASK REV REVIEWER_EXECUTION_ID revise CANDIDATE reason.txt
# Or approve, only for the reviewer's actual approval decision:
lsp-trace inventory respond DIRECTORY RUN REVIEW_TASK REV REVIEWER_EXECUTION_ID approve CANDIDATE reason.txt
```

A different Actor string is not proof of independence. Do not pass author private
reasoning, author reports, previous review conclusions or rejection history into the
independent reviewer. Packet review input remains candidate plus original evidence.

## 6. Correct or continue

A revise response returns Current with a higher-revision describe task and no candidate.
Read a fresh author packet (optionally export it). The correction author may read its explicit RejectionReading
selector for the last rejected candidate and feedback. Submit the corrected description,
then dispatch another independent review of the new exact candidate.

Approval returns Current.ReviewedRevision and Pending=false for that record. These are
protocol markers, not global completeness or production acceptance. Continue from the
existing paginated index for other records. Preserve analyzed-version, source-coverage
and provisional qualifications in any delivered inventory.
