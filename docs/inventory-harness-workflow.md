# Inventory harness workflow

The host starts independent savants once with a configured binary, user configuration,
inventory directory, stable worker identity, private work directory and explicit budget.
Each savant pulls and submits its own assignments; there is no parent dispatch per task.
The CLI is passive: it allocates persisted work, reads native selections, optionally
exports selected pages, and accepts fenced native answers. No model SDK, autostart,
daemon, execution API, central runner or batch API is provided. `respond --next` is
not implemented. Optional parent guidance is
[lsp-trace-retained-work](../cmd/lsp-trace/embedded-skills/lsp-trace-retained-work/SKILL.md),
retrieved with `lsp-trace skills show lsp-trace-retained-work` without configuration,
provider, store or workspace access. Workers use `inventory --help` and native handoffs;
parents must include the core's explicit launch constraints, especially staged grouping
and all-contributor independence. See the
[rule-location checklist](qualification/parent-retained-work-rule-locations.md)
for delivery gaps and unexecuted roles; this guidance does not establish native-only qualification.
Only snapshot format 6 is supported. Earlier snapshots are refused and remain untouched;
conversion and automatic reacquisition are not implemented.

**Packets and native selections ARE the sole code-evidence environment** for both
author and reviewer. Exported packet parts are permitted reading views. There is no
separate repository-access prerequisite, and exporting a bundle does not establish
evidence sufficiency or full coverage. URIs and source paths are locators, not
permission to read the filesystem. Do not fall back to a checkout, direct source
files, the raw artifact store, or prior semantic conclusions. This restricts agent
evidence access, not the native CLI reader's internal access to retained source
objects. It is an operating contract, not an agent security sandbox.

## Host preparation: independent retained owners

Before starting savants, the authorized host captures and initializes separately:

```sh
"$BIN" census capture "$SCOPE" "$CAPTURE" --queries queries.json
"$BIN" inventory start "$CAPTURE" "$DIR"
# Explicit selected-source subject mode, without numerical partitioning:
"$BIN" inventory start "$CAPTURE" "$SUBJECT_DIR" --subject "$OCCURRENCE"
```

The query plan, not all symbols in selected files, defines the community root denominator.
Actual numerical membership controls community tasks. Every seed has an accounting row;
unresolved roots and support-only groups do not become descriptions. Insufficient grouping
returns a precise failure with no synthetic singleton tasks. Subject mode accepts repeatable
exact occurrence tokens, rejects duplicate canonical subjects, and permits an explicitly
chosen readable conflicting extent. No standalone grouping command or `--structure`
inventory adapter exists.

Startup reads `capture.json` once, then inventory retains the exact immutable reference
and compact capture detail. Reopen freshly recomputes against that reference, independent
of mutable manifests. Source files may be deleted while the retained Git repository and
objects remain available; no source copies or workspace fallback are used. Separate Git
directory layouts and complete workspace-directory deletion are not qualified by this
integration. Start/read need configured `artifact_store` and local Git, not a provider.

This is a working implementation candidate, not combined acceptance or full legacy-suite
migration. Existing directories are never overwritten or migrated. Preparation is host
authority, not implicit savant permission. See [retained owner contracts](retained-owners.md).
The legacy refactoring/structure routes remain separate and unchanged.

## Minimal path: claim, read, respond, retain receipt

Use the host's absolute executable path as `BIN`, authorized inventory as `DIR`,
and stable worker identity as `WORKER`. Save the unique `REQUEST`, optional exact
`--task` target, and command bindings **before invoking**. The CLI does not persist
that local journal for you.

```sh
"$BIN" inventory read "$DIR" --worker "$WORKER" --request "$REQUEST" --out claim-001
# Read claim-001/brief.md, then its relevant part files and complete candidate.json
# for review. No Python decoder or redundant initial assignment export is needed.
# Follow the brief's assignment --out continuation only if more context is needed.
"$BIN" inventory respond "$DIR" "$RUN" "$TASK" "$REV" "$WORKER" describe response.json --assignment "$ASSIGNMENT"
# Retain and inspect Accepted, Receipt and Directory; review uses approve/revise below.
```

Take `RUN`, `TASK`, `REV`, and `ASSIGNMENT` from `claim.json`, never guessed values.
Save exact response bytes before responding. A delivered page is not evidence read;
reading it does not by itself establish sufficiency. Select claim-critical context,
qualify unread scope, and stop rather than force an unsupported answer.

### Optional saved-packet metadata inspection

For an existing local Python, this bounded metadata view validates the saved envelope;
it is not semantic reading or candidate-completion proof. Read exact part files for
content; never parse a truncated tool display or fetch again just to recover saved metadata.

```sh
python3 - "$BUNDLE/packet.json" <<'PY'
import json, sys
try:
    with open(sys.argv[1], encoding="utf-8") as f:
        p = json.load(f)
    task = p["Packet"]["Task"]
    if "View" in p or task != p["Selection"]["Packet"]["Task"]:
        raise ValueError("wrong envelope or task binding")
    result = {"Run": p["Run"], "Status": p["Status"],
              "Task": {k: task[k] for k in ("ID", "Kind", "Revision", "Evidence")},
              "Next": p["Page"]["Next"]}
except (OSError, ValueError, KeyError, TypeError):
    sys.exit("expected packet.json: complete native Selection + flattened View; check saved file/envelope")
print(json.dumps(result))
PY
```

## 1. Acquire work explicitly

```sh
"$BIN" inventory read "$DIR" --worker "$WORKER" --request "$REQUEST" [--task TASK_JSON] [--size N] [--out NEW_DIRECTORY]
```

The bracketed options are optional syntax, not literal shell text. Omitting `--out`
preserves ordinary native JSON. With `--out`, stdout still contains exactly one
native work response; files use that same single selected ReadOperation, not a
second read or admission. The native response remains authoritative, not a filesystem
ledger. Output paths and `--size` are presentation only and are not part of native request identity.

Optional `--size N` selects up to N exact native parts for a describe/review claim,
not a byte/context quota. Omission preserves three author or four review parts.
Explicit claim sizes must be positive integers in the platform `int` range; duplicate,
missing, malformed, zero, negative and overflowing values fail before admission or
claiming. This reuses assignment numeric parsing; existing `assignment --size 0`
still means default. There is no added fixed maximum quota. Grouping, no-work and
inactive replay harmlessly ignore a valid size and never fabricate packets.
Retrying the same worker/request/target with a different size (and an unused `--out`
when exporting) recovers the same claim/disposition, not another task. The returned
Selection, single native View, packet, manifest and generated continuation agree;
`request.json` retains only identity bindings, not delivery preferences.
For example, append `--size 12` to the claim command to request a larger first page.

The output must not exist and its parent must exist. A temporary sibling is prepared
before acquisition, so obvious invalid/existing destinations cause no persisted claim
mutation. This is not a race, permissions-after-preflight, disk-space, crash, or power-loss
guarantee. Publication rechecks the destination and never overwrites a known destination;
no merging or magical reuse of a partial folder. Ordinary failures clean up the temporary
sibling. Hostile filesystem races are outside this local export contract.

Every published claim bundle contains:
- `request.json`: schema `lsp-trace.inventory-claim-request.v1`, with `Schema`,
  `Directory`, `Binary` (the running executable's absolute path), `Worker`, `Request`,
  and optional `Target` (the exact Task). It contains no copied environment or credentials.
  This is replay metadata, not an executable command, authentication, or a durable journal.
- `claim.json`: full native work JSON, matching stdout on successful publication.
- `brief.md`: selected role/reading guidance or a short actual disposition.

Packet claims also contain `packet.json`, `manifest.json`, exact `part-*.bin`, and
`candidate.json` only when the complete exact candidate is on the delivered page.
Grouping remains legitimate automatic work: `grouping.json` preserves the returned
View, including readable grouping content and native qualifications; the brief gives
proposal/review instructions. No packet is fabricated and eligibility is not filtered.
Waiting/blocked/complete and inactive replay have only the request, claim and brief.
A failed packet read likewise invents no packet.

After commit, publication failure exits 1 with a separate `BundleError` field and
explicit stderr diagnostic; the native committed response is still attempted once on
stdout. `PostAssignmentError` remains the selected-read failure field. Cancellation,
write/rename failure or broken stdout never rolls back the claim. If output is ambiguous,
retry the **same worker/request/target**; use a new unused output destination if necessary.
The retry recovers the original native disposition (or that claim's current inactive
status), never an extra task. A published bundle may already exist even if stdout failed.
Until publication succeeds, `request.json` is not available as a recovery record:
persist-before-invocation remains the caller's responsibility. No new local journal
or crash-recovery promise is introduced.

The JSON result contains `Run`, `Directory`, `Worker`, `Request`, `Disposition`, and,
when allocated, `Assignment`, `Selection` and native `View`. Assignment contains the
fence ID, nonce, request/worker, full Task, optional Target, original Outcome/Reason,
allocation position At, and mutable Disposition.
The claim is persisted before its packet is read. Ordinary reads and `assignment`
only select evidence: they never acquire more work. Use the existing index for progress:

```sh
lsp-trace inventory read DIRECTORY '{"Index":{"Size":8}}'
```

Use the allocation's exact Assignment.Task and Assignment.ID for execution. Follow
native Page.Next with the same selector as Page.After for more evidence; do not call
acquisition to paginate. Page-local Next is not completion. Do not launch census again.

`assignment` is actionable; `waiting` means all globally unfinished tasks are in flight;
`complete` includes grouping approval; `blocked` identifies terminal run state or a
worker that cannot independently review the remaining candidates. Grouping is offered
only after pending descriptions/reviews finish and uses the existing Grouping view.
A retry of an allocated request returns that same claim, including `completed`,
`released`, `canceled`, or `superseded`. Successful waiting/blocked/complete results
are also persisted and reserve the request ID: exact retry returns the original
outcome/reason, not a new selection. Use a new request for a later poll or new work.
Request IDs are unique across workers within a run; conflicting worker, target or
targeting-mode reuse fails. Busy, parse and precommit errors are not successful
outcomes. No automatic timeout exists.

### Deliberate post-approval correction

```sh
# Copy the full current Task from Index or Receipt.Current into CURRENT_TASK_JSON.
"$BIN" inventory read "$DIR" --worker "$WORKER" --request "$REQUEST" --task "$CURRENT_TASK_JSON" --out correction-001
```

`--task` accepts inline JSON with exactly the existing Task fields: `ID`, `Kind`,
`Revision`, and `Evidence`. Supported kinds are `describe`, `review`, `group-propose`,
and `group-review`. An approved record retains its next describe revision for deliberate
correction. Wrong/stale bindings on a ready run fail before recording success. The
targeted request acquires an ordinary exclusive claim and returns the same native
packet for record work or Grouping view for grouping work. Default acquisition never
automatically reopens approved records. An active targeted correction counts as unfinished work and gates
new grouping allocation; another request for the same active target returns waiting.
A targeted waiting retry stays waiting after release—use a new request to try again.

The correction is submitted through ordinary fenced respond/submit, independently
reviewed, and regrouped through the existing lifecycle. Description transitions
supersede obsolete in-flight grouping claims; those requests return `superseded`,
with no executable selection. Accepted submissions/receipts are not erased.

### Exact targeted grouping

First obtain current grouping metadata without allocating a claim:

```sh
"$BIN" inventory read "$DIR" '{"Grouping":true}'
```

This read returns a flattened View: use `Grouping.Task` and `Grouping.Candidate.ID`;
`grouping.json` uses the same paths. Acquisition responses and `claim.json` wrap View:
use `View.Grouping.Task` and `View.Grouping.Candidate.ID`.
Copy the complete `Grouping.Task` object from the saved ordinary read into
`CURRENT_TASK_JSON`, preserving all four Task fields: ID, Kind, Revision and Evidence,
and use the same `read --worker --request --task` command above.
Do not acquire a claim merely to obtain pre-claim metadata.
Ordinary acquisition without `--task` remains supported. Targeted grouping selects
only that exact task under ordinary eligibility: pending record work and active
record corrections gate new grouping claims. It does not reopen approved grouping
merely because a next `group-propose` Task is displayed. Review must bind the current
candidate ID from the appropriate envelope above; historical and superseded proposals
are not current work.
Use native `submit` with Answer.Grouping for a proposal, or Answer.Review (or existing
`respond approve|revise`) for review, always with the exact claim fence and worker.

Worker/request/full target and ordinary-versus-targeted mode are immutable retry
bindings. Changing any under the same request fails; exact retries recover the original
assignment or its current inactive disposition even after later revisions. Competing
claims return persisted waiting; ineligible current authors receive persisted blocked.
These are successful recorded no-work outcomes, unlike invalid/stale ready-run errors.
Non-ready runs retain their existing recorded blocked behavior. Neither mode bypasses
the current-author native exclusion or the stronger all-contributor procedural
independence requirement described below. Description transitions supersede active
grouping claims; completed/released/canceled/superseded history remains admissible
against the submission prefix at allocation, not the latest grouping task.

Targeted grouping uses existing snapshot format 5 and the existing Task/claim fields;
no format change or migration is introduced.

Fence IDs bind immutable run/nonce/request/worker/full Task/allocation position/target/
original outcome data with the existing digest helper. Disposition is separate so
release/completion can advance without changing identity. This detects inconsistent
rebinding at admission, not wholesale hostile-history replacement or authentication.

```sh
"$BIN" inventory release "$DIR" "$RUN" "$ASSIGNMENT" "$WORKER"
```

Release requires the exact active ID and worker. Its pending task becomes eligible
again with a new fence. Old responses cannot advance it. Cancel invalidates all active
claims. CLI contention may return `snapshot busy`; retry the same request after the
other mutating command finishes. A crashed command guard requires operator-established quiescence
before removal; claim release is a separate explicit operation, not guard deletion.

The writer guard covers only mutations, starting **before reopen** and lasting through
receipt output: worker/request reads (including waiting/blocked/complete outcomes and
retries), release, respond, submit and cancel. Ordinary reads, assignment display or
`assignment --out` export, browse, export-references and offline relationship questions do not
acquire or remove that guard. Assignment export writes only its requested new export,
not inventory state.

Each read command fully admits one coherent published snapshot, then uses that same
in-memory snapshot for all of its selections. Ordinary read, assignment/export, browse,
and export-references hand off that admission to one selected delivery; worker/request
read does so only after persisting its claim. Semantic/numerical admission is reused
only when the entire admitted state is unchanged or differs solely by one appended
successful active claim. Exact successful claim retries remain eligible because they
do not change state. Description/review submissions, release, cancel, persisted
waiting/blocked/complete outcomes, and any other state change fall back to ordinary
full admission when the selection requires it. Acquisition/partition artifacts
and all resolved global dependencies are freshly rechecked before evidence delivery;
metadata-only selections retain their ordinary metadata validation behavior. Selected
source identity, length, digest and range checks remain fresh. Missing/corrupt dependencies
between reopen and delivery still fail. This is not an atomic filesystem view: a change
after an object's check has the same limits as an ordinary read.

The explicit library API is `ReopenReferenceReadContext`, returning an Owner and a
one-shot `ReadOperation`. Its `ReadContext` consumes the handle on success or error;
reuse returns `ErrInvalid`. The originating context must remain live. Current task,
candidate and claim state is replayed from Owner; the retained snapshot is only a
comparison fence, never an authority source for delivery. Ordinary
`ReopenReferenceContext` and `Owner.ReadContext` stay fresh across separate calls;
submission/review and multi-selection relationship questions do not use the handoff.

A concurrent writer can make a read's view older than the latest publication;
reads do not refresh mid-command or write state
back. Full snapshot/replay/source validation is unchanged. Writers still serialize
reopen plus mutation, so a later writer starts from its predecessor's committed state.
Publication stages a complete file and renames it; there is no cross-process CAS,
power-loss durability or hostile-filesystem guarantee. On Windows an open snapshot
reader may prevent replacement: the write reports failure without accepting the
mutation and can be retried after the reader closes. Filesystem/platform errors are
not hidden by retries or treated as successful publication.

If packet delivery fails after allocation, JSON retains Assignment and Selection with
`PostAssignmentError` instead of View, and exits 1. Retry the same request to recover
or release. Output-device failure can prevent acknowledgement delivery, so do not
invent a new request after ambiguous output. Claims/requests are correlation fences,
not secrets or proof of independent execution.

## 2. Read a bounded author assignment (optional export)

Read the claim bundle's brief and relevant files first; do not export the initial page
again. A packet-native savant may instead consume returned Selection/View directly.
`inventory assignment` without `--out` displays escaped text; its existing optional
export is useful for continuation or selected context, not a new lifecycle.

```sh
"$BIN" inventory assignment "$DIR" "$RUN" "$TASK" "$REV" "$EVIDENCE" describe --after "$NEXT" --out author-next
```

`--size N` counts parts, not bytes; `--after TOKEN` continues the exact selection.
Omitted/null Members and Sections retain orientation with instructions/schema,
exact review candidate, overview, root-first bodies and full metadata. Its default
page reaches the first small root source section; large sections remain fragments.
Explicit non-null selectors (including JSON empty arrays) deliver only their stable union:
Members bodies first, then Sections in caller order, deduplicated before body
resolution. Duplicate Members are invalid; duplicate Sections and overlap deliver
once. No automatic member-info, instructions, candidate or default body prefix.
Explicit pages default to two parts. Supported sections: root, manifest, dependencies
with member sentinel `-`; member and member-info with exact IDs. Request member-info
for range/availability details. Keep selector order, duplicates and nil versus empty
exactly across continuation; arrays remain identity-bearing. Root-first is not
a project-ownership claim. RangeSource and range locators qualify what was captured:
a seven-byte identifier is not evidence that its enclosing definition was read.

The output directory must not exist; its parent must exist. Export writes a temporary
sibling and renames only after all files succeed. On ordinary failure there is no
complete-looking destination. Existing directories are never merged or overwritten.
Assignment export prints only a saved message; claim `read --out` still emits native JSON.

- `packet.json`: the unchanged native Selection plus View, including Task, candidate
  binding, member identities, selected parts and cursors. **Authoritative.**
- `brief.md`: native bindings, delivered instructions/schema and overview when present,
  partial-page warning and exact continuation command. Explicit evidence omits the
  orientation instructions/schema and candidate; bindings do not imply delivery.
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

The author reads its own saved bundle. For instructions/schema and the complete
candidate, start a fresh no-selector orientation for the same Task with an empty
cursor and follow that orientation's own Page.Next, separate from selected evidence.
The native orientation instructions carry the schema;
do not create a separate prompt-specific semantic envelope. Keep all useful distinct
evidence-backed invariants and questions within that schema, without a count cap,
padding or mandatory extra exploration.

## 3. Retrieve only claim-critical context

Every bundle is labeled **PARTIAL selected page**, even a terminal page: exhausting
one selection does not establish full evidence or semantic completeness. Packet.Members
retains full native ordered membership. Bodies absent from the page are NOT_DELIVERED,
not empty or unavailable. Follow the brief's continuation command into a fresh output
directory when needed; it preserves selections and uses the current Page.Next cursor.
Generated continuation quotes every shell argument and uses the actual running executable,
not a `lsp-trace` PATH assumption. If relocating the executable, use the host's explicit
absolute `BIN` with the identical arguments. No environment secrets are copied.
Do not reuse a cursor after a task transition or presentation revision. Orientation
retains root-first-packet-only-v4; precise-selection-v1 invalidates old explicit
additive-selection cursors without changing persisted format. Fresh admission is unchanged.
Assignment flags cannot originate empty arrays. Bundle helpers explicitly refuse
any non-nil empty selector before publication rather than generate stale continuation
flags. Use native JSON inventory read for those selections; that path emits JSON,
not a bundle and does not support --out.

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

CLI `submit`/`respond` hold the writer guard from reopen through acknowledgement and
use an explicit one-shot `SubmissionOperation`. An unchanged full snapshot may reuse
reopen's semantic/numerical admission, but the operation re-admits acquisition,
clears byte/source caches and accounting, rereads every resolved object in original
resolution order with identity/length/digest checks, and re-resolves the partition.
Current answer, task, worker, assignment, candidate, selected sources (including
mandatory/non-root/context members), replay and transition checks remain ordinary.
When a new submission reaches reference validation, any state change, including a
newly appended claim, requires full fresh admission; earlier refusals and exact
duplicate returns keep their ordinary ordering.

The first attempted submission consumes the handle even on invalid input, dependency
failure, duplicate or save failure. Origin and operation cancellation are checked
before commit; cancellation after commit cannot erase an accepted receipt. There is
no implicit read or retry. Public `Owner.Submit` still freshly admits each new
reference submission; ordinary start/reopen APIs have no cache. Exact accepted
retries retain their earlier no-write/no-dependency-check behavior on a retained
Owner, while CLI retry still must pass reopen. This is neither a filesystem
transaction nor cross-process CAS: external stores can change after their individual
checks, and cooperating-writer admission remains the host's responsibility.

Use the savant's stable, host-configured Worker, not a new execution label:

```sh
"$BIN" inventory respond "$DIR" "$RUN" "$TASK" "$REV" "$WORKER" describe response.json --assignment "$ASSIGNMENT"
```

Both `respond` and `submit` emit the same JSON acknowledgement, including
`Accepted: true` and Receipt.Current with the exact current Task and CandidateID.
`respond` accepts the convenient description/reason inputs shown above; `submit`
accepts a native Answer JSON file:
Answer.Description is a JSON-encoded byte slice (base64 in Go's native JSON encoding),
not an invented wrapper for semantic output. Set Actor to the stable claimed Worker,
or omit it and supply it as the CLI actor argument. Set Answer.Assignment to the
allocated fence ID; Actor must equal its Worker. The submitting savant constructs that
native Answer using a standard JSON encoder, preserving exact semantic bytes.

```sh
"$BIN" inventory submit "$DIR" "$RUN" "$TASK" "$REV" "$WORKER" answer.json
```

On success, acquire the next assignment with a new request ID. Receipt.Current is
useful progress metadata, not authorization to submit an unclaimed next task. Current is the **submitted record at response time**, not global Next
and not a historical transition receipt. Exact retries can therefore return a later
binding, including a correction task or reviewed marker. Failed persistence returns
no accepted receipt or Current binding. Grouping submissions omit Current because this is a record entry.

Submission and receipt delivery have distinct outcomes. A failed submission exits 1
with `submission failed` on stderr and no acknowledgement on stdout. After successful
submission, both commands attempt exactly one JSON object with only `Accepted: true`,
`Receipt`, and `Directory`. No implicit ReadContext or unrelated descriptions are
included. Read any subsequent context explicitly with a native selection.

Cancellation after Submit still attempts this accepted receipt, then exits 1 with a
post-submission context diagnostic. It cannot undo acceptance. Acquisition's separate
`PostAssignmentError` contract is unchanged.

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

Acquire with the independent reviewer execution's worker ID and a new request. Use
that claim's Task.ID, Task.Revision and Task.Evidence; the allocator may return another
pending task, so dispatch according to its returned Kind, never an assumed next record:

```sh
"$BIN" inventory read "$DIR" --worker "$WORKER" --request "$REQUEST" --out review-001
```

An independently started reviewer claims the review and follows these instructions:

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

The reviewer saves this object, wraps it as Answer.Review with its allocated Assignment
and stable Worker as Actor, and submits with the exact review Task/Revision. Alternatively, extract the
exact Reason string into a file and use the convenient `respond` input command:

```sh
"$BIN" inventory respond "$DIR" "$RUN" "$TASK" "$REV" "$WORKER" revise "$CANDIDATE" reason.txt --assignment "$ASSIGNMENT"
# Or approve, only for the reviewer's actual approval decision:
"$BIN" inventory respond "$DIR" "$RUN" "$TASK" "$REV" "$WORKER" approve "$CANDIDATE" reason.txt --assignment "$ASSIGNMENT"
```

A different Actor string is not proof of independence. Do not pass author private
reasoning, author reports, previous review conclusions or rejection history into the
independent reviewer. Packet review input remains candidate plus original evidence.
Native eligibility only excludes the current candidate author: earlier authors and
reviewers may claim corrected work. That is a known independence ceiling, not permission
to self-review through revision or identity rotation. Each savant uses its own history
to refuse work it authored, corrected or judged, deliberately releases such a claim,
and reports the need for an independent worker. Grouping views expose feedback/history;
that exposure does not establish independent review and must not become its evidence.

## 6. Correct or continue

A revise response returns Current with a higher-revision describe task and no candidate.
Acquire its pending correction under a new request, then read a fresh author packet
(optionally export it). The correction author may read its explicit RejectionReading
selector for the last rejected candidate and feedback. Submit the corrected description,
then leave the new exact candidate pending for another independent savant to claim.

Approval returns Current.ReviewedRevision and Pending=false for that record. These are
protocol markers, not global completeness or production acceptance. Continue from the
explicit acquisition loop for other records and grouping. To deliberately correct an
approved description, use the exact current Task with `--task` as above. Index cursors
bind global snapshot state; grouping and other global cursor rules are unchanged.
Packet cursors are task-local: they bind the run, full selected Task, selected candidate
and author-visible rejection, immutable acquisition/partition and selected source
bindings, exact member/section selectors, assembled section content/locators/record
spans, and active presentation. Unrelated claims, releases, descriptions and reviews
leave an unchanged selected packet's continuation valid, even though run-wide View
coverage/status can change. A selected-task transition or changed selected dependency,
selector or presentation makes an old packet cursor stale. Page size may change.
On stale cursors reread the exact current selected task from its start; do not reacquire
a different assignment merely to paginate. Existing cursors from the earlier global
packet fingerprint must be restarted; no compatibility decoder is provided. Preserve
analyzed-version, source-coverage and provisional qualifications in any delivered inventory.
