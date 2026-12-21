# Canonical inventory API — bounded new-run core

`lsp-trace/inventory` is the canonical **new-run API core**, not an alternative
manual inventory product. `lsp-trace inventory` now connects supplied native
mixed-collection input through structural proposals, descriptions, independent
review and semantic grouping using this API. MCP and live acquisition are not
connected. See [grouped CLI contract](../docs/inventory-grouped-cli.md).

## Canonical model and reset boundary

There is one new assignment/packet model: an acquisition-supplied evidence record
and its selected root/context, current describe/review and group-propose/group-review tasks, immutable
candidate attempts, and separately approved results. Context members are evidence,
not inferred features or automatically generated assignments. Read selected,
claim-critical evidence and disclose what remains unread; request more explicitly.
A review binds the exact candidate to its corresponding original evidence and
must execute separately from the author. These are new product requirements, not
legacy parity requirements.

The existing MIXED_FOLDER and retained V3/V4 input adapters are **intermediate
fixture/integration coverage**, not version-specific formats required by the new
public contract. Their original input instructions are test material. The reset
drops commitments to preserve legacy entrypoints, tests, custody machinery, or
V3/V4 compatibility. The connected supplied-native adapter reuses those data-only
representations with untimed common-task instructions, not their ownership architecture.
No broad deletion is performed before replacement evidence and review.

## Contract

A host constructs `New(snapshotPath, Acquire)` and keeps exactly one live `Owner`
for that path/run. The path is application configuration, never a run/task input.
The parent directory must already exist. `Start(ctx, Scope{Roots: ...})` persists
an acquiring run and invokes the host acquisition adapter once in a goroutine.
An adapter must honor context cancellation and return the original acquired
`Batch`; it may return verified partial evidence with an error. It must not
return concurrently mutable data or panic. There is no automatic acquisition
retry. No deadline is copied from `ctx` into state.

- `Read(run, Selection{})` discovers **one metadata-only evidence-index entry**,
  current task metadata, progress, and a lightweight run-wide coverage summary.
  It never defaults to a body dump. `Selection{Index: &PageRequest{Size: n,
  After: cursor}}` navigates more entries; `Page.Next` is the continuation.
- `Selection{Evidence: refs}` explicitly returns only those original source
  units, original trace bytes, formatted requests, candidate and last reviewed
  content, and tasks. Unknown references fail. It includes no coverage-range
  observations from other records (or guessed record-to-range associations).
- `Selection{Coverage: &PageRequest{Size: n, After: cursor}}` separately pages
  the unchanged **run-level accounting ranges** in stored order, including their
  original ordinals, members, candidates, selections, calls, queries, and gaps.
  It returns no item bodies or index entries. The seven selection modes cannot
  be mixed. All returned data are detached copies.
- `Selection{Rejection: &evidenceRef}` explicitly returns `View.Rejection`: the
  **latest rejected Candidate and its exact Decision feedback** for that record.
  Candidate description bytes (including whitespace), ID, author and task revision
  survive reopen. Candidate ID identifies the attempt, not the content digest:
  identical bytes on a new attempt have a new ID and the same content SHA-256.
  No source, approved result, index, pending-work pointer or older history is
  included. A known never-rejected record returns nil; unknown references fail.
  The latest rejection remains separately readable during later attempts and
  after approval/cancellation. No general history navigation is exposed.
- `Selection{Packet: &PacketRequest{Task: currentTask, Page: PageRequest{Size: n,
  After: cursor}}}` reads the existing native root-local assignment as ordered
  parts. It returns `View.Packet`, not item/index/range bodies. See below.
- `Selection{Grouping:true}` reads the current group task, exact proposed bytes,
  decoded proposal, current groups with readable descriptions/evidence IDs,
  unassigned reviewed items, staleness, rejected proposal feedback, superseded
  pending proposals and immutable approved history. `Groups` and `Unassigned`
  partition exactly the current reviewed candidate IDs. When stale, `Groups` is
  empty and all current reviewed descriptions are `Unassigned`, including prior
  approved content during pending correction. `History[].Groups` separately
  renders historical membership/purpose with its exact description bytes. This small connected slice
  returns grouping history in full, not a paginated large-inventory view.
- `Selection{Structure:true}` explicitly reads acquisition-supplied structural
  nominations and their original native carrier. These never accept group semantics.
- `Submit(ctx, run, task, revision, Answer)` accepts strict existing semantic
  response JSON for a description, retains its exact bytes, and issues review
  of that immutable candidate. The host passes through the task and candidate
  bindings; models need not reconstruct them.
- A review requires the exact candidate identity and an actor different from
  its author. Approval publishes the candidate as reviewed, **not accepted
  feature truth**. Rejection retains feedback and creates the next description
  revision. Each item exposes its next description task even after approval:
  submitting there is a correction, and requires a new review. During correction
  the previous reviewed result stays visible. `Next` identifies pending work
  within the selected content or current index page only. Its absence does not
  imply run completion: consult run-wide `Coverage.Pending` and `Page.Next`.
  Optional correction tasks remain available on item/index entries.
- Repeating an accepted task/revision/answer returns `Duplicate=true`, including
  after reopen or cancellation. A changed answer or wrong revision is `ErrStale`.
  Unaccepted submissions cannot progress a canceled run. Context cancellation
  before submission commit returns an error without accepting the update.
- `Cancel(run)` cancels active acquisition and persists canceled status without
  discarding evidence or reviewed results. If persistence fails, cancellation
  remains effective in memory, an error is returned, and retry attempts to save
  again. An adapter that ignores cancellation cannot be forcibly killed by Go.
- `Reopen(path)` is a single-owner handoff after the previous owner has stopped.
  It verifies canonical snapshot encoding/digest, evidence/request identities,
  semantic JSON, and every accepted transition before exposing results. An
  acquiring snapshot becomes `interrupted`; acquisition is never replayed.

`reviewed` means all acquired evidence records have approved descriptions and the
current grouping proposal is independently reviewed, nonstale and has no pending
correction. An all-unassigned grouping is allowed. It does not mean software
coverage or domain acceptance is complete. Coverage.Pending counts description
work; consult Grouping and its task for grouping work. `failed`, `interrupted`, and `canceled` retain
partial outcomes and issue no work.

### Small reads and honest accounting

From only a run ID after `Reopen`, read the default index page, choose its evidence
reference, then explicitly read that record for author/reviewer work. Continue the
index with `Page.Next` when needed. `IndexEntry` contains a reference, current task,
candidate identity, reviewed revision, and pending flag—no source, request, trace,
or semantic-answer bodies. Its task is the core's current **record-level protocol
task**, not a new feature grouping. An explicit Packet selection projects the
already captured native assignment; the index never generates its membership.

Page size is navigation only: zero defaults to one entry/range; any positive size
is allowed. It is not a quota, permission, lease, or limit on retained evidence.
`Page.Total` is the count for that index or range collection. `Page.Revision` binds
the complete current read state. Continuations are mode-specific and fail with
`ErrStale` after state changes; restart discovery rather than silently continuing
across revisions. Unchanged reopen and identical accepted retries preserve the
revision. A changed page size continues at the same next position. Malformed,
out-of-range, or wrong-mode cursors fail with `ErrInvalid`.

Every view's `Coverage` is explicitly **run-wide**, including `EvidenceRecords`,
`Reviewed`, and `Pending`, regardless of selection. `Coverage.Source` retains the
original run/plan/denominator identities, source counts, observation counts, and
counts of unknown candidate ranges and partial candidate/selection ranges. These
are observations, not quotas or completeness claims. Observation counts sum stored
rows across ranges, not deduplicated sources; `PlanMembers` and `EligibleSources`
retain the original run counts. Missing candidate accounting is not treated as
observed empty. Exact detail stays available via explicit
coverage pages. No item-to-range mapping is inferred from file names, ordinal
position, or symbol similarity.

### Task-bound assignment packets

```go
index, err := owner.Read(run, inventory.Selection{})
// Check err/status, then select the existing task; do not invent memberships.
task := index.Index[0].Task
page, err := owner.Read(run, inventory.Selection{
    Packet: &inventory.PacketRequest{Task: task},
})
// Read each returned part completely. Request more with the same Task and
// PacketRequest.Page.After = page.Page.Next until Next is empty.
```

The current intermediate adapter supports a native **MIXED_FOLDER** input produced by
`MixedFolderBatch.take` and `FormatMixedFolderRequest`: one selected root plus
its ordered retained context members. This is not one file per feature. The
adapter extracts the original packet, verifies its root/target against the bound
trace and root body, preserves its explicit membership/order, and does not run
partitioning, assign new roots, or choose feature identities. Unsupported source-only
or unknown packet contracts return `ErrUnsupported`, without a guessed conversion.

The intermediate **retained V3/V4 input adapter** uses an explicit `Evidence.Retained = &RetainedInput{Manifest,
SharedContext, SharedIndex}` at acquisition. Supply the original bytes, not newly
computed membership. Manifest must equal Trace. The original native manifest and
index validators bind the root unit, source version, identities, ordered chunks,
lengths and digests; the exact original versioned request is checked against them.
All inputs persist in the same snapshot and are revalidated on reopen; there is no
host-memory-only manifest, URI resolver, legacy store capability or admission step.

For retained packets, `Packet.Members` is the complete original ordered context
membership, **not a list of new tasks or evidence already read**. Optional
`PacketRequest.Members` selects claim-critical body/info pairs; nil selects none.
`PacketRequest.Sections` adds exact `{Section, MemberID}` selections. Root, manifest
(with root body separately readable) and dependencies always precede selected
context. Additional sections are `members`, `relations`, `all-relations`, `facets`,
`partition`, `shared-context`, and `shared-index`; root-only selectors use `-`.
Dependency `Target.Operations` values are `[Section, MemberID]` pairs to pass back
as Sections on the same Task, not executable CLI commands. Original directional
order/multiplicity and null/empty qualifications are unchanged. Cursors bind the
selection as well as task/state; changing the selection requires a fresh cursor.

For these historical input fixtures, instruction bytes remain unchanged. The V4
fixture requests root/manifest and claim-critical source/qualifiers, whereas the V3
fixture requests whole shared context (`Sections: []PacketSelection{{"shared-context",
"-"}}`). Their protocol witnesses actually read the selected material, including
whole context for that V3 fixture. This is input-specific test coverage, not a
whole-context obligation or version requirement of the canonical product.
`AdditionalReading` explicitly exposes complete original evidence, including
persisted inputs; it is not the default small response.

A MIXED_FOLDER author packet contains the exact original instruction prefix, root body,
complete native packet fields other than the separately delivered Members array,
original directional observations, then each complete member body and metadata.
Member metadata omits only Body, which has its own section. Unknown original
fields are retained. `RequestID`, `InputSHA256`, `Evidence`, root and member IDs,
and the current task/revision bind delivery. `Delivery` explains the common API
transport without rewriting original instructions. The original complete request,
trace and source unit remain available via `Packet.AdditionalReading`; omitted
trace/transport details are explicitly unread, not declared irrelevant.

A review packet substitutes the original native exact-candidate reviewer prompt
plus common-API review guidance and exact candidate bytes. It never includes the
author instruction section, author report or rejection feedback. Candidate metadata
binds ID, author, revision, digest and byte length. The host must dispatch it in a
separate execution; the core retains its existing Submit validation. Changing a
candidate, revision, task or run state requires a fresh packet. An author packet
with a prior rejection has `RejectionReading`, a ready-to-pass `Selection` that
retrieves the latest rejected description plus exact candidate-bound feedback.
Rejection bytes are not automatically added to packet parts. Reviewer packets
never contain that link, rejected candidates, feedback, or author instructions.
Previously approved content remains separate in the explicit evidence view.

`Packet.Parts` use the same pure UTF-8/line splitter and ordered evidence assembly
as the existing native reading handoff. Each part is at most 16384 content bytes
and 1000 lines; these are navigation boundaries, not a total evidence quota.
Metadata is not covered by a final encoded-response byte cap. A page defaults to
one part; positive page sizes are unrestricted. Every part carries section/member,
status, original content path, section digest, byte offset and total. Concatenate
parts of a section without separators. MIXED_FOLDER empty embedded bodies stay
`EMPTY`; missing/null bodies and source gaps stay `UNAVAILABLE`. Retained V3/V4
preserve original member statuses verbatim, including `RETAINED` on an empty body
and `SOURCE_CONTEXT_UNAVAILABLE` on an unavailable source. Native statuses,
null/empty observations and source qualifiers are not upgraded. No default packet
asserts semantic sufficiency, complete reading or accepted feature identity.

Packets reject canceled runs (`ErrCanceled`), stale tasks/revisions/cursors
(`ErrStale`), conflicting modes and malformed selections (`ErrInvalid`), and
unsupported packet versions (`ErrUnsupported`).
Original evidence, last-reviewed content and explicit latest-rejection reading
remain valid after cancellation; task packets still reject canceled runs. Reads
are observations: no packet receipt, lease or proof-of-reading is required by
Submit. There is no new autonomous controller; the CLI uses the same API. Assembly is
recomputed under the owner mutex for each page; no large-run performance claim or
external backing resolver is provided.

## Independence and evidence boundary

Go owns mechanics; the host/caller dispatches author and reviewer executions.
`Answer.Actor` is **trusted host metadata derived from actual execution**, not a
model-provided reviewer label. The core rejects equal author/reviewer identities;
strings alone cannot authenticate actors or establish execution independence.
CLI/MCP integration must supply that provenance from separate executions before
claiming independent review. The controlled bridge actually launches reviewer
subprocesses with process-derived identities and checks candidate/evidence input.
It qualifies the protocol, not independent model judgment or semantic acceptance.

Evidence aliases reuse `targetpacket.PrivateSourceUnit`, `describerequest.Record`,
and `partitionaccounting.Coverage`; descriptions reuse
`describeworker.ParseSemanticResponseV2Unbounded` (shared schema/value checks,
without byte, text-length or limitation-count quotas). Hashes are ordinary integrity/identity,
not proof of acquisition or semantic correctness. The adapter is responsible for
acquisition provenance and scope binding; the core validates internal identities
and preserves originals, rather than pretending to reacquire source from a body.
Existing formatted requests may contain historical formatter metadata; it is
preserved as evidence, never used as a run deadline or execution grant.

## Persistence and portability limits

One mutex owns a run. Each accepted change replaces one ordinary JSON snapshot
via a same-directory temporary file (0600) and rename. Accepted submissions are
retained inside the snapshot for idempotency and transition validation; this is
not an append journal. Failed saves do not accept semantic updates. If acquisition
completion cannot be saved, the live owner reports failure and the last persisted
acquiring snapshot reopens as interrupted. State is not a tamper-resistant store.

The core itself has **no multi-process locking/CAS, durable fsync protocol,
power-loss atomicity guarantee, migration system, database, or daemon**. A direct
API host must retire an owner before reopening and must not write concurrently
with CLI operations. The CLI now enforces a nonwaiting exclusive-create sidecar
at `<canonical-snapshot-path>.inventory-writer` around the entire open/validate/
commit/receipt transaction. Inputs are parsed before admission; state is freshly
opened afterward. Relative and ordinary symlink aliases share admission. CLI reads
also participate because Reopen may persist interruption state. Normal errors
release admission; a crash may leave the guard. There is no automatic removal,
TTL or age-based takeover: manual recovery requires establishing that all owners
have stopped before removing the sidecar. A commit may precede a crash or receipt
output failure; retrying its exact submission remains idempotent. This is not a
hostile-filesystem or hard-link-alias contract and adds no UID/inode admission.
See [CLI recovery details](../docs/inventory-grouped-cli.md#cli-writer-admission-and-recovery).
No foreign-platform filesystem runtime behavior is claimed.
Runtime cancellation takes effect even if its save
fails, but that failure cannot promise durable cancellation. Snapshots/replay
scale with accumulated answers; no large-run performance claim is made. Retained
backing is also embedded, decoded and verified in full in memory; pagination bounds
delivered content parts, not snapshot memory, total metadata size or verification
work. Shared inputs may be duplicated across roots; there is no new storage engine.

The core has no OS build tags or permission/UID/inode admission requirements.
Its Linux amd64/arm64 and Windows amd64 test binaries cross-compile. Native
functional/race tests run on Darwin; other-OS runtime behavior is not qualified.
The actual capture fixture/adapter is still Darwin-only.

## Bridge and next integration

`TestCommonAPICapturedLifecycle` in `cmd/lsp-trace` uses the existing controlled
three-file, one-range acquisition: after reopen, RunID-only paged discovery drives
explicit selection of two original source/trace/request records for descriptions,
separate reviewer processes, correction, and another reopen/discovery. Originals
are a comparison oracle, not the source of navigation references. Supplemental
package tests cover selection isolation, explicit coverage pages, stale cursors,
errors, cancellation, corruption, interrupted acquisition, concurrent retries,
and failed snapshot persistence.

The captured mixed-folder packet bridge is integrated and covered by
`TestCommonAPICapturedLifecycle`: small author parts → further parts → description
→ separate-process reviewer packet → approval → correction/fresh review → reopen.
It compares original selected member bodies, full member metadata, structural
context, instructions, order and bindings. `internal/inventoryreading` supplies
pure assembly/splitting to both the old reading handoff and this adapter; the native
reviewer prompt is shared without changing its bytes. Retained source/status and
dependency projections are shared with legacy record-view; platform-neutral
`internal/retainedcontext` owns the original wire types and pure manifest/index
validators (legacy aliases/wrappers preserve callers). V4 handoff guards remain
unchanged. `TestCommonAPIRetainedNativeBridge` reuses the controlled native evidence
producer/parser fixture for both versions and compares original instructions and
legacy projections. `TestRetainedPacketAdapter` exercises selective reading,
separate-process protocol review, correction and RunID-only reopen; alteration
and exact-revision tests cover bindings and rejection/identical-byte revisions.
The reviewer subprocess compares delivered root/member bodies and reconstructed
metadata with trusted original acquisition inputs, checks request/evidence/context
bindings, and refuses omitted or altered selected inputs. Negative witnesses are
`TestReviewerSelectedEvidenceWitness/{omit-root,change-root,omit-member,change-member,
omit-metadata,change-metadata,wrong-request,wrong-evidence,wrong-context,wrong-version}`
under each historical input fixture; these are protocol checks, not LLM review.
These retained fixtures are native-format/request-producer witnesses, not an
actual retained production-store or captured V3/V4 acquisition qualification.
This is controlled protocol qualification, not independent semantic
acceptance or acceptance of the whole inventory product.

## Product requirements versus discarded compatibility obligations

| Decision | Witness / disposition |
| --- | --- |
| Exact latest rejection remains readable after reopen and RunID-only discovery | `TestRetainedExactRevisionCorrection`; whitespace, exact feedback/ID, same-byte new attempt and changed-byte correction |
| Rejection is explicit, detached, source-free and valid after cancellation; prior approval remains separate | `TestRejectionReadIsolationAndCancellation` |
| Invalid UTF-8 must not spend an attempt; valid Unicode bytes are exact | `TestInvalidUTF8DoesNotSpendAttempt` |
| Approve only the selected native assignment; other pending work stays unchanged/actionable | `TestCommonAPISelectedNativeApproval` uses two separately produced, bound assignments |
| Exact accepted retries are idempotent, including after reopen; conflicts/stale updates fail | Revision-correction and selected-approval witnesses; deliberate new behavior, not blanket duplicate refusal |
| Independent reviewer actually inspects selected evidence | `TestReviewerSelectedEvidenceWitness` subprocess checks and omission/change negatives |
| Preserve legacy workflows/tests or require V3/V4 compatibility | Dropped by user reset; fixture coverage is intermediate, not acceptance policy |
| Repair legacy pinned-seal startup/custody | Excluded; `TestDescriptionReviewCLIFreshRevision` has a previously reported legacy-specific startup failure, not a new-API failure or whole-suite pass; not rerun in this repair |

After new-path integration, review replacement/removal of legacy Describe/review
CLI startup tests and grant/custody entrypoints, plus version-specific retained
adapters. None is retired blindly here; historical evidence is untouched. This
repair directly replaces only the inadequate rejection-read and source-blind
review witnesses. Parent diff/transcript inspection and independent review remain
pending; there is no full product acceptance or delivered inventory.

The supplied-native CLI adapter now feeds this same Batch from OpenMixedSeal and
GroupRetainedWorkspaceMixedForVersion, including existing Leiden computation and
source-member selection. It does not wrap the old Describe grant/lease workflow.
Live acquisition and MCP remain outstanding. The caller executes authors and
reviewers; the CLI does not authenticate arbitrary actor labels or launch models.

Grouping proposals use Answer.Grouping with exact reviewed Candidate.ID members.
The shared native catalog membership validator checks shape, eligible IDs and
unique membership; purpose claims still require independent review. Revisions
reuse the same submission log and snapshot. Description transitions invalidate
pending group tasks and preserve them in Superseded; changes to member descriptions
mark reviewed groups Stale without deleting history. Stale groups appear only
under History, not as current Groups; their current reviewed members remain
Unassigned. A fresh proposal and review are required to bind corrected descriptions.
Cancellation preserves all results.

The supplied-native fixture specifically witnesses two directional CALLS site
occurrences forming one weight-2 arc, two identity-only definition observations
that contribute no weight, zero reference occurrences with one unavailable
reference facet, and an observed-empty **outgoing CALLS** facet. It does not witness
observed-empty references. Assertions pair each method with its state/disposition;
depth frontiers and source exclusion remain separate from observed emptiness.

The new core does **not** require budgets, controller grants, leases, transferable
filesystem capabilities, timed task windows, or platform-specific inventory
lifecycles. Existing `applicationinventory.DurableStore`, `StartFromDiscovery`,
`PrepareInputs`, Describe/review transports, census/controller paths, and their
compatibility/storage machinery remain old entrypoints. The bridge fixture uses
them only to acquire and extract verified original evidence; this slice does not
port or remove that acquisition implementation or change historical artifacts.
