# Ordinary census: bounded consolidated-owner command protocol

`lsp-trace census .` now creates and enumerates a fresh job through the consolidated inventory owner. It returns **operations**, not a completed feature inventory. This is a bounded command integration, not general whole-repository inventory qualification.

## Initial input and capability

```sh
lsp-trace census . --publication-root /absolute/private/output-parent \
  --interpreter interpreter --reviewer reviewer --semantic-window 10m \
  --storage-bytes 2147483648
```

The output parent must already be canonical, private (0700), owned by the caller, and outside the workspace. New ordinary jobs use the `durable-quota-v1` child of the explicit private parent, or the per-user census directory when no parent is supplied. They never upgrade the historical `durable` store. New operations always carry their exact canonical `--store` path, so a fresh process needs no environment override. `--publication-root` retains its historical **parent** semantics; `--store` means the **actual durable store** and is not interchangeable. An explicitly empty `--store` operand is invalid, including for status/acquire/seal, and refuses before opening a store or constructing a provider. It never selects environment/default storage. Historical omitted-store selection on legacy routes remains unchanged.

Supported new connected jobs default to distinct declared actor labels `interpreter` / `reviewer`, ten minutes per semantic task, four stages, forty minutes cumulative reserved response windows, and no overall job expiry. Actor labels are not authentication or proof of independence. The default model/worker/grammar pins are an explicitly hashed UNSPECIFIED declaration, not claims that any actual model or executable was authenticated. A positive finite `--semantic-window` may be selected only when creating a new job (implementation validation maximum 24h/task, not a product requirement). Old stored jobs do not inherit defaults or renew expired tasks.

Source roots/includes/excludes/prunes and frozen project file associations/declared eligibility are preserved. Default Go selection requires the existing root Go evidence and rejects ambiguous default roots. The existing single-segment v10 composition can acquire **exactly seventeen eligible members**, split 16+1, and retains only **two query-side R admissions**. It requires one unambiguous Function or Method in the first sorted member of each batch. All members receive document-symbol discovery; this is not seventeen descriptions or features. D/CALLS and other target selections are not performed by this bounded profile. Original references are query-to-reported-location observations, not CALLS, authenticated target-source capture, feature identity, or complete provider coverage.

Unsupported populations/profiles and incomplete enumerations return `UNSUPPORTED_SCOPE_OR_PROFILE` with the full paid counts and unknown/excluded diagnostics. They do not truncate or silently change the selected population. Explicit custom server/config overrides are metadata-only in this path. Legacy depth/node/batch/native-timeout controls cannot replace this frozen profile; use the explicit legacy `--workspace` route for those old contracts. No arbitrary multibatch continuation, allocated-block/whole-machine quota, or pacing guarantee is introduced. The new retained-content quota is defined separately below.

### Darwin first-folder dispatcher: scoped mixed traversal

The first-folder dispatcher is separate from the v10 composition above. One window may contain multiple selected roots; that is not a partitioned run. For a closed plan dispatched to multiple windows, a bare `lsp-trace census FOLDER` runs mixed traversal **within each frozen range**, down 2 and up 2. The dispatcher binds those depths before the range consumes its reservation. `--down-depth` and `--up-depth` independently replace the corresponding limit, including zero. No caller-supplied depth declaration or additional provider is required.

**Ordinary first-folder acquisition funding (new Darwin jobs).** Each acquisition operation has a 64 MiB ceiling (67,108,864 logical work bytes); new bare jobs have no cumulative acquisition ceiling. `--acquisition-bytes` remains the existing explicit finite grant on its own route. Reopening a job preserves its original funding terms, including a previously stored lifetime ceiling. Membership enumeration and its reserved readback are charged to the enumeration ledger. The folder owner, source preparation, lookup of the frozen ordinal, and verified service are acquisition charges. Lookup and service for one advertised ordinal share one operation ceiling: lookup is paid first, service is paid from what remains, and neither is refunded on interruption. A captured range receipt charges a **separate** capture/completion byte ledger; `--completion-byte-limit` is not acquisition credit. Storage bytes and job expiry are independent constraints.

**Prepared-range lifetime.** For fresh ordinary jobs on the source-page preparation route (more than 512 ranges), omitting `--timeout` binds per-operation deadlines without an overall age limit. The initial claim is still finite. Each advertised page or ordinal needs its exact unspent head and a new bounded caller operation; lookup and service cannot renew one another. A supplied folder timeout persists an absolute expiry, not a renewable duration. Previously created heads retain their stored expiry even if their creator used a default. This does not add final-range, review, or publication authority. Smaller frozen-range and completion protocols retain their existing lifetime rules.

On owner status, `AcquisitionFunding.OperationLimitBytes` describes one operation, not an available lifetime balance. `CumulativeAcquisitionBytes` never resets; `EnumerationBytes` is separate. `LifetimeLimitBytes` and `LifetimeRemainingBytes` are null without a caller limit (not zero funds). The top-level `Used` is aggregate logical spend, not acquisition-only spend. Reaching a prepared or captured prefix is not publication.

There is one provider enclosure per dispatched range and one review controller. No lookup is routed to another range. Out-of-range returned locations can record a binding gap; they are not numerical graph contributions. The selected source, typed occurrences, predecessor request IDs and graph arcs are range-local. A portable trace distinguishes its local `Target` from its range-qualified `LeadID`; request IDs in different ranges must not be joined. The output reports ordered membership and remains provisional after review. For fresh ordinary first-folder completion, preparation and each paid operation retain the 64 MiB logical work-byte bound. The controller reserves the current operation and protects delivery of its advertised successor, not the sum of every future Describe, proposal and review. `Used`, work and packets carry forward on the same durable completion head. `StepByteLimit` reports the step bound; `RunByteLimit: 0` means no optional cumulative completion-byte ceiling. `--completion-byte-limit N` sets that ceiling; it is not a storage quota, a replacement native grant, or a promise that every future answer will fit. The existing `--storage-bytes`, range grants and deadlines still apply. For incremental completion, `StepPacketLimit: 64` bounds a protected forward window. `Packets` counts charged attempts across the run; it never resets. `RunPacketLimit: 0` means there is no optional cumulative packet ceiling; `--completion-packet-limit N` sets one. This changes neither acquisition packet grants nor the per-page byte limit. A refused Start does not undo earlier paid preparation. If a submitted stage is permanently claimed but its successor is unaffordable, observe `current_task`; do not retry the spent submission. Only the full reviewed catalog may publish. The frozen census, bounded head and catalog sizes, final aggregate review/export, packet window and lifetime still limit folder size.


## Retained-content quota

New ordinary stores default to **2 GiB (2,147,483,648 bytes)**. `--storage-bytes` selects the immutable shared-store capacity only at initial creation. Subsequent new jobs in that same store must specify the same value (omitting the flag requests the 2 GiB default); follow-up operations inherit the stored policy. There is no resize/top-up/automatic migration. Current implementation accepts 128 KiB through 1 PiB as validation bounds, not capacity/performance qualifications.

The bound covers regular-file content lengths throughout the store, including the fixed quota ledger, all job metadata/evidence/journals/publication, orphans and live-copy reservations. It **does not bound allocated filesystem blocks**, filesystem metadata, source/provider caches, RSS, cumulative I/O or machine-wide resources. See `census-storage-quota.md` for accounting, exclusive short storage locks, conservative uncertain-write and retired-inode reservations, control reserve and limitations.

Eligibility in `Capability` is not a capacity grant. A write can refuse for storage exhaustion while an earlier accepted prefix remains READY, or a claimed attempt can become spent/uncertain. Observe `Storage`, the exact status/current task and diagnostics; do not replay, reset or extend capacity. Insufficient/corrupt configuration fails closed. Historical unconfigured stores explicitly remain no-quota compatibility paths.

## Follow returned operations

Outputs have `StoragePolicy` (`OWNED_STORE_CONTENT_LENGTH_V1` or `HISTORICAL_NO_STORAGE_QUOTA`), optional `Storage` accounting, `Store`, `RunID`, `Head`, `TaskID` when present, `Phase`, `Status`, `Capability`, complete `Enumeration`, and `Operations`. Nested Enumeration fields (including its historical `AcquisitionImplemented: false` / `ACQUISITION_UNAVAILABLE`) describe that metadata-only layer, not the top-level command capability. Its closed denominator is not feature completeness. Arrays are executable argv, not shell scripts. Placeholder names below explain the grammar; actual output supplies every value:

```text
lsp-trace census durable status RUN --store STORE
lsp-trace census durable acquire RUN EXACT_HEAD --store STORE
lsp-trace census durable seal RUN EXACT_HEAD --store STORE
lsp-trace census durable task RUN [EXACT_TASK] --store STORE
lsp-trace census durable read RUN EXACT_TASK input OFFSET 32768 --store STORE
lsp-trace census durable submit RUN EXACT_TASK ROLE --store STORE
lsp-trace census durable result RUN EXACT_TASK --store STORE
```

1. Creation/enumeration returns `BOUNDED_ACQUISITION_READY` only within the profile's metadata eligibility. This is not a capability or provider-installation/behavior proof; `acquire` revalidates before effects. A start diagnostic also supplies the run/store/status command if later work fails.
2. Execute the returned `acquire`. That one process holds the original native owner across funded discovery, original query capture, cleanup, selected preparation and admission. No native handle or original is exported. Native/source deadlines remain at most fifteen seconds; no daemon or second overall controller exists.
3. First success returns a clean `READY` pause, one admission and a new exact-head `acquire`. The process may exit, and the expired first native window does not expire the job. Controlled command tests pause past that window and verify unchanged head/byte/packet state. That returned operation in a fresh process selects **only the remaining member**, with cumulative spending and original first admission preserved.
4. Second success returns two admissions and `READY_TO_SEAL`. Arrange actual interpreters/reviewer **before** executing `seal`; it starts the first semantic lease. Do not reseal or replay an old head.
5. The returned task has current role, actor, immutable `InputSHA256`, finite issuance/deadline/policy, and `Contract` with actual supported operations, response schema, encoding and examples. Read every page: base64-decode `Data`, advance only OFFSET by decoded byte count, stop at `Total`, verify SHA-256 of the exact concatenated bytes. For another page change only the documented offset operand of the returned read argv. Repeated/overlapping reads are separately charged and may refuse; the reservation cursor is not proof of delivery.
6. Submit **exact authored response bytes on stdin, then close stdin**, using the returned role/task/store operation. Describe requires the canonical ordered adapter JSON plus LF defined in the task contract; grouping/review requires its actual input revision and actor. These are semantic response serialization, not evidence conversion. Schema examples are not ready-made judgments.
7. Use the returned successor task; never replay a predecessor. If submit output is lost or ambiguous, use the saved task Contract `Operations.task` or `Operations.current_task`: both observe the current run task, including a successor. Do not repeat Submit. `Operations.exact_task` checks the supplied current TaskID and refuses once that ID becomes a predecessor; it is not a recovery alias. These observation operations do not renew leases or reset accounting. A separate reviewer task is always retained. Published tasks advertise Result and corrected-catalog Read, but no Submit. Result verifies actual publication; it remains PROVISIONAL, Authority 0, Accepted false, completeness UNKNOWN.

Waiting consumes response opportunity but not incremental logical byte/work reservations. Read/Submit remain separately bounded active processing. The cumulative semantic counter reserves whole issued windows, not measured active model time. Task/status do not renew leases. A running command owns its in-memory capability; a persisted claimed head alone cannot prove whether it is still active. `PARTIAL_UNCERTAIN` therefore exposes status-only observation, never a replay action. Native failure/unsupported evidence has no fabricated success. Stale, late, wrong-role/actor, malformed, corrupt/missing and spent work refuse under existing owner rules; use previously returned status/current-task operations to observe, not to reset.

## Scope of verification and remaining acceptance

Controlled command tests use constructor-owned io.Pipe runtime injection **inside the test command process**. The external caller imports no internal package and follows only returned public argv/JSON/stdin, with follow-up commands running from a different working directory. Default-store observation is also tested with a different HOME. The executable test helper embeds those public argv behind a fixed test-only process prefix; this is not a claim that the installed CLI was run against a real provider. Fixture setup is test substrate, not required caller coordination. Successful test responses are mechanical fixtures, not independently authored judgments. They establish neither real gopls behavior nor arbitrary-repository readiness.

The production constructor reuses the existing current gopls profile/managed starter; no provider is started until the funded acquire operation executes. It was source-inspected, not executed against a real provider in this delivery. Retained revision labels are inherited bounded-owner declarations, not a fresh Git-revision attestation. Runtime construction/fingerprint is fresh per batch; frozen file eligibility is not a claim that the installed provider binary/configuration is immutable.

Independent implementation review and parent backup must precede live public-caller activation acceptance. Preserve actual task inputs and attributable independently authored judgments in that later run. Completed prior runs are immutable references, not templates for identity rebinding. Slice 3 now supplies the bounded retained-content quota described in `census-storage-quota.md`. Allocated-block enforcement, pacing redesign and deep quote optimization remain deferred. This delivery still requires independent implementation review and parent disposition/backup.

Older explicit acquisition/one-item routes and stored task versions remain compatibility paths. The connected caller-HOST and private-inventory CLI family is retired; use snapshot-native `inventory source-start` and `inventory read`/`submit`/`cancel` for inventory. Explicit `LSP_TRACE_CENSUS_CALLER` declarations also select the historical producer rather than being silently ignored; new semantic-policy flags are refused on those legacy lanes. Fresh ordinary callers need no declaration environment; `docs/census-durable-inventory.md` describes that historical surface, not the new ordinary-entry timing policy.

For partitioned ordinary folders, the one-shot controller handoff reserves coordination only: no provider or semantic calls. The durable completion head authorizes one current task at a time; its future stage quotes are not permits. A future worst-case review larger than a step may shrink after actual Describe replies. If it still cannot fit when admission is due, no successor is issued. The fixed-plan V3 application grant still rejects more than 16 planned calls.

Incremental completion pays to retain a compact view of the sealed proposal when GroupDecision succeeds. The view contains lineage, actor, reason and the complete admitted group memberships, not a second set of evidence rows. Reviewers still receive the full proposal through the advertised paginated read. Export verifies the stored view against the committed task/state and reviewed predecessor; it never reconstructs a missing or corrupt view from caller text. Only a successfully reviewed inventory is portable. Its `DecisionSteps` identify the two actual task IDs, sequence numbers and input-object digests. These are operation provenance, not acceptance or authority. Review, reconciliation and final publication remain bounded aggregate operations.

### Partitioned folder input preparation

For a sufficiently large frozen mixed selection the first advertised task is
`PrepareInputs` (role `controller`), not a semantic Describe. Follow its
`prepare` argv (`census durable prepare RUN_ID TASK_ID`); it takes no answer.
Repeat with each returned task. A fresh process can observe `current_task`
using the same store after a lost reply. A stale task cannot advance the run.
A pre-claim byte or packet refusal leaves the head unchanged; a claim without
its accepted successor stays spent and is not a retry grant.

Start transfers source custody **one frozen range at a time**, before starting
the next range. A successful transfer consumes one packet and its reserved
logical bytes, binds retained source and attributed trace to the ordered
selection and observed range, and releases the live source owner. A `CAPTURED`
range is not a semantic task or a complete inventory. If Start is interrupted,
a paid prefix remains in the store; it cannot authorize reopening the workspace
or replaying a claimed transfer.

For a fresh ordinary **multi-range** plan, Start returns `READY_NEXT_RANGE` after
range 0 is captured and before range 1 is claimed. Follow the exact
`Operations["next-range"]` argv (`census durable next-range RUN HEAD --store STORE`)
in a fresh process. Status can redisplay this operation while the selected
head is current and unexpired. Start returns no semantic task or interim result.
A lost reply after the next claim is not permission to try again. Once the
next range finishes, follow its returned operation: another exact `next-range`
after a nonfinal capture, a `verify-ranges` operation, or the first global task after final handoff.

For N ≥ 2, freeze reserves `4 MiB + (N−2) × 1 MiB + 4 × sum(member read cap + 1)` logical bytes
from the remaining acquisition balance before opening named sources. It checks
all frozen members by content, not size alone; a failed bounded read refuses.
The next range separately debits its original source/work/retention pools for
pre-start verification, and compares the digest of bytes actually supplied.
Changing a source and restoring it after a refused claim cannot revive it.
The job deadline is set once. Each operation is bounded by the earlier of its
own request window (at most 15 seconds) and that original job deadline.
The 180-second default has not been extended for human-paced continuation.
Singletons keep their existing acquisition route. Two ranges keep the original
manifest format. For three or more, the manifest commits an ordered index of
per-range pages. Each fresh native consumer, including the last, loads only its own source page. Before the last range the owner advertises `VERIFY_FROZEN_PREFIX` and `census durable verify-ranges RUN HEAD --store STORE`. Follow the exact returned argv. Each verification claims up to four prior ranges in reverse predecessor order, precharging 224 KiB per operation plus 352 KiB per checked range from existing acquisition funds. A spent verification is not reopenable. No verification starts a peer or issues a task. Only a complete chain returns the last `next-range`. Older paged runs retain their original verifier.

The final acquisition still reads the bounded ordered reference index (16 KiB maximum), immediate predecessor, receipt and observation. It holds one range plan, not the entire membership or execution history. This is **not** constant work for the whole invocation: the subsequent global coverage pass reads observations and ordered witness records, checks page/prefix revisions and retains portable members and captured descriptors. The membership seal independently rechecks receipts, and linking/status can traverse partition review history. Those reads guard against changed or missing evidence after a window; an earlier successful window alone cannot publish. Revision checks are change detectors, not filesystem locks. Neither capture nor verification returns a partial inventory.
An over-budget or unrepresentable plan refuses; there is no automatic serial fallback.

After all ranges finish, the controller verifies their order, observation,
selection, source receipts, and cumulative charges before issuing the first
task. The membership seal records its own reservations before use. Preparation
and later tasks inherit that spend and the original deadline. The 64 MiB step
bound and optional cumulative byte and packet ceilings still apply. The seal,
preparation handoff, proposal-to-review handoff, and final publication each
remain bounded; successful capture does not imply any of those will fit.

### Proposal delivery and review activation

For a partitioned folder, a successful `GroupDecision` submit can return an
`ActivateReview` controller instead of immediately returning `Reviewer`. Follow
its advertised `prepare` argv with no body. There is no review input or semantic
submit on the controller. The proposal is already sealed. Activation claims
its own bounded control work, verifies the paginated delivery index, then
advertises the full Reviewer. Its task ID is distinct; its semantic sequence is
the Reviewer's reserved slot, not another semantic vote. Neither the review
window nor the run deadline is renewed. After a lost reply use `current_task`;
a claimed activation with no verified successor is not replayable.

The split requires the proposal operation and the activation plus protected
review/delivery window each to fit independently. Explicit whole-run ceilings
cover both. It does not split global groups or review individual pages as
independent catalogs. A later review, reconciliation or export may still refuse.

For a byte refusal at the initial range membership seal, `NOT_CLAIMED` means
completed captures remain paid but no seal debit was recorded.
`SPENT_NO_SUCCESSOR` means earlier seal debits were recorded and the next
reservation could not be made; no first task was issued. The refusal reports
run spend, the binding limit's scope, required reservation (including journal
cost), available bytes and deficit. Neither state is a fresh grant.

### Global review of mixed-folder commitments

If the ordinary activation window does not fit with legacy reconciliation, a
fresh mixed-folder job may instead fund a verifier over the sealed correction.
There is still one proposal and one Reviewer. Each evidence entry must match
its accepted Describe object (exact encoded length and SHA-256), prepared
input digest, and attributed lead/trace. Membership is projected in original
Describe order only after the entire corrected set checks. No additional
semantic credit or new deadline is issued.

On this route the standalone `lsp-trace.ordinary-discovery-inventory.v2`
copy normalizes two redundant display fields. Each reviewed `Groups[].Members`
entry is an item anchor: resolve its file in `Explanation.Items[anchor].File`
and its evidence ID in `EvidenceIDs[anchor]`. Resolve an item's
`Observation.Basis` key in the top-level `ObservationBases` dictionary.
All dictionaries, judgments, original mixed traces, group memberships and
both decision-task identities are in the copy. No workspace or store lookup
is needed. Existing v1 copies retain their inline display fields and size policy.

For the v2 mixed-commitment route, the producer no longer builds a complete
encoded copy before writing. It reserves a stream window priced from the
observed base catalog length, counts and hashes the actual encoding, then
reserves storage for that measured length before creating any files. It emits
items separately, with at most 32 KiB per write. A private 0600 staging file
must match the count and SHA-256 before its complete inode is linked without
replacement at `inventory.json`. The installed file is verified again. A
public `result` requires the accepted head and manifest and re-hashes the
file through a bounded reader. A staged prefix is never a public result.

This removes the fixed 128 KiB **compact file** ceiling, not every size limit.
The per-job stream allowance can refuse a larger encoding. The step, lifetime,
packet, storage and deadline policies still apply. Proposal and correction
are still whole semantic catalog revisions. Catalog decode, commitment joins,
coverage and membership indexes, the other publication artifacts and their
readbacks are not constant-memory operations. The standalone file contains
all its own references; consumers may choose to load it entirely.

### Enumeration claims are not files or acquisition ranges

Fresh ordinary first-folder owners use enumeration resource policy v8. A frozen
set of literal extension rules prices one suffix scan and bounded rule comparisons;
policies containing general globs retain the earlier selection-work quote. One
claim pays for at most 128 traversal steps (root, directory entry, or
end-of-directory), not 128 selected files. Acquisition ranges are selected
only after the observed denominator closes. Creation uses one packet, closure
is reserved once, and every claim costs two more packets and a 28 MiB
logical batch quote. The pristine owner keeps the canonical traversal's
cumulative packet budget rather than conflating it with the 64-packet
forward window. Work, retained metadata, explicit enumeration funding,
storage and deadlines still apply. First-folder claim and link each charge
one further packet to the same owner; neither is another enumeration grant.
Other resource policies retain their own ceilings.

One invocation advances a live directory cursor and commits each ordered
segment to the same hash-linked owner. An interrupted claim is spent, not
permission to reopen or skip ahead in a mutable workspace. A budget-stopped
prefix stays incomplete even when all regular files happen to be in it.
Subsequent planning uses verified segments, not a directory rescan or Git's
index: tracked and untracked files are subject to the same selection rules.
This freezes **observed metadata**, not an atomic snapshot of a concurrently
changing filesystem or an attestation of source bytes. Single-window and
partitioned acquisition still have independent budgets; closure replay,
metadata projection, provider acquisition and whole-catalog decisions remain
bounded. Enumeration funding is not semantic-task or completion funding.

Fresh ordinary Start builds a **process-local authenticated membership index**
while the paid enumerator encodes each DFS batch. The encoding is the stored
segment: its ordinal, run, predecessor, records and frontier/EOF are covered
by its SHA-256. The index retains a 40-byte digest/length witness per segment
and compact relative regular-file descriptors with original segment and record
ordinals, role, language and observed size. Together these consume a bounded
32 KiB logical descriptor allowance; this is not a measurement of process RAM.
When relative descriptors crowd out segment witnesses, or absolute consumer descriptors
would exceed their small allowance, the writer discards the optional file cache.
The already committed DFS segments themselves are the membership pages. Only the
ordered 40-byte witnesses and scalar counts/quotes survive in the index; running
out of witness space still refuses. There is no second walk. Cursor creation, every batch and closure still require
the original pre-effect claims, including explicit cumulative limits.

Closing the live cursor does not by itself authorize a provider. To use the
index the owner must commit exact closure and match the config, final digest,
claims, batches, steps, work, counts and aggregate bytes. The acquisition CAS
precedes checking the private namespace and streaming each expected segment
once against its own length and digest. Verification failures consume the claim;
no checked prefix supplies a range. Under v8 the owner claim CAS must buy a separate 4 MiB
readback allowance **in addition to** the original 24 MiB. The resulting
28 MiB debit comes from the same owner before DFS or publication; no limit
is increased. The original 8 MiB control allowance remains for the claim and
progress head replacements (encoding, predecessor checks, staging and final
verification). The original four 4 MiB segment lanes cover JSON encoding,
staging write, staging reread and installed reread. The two publication rereads may each probe one extra byte on a malformed file;
two bytes are carved out of the 8 MiB head-control envelope for these probes.
Only the fifth segment
lane transfers. Hashing and comparison are CPU work on these bytes; this is
logical payload accounting, not RSS, filesystem block traffic or fsync cost. The reservation is cumulative, including a claim interrupted before
segment commit. Creation + all batches must still fit explicit lifetime, step,
work, storage, packet and deadline limits. No older claim can transfer a v8
reservation. An independently reopened status may inspect the committed
records, but cannot spend the live invocation's escrow or instantiate its index.

The sole partition-owner claim transfers the closed owner's readback once.
Its acquisition debit pays the existing head/config/descriptor lanes plus 256
logical control bytes per segment for revision accounting. Content is not
charged twice or obtained from another acquisition grant. Before each hash
window the live verifier debits the exact lengths from that one transfer; a
window covers at most 4 MiB and 64 segments. No unused portion becomes a
provider budget. The claim binds the schedule count/peak in advance; the
first range cursor can record the measured bytes/count/peak only after the
whole chain verifies. Link verification checks the actual against the claim.
The native small-window route retains its original bounded acquisition claim.

A window is **not** a durable checkpoint. Interruption after any window,
even after the last content hash but before final validation, leaves the owner
claim spent. There is no resume, prefix handoff, or new deadline. Verification
checks namespace cardinality, reads canonical ordinals through a pinned private
directory without following file links, and compares content SHA-256 and exact
length. A final metadata-only pass rechecks inode identity, size, mode and
change time for every name; the binding and revision of the directory itself
are checked again. This catches replacement and in-place changes between a
file's hash and its final recheck, even if mtime was restored. It is **not** an
atomic multi-file filesystem snapshot or a lock against a writer after the
individual rechecks; the resulting authority refers to the verified index,
not to later disk contents. Separate status inspection remains independent.

A singleton range is not a partial multirange plan: the same one-shot claim
drives every range in the verified plan, without a second provider grant.

This removes full-history *decoding* from the fresh handoff, not the need to
read history for tamper detection. Independent status inspection still replays
persisted segments; it cannot reconstruct the live index. A source edit need
not change previously observed metadata: actual source selection, supply and
source digest remain acquisition responsibilities. Retained older routes,
index capacity, acquisition and semantic limits, and deadlines remain distinct.

A paged partition claim separately pays for decoding and plan construction from
its remaining acquisition balance: four logical passes over authenticated segment
bytes (buffer, parse, decode and traverse), and sixteen over the expanded descriptor
size (URI and path, role, language, and fixed record cost) for selection, canonical
identity, copies and range planning. This supplements, not replaces, the v8 read
reservation. A single content read feeds both digest and bounded page buffer. Rows
enter the private plan builder in original segment/record order only after the
page digest and revision checks. No cursor or provider can use that builder until
terminal closure, counts, total descriptor bytes and final revision audit agree.
Native range planning still materializes/sorts a separately charged complete plan;
this is not constant-memory acquisition or a resumable membership index.

Bare 600-file regression: 599 short Go filenames, go.mod, four symbol-bearing
files. Before paging, the third batch refused a 93-byte descriptor with 18 bytes
left. This was neither a public 333-file threshold nor a semantic limit. The paged
fixture closed five segments and built 38 ranges. Partial acquisition under the
original deadline is not an inventory or a successful Describe.

### Range progress and the shared deadline

On a range-acquisition refusal, `ConfirmedProgress` is invocation-local and
non-authoritative: `Spent` counts acknowledged range reservation CASes, `Next`
counts confirmed cursor advances after service and observation, and `Captured`
counts receipt transfers that returned successfully. A lost reply can leave the
store ahead. Do not retry from these numbers, publish a prefix, or infer capture
from a cursor advance. The range deadline is still one absolute 15-second bound;
the 180-second durable deadline is independent, not an extension for a late range.

On the offline Darwin 600-file control at the membership checkpoint, 24 successful
range samples had medians of 216 ms for local provisioning and reservation,
12 ms for peer startup/readiness, 2.4 ms for peer service, 84 ms for operation
completion and 140 ms for receipt transfer. A separate diagnostic run counted
1,889 fresh storage quota scans, 541,887 entry visits and 7.45 s inside scans.
That count covers the command, not just transfer, and timings are not additive
across nested stages. Each scan still enumerates and stats the current namespace.
The walker now uses the fresh, identity-checked child descriptor directly instead
of reopening `.` again, and requests names rather than allocating directory-entry
objects. Admission, staging observation, final checks, debt and close rules are
unchanged. This reduces repeat work but does not make growing-store scans constant.

Use `TestBareSparse600Membership` for the membership/refusal control. Set
`CENSUS_REQUIRE_SPARSE600_PUBLICATION=1` to make the **same** bare fixture require
all 38 serviced/captured ranges, handoff, four Describes, global proposal, separate
review and copied publication. A normal refusal-control pass is not that positive.
`CENSUS_TEST_RANGE_TRACE=/absolute/new/path` records a Go execution trace of just
the test's bare subprocess (exclusive create). `go tool trace -d=parsed` exposes
paired monotonic regions for READY initialization, provisioning/reservation, peer
startup/readiness, service, completion, transfer, complete handoff, and fresh quota
scans. No handoff region means the stage was not reached, not that it took zero time.

### Empty transfers and the READY boundary

For an already serviced range with no selected inputs to take, the ordinal's
absence-CAS now records the original debit and `CAPTURED` together. Its inline
receipt commits to the actual observation, membership, predecessor, ordinal,
limits and deadlines. `EMPTY_RECEIPT` is its canonical digest preimage, not a
prior journal event. There is no source-staging effect between a claim and this
commit. A missing, modified, multiply linked or noncanonical ordinal cannot
stand for an empty receipt. A lost reply grants no retry. Nonempty transfers
retain a pre-staging `CLAIMED` record, immutable slot receipt and exact-predecessor
replacement. Range completion, grant consumption, peer service and the final
membership seal remain separate for both paths.

Isolated empty transfer, same quota-backed fixture: six storage reservations and
18 fresh scans on b9f4de9fc; two reservations and six scans with the single
absence-CAS (including its lock). Its logical debit is still 32,768 bytes. This
removes mutations, not quota checks on remaining mutations. No active reader's
retirement debt is adjusted.

The first remaining setup contract is independently reopenable READY. The current
initializer stores the authorization, creates a stable no-replace initialization
marker, publishes the immutable READY head, and selects READY by absence-CAS.
Reserve requires a verified selected READY predecessor, stores the exact tranche
and PENDING head, then replaces the selector. The current chain verifier reads
both the digest-addressed READY predecessor and the stable marker. Deleting either
makes reopening PENDING fail, even though their contents were identical. Reusing
a process-local DTO for one would weaken missing-record detection. A future local
protocol could make the first selected state PENDING, but must specify how a
single-use authorization/marker survives crash or missing-selector cases, how
readers verify lineage and remaining debt, and how old chains stay verifiable.
That is a versioned custody decision, not an optimization applied here.
