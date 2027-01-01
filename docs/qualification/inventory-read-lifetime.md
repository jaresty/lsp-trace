# Inventory read: first-verified-byte lifetime

## Decision and boundary

One user-facing inventory evidence read owns one temporary Git-byte resolver.
A complete repository/source binding is verified on its first successful lookup;
those bytes remain usable until that read ends even if the repository's config,
blob or locator changes afterward. This is **not an atomic filesystem snapshot**.
A different unverified binding must still pass fresh Git safety, mapping and
content checks; the operation-local historical commit-type exception is described
below. Each retry, continuation and independent `Owner.ReadContext` starts fresh.

This optimization introduces **no arbitrary resource quotas**. An earlier
candidate's source/retention/request/work/metadata limits and terminal budget
errors were withdrawn before qualification of this revision. No replacement
limit, eviction/reload, spilling, fallback or persistent cache was substituted.
Resource policy is a separate deferred decision. Large operations can retain
large amounts of memory; this change does not promise a hard overall memory bound.

## Custody and explicit dispatch

- `ReopenReferenceReadContext` creates its private resolver before
  `reopenWithOperations`, covering both reopen admissions and selected delivery.
- `ReadOperation` owns it, is one-shot, rejects copied/closed handles, and exposes
  idempotent `Close` for abandonment. Origin cancellation also releases it.
  Hosts must `defer operation.Close()` after a successful reopen even when they
  might not perform a read. `ReadContext` consumes and closes it on success/error.
- `Owner.ReadContext` creates and defers closure of its own independent resolver.
  It does not borrow a resolver from another operation or store one on the Owner.
- Inventory's private context carrier is not a context-value key. Only exact
  internal read dispatch recognizes it; derived contexts cannot discover it.
  Public read entrypoints create fresh ownership, ordinary reopen strips it, and
  `referenceReaderFor` strips it for ordinary/submission readers. Explicit read
  admission uses the private `referenceReaderForRead` path instead.
- Inventory strips the carrier at the structure/census bridges and before
  context-aware external object callbacks. `TestReadLifetimeContextBoundary`
  checks both nested contexts and callback non-disclosure.
- `structure.DeriveCaptureForInventoryRead` and
  `RevalidateCaptureForInventoryRead` pass the internal-package capability to
  the matching census `...ForInventoryRead` bridges. They share private
  implementations with the ordinary APIs; they do not duplicate validation.
- Ordinary structure/census entrypoints omit the capability. They never look for
  a resolver in context. Internal bridge functions are exported only for Go
  package visibility and require a type from `internal/capturegit`; this is not
  a user CLI token or a new standalone authorization credential.
- No resolver field is added to exported dependencies, evidence, projections,
  cursors or Owner. Temporary readers and their source resolver do not appear
  in delivered data.
- CLI read/assignment/browse/export defer closure. Delivery releases bytes before
  detached rendering; claim errors and no-work paths close before rendering too.
  Startup, submission, review, standalone census/structure and refactoring do
  not automatically acquire or inherit this reuse behavior.

## What remains fresh

Current Owner authority/state replay, candidate, task, revision, actor and scope
fences are unchanged. `refreshReferenceReader` still rebuilds admission and
revalidates retained acquisition/partition/object dependencies. Capture/artifact
inspection and replay are not cached across those checks. Existing published
snapshot and cross-process semantics are not strengthened into a transaction.

Source membership (selected versus explicitly admitted support) is checked before
**every** lookup, including hits. Every requested encoding, UTF-8/range conversion
and delivered provenance comparison still runs. The key contains all nine
`capturegit.Repository` fields and all five `capturegit.Source` fields, not merely
a path, blob or digest. Only successful resolutions are retained; returned bytes
are cloned. Failed or canceled misses do not seed entries, so repair can be
observed by a later lookup. Successful entries are never evicted/reloaded during
the lifetime.

**Historical implementation note (original read-lifetime qualification):** the
following paragraph records that earlier baseline comparison, not the current
implementation. The later batch/locator and commit-fact changes mean its
byte-identical-file and ordinary-`Resolve` statements no longer describe the
current scoped path.

`internal/capturegit/git.go` and `read.go` are restored byte-for-byte to the
pre-change baseline. The ordinary Git integrity, environment/configuration,
subprocess cancellation/waiting and auxiliary-read behavior is unchanged. The
new resolver merges its owning cancellation with each lookup context, then calls
ordinary `Resolve`. There is no new subprocess output cap or WaitDelay.

## Current commit-type fact boundary (2026-12-31)

`ReadScope` retains a historical native observation that the pinned object was a
commit, keyed by the exact nine-field `capturegit.Repository` value: `Version`,
`Root`, `GitDir`, `CommonDir`, `Workspace`, `RequestedWorkspace`, `Prefix`,
`ObjectFormat` and `Commit`. The fact is published only with a successful complete
repository/source binding, after checked accounting, key/result cloning and the
final cancellation check. A failed or canceled attempt publishes neither bytes nor
a new fact and does not remove earlier successful facts.

For a new full binding under that same repository key, the private scoped resolver
may omit only the repeated native commit-type query. It still validates the source
binding and freshly checks the locator (including linked-worktree routing), object
format, configuration and alternates, selected path/mode/blob mapping, actual blob
type and batch framing, content digest and byte length. This fact is not current
object immutability, authority or a cached repository-safety verdict. Native mapping
or content checks can still refuse a changed or unavailable object. A different
repository key must establish its own type fact.

Unscoped `capturegit.Resolve` and capture's `Entries` path still check commit type
freshly. An independent operation starts with no facts. Within one operation, an
already successful full fourteen-field repository/source binding still returns
cloned retained bytes; fact reuse does not broaden that byte-cache key. Owning and
lookup cancellation remain combined, and Close/origin cancellation drop byte,
payload-accounting and commit-fact maps. There is no persistent cache, fallback,
eviction or new resource quota.

## Memory accounting and scaling

`ReadStats` is measurement, not admission. Counters use checked arithmetic only
to prevent real integer wraparound. No numeric policy threshold controls them.

- `Bindings`: successful distinct complete binding keys in the lifetime.
- `UniquePayloads` / `UniquePayloadBytes`: distinct digest+length payload
  identities, for measurement only. Different full bindings still verify
  separately and retain separate allocations even when payload identities match.
- `PayloadBytes`: sum of actual source lengths retained by binding.
- `PayloadCapacityBytes`: sum of retained source slice capacities. This can
  substantially exceed payload length because ordinary Git output buffers grow.
- `KeyBytes`: lengths of the explicitly cloned strings in complete binding keys.
  Historical commit-fact keys share the owned repository strings from the first
  successful binding for that exact repository; they do not clone or charge those
  strings a second time. The payload-identity key likewise shares its owned digest.
- `EntryBytes`: platform-dependent inline map key/value sizes, including each
  binding, unique payload identity and unique nine-field repository commit fact.
  A new fact adds `unsafe.Sizeof(Repository{})`; later bindings under that same
  repository key add no further fact entry charge. `unsafe.Sizeof` is used only
  for size measurement, not memory access.
- `Retained`: current logical retained capacity + key strings + inline entries.
  `PeakRetained` is its lifetime maximum. Other totals remain as historical
  observations after closure; maps and payload references are dropped and
  `Retained` becomes zero.

This does **not** measure map buckets, allocator size classes/slack, temporary Git
verification buffers, caller clones, view/JSON assembly, subprocess memory or
process RSS/heap. No reliable total-process allocation attribution is claimed.
Retention scales with the sum of distinct complete-binding source capacities
and key/entry data resolved during the operation, not just the selected output
body. Full admission may resolve sources not ultimately delivered. Caller-owned
output can outlive resolver cleanup. Resource policy for larger workloads remains
deferred rather than hidden in this optimization.

## Historical bounded read-lifetime qualification

The observations below belong to the original read-lifetime candidate/comparison,
not a rerun of the current batch/locator or commit-fact implementation. In particular,
the Git command counts, timings and inline-entry totals are historical; current
accounting additionally includes unique commit-fact entries as described above.

All qualification is offline with controlled fake-provider temporary Git fixtures.
No live provider, network, installation or repository-wide test campaign is used.
The eleven paused slice-14 paths remain byte-identical. Native candidate and
comparison builds apply the same external overlay excluding those paused changes;
only the comparison additionally removes this optimization. No protected source
is rewritten to perform that comparison.

Focused guards cover the complete key, cloned results, selected/support membership,
encoding/UTF-8/ranges, config/blob/locator mutation within versus between operations,
failure then repair, fresh artifacts/authority, copied/closed/concurrent use,
initial/active/hit/origin cancellation, direct-child reaping, abandonment and
success/error/cancellation release. Practical compatibility fixtures admit a
16 MiB + 1 byte source, 4,100 tiny-source requests and valid metadata/auxiliary
content over 1 MiB through ordinary integrity rules. They do not allocate 1 GiB
merely to cross a withdrawn policy or establish large-workload capacity.

The paired inventory fixture observed two successful binding misses and 177 hits
per operation, reducing actual Git commands from 1,253 to 14. Its peak logical
retention was 3,976 bytes: 122 payload bytes in 2,048 bytes of slice capacity,
1,400 key-string bytes and 528 inline entry bytes. It returned to zero current
retention on delivery. These numbers depend on fixture paths and architecture.

The exact native CLI pair observed:

| Mode | Baseline Git | Candidate Git | Baseline wall | Candidate wall |
|---|---:|---:|---:|---:|
| First claim | 1,785 | 14 | 17.936 s | 0.501 s |
| Exact retry | 1,785 | 14 | 17.607 s | 0.188 s |
| Continuation | 1,785 | 14 | 17.911 s | 0.188 s |
| Explicit selection | 1,596 | 14 | 15.748 s | 0.183 s |

First-claim comparison permits only assignment ID/nonce normalization. Retry,
continuation and explicit response bytes match exactly. Each operation still
resolves its two bindings anew; the result is not a cross-request warm cache.
These are single controlled observations, not a latency distribution, production
capacity estimate or platform extrapolation. Separate inventory-fixture timings
are retained in the external handoff rather than conflated with native timings.

Useful focused roots are `TestReadScope*`, `TestCapture*ReadScope*`,
`TestCaptureInventoryReadBridge`, `TestReadLifetimeOwnership`,
`TestReadLifetimeContextBoundary`, the existing named `TestReadOperation*`
authority/artifact guards, and `TestReadLifetimePairedMetrics`. Native proof uses
`TestInventoryReadLifetimeNative` with exact candidate/comparison binary paths in
`INVENTORY_LIFETIME_CANDIDATE` and `INVENTORY_LIFETIME_BASELINE`; it is skipped when
those inputs are absent. The handoff retains exact commands, overlays, hashes,
raw outputs and logs. The earlier capped implementation and its test logs remain
superseded historical evidence, not qualification of this revision.

## Current bounded CI qualification (2026-12-31)

The portable selector adds these five package-qualified roots, all in
`lsp-trace/internal/capturegit`, from `commit_scope_test.go`:

- `TestCommitScopeNativeCounts`
- `TestCommitScopeFreshRefusals`
- `TestCommitScopeHistoricalType`
- `TestCommitScopeSuccessPublication`
- `TestCommitScopeFactOwnership`

The portable lane grows from 47 to 52 roots. The independently pinned transitions
19→29→39→47 remain guarded, with 47→52 added; all prior lane memberships and
10-minute process timeouts remain unchanged. The eight batch/locator roots remain
the same eight roots. Native discovery on a clean `ccd7fd1b0b115d9185f4d8a01ba096f70efdf787`
archive with exactly the five current capturegit Go-file overlays and the authorized
CI/docs overlays found 254 offline package-qualified roots plus one separately
discovered live root: 255, versus 249+1=250 before the five additions. Discovery
is not execution or full qualification.

In that offline macOS archive, the actual platformguard passed, 87 native Python
guards and 63 support tests passed, and all five new Go roots passed normally with
`-count=1 -timeout=3m`. No provider/live test, network installation, race rerun or
repository-wide Go suite was run for this documentation/CI update. The eleven
paused slice-14 changes were excluded. External command receipts, selection and
custody evidence are retained at
`/Users/schwa/recovery/commit-doc-ci-20261231-mdkdp8iy/`.

The batch compatibility fixture now separately exercises tab/newline **Git tree
paths** without checkout. The removed physical newline-directory/filesystem-path
fixture is not equivalently covered by that test or by locator-response parsing.
This is a coverage distinction, not a new source-policy claim or hosted-platform
acceptance.
