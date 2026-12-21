# Canonical inventory API — common new-run core

`lsp-trace/inventory` owns persisted common-run mechanics. The public CLI connects
**source acquisition** through `inventory source-start SNAPSHOT SOURCE_JSON`, then
read/submit/cancel. It launches the configured provider; it is not retained-only
startup. MCP is not integrated. Retained-only startup remains a required gap in
this **new snapshot-native `inventory` CLI**, despite API support for
acquisition-supplied `Batch` and explicit `RetainedInput` fixtures. The separate
legacy `census durable start-retained` route remains supported with task/work,
selective V4 record-packet, bounded aggregate-view and exact-candidate review; see
[active retained workflow](../.pi/skills/lsp-trace-feature-inventory/references/retained-workflow.md).
Choose it explicitly for appropriate pinned input; its task contracts are separate
from common snapshot support. Replacement tracking belongs to the reconciliation matrix.

For current commands, exact JSON selections/encodings, author/reviewer handoffs and
stop conditions see [common workflow](../.pi/skills/lsp-trace-feature-inventory/references/native-pi-workflow.md).
For support levels and proposed acceptance witnesses see
[reconciliation matrix](../docs/inventory-skill-reconciliation.md). These documents
are a first reconciliation checkpoint, not a delivered inventory or product acceptance.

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

Seven exclusive Selection modes return detached data:

| Selection | Content and bound |
|---|---|
| `{}` or Index | API default: one metadata-only evidence/task entry. Index pages have no source/request/answer bodies. |
| Coverage | Pages original run-level accounting ranges, not inferred item-to-range associations. |
| Evidence | Explicit original source/trace/request, task, current candidate and last reviewed bytes for selected references; not paginated. |
| Rejection | Latest rejected Candidate plus exact Decision for one record, source-free and separate from approval; nil if known and never rejected. No general item history navigation. |
| Packet | Current task-bound ordered instruction/evidence parts; see adapter distinction below. |
| Grouping | Current groups, unassigned descriptions, proposed exact bytes/decoded proposal, feedback, superseded proposals, staleness and approved history, **all in one response**. |
| Structure | Original structural nominations/carrier and source payload when present, not semantic acceptance; not paginated. |

The CLI default without a selection file is **Grouping**, not `{}`. Page size zero
means one entry/range/part; positive sizes are navigation choices, not quotas.
`Page.Next` is an opaque string continuation. Index/coverage cursors bind state
and mode; packet cursors also bind exact task and selection. Changed state returns
stale, malformed/wrong-mode cursors invalid. An unchanged reopen or identical retry
preserves revision. Empty Page.Next only ends that collection. `Next` names work
within the selected page/content; it does not summarize all work.

Every view's Coverage is run-wide. `Coverage.Pending` counts description work;
consult Grouping for grouping work. Status `reviewed` means all acquired items have
approved descriptions and grouping is reviewed, nonstale and without pending
correction; it does not establish complete source coverage or product acceptance.
All-unassigned grouping is valid. Failed/interrupted/canceled states retain partial
outcomes and issue no work. Original missing accounting is not observed empty.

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
compatibility fixtures in this checkout, not future format obligations, a public
startup route or production-store qualification.

Review packets bind exact candidate ID/author/revision/digest/length and original
evidence. They omit author instructions/reports/rejection feedback. Author packets
expose `RejectionReading` explicitly; feedback is not automatically in parts.
`AdditionalReading` retrieves original retained evidence; `SourceReading` retrieves
existing source payload. Neither acquires new evidence. Unsupported contracts fail
without guessed conversion. Canceled runs reject task packets; evidence and latest
rejection stay readable.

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

A human-readable common consumer view and strict no-write reading remain unresolved
product decisions. Common bounded aggregate grouping and retained-only `inventory`
CLI startup are not supplied by index pagination or API fixtures. Retained
startup and bounded readable/selective surfaces are available separately with their
existing limits and single-submit rules. No large-run performance,
production selectivity, independent model judgment or whole-inventory acceptance
is claimed here.

## Existing witnesses, not a new run report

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
