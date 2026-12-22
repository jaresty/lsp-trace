# Canonical inventory API — common new-run core

`lsp-trace/inventory` owns persisted common-run mechanics. The public CLI supports
**source acquisition** with `inventory source-start SNAPSHOT SOURCE_JSON` and
**supplied retained evidence** with `inventory retained-start SNAPSHOT RETAINED_JSON`,
followed by the same read/submit/cancel lifecycle. Only source-start launches a
provider. MCP is not integrated. The separate legacy `census durable start-retained`
route remains supported with its own task/work, selective V4 record-packet, bounded
aggregate-view and exact-candidate review contracts; see the
[active retained workflow](../.pi/skills/lsp-trace-feature-inventory/references/retained-workflow.md).
Do not silently switch runs or migrate stores. Batch3 deletion remains on HOLD
pending independent replacement review and an explicit later removal decision.

For current commands, exact JSON selections/encodings, author/reviewer handoffs and
stop conditions see [common workflow](../.pi/skills/lsp-trace-feature-inventory/references/common-workflow.md).
For support levels and proposed acceptance witnesses see
[reconciliation matrix](../docs/inventory-skill-reconciliation.md). These documents
are a first reconciliation checkpoint, not a delivered inventory or product acceptance.

## Supplied retained input contract

```sh
lsp-trace inventory retained-start /existing/parent/new-snapshot.json /supplied/mixed-collection.json
```

`RETAINED_JSON` is the **exact canonical mixed-collection carrier**, including its
trailing newline: the versioned `censusacquisition.MixedCollection` encoding accepted
by `OpenMixedSeal` (v1–v4 schema dispatch), then the existing V2 grouping policy and
selected-root correspondence validators. The producer/export is an existing native
mixed-seal producer's `MixedSeal.Bytes()` / exported `mixed-collection.json` (including
a previously supplied file used by legacy pinned startup). This command does not
restore retired acquisition/export commands or open a legacy store. The checked-in
synthetic example is `cmd/lsp-trace/testdata/inventory-grouped-native.json`.

No wrapper is added: legacy `{pinned_seal: ...}` requests, publication receipts,
arbitrary `Batch` JSON and provider-record JSON are **not** accepted. Current common
source-start retains `provider.Record` through Structure/Source reading; it does not
export a native mixed seal. These result-payload records cannot be converted into
original native wire proof. No automatic source-record conversion or legacy-run
migration is implemented. Structural support for schema versions is not qualification
of every historical producer or variant.

API: `scope, batch, err := inventory.RetainedBatch(ctx, raw)`, then
`inventory.NewRetained(path, func(ctx context.Context, _ inventory.Scope) (inventory.Batch, error) {
return batch, ctx.Err()
})` and `owner.Start(ctx, scope)`. Keep one live owner, honor context cancellation,
and observe readiness before use. The adapter itself has no lifecycle or filesystem
access. It validates strict UTF-8/canonical JSON, duplicate/unknown fields, version,
source identity/content, native payload/result/discovery/scheduler correspondence,
and structural policy via existing pure methods. Coverage, root assignments, V4
untimed requests and shared context/index are derived, never trusted as input.
The common owner persists the retained-start origin separately from the batch. On
reopen a ready retained-start run must still have its native carrier and matching
scope and derived batch. This checks consistency, not authenticity: a writer able
to replace the snapshot can also rewrite the origin and digest. Input validation
precedes CLI admission; malformed inputs create no run.

Original carrier bytes remain in `Structure.Native`; exact selected source and raw
candidate bytes survive snapshots. Original sources may be absent. There is no
source lookup, provider/model execution, custody owner, authenticated producer claim,
new byte admission quota, private-path policy, lease or persisted deadline. Historical
limits in supplied evidence remain observations, not new-run execution authority.
The destination parent must exist and the snapshot must be new; ordinary CLI writer
admission applies. Retained-only is not no-write or semantic acceptance.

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

The generic `inventory read` default without a selection file is **Grouping**, not `{}`. Page size zero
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
lsp-trace inventory browse SNAPSHOT RUN [list] [--size N] [--after TOKEN]
lsp-trace inventory browse SNAPSHOT RUN show EVIDENCE CANDIDATE REV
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
lsp-trace inventory assignment SNAPSHOT RUN TASK REV EVIDENCE describe|review [--size N] [--after TOKEN] [--member ID ...] [--section SECTION MEMBER ...]
lsp-trace inventory respond SNAPSHOT RUN TASK REV ACTOR describe CONTENT_FILE|-
lsp-trace inventory respond SNAPSHOT RUN TASK REV ACTOR approve|revise CANDIDATE REASON_FILE|-
```

`assignment` requires the complete exact Task from metadata Index; it never guesses
kind, scans tasks, or fetches another page. Default size is **8 native parts**;
explicit zero means one. Repeat member/section flags for retained claim-critical
selection (native validation applies; MIXED_FOLDER rejects these selections).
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

### One disposable native-fixture exchange (host-operated)

From the repository root, with an already available Go toolchain (and `jq` only
for metadata extraction below; no install is required by the adapter):

```sh
D=$(mktemp -d)
env -u GORACE GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOWORK=off GOTELEMETRY=off go build -o "$D/lsp-trace" ./cmd/lsp-trace
BIN="$D/lsp-trace"
SNAP="$D/run.json"
"$BIN" inventory retained-start "$SNAP" cmd/lsp-trace/testdata/inventory-grouped-native.json > "$D/start.json"
RUN=$(jq -r .Run "$D/start.json")
printf '%s\n' '{"Index":{"Size":1}}' | "$BIN" inventory read "$SNAP" "$RUN" - > "$D/index.json"
TASK=$(jq -r '.Index[0].Task.ID' "$D/index.json")
REV=$(jq -r '.Index[0].Task.Revision' "$D/index.json")
EVIDENCE=$(jq -r '.Index[0].Task.Evidence' "$D/index.json")
"$BIN" inventory assignment "$SNAP" "$RUN" "$TASK" "$REV" "$EVIDENCE" describe --size 8
```

The supplied canonical carrier starts synchronously to readiness; its synthetic
source workspace need not exist. No injection, snapshot rewrite or acquisition
setup is needed. Dispatch the displayed assignment to one author execution, follow
any `Page.Next` with `--after TOKEN`, and supply claim-critical member/section reads
as requested. Have that author write `$D/description.json` under native instructions;
set `AUTHOR_ACTOR` to its real host execution identity, then:

```sh
"$BIN" inventory respond "$SNAP" "$RUN" "$TASK" "$REV" "$AUTHOR_ACTOR" describe "$D/description.json"
printf '%s\n' '{"Index":{"Size":1}}' | "$BIN" inventory read "$SNAP" "$RUN" - > "$D/review-index.json"
TASK=$(jq -r '.Index[0].Task.ID' "$D/review-index.json")
REV=$(jq -r '.Index[0].Task.Revision' "$D/review-index.json")
CANDIDATE=$(jq -r '.Index[0].CandidateID' "$D/review-index.json")
"$BIN" inventory assignment "$SNAP" "$RUN" "$TASK" "$REV" "$EVIDENCE" review --size 8
```

Dispatch only the review assignment and its explicit continuations/selected evidence
to a distinct reviewer execution, not the author's report. Have it write
`$D/reason.txt`; set `REVIEWER_ACTOR` to that execution identity. After its actual
decision, run **one** of:

```sh
"$BIN" inventory respond "$SNAP" "$RUN" "$TASK" "$REV" "$REVIEWER_ACTOR" approve "$CANDIDATE" "$D/reason.txt"
# OR, only for an actual revision decision:
"$BIN" inventory respond "$SNAP" "$RUN" "$TASK" "$REV" "$REVIEWER_ACTOR" revise "$CANDIDATE" "$D/reason.txt"
```

This exercises one of the fixture's two records, not all records or grouping; it
cannot establish whole-inventory completeness or production semantic acceptance.
Without `jq`, copy these exact fields from the printed metadata JSON instead.
`TestInventoryAssignment*` and `TestInventoryRespondExact` cover adapter mechanics;
those tests do not constitute the distinct semantic exchange above.

## Flat current-group discovery

Use an explicit selection file, or stdin, through the unchanged generic CLI read:

```sh
printf '%s\n' '{"GroupIndex":{"Size":1}}' | lsp-trace inventory read SNAPSHOT RUN -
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
Index, CLI default Grouping and writer admission are unchanged. This is metadata
pagination, **not a hard byte or memory bound**: labels have no new cap, and
snapshot loading, full-state hashing, replay and accumulated history remain in
memory. This selector does not deliver an aggregate semantic inventory.

## Compact last-approved description

Use an explicit selection file (or `-` for stdin):

```sh
lsp-trace inventory read SNAPSHOT RUN reviewed-selection.json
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
no-write access. The CLI default remains Grouping.

## Packets and exact bytes

MIXED_FOLDER preserves the selected root and original ordered members. It does not
make one feature per file. It assembles **all** members and rejects nonempty
PacketRequest.Members/Sections. Thus source-path packet pagination is not general
claim-critical selection; production selectivity remains a gap.

The retained V3/V4 adapter accepts explicit `Evidence.Retained` manifest/shared
context/index bytes, validates identities and persists them in the same snapshot.
It supports Members and Sections selectors, while preserving full membership
metadata. Root/manifest/dependencies precede selected body/info pairs. Dependency
operations are section/member pairs, not CLI commands. Historical V3 input requires
whole shared context; V4 requires claim-critical context. These are limited
compatibility contracts, now also populated by public retained-start; they are not
future format obligations or production-store qualification.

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

Common Grouping is not aggregate-paginated; surviving legacy aggregate-view has a
different task/encoding contract and cannot read common snapshots. Grouping exposes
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
Common retained-start supports only the carrier documented above;
legacy bounded aggregate reading remains separate with its existing limits and
single-submit rules. No large-run performance,
production selectivity, independent model judgment or whole-inventory acceptance
is claimed here.

## Controlled retained-start witnesses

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
not independent LLM semantic acceptance. Retained startup is a separate supported route: current dispatch and contract
sources establish its availability. The parent's independently reported synthetic ordinary-binary witness
is not a test run by this documentation pass or a real-provider/all-variant claim.

No budgets, grants, deadlines, leases or custody machinery become new common-product
design authority. Existing retained-workflow contracts still bind operations on
that route; use its instructions for startup, reading and review. Structural communities, CALLS overlap, names and capture co-membership
are nominations only. Preserve exact evidence, qualifications, uncertainty,
correction lineage and independent semantic review; external acceptance remains
separate.
