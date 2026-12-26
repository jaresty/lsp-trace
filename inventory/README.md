# Canonical inventory API — common new-run core

`lsp-trace/inventory` owns persisted common-run mechanics. Public preparation is
`census SCOPE DIRECTORY`; common continuation is `inventory read DIRECTORY` and
its assignment/respond/submit/browse operations. The directory contains only
`inventory.json`. Provider profiles use shared TOML; one
absolute `artifact_store` in normal user TOML selects existing ordinary evidence
storage for trace, saved inspection and inventory. A directory or serialized root
never selects evidence authority. CLI guards serialize reads and writes; independent
assignment work precedes coordinated exact-revision submissions. Moving the
snapshot alone does not make its evidence portable. See the [canonical directory workflow](../docs/inventory-directory-cli.md).

Legacy durable startup/existing-store commands, source-start, retained-start,
file-based CLI continuation and manual artifact-root selection are discontinued.
There is no old-format migration or preparation-start import. The common snapshot
is saved before acquisition and can be read offline after failure/interruption,
without automatic reacquisition. MCP semantic-owner integration remains outside this path.

For current commands, exact JSON selections/encodings, author/reviewer handoffs and
stop conditions see [common workflow](../.pi/skills/lsp-trace-feature-inventory/references/common-workflow.md).
For support levels and proposed acceptance witnesses see
[reconciliation matrix](../docs/inventory-skill-reconciliation.md). These documents
are a first reconciliation checkpoint, not a delivered inventory or product acceptance.

## Source acquisition and internal retained adapters

Canonical census uses inventorySourceAcquire → provider.Acquire →
AcquireMixedScopeWithBoundary, then ReferenceBatch/NewReference in this existing
owner. Resolution batching preserves the whole logical scope, CENSUS_FRONTIERS_V1 /
CENSUS_EVIDENCE_V1, occurrence weights and source membership. Result-payload evidence
is not relabeled as native wire records. The CLI holds writer admission across
startup, cleanup and output. CurrentRun exposes only the admitted saved identity.
The unused PreparationBatch/NewPreparation detour and its native inventory origin
have been removed; source-reference startup remains the single canonical owner.

The internal `RetainedBatch(ctx, raw)` adapter is **strict provider.Record decoding
followed by SourceBatch**, not OpenMixedSeal or a mixed-collection v1–v4 adapter.
It has no public retained-start dispatcher. Embedded `New`/`NewRetained` and
retained adapters remain library mechanisms, not competing CLI workflows.
Neither source acquisition nor these adapters authenticate a producer, manufacture
missing records, or migrate a legacy store. Structural nominations remain scoped
and provisional; exact selected source and raw candidate bytes retain their existing
common-owner rules.

## Owner and lifecycle

A host constructs `New(snapshotPath, Acquire)` with an existing parent directory
and keeps one live `Owner`. `Start(ctx, Scope{Roots: ...})` persists acquiring state
and invokes the adapter once asynchronously. Adapters must honor cancellation,
return stable original evidence, and may return verified partial evidence with an
error. No automatic acquisition retry or context-derived deadline is persisted.
`SourceBatch` projects provider evidence; validation checks internal consistency,
not independent source authentication.

`Submit(ctx, run, task, revision, Answer)` binds exact current task/revision and
trusted execution-derived Actor. Description bytes satisfy the shared native
semantic JSON parser; Grouping bytes satisfy GroupProposal. Both retain exact
bytes. Reviews use `Decision{Candidate, Approve, Reason}`, not replacement views.
Distinct author/reviewer strings are checked, but a host must actually dispatch
independent executions; strings do not authenticate identity or semantic judgment.

Approval exposes reviewed content, not accepted feature truth. Rejection retains
exact candidate-bound feedback and advances author work. An optional description
task remains after approval; a submission is a correction requiring fresh review.
Previous reviewed content stays readable. Exact accepted retries return
`Duplicate=true`, including after reopen/cancel; conflicting retries return
`ErrStale`. Observe state after ambiguous output before an explicit exact retry.
Never reacquire to resolve uncertain submission outcome.

`Cancel(run)` stops active acquisition and persists canceled status without erasing
results. A persistence error can leave cancellation effective only in memory;
retry may save it. An uncooperative adapter cannot be forcibly killed by Go.
`Reopen(path)` verifies canonical encoding/digest, evidence/request identities and
accepted transitions. An acquiring snapshot is saved as interrupted, never replayed.
The prior owner must have stopped before reopen. No operation adds acquisition to
an existing run.

## Read contract

Nine exclusive Selection modes return detached data:

| Selection | Content and bound |
|---|---|
| `{}` or Index | API default: one metadata-only evidence/task entry. Index pages have no source/request/answer bodies. |
| Coverage | Pages original run-level accounting ranges, not inferred item-to-range associations. |
| Evidence | Explicit original source/trace/request, task, current candidate and last reviewed bytes for selected references; not paginated. |
| Rejection | Latest rejected Candidate plus exact Decision for one record, source-free and separate from approval; nil if known and never rejected. No general item history navigation. |
| Reviewed | Exact last-approved description bound to evidence/candidate/authored revision, with body-free source locator and current task/pending state; whole description, no pagination or hard byte bound. |
| Packet | Current task-bound ordered instruction/evidence parts; see adapter distinction below. |
| Grouping | Current groups, unassigned descriptions, proposed exact bytes/decoded proposal, feedback, superseded proposals, staleness and approved history, **all in one response**. |
| GroupIndex | Row-paginated current group headers, member Reviewed bindings, then unassigned Reviewed bindings; no descriptions, proposals, feedback or history. |
| Structure | Original structural nominations/carrier and source payload when present, not semantic acceptance; not paginated. |

Bare `inventory read DIRECTORY` returns the saved Run and one metadata entry;
grouping is included only when run-wide pending descriptions reach zero. `{}`
explicitly selects metadata. Page size zero
means one entry/range/part/row; positive sizes are navigation choices, not quotas.
`Page.Next` is an opaque string continuation. Index/coverage/group-index cursors bind state
and mode; packet cursors also bind exact task and selection. Changed state returns
stale, malformed/wrong-mode cursors invalid. An unchanged reopen or identical retry
preserves revision. Empty Page.Next only ends that collection. `Next` names work
within the selected page/content; it does not summarize all work.

Every view's Coverage is run-wide. `Coverage.Pending` counts description work;
consult Grouping for grouping work or GroupIndex.Pending for its pending disposition.
Status `reviewed` means all acquired items have approved descriptions and grouping
is reviewed, nonstale and without pending
correction; it does not establish complete source coverage or product acceptance.
All-unassigned grouping is valid. Failed/interrupted/canceled states retain partial
outcomes and issue no work. Original missing accounting is not observed empty.

## Human-readable browse

```text
lsp-trace inventory browse DIRECTORY RUN [list] [--size N] [--after TOKEN]
lsp-trace inventory browse DIRECTORY RUN show EVIDENCE CANDIDATE REV
```

`browse` is an explicit presentation command, not a new API selection mode. Omitted
`list` defaults to one **20-row** GroupIndex page; `--size 0` preserves the API's
one-row meaning. Negative or overflowing sizes, unknown/repeated flags, malformed
arguments and empty/invalid UTF-8 bindings are rejected before snapshot admission.
`show` requires the exact evidence reference, approved candidate ID and nonzero
uint64 **authored** revision; it does not use a row number, label, current task
revision or description digest. Arguments are never read from stdin. API validation
still determines whether a cursor/binding is valid or stale for the opened run.

List shows run/status/failure, last-approved grouping identity (or null), stale and
pending flags, the exact qualification/delivery disclosures, page revision, global
row total, fetched row count and next token. Each row retains its kind and GroupID;
only headers have labels. Duplicate labels are not identities. Member-only pages
are not enriched by fetching another page. Member/unassigned rows include complete
Reviewed bindings and explicit show argument values. A continuation is displayed as
next-list argument values, **not an executable shell command**. There is no automatic
continuation, group filter, whole-group scan, fallback, history/deep read or source
resolution. Run a separate explicit command to continue or show a binding.

Show presents one complete last-approved UTF-8 description without schema inference,
JSON normalization or trimming. Its original byte length and SHA256 label refer to
stored bytes, **not the display**. All body-free Source locator fields, evidence and
candidate identity, authored revision, current Task/Pending/Next, run status/failure,
disposition and exact qualification/delivery are displayed. It is not current group
membership; separate discovery/show commands do not form an atomic snapshot. Pending
or rejected corrections retain the old approval; replacement approval makes the old
binding stale. Canceled runs remain readable without issuing work.

This is **presentation, not exact transport**. Metadata is single-line ASCII-quoted,
including Unicode format/control characters and line separators. Description blocks
preserve original LF/TAB and whitespace, double literal backslashes first, then
escape other controls, format characters and U+2028/U+2029. The newline separating
the closing marker is explicitly not original content. Use unchanged `inventory read`
JSON with an explicit Reviewed selection for lossless bytes (base64 Description).
Browse diagnostics apply the same safe single-line quoting to arbitrary error/path
text; other CLI commands retain their existing error/JSON contracts.

Browse performs one selected read under the shared writer guard, held through all
output, including output failure cleanup. Reopen may persist interrupted acquisition:
this is **not strict no-write access**. Row pagination does not bound snapshot
loading, replay, hashing or memory, and show has no description byte cap. Review is
not semantic acceptance, and no aggregate inventory completeness is claimed.

`TestInventoryBrowse*` provides synthetic parser/presentation, separate-process
paging/correction/cancellation, writer/output-error and ordinary production-binary
checks using the supplied retained carrier. These are controlled mechanics tests,
not semantic approval or qualification of private snapshots.

## Worker assignment and response adapter

```text
lsp-trace inventory assignment DIRECTORY RUN TASK REV EVIDENCE describe|review [--size N] [--after TOKEN] [--member ID ...] [--section SECTION MEMBER ...]
lsp-trace inventory respond DIRECTORY RUN TASK REV ACTOR describe CONTENT_FILE|-
lsp-trace inventory respond DIRECTORY RUN TASK REV ACTOR approve|revise CANDIDATE REASON_FILE|-
```

`assignment` requires the complete exact Task from metadata Index; it never guesses
kind, scans tasks, or fetches another page. Default size is **8 native parts**;
explicit zero means one. Repeat member/section flags for retained claim-critical
selection; native validation preserves original membership and refuses unknown bindings.
Follow `Page.Next` explicitly with unchanged task/member/section bindings. A state
change can stale a task or cursor; rediscover rather than silently restarting.

The page presents native instructions, full selected part content, task/candidate
identity, provenance, ordered membership, coverage, delivery, exact section digest,
byte offset/total, fetched count and continuation. It uses browse's terminal-safe
presentation: Unicode body text and LF/TAB/whitespace remain readable, literal
backslashes double, other controls/format characters escape. Separator newlines
are not content; digests and byte counts refer to original bytes. No base64 decoder
or extra fixed-width chunk transport is needed. Metadata/references are locator
information, not delivered evidence. `AdditionalReading`, `SourceReading`, and
author-only `RejectionReading` remain explicit generic `read` selections. Reviewer
packets do not inherit prior feedback. Use `read` for exact machine transport.

Part count is **not a hard output byte bound**: native content chunks are retained,
metadata is uncapped and escaping adds bytes. No silent truncation is applied.
Snapshot loading/replay/hashing and response file reads remain whole-memory work.
Both commands share existing writer admission through output/error cleanup; reads
may persist interrupted state. No scheduler, provider, model, or new Owner is added.

`respond` reads the file or stdin without trimming or JSON-envelope construction.
Description must still satisfy the native semantic JSON contract. Review reason is
plain UTF-8 text, with nonempty and exact-candidate checks left to Submit. ACTOR is
supplied by the trusted host from the **actual execution identity**, never chosen
by worker content. Distinct strings alone do not prove independence. The host must
run author and reviewer separately. Output is only run/status and receipt identity,
revision and duplicate status, not bodies/history. Exact retry/conflicting retry
and ambiguous-output rules are unchanged.

A worker that cannot finish reports **NEEDS_EVIDENCE** plus exact missing locators,
or **BLOCKED** plus the blocker, directly to its parent/host. Do not call `respond`
for these outcomes: they are not persisted Answer states or fabricated revisions.
The host decides whether to supply additional existing evidence or stop.

### Canonical host-operated exchange

These are syntax templates, not permission to acquire or a fixture recipe.
First provision the existing ordinary `artifact_store` in normal user TOML and
select the provider through shared configuration; see the
[configuration contract](../docs/inventory-directory-cli.md). With separate
acquisition authorization, prepare a new directory; for an existing run, begin
with read instead of reacquiring:

```text
lsp-trace census SCOPE DIRECTORY
lsp-trace inventory read DIRECTORY
lsp-trace inventory assignment DIRECTORY RUN TASK REV EVIDENCE KIND --size 8
```

Replace RUN with the returned Run. Copy TASK, REV, EVIDENCE and KIND from the
selected returned Task.ID, Task.Revision, Task.Evidence and Task.Kind. KIND is
`describe` or `review`, never inferred from an index position or a prior task.
Follow Page.Next explicitly; stop if there is no applicable current task.

Dispatch the complete assignment and selected evidence to the actual author.
For a describe task, after the author has prepared exact bytes under the native
instructions, the coordinator may submit:

```text
lsp-trace inventory respond DIRECTORY RUN TASK REV AUTHOR_ACTOR describe description.json
lsp-trace inventory read DIRECTORY
```

`respond describe` is root-only; when claim-critical context must be declared,
use `submit` with the actual ReferenceMembers rather than silently dropping them.
Read the successor Task and repeat assignment with its exact returned identity,
evidence, revision and kind. Only after its candidate exists, dispatch the review
assignment to a distinct reviewer, not the author's report. Bind CANDIDATE to the
returned candidate, and submit only the reviewer's actual decision:

```text
lsp-trace inventory respond DIRECTORY RUN TASK REV REVIEWER_ACTOR approve CANDIDATE reason.txt
# Or, for an actual revision decision:
lsp-trace inventory respond DIRECTORY RUN TASK REV REVIEWER_ACTOR revise CANDIDATE reason.txt
```

Actor values come from actual host executions. These templates do not establish
independent review, whole-inventory completeness or semantic acceptance. No
retired startup command, supplied classic collection, build or provider run is
part of this documentation correction.

## Flat current-group discovery

Use an explicit selection file, or stdin, through the unchanged generic CLI read:

```sh
printf '%s\n' '{"GroupIndex":{"Size":1}}' | lsp-trace inventory read DIRECTORY RUN -
```

`View.GroupIndex.Rows` is a flat typed stream: each approved group contributes one
`{"Kind":"group","GroupID":"...","Label":"..."}` header followed by its
members in approved order. A member row has `Kind: "member"`, `GroupID`, and
`Reviewed: {Evidence, Candidate, Revision}`. Unassigned rows follow all groups in
existing replay order and have `Kind: "unassigned"` and the same Reviewed binding,
with no GroupID or Label. Only headers carry labels. GroupID remains on every
member even when its page does not include the header. No embedded group,
candidate, proposal, description, feedback or history payload is delivered.

`Size` counts **rows**, not groups: a large group spans pages. Zero means one row,
negative sizes are invalid, and there is no new positive size cap. Continue with
`{"GroupIndex":{"Size":1,"After":"<exact Page.Next>"}}`; changing Size between
pages is supported. `Page.Total` counts the entire row stream. The distinct
`group-index` continuation binds the digest of the full persisted state, not just
group membership. Any accepted state change, including unrelated description work
or cancellation, invalidates it with `ErrStale`. Malformed or cross-mode cursors
are invalid. Exact duplicate acknowledgements and unchanged ready-state reopen
preserve it. `View.Next` is always nil for discovery, even when work is pending.

`LastApprovedGrouping` is null before any grouping approval; otherwise it contains
only the approved grouping's Candidate and authored Revision, never a pending
proposal's identity. `Stale` and `Pending` reuse existing grouping replay semantics.
Pending or rejected grouping corrections do not replace the approved stream.
Stale approved membership is suppressed, not exposed as current: current reviewed
descriptions become unassigned, including last-approved predecessors while their
corrections are pending or rejected. No approved grouping is a valid empty or
all-unassigned discovery. Approval of zero groups is valid; a zero-member group is
still invalid. Canceled runs retain discovery without issuing work.

For each member or unassigned row, use `Selection{Reviewed: row.Reviewed}` (JSON
`{"Reviewed": <the row's Reviewed object>}`) to retrieve the exact last-approved
description separately. **GroupIndex and subsequent Reviewed reads are not an
atomic membership snapshot.** A replacement approval can stale the binding;
grouping changes can alter membership without invalidating an unchanged description
binding. Recheck the discovery revision if a consistent membership view is needed.
`AdditionalReading` is exactly `Selection{Grouping:true}` for full grouping details.

Fixed Qualification and Delivery disclosures preserve PROVISIONAL, authority=0,
accepted=false, completeness=UNKNOWN, absence=PROHIBITED, and
ANALYZED_VERSION_UNVERIFIED. Unassigned is not absent; review is not semantic
acceptance. Omitted payloads are **NOT DELIVERED**, not absent or unavailable.
Shared run metadata, Coverage, detached cloning, existing selectors, API default
Index and writer admission remain; directory reading discovers metadata and only
includes grouping once pending descriptions reach zero. This is metadata
pagination, **not a hard byte or memory bound**: labels have no new cap, and
snapshot loading, full-state hashing, replay and accumulated history remain in
memory. This selector does not deliver an aggregate semantic inventory.

## Compact last-approved description

Use an explicit selection file (or `-` for stdin):

```sh
lsp-trace inventory read DIRECTORY RUN reviewed-selection.json
```

```json
{
  "Reviewed": {
    "Evidence": "sha256:<exact-evidence-id>",
    "Candidate": "sha256:<exact-approved-candidate-id>",
    "Revision": 1
  }
}
```

These are placeholders for the actual evidence reference, approved candidate ID
and **authored** revision, not the current task revision or description digest.
Obtain the binding from GroupIndex member/unassigned rows, an existing exact approval
handoff, or an explicit Evidence read's `Items[].Reviewed`; Index alone does not
supply the approved candidate ID.
The selection cannot be combined with another mode. Empty/malformed bindings,
unknown evidence and known evidence without an approval return `ErrInvalid`.
A candidate/revision mismatch on an approved record returns `ErrStale`, including
an older approval after an approved replacement. There is no approval-history lookup.

`View.Reviewed.Description` is the whole exact submitted `[]byte` value (base64 in
JSON), preserving whitespace and Unicode. `Candidate`, `Revision`, `Bytes` and
`SHA256` identify the approval and content separately. `Task` and `Pending` describe
current work: pending or rejected corrections do not replace the last approval.
`Disposition` explicitly says last-approved description, **not group membership**.
The existing run-wide metadata and selected-content `Next` semantics are unchanged.
Canceled runs retain this read, with no `Next`; unchanged reopen preserves it.

`Source` is an explicit body-free allowlist of source identity/provenance: version,
IDs, URI, source digest/revision, privacy, workspace, session/generation, document
version, position encoding, symbol ID, display/selection ranges and claim ceiling.
It is not an embedded SourceUnit, raw request or open-ended metadata envelope.
`Qualification` remains provisional, authority=0, accepted=false,
completeness=UNKNOWN, absence=PROHIBITED and ANALYZED_VERSION_UNVERIFIED; review is
not semantic acceptance. `Delivery` labels source bodies, request transport,
trace, shared context, detailed gaps and facet observations **NOT DELIVERED**, not
absent or unavailable. `AdditionalReading` is exactly an Evidence selection for
this reference and retrieves the retained originals without acquisition.

Compact here means omission of evidence payloads, **not a hard byte bound**.
Description and metadata have no new size caps, and this slice has no pagination.
It does not bound snapshot loading/replay, deliver a readable aggregate inventory,
change Grouping, relax claim-critical evidence reading, or establish semantic
sufficiency. CLI reads still take the existing writer guard: this is not strict
no-write access. Use an explicit Grouping selection when the complete aggregate
is needed; the directory default is metadata discovery.

## Packets and exact bytes

Current source-reference packets preserve the selected root, original units and
complete membership. Explicit Members/Sections select retained context; root,
manifest and dependencies remain mandatory. Root/manifest/dependencies precede
selected body/info pairs. Dependency operations are section/member pairs, not CLI
commands. Unknown bindings are refused. Selection does not make one feature per
file or establish semantic completeness.

Historical MIXED_FOLDER and V3/V4 carrier contracts do not create public startup
routes. The internal retained adapter is the strict provider.Record → SourceBatch
mechanism described above, not a classic mixed-collection importer. Use the
[common workflow](../.pi/skills/lsp-trace-feature-inventory/references/common-workflow.md)
for current selected-reading instructions.

Review packets bind exact candidate ID/author/revision/digest/length and original
evidence. They omit author instructions/reports/rejection feedback. Author packets
expose `RejectionReading` explicitly; feedback is not automatically in parts.
`AdditionalReading` retrieves original retained evidence; `SourceReading` retrieves
existing source payload. Neither acquires new evidence. Unsupported contracts fail
without guessed conversion. Canceled runs reject task packets; Evidence, latest
Rejection, compact Reviewed and GroupIndex selections stay readable.

Packet parts carry section/member, status, content path, section digest, offset and
total. Content is `[]byte`, hence base64 in JSON; concatenate decoded section parts
without separators. Parts are split at 16384 content bytes/1000 lines; response
metadata is not capped. MIXED_FOLDER empty bodies are EMPTY, missing/null/gapped
bodies UNAVAILABLE; retained adapters preserve their original statuses. Empty is
not unavailable or absence. Read every selected claim-critical part completely;
integrity is not comprehension. If complete selected reading cannot fit, stop and
name the missing capability rather than silently use a full dump.

Common Grouping is not aggregate-paginated; legacy aggregate-view is discontinued
and is not a reader for common snapshots. Grouping exposes
exact base64 Description bytes and
readable Content projections (not byte-exact formatting). Current Groups and
Unassigned partition current reviewed IDs. Description changes supersede pending
group proposals and can stale approved membership. Stale groups appear in immutable
History, not current Groups; current reviewed content remains Unassigned. Fresh
proposal/review is required. Group membership/shape validation cannot establish
purpose or semantic identity.

## Persistence and operating limits

Accepted changes replace an ordinary JSON snapshot via a same-directory temporary
file and rename. Failed saves do not accept semantic submissions. This is not an
append journal, tamper-resistant store, fsync/power-loss guarantee, database or
migration system. Snapshot load/replay and backing evidence verification happen
in memory; pagination does not bound that work or accumulated history.

The API supplies no cross-process locking. The CLI adds a nonwaiting exclusive
`<canonical-snapshot-path>.inventory-writer` guard spanning reopen, validation,
commit and output. Relative/ordinary symlink aliases share admission; this is not
a hostile-filesystem or hard-link-alias guarantee. Reads participate because
Reopen may persist interruption. **Offline does not mean no-write.** A crash may
leave a guard; no age/TTL takeover is provided. Manual recovery first establishes
all owners stopped. Commit may precede output failure. During guarded startup,
external CLI read/cancel may be busy; caller context cancellation is the active
path, with provider retirement before admission release.

A human-readable aggregate common consumer view and strict no-write reading remain
unresolved product decisions; explicit browse presents a GroupIndex page or one
compact Reviewed description, not a combined aggregate. GroupIndex supplies paginated
membership metadata and bindings, not a hard-bounded aggregate description view.
Canonical source acquisition and same-directory offline continuation are supported;
legacy retained-start and aggregate reading are not alternatives. No large-run performance,
production selectivity, independent model judgment or whole-inventory acceptance
is claimed here.

## Historical retained-start witnesses (not current CLI instructions)

The names below identify historical controlled tests and prior claims. Some still
exercise retired syntax; they were not run or migrated in this DOCONLY correction
and do not establish current dispatcher availability.

`TestInventoryRetainedOnlyConsumerLifecycle` builds and executes the ordinary CLI
in separate processes with the synthetic carrier's source workspace unavailable,
provider/model executable sentinels on PATH and no startup injection. It checks
unchanged input digest, fixture projection correspondence, paged exact selected
root/member bytes, separate-process exact-candidate rejection/correction/approval,
reopen, retry and grouping. This is controlled review mechanics, not semantic quality.
`TestInventoryRetainedStartRejectsInvalid`, `TestInventoryRetainedAdmissionCancellation`,
`TestRetainedBatchValidation`, `TestRetainedBatchRejectsCarrierCorrespondence`,
`TestRetainedBatchOwnerReopenScope` and `TestRetainedUnboundedFormatter` cover strict
input refusals, recomputed scope/coverage/payload/source/policy correspondence,
writer conflict/no overwrite, cancellation, checksum-recomputed snapshot tampering
and the unchanged legacy formatter bound versus the unbounded common formatter.
`TestInventoryProductionDependencyBoundary` excludes displaced owners, worker and
catalog from the new route's import closure. Existing targetpacket/publication/runtime
chains remain extraction debt. None of these tests accepts feature meaning.

## Earlier witnesses and qualifications

Current source contains `TestLifecycle`, `TestReadIndexPaginationReopen`,
`TestReadCoverageSummaryAndExplicitPages`, `TestPacketNativeAssignment`,
`TestRetainedPacketAdapter`, `TestRetainedExactRevisionCorrection`,
`TestRejectionReadIsolationAndCancellation`, `TestReviewerSelectedEvidenceWitness`,
`TestGroupingCurrentMembershipCorrection`, and `TestGroupingExactRevisionAndRejection`.
These names identify inspectable controlled mechanics tests; none was run for this
documentation checkpoint. Retained reviewer subprocess checks are protocol evidence,
not independent LLM semantic acceptance. Historical retained-start witnesses do
not restore its dispatcher. Current public preparation uses census SCOPE DIRECTORY;
current controlled source-reference witnesses are documented in the common
workflow. The older test list above remains historical rather than new qualification.

No budgets, grants, deadlines, leases or custody machinery become new common-product
design authority. The retained-workflow reference is a retirement notice, not
permission to execute its historical startup, reading or review commands. Structural communities, CALLS overlap, names and capture co-membership
are nominations only. Preserve exact evidence, qualifications, uncertainty,
correction lineage and independent semantic review; external acceptance remains
separate.
