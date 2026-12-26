# Historical grouped inventory CLI connection contract

**Historical implementation notes, not current command guidance.** Public startup
is now `census SCOPE DIRECTORY` through the source-provider/common reference owner;
offline continuation and inspection of failures use that same directory. Source-start, retained-start, file operands and
manual artifact-root selection below are discontinued public syntax. Use the
[canonical directory workflow](inventory-directory-cli.md) and current help.
Underlying common-owner and acquisition mechanisms are not thereby deleted or
migrated; the older qualification statements below are source-bounded history.

This increment connects `lsp-trace inventory` to the common `inventory.Owner`
Start/Read/Submit/Cancel API. MCP is not connected. `source-start` launches an
explicitly configured ordinary provider; `retained-start` admits an existing current
provider record without launching one. Source-start
is qualified here only with controlled offline stdio processes, not real providers.
The CLI enforces one admitted invocation per canonical snapshot path. The
in-process Owner remains single-owner; its mutex is not a process lock.

## Source input and executor ownership

```sh
lsp-trace inventory source-start /tmp/source-inventory.json source.json
```

`source.json` uses the ordinary provider command/args/env inputs:

```json
{
  "Workspace": "/absolute/workspace",
  "Roots": ["."],
  "Filters": {"Includes": [], "Excludes": ["excluded.go"]},
  "DownDepth": 1,
  "UpDepth": 1,
  "Command": "/absolute/path/to/authorized-language-server",
  "Args": [],
  "Env": []
}
```

No provider is selected, installed, or authorized automatically. Source acquisition
runs under the caller context (the CLI installs explicit `os.Interrupt` cancellation where supported), with
ordinary `server.Start -> jsonrpc.NewWithTrace -> lsp.NewClient -> Initialize`.
SIGTERM now retains OS-default behavior and carries no application cleanup guarantee.
The provider must stay foreground and own its descendants; lsp-trace owns only its
exact direct child, parent pipes, Wait and joined readers. See [portable lifecycle](portable-child-lifecycle.md).
The acquisition chain is `inventory.Owner -> inventorySourceAcquire ->
provider.Acquire -> EnumerateWorkspaceUnbounded -> SelectedSourceFiles ->
DiscoveryAdapter.DiscoverUnbounded -> acquisition.AcquireMixedScopeWithBoundary`.
The last function owns 64-wide internal resolution groups and reuses the same
runner, caches, stable target IDs, graph merge and mixed-method traversal. There
is one logical scheduler request, not a caller-orchestrated batch lifecycle or
rediscovery per group. CLI and common inventory expose no batching controls.

`provider.Record` persists detached observed scope/enumeration/request inputs,
source bytes/digests, exact original result tokens as byte arrays, and explicit
scheduler/graph fields. Full records replay discovery and scheduling on reopen;
the private live invocation receipt is neither serialized nor reconstructed.
Independent altered inputs, parameters, discovery membership, and projections
are rejected. This is correspondence validation, **not authenticated custody**.
Interrupted/unable records retain original observations and locally checked
operation correspondence but explicitly do **not** claim completed replay; they
admit no description assignments. An inability in projection also retains the
source record rather than publishing a truncated assignment set.

Source/member packets use the existing mixed-description formatter and reading
assembler. Original source records are reachable via `Packet.SourceReading`
(`{"Structure":true}`), alongside the structural proposal. Numerical nomination
uses the shared `groupingOccurrences` / `projectGroupingFacts` V2 policy and
`PartitionGroupingInput` / existing Leiden kernel. Each raw incoming/outgoing
CALL site contributes one unit (including repeated equal ranges); each independently
bound nonidentity D/R occurrence contributes one unit. Identity-only D/R contributes
no weight. Reused scheduler uses do not multiply occurrences. Exact endpoint IDs
include namespace, supplied source identity and node fields; endpoints without
supplied source are excluded. `provider.Record.GroupingInput` supplies actual result
payloads, method parameters, source identities and observed execution order—not
fabricated native frames or seals. Native seal validation remains in the native
wrapper; ordinary source-record replay remains in the provider wrapper.
Original D/R and incoming/outgoing outcomes, observed-empty facets and depth
frontiers remain in the source record. Files and communities are not features.
Description parsing, exact-candidate review, semantic grouping, correction and
membership validation are the existing common path.

### Stops and remaining limits

Typed execution now records context termination as `CANCELED` or `TIMED_OUT`,
with a typed `ContextStop` cause; it no longer labels it `BUDGET_BLOCKED`.
Undispatched context stops and local execution-boundary failures are explicit
local events, not fabricated provider responses. Legacy outcome vocabulary is
otherwise unchanged. Source-start uses no acquisition/request timer and no
request-count budget. Context deadlines remain possible when supplied by a host.

Source-start exposes no resource budgets. Logical-scope execution accounts nodes,
requests, evidence and path work without quota admission. Its response/evidence
sizes are accounting, not inability thresholds. Enumeration and symbol flattening
use iterative traversal without entry, callback, path, target, symbol, string-byte
or nesting quotas. Requested relation depths must be nonnegative; they are user
scope, not the removed artificial maximum of 64. The mixed source formatter and
semantic grouping answers have no whole-packet byte admission budget. Common
inventory description submission uses `ParseSemanticResponseV2Unbounded`: the
same required fields, enums, nonempty values, duplicate/unknown-field rejection
and citation vocabulary, without answer-byte, text-length or limitation-count
quotas. The ordinary bounded worker parser retains its existing contract.

Remaining checks are semantic and representational: canonical URI/source identity,
required JSON fields/types/ranges, exact request/result/replay correspondence,
UTF-8 and disjoint eligible group membership, integer/coordinate overflow and
exact rational-to-float representability. Content-Length remains required, unique,
nonnegative and representable; the transport reads exactly the declared bytes,
growing with actual input, and reports truncated input. Standard-library JSON and
filesystem representability constraints still apply. Real provider/I/O failures
and caller cancellation remain qualified outcomes. Process-level OOM is not
converted into a false successful or complete result. No custom memory manager
or durable crash-recovery claim is introduced. Legacy explicitly bounded APIs
remain bounded; source acquisition and provider-free replay both use the new
non-resource-limited entry points.

### Regression coverage for removed gates

| Gate / owner | Regression evidence |
|---|---|
| 10,000 selected targets and final discovery validators | `TestUnboundedDiscoveryTargets`: 10,001 selected, complete, accounting valid |
| 100,000 symbols, depth 64, 1 MiB aggregate strings | `TestUnboundedSymbolFlatten`: 100,001 nodes, 66 levels, >1 MiB name; iterative helper |
| Wire nesting 128 | `TestSourcePayloadDeepSymbols`: actual valid nested JSON; malformed coordinates still rejected |
| Enumeration entry/work/path/depth quotas | Explicit unbounded entry plus provider acquisition/replay with tiny legacy traversal settings; million-entry/path extremes not materialized |
| Per-operation 16/64 MiB capture admission | Live controlled acquisition and replay with one-byte legacy settings; no 64 MiB source fixture allocated |
| 16 MiB JSON-RPC frame | `TestValidResponseAboveFormerLimit`: actual >16 MiB valid frame and exact result length |
| Conservative six-times-body formatter / 8 MiB budget | `TestMixedFolderUnboundedAboveConservativeLimit`: real body above former bound, exact packet round trip |
| 64 KiB semantic answer, 4,096-byte text, eight limitations | `TestSemanticResponseUnbounded` and `TestLargeDescriptionSubmissionReopen`: >64 KiB actual answer, nine limitations, preserved syntax/value checks and exact persisted/reviewed bytes |
| 8 MiB grouping answer and presentation quotas | `TestGroupingAnswerAboveFormerLimit`: actual >8 MiB valid answer; UTF-8 rejection retained |
| Current retained/source numerical policy reuse | Newly acquired controlled provider records versus shared projection: exact occurrence input, method facets, exclusions/frontiers, six raw CALL sites, identity-only D/R and Leiden weight; separately captured unavailable references |
| Actual source CLI | Repeated incoming/outgoing sites yield weight 6 (old merged path yielded 1), persistence/reopen, independent review and grouped content |

These are bounded functional and static witnesses, not whole-product or real-provider acceptance.

Writer admission covers startup, acquisition, teardown and terminal persistence.
Consequently progress reads and an external `inventory cancel` can report busy
while source-start is active; an external cancel command is **not** advertised as
stopping that process. Interrupt its caller context instead. The worker retires
and the provider is reaped before admission is released. New snapshots never
overwrite an existing snapshot. Reopen never replays uncertain source effects.

## Offline retained startup

```sh
lsp-trace inventory retained-start /existing/parent/new-inventory.json provider-record.json
```

Supply the complete current `provider.Record`, available as `View.Source` through
an explicit `{"Structure":true}` source-start read. Do not pass the enclosing View,
a Batch, classic MixedCollection, pinned wrapper or old store. `RetainedBatch`
shares the strict decoder with `ReferenceBatch` and the offline projection with
`SourceBatch`; `NewRetained` uses the same snapshot lifecycle. Explicit census
intent (`CENSUS_FRONTIERS_V1` / `CENSUS_EVIDENCE_V1`) must already be recorded.
Missing/unknown policies are refused; old records are neither changed nor converted.

The existing source bytes, exact result tokens, scope, method outcomes, occurrence
identities and raw-site Leiden weighting are revalidated on reopen. No workspace
fallback, provider/model execution, implicit quota or producer-authentication claim
is added. Collection-backed startup snapshots are refused. Current controlled
records were acquired through the existing hardwired stdio fixture, including a
separate method-unavailable observation; the classic fixture remains unchanged as
refusal evidence. The obsolete native-comparison adapter has been removed.

Current provider-record packets support explicit `Members`/`Sections`. Both nil
preserves the existing source packet's complete context delivery; explicit empty
Members selects only mandatory root/manifest/dependencies. Exact selected member
body/info sections preserve full membership metadata and reject unknown IDs.
SourceReading retrieves the complete original provider record on explicit request.
Changing selectors invalidates continuation cursors. These are current source
packets, not restored V3/V4 retained-context/index contracts. Structural membership
never becomes feature identity or accepted semantic grouping.

Group proposal/review are common Task kinds and common Submit log entries.
Membership names exact reviewed description candidate IDs. An independent review
binds the exact proposal ID/bytes. Starting a member description correction makes
its dependent group stale; previous reviewed content/history is retained. Group
correction requires another review. Unassigned reviewed items stay visible.
The reusable native catalog membership validator supplies unique group/member,
nonempty purpose and eligible-membership checks without its old budget/owner API.

## Small expected output

Controlled fixture, not live acquisition or semantic acceptance:

    PROVISIONAL — completeness UNKNOWN; absence PROHIBITED
    Value operations: bounded value-handling behavior [reviewed proposal]
      First — exact reviewed technical description, evidence reference
    Unassigned:
      Second — exact reviewed technical description, evidence reference

A correction to First makes the grouping `Stale: true`. Current `Groups` is then
empty and **every current reviewed description** is in `Unassigned`, including
First's last approved description while its correction is pending. After approval,
First's new candidate replaces the old candidate in current output. `History[].Groups`
keeps the old membership, purpose and descriptions separately. Every reviewed
description row (current, unassigned, or historical) exposes `Description` as
exact submitted bytes (`[]byte` in Go, lossless base64 in CLI JSON), including
whitespace and Unicode. `Content` is the readable parsed JSON projection of
those same bytes; its formatting is not byte-exact. Decode `Description` when
exact payload comparison is required. Returned rows are detached copies; saved
original answers are unchanged.
A fresh proposal and independent review restore current membership. `Groups` and
`Unassigned` are disjoint and together cover exactly the current reviewed IDs.
Cancellation preserves results; duplicate submissions remain idempotent.

## Connected command surface

`inventory source-start SNAPSHOT SOURCE_JSON` outputs the RunID and initial view.
`inventory read SNAPSHOT RUN` accepts an optional Selection JSON file; the default
shows grouped output without reading stdin. Pass `-` for an explicit Selection on
stdin. Index, original evidence, coverage and packet selection use the same
common Read API. `{"Structure":true}` reads the original source record plus derived
partition/facet ledger. Grouped output includes a link and qualification for this
selection. Current source/retained-start snapshots contain provider-record evidence;
the former classic comparison-snapshot adapter has been removed.
`inventory submit SNAPSHOT RUN TASK REV ACTOR ANSWER_JSON` supplies Actor from the
caller, not authored JSON. Caller must independently execute author/reviewer;
different labels alone do not prove independence.
`inventory cancel SNAPSHOT RUN` preserves results.

Example (build the normal CLI first):

```sh
lsp-trace inventory source-start /tmp/my-inventory.json source.json
# Use the returned Run field below.
lsp-trace inventory read /tmp/my-inventory.json RUN
printf '%s' '{"Index":{"Size":2}}' | lsp-trace inventory read /tmp/my-inventory.json RUN -
printf '%s' '{"Structure":true}' | lsp-trace inventory read /tmp/my-inventory.json RUN -
lsp-trace inventory submit /tmp/my-inventory.json RUN TASK REV HOST_ACTOR answer.json
```

`answer.json` is the common Answer JSON. `Description` and `Grouping` are base64
encodings of the **exact** UTF-8 JSON bytes (Go `[]byte` encoding); `Review` is a
Decision object with Candidate, Approve and Reason. The host supplies `ACTOR` and
must not derive it from authored JSON. A conflicting Actor field is rejected.
Group proposal bytes decode to `GroupProposal`: Groups (id, label, reason,
members), RejectionConditions, Uncertainty. Members are exact reviewed candidate
IDs. Empty Groups is an explicit all-unassigned proposal, still requiring review.

The current witnesses are `inventory-provider-record.json` and the separately
captured `inventory-provider-unavailable-record.json`. Their opt-in generator tests
use the existing current-test-executable `TestInventorySourcePeer` over stdio, not
installed-provider discovery or the retired fixturegen comparison adapter. Both
records retain two selected roots, one excluded source and up/down depth 1.

- The success record has one incoming and one outgoing nonempty CALLS entry,
  each reporting three raw sites: **six unit weights form one directed weight-6 arc**.
- Its two definitions and one observed reference are
  `IDENTITY_ONLY_EVIDENCE_NOT_WEIGHT`; they contribute no numerical weight.
- The separately captured unavailable record reports a real controlled -32601
  references error: zero reference occurrences, an `UNAVAILABLE` facet with
  unknown counts, and the same six-site CALLS weight. It was not produced by
  editing the success record.
- Both retain the outgoing `OBSERVED_EMPTY` facet with explicit zero entry/site
  counts. Neither witness establishes observed-empty references.

Current tests compare the shared provider projection, retain depth frontiers and
exclusions, and exercise exact description/review/grouping content with controlled
reviewer processes. These are protocol and structural-evidence witnesses, not
semantic acceptance. The frozen `inventory-grouped-native.json` remains unchanged
as refusal/historical evidence. Its former weight-2, V3/V4 shared-context/index and
schema-repair contracts are not the current retained-start format or instructions.

## CLI writer admission and recovery

Each CLI operation uses `<canonical-snapshot-path>.inventory-writer`, created
with portable `O_CREATE|O_EXCL`, as a nonwaiting exclusive guard. Relative paths
and ordinary symlink aliases resolve to the same snapshot/guard. Answer/selection
input and source-configuration validation occur **before** admission; `New`/`Reopen` occur
**after** admission. The guard covers state validation, mutation, commit and
receipt output. No stale pre-admission owner is reused. Reads participate because
`Reopen` can persist an acquiring-to-interrupted transition. Slow output holds
admission until that invocation finishes; contenders receive an explicit busy
error rather than waiting or overwriting.

Ordinary completion and errors release the invocation's own guard. A crash can
leave the guard in place, including after a commit but before receipt delivery.
There is **no TTL, timer, age-based takeover or automatic deletion**. For manual
recovery, establish that every possible owner has stopped, preserve/inspect the
snapshot, then remove only its `.inventory-writer` sidecar. Reopen and inspect the
state or retry the exact submission; a previously committed answer remains an
idempotent duplicate. Never remove a possibly active owner's guard. A guard-release
error reports failure and warns that the state may already be committed.

This is cooperating-CLI admission, not distributed locking or filesystem custody.
Direct API users must still obey the single-owner contract and must not write
concurrently with the CLI. Hard-link aliases, hostile path replacement, manual
lock removal during execution and unqualified network-filesystem semantics are
outside the contract. No Windows rename/runtime guarantee is claimed. There is
no fsync/power-loss guarantee, new database, daemon, autonomous author or lifecycle.
Historical stores are not opened or changed. Source observations are retained in
the new snapshot.

## Identity and dependency boundary

Retained source identities are exact canonical workspace-relative slash paths,
with exact path/URI correspondence. Case is not folded based on GOOS. Thus distinct
case-only paths remain distinct namespace members. Fresh source acquisition also
uses `os.SameFile` to reject selected aliases (including hard links) before discovery
or supply. This is an observation of the current filesystem, not an atomic snapshot
or custody proof. Retained replay never consults today's filesystem. Symlinks remain
ineligible under enumeration policy. Native Windows URI/path parsing still uses Go's
platform path rules; no synthetic Windows filesystem claim is made.

The original connection checkpoint described retained-member selection through
`internal/retainedcontext` and reported package chains through censusacquisition,
targetpacket, describeworker and their runtime/publication dependencies. It also
reported a whole-Windows-CLI failure in then-present inventorysuccessor code.
Those are historical checkpoint observations, not a recertified current dependency
closure or current Windows failure claim. Current provider-record selection uses
`inventory/packet.go` and the shared reading assembler; the classic comparison
adapter is removed. Remaining shared/classic consumers require their own bounded
retirement review. Local compilation and selected tests do not establish native
Linux/Windows/hosted runtime qualification.
