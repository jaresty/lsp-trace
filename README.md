# Experimental census, structure, inventory, and refactoring

This experiment separates acquisition evidence, provisional numerical structure,
and semantic work. Everything remains **provisional, not an accepted semantic
inventory**. No MCP, native Trace, legacy combined startup, hidden baseline dependency,
provider fallback, automatic refactor, or automatic semantic approval is exposed.

## Capture once; derive and continue offline

```sh
lsp-trace census SCOPE CENSUS_DIRECTORY
lsp-trace census read CENSUS_DIRECTORY
lsp-trace structure derive CENSUS_DIRECTORY STRUCTURE_DIRECTORY
lsp-trace structure read STRUCTURE_DIRECTORY
lsp-trace inventory start CENSUS_DIRECTORY DIRECTORY --structure STRUCTURE_DIRECTORY
lsp-trace inventory read DIRECTORY
lsp-trace refactor CAPTURE_DIRECTORY --direction outgoing > report.json
lsp-trace refactor CAPTURE_DIRECTORY --direction incoming --structure-capture STRUCTURE_JSON
lsp-trace refactor read report.json --occurrence OCCURRENCE_TOKEN [--after CURSOR] [--size N]
```

Without exploration, `SCOPE` is the workspace and roots are `["."]`; queries remain
selected-only. For one shared capture with depth-bounded dependency exploration:

```sh
lsp-trace census --explore-root REPOSITORY --down-depth 1 --up-depth 1 REPOSITORY/cmd/lsp-trace CENSUS_DIRECTORY
```

The canonical repository becomes the LSP workspace; `SCOPE` must be contained within
it. Only the initial relative scope is enumerated for discovery and inventory targets.
Reached repository dependencies may receive execution queries at the requested depths,
but remain context rather than new inventory targets. Exclusions, prunes, language
policy and source-alias checks still apply. Returned source bytes alone never grant
query permission. Both inventory and refactoring use this **same retained census**;
neither consumer recaptures or silently broadens it.

Each destination must be new and its parent must exist. Census uses the existing
provider owner, outgoing depth=1 and incoming depth=0 (override with
`--down-depth`/`--up-depth`). It writes **census.json**,
never inventory tasks or a partition. The immutable retained census reference binds
both native evidence and the terminal cleanup/cancellation outcome. A rewritten
manifest cannot promote failed evidence to ready. Valid partial diagnostics remain
readable; no overwrite or automatic retry is provided.

The independent `structure` owner uses existing Leiden parameters seed=1,
resolution=1 and unchanged endpoint/weight policies. **structure.json** binds exact
census identity and byte length, qualified members, execution-witness roots, and
canonical numerical detail in the existing global artifact store. Reopening replays
original census correspondence, not just internally consistent mathematics. Empty
task eligibility or no-target communities do not invalidate a structural result.

`inventory start` creates **inventory.json** and derives Describe selectors from
retained inputs. Omit `--structure` to derive/retain through the same independent
structure API. Supplied structure must match the selected census exactly. Two
inventories can consume one census without modifying it. No eligible Describe tasks
produces an explicit failed inventory, not fallback tasks or an invalid census.
Reads/start/derive/refactor need only normal user `artifact_store` configuration,
not provider configuration, PATH executables, or the source workspace.

`refactor` is a read-only JSON report before any inventory exists. It reports all
eligible pairs without structure, or only cross-community comparisons when supplied
structure is verified; same-community pairs remain `NOT_COMPARED`. The family rule
is Jaccard >= 0.5 **and** at least two shared neighbors, independently per direction.
Incoming comes from incoming observations, never reversed outgoing edges. Unknown,
failed, unavailable and partial sets are not empty. Connected families retain
isolates and within-family gaps; they are not cliques or semantic abstractions.
See [retained owner contracts and refactoring policy](docs/retained-owners.md).

`refactor work` adds a passive investigation/review/correction loop over selected
pairs from one frozen report v2. Triage v3 retains exact contribution bytes and
independent-actor `approve|revise` decisions, historical feedback and superseded
approvals in the same `triage.json` owner. Deliberate post-approval corrections use
all three current selectors (`--task`, `--revision`, `--kind`); ordinary claims do
not reopen approvals. Older jobs are refused, not migrated. Approval concerns the
investigation record only—not code changes, semantic equivalence, authenticated
independence or source-reading proof. See [native work and recovery](docs/refactoring-work.md)
and `lsp-trace refactor work --help` for executable actions and exact retry rules.

This is a clean break: previous combined-startup artifacts are unsupported and are
not migrated, even when their outer inventory snapshot version is also 5. Provider
and structural storage versions have separate validation contracts.

Ordinary read returns the saved Run and one metadata/index entry without claiming work. Explicit `read DIRECTORY --worker WORKER --request REQUEST` persists an assignment before returning its native packet; use this pull loop for execution. Copy actual task IDs,
revisions, evidence IDs and kinds; follow `Page.Next`. `Next` is page-local, not a
whole-run completion signal. After all descriptions are approved, the default
read exposes the grouping task.

```sh
# The experiment's inline JSON convenience remains supported.
lsp-trace inventory read DIRECTORY '{"Index":{"Size":8}}'
lsp-trace inventory read DIRECTORY '{"Export":{}}'

# Baseline lossless selection-file/stdin contract:
lsp-trace inventory read DIRECTORY RUN selection.json
lsp-trace inventory read DIRECTORY RUN - < selection.json

lsp-trace inventory assignment DIRECTORY RUN TASK REV EVIDENCE KIND
lsp-trace inventory assignment DIRECTORY RUN TASK REV EVIDENCE KIND --out NEW_BUNDLE
lsp-trace inventory read DIRECTORY --worker AUTHOR --request UNIQUE_REQUEST
lsp-trace inventory respond DIRECTORY RUN TASK REV AUTHOR describe description.json --assignment ASSIGNMENT_ID
lsp-trace inventory respond DIRECTORY RUN REVIEW_TASK REV REVIEWER revise CANDIDATE reason.txt --assignment REVIEW_ASSIGNMENT_ID
lsp-trace inventory respond DIRECTORY RUN REVIEW_TASK REV REVIEWER approve CANDIDATE reason.txt --assignment REVIEW_ASSIGNMENT_ID
lsp-trace inventory release DIRECTORY RUN ASSIGNMENT_ID WORKER
```

Assignment KIND is exactly `describe` or `review`. No-selector orientation delivers
short active instructions, the exact candidate for review, a community overview,
then root-first `member` source sections with file/range locators before detailed metadata.
Root membership does not prove project ownership; captured ranges may be identifiers,
not whole definitions. Exact bytes and native range/status qualifications remain unchanged.
For no-selector orientation, without `--size` (or with zero), a page contains three author or four review parts,
so a small singleton source appears on the first page. Explicit `--size` still counts
parts, not bytes. Larger bodies/communities continue with `--after TOKEN` and the
same task/member/section arguments; no source or observation is dropped.

Selective provisional authoring and independent spot review are permitted. Support
central claims with inspected source and necessary context; disclose unread scope
and missing critical evidence. Read the exact review candidate completely.
`COMPLETE` is a response verdict, not exhaustive reading or semantic acceptance.
The original semantic JSON schema is unchanged; keep specific supported central
fields rather than replacing them with generic limitation paragraphs.

Every community member, including non-root contributors, remains accessible.
Omitted or null Members/Sections retain orientation: instructions, exact review
candidate, overview, root-first bodies, relationships, then full metadata through
that orientation's `Page.Next`. Explicit non-null selectors (even `[]`) instead
return only their stable union: Members bodies first, then Sections in caller order,
deduplicated before resolution. No instructions, candidate, member-info or default
prefix is added. Duplicate Members are invalid; duplicate Sections and overlap
are delivered once. Supported sections: `root`, `manifest`, `dependencies` with
member sentinel `-`; `member`, `member-info` with an exact ID. Explicit pages default
to two parts. Request member-info for range provenance and missing-source reasons.
Unselected bodies are NOT_DELIVERED, not EMPTY or UNAVAILABLE; identifier-only
captures must not be reconstructed. For instructions/schema and the complete
candidate, start a fresh no-selector orientation for the same Task with an empty
cursor, then follow its own Next. `AdditionalReading` selects
original task evidence; `SourceReading` selects paginated acquisition evidence.
Archived original prompts are metadata, not current exhaustive-reading instructions.
`Packet.Roots` and reviewed `Sources` remain plural—there is no first-root summary.
Orientation presentation `root-first-packet-only-v4` remains unchanged; explicit
presentation `precise-selection-v1` invalidates old additive-selection cursors,
not retained acquisition identity. Selector arrays remain identity-bearing: keep
order, duplicates and nil versus empty exactly on continuation; do not normalize.
Assignment flags cannot express empty arrays; bundle helpers refuse their export
before publication. Use native JSON `inventory read` for them (no bundle output).
Packet cursors bind the selected task, evidence,
selectors and presentation, not unrelated claims, submissions or reviews. Selected
task/dependency changes still stale them; global index/grouping bindings are unchanged.
Cursors from the earlier global packet fingerprint must be restarted.
Snapshot format 5 adds canonical assignment history.
Format-4 inventories are refused and left untouched; conversion is not implemented.
The Describe/review/correction lifecycle is preserved behind fenced acquisition.
Ordinary acquisition selects pending work only; deliberate post-approval correction
uses an explicit exact current Task selector (not an unclaimed direct submission):

```sh
# CURRENT_TASK_JSON is the full Task object returned by Index or Receipt.Current.
lsp-trace inventory read DIRECTORY --worker CORRECTION_WORKER --request NEW_REQUEST --task "$CURRENT_TASK_JSON"
```

The object contains exact `ID`, `Kind`, `Revision`, and `Evidence`. Targeting supports
current record describe/review tasks, including an approved record's next describe
revision. It does not retarget grouping; grouping retains ordinary acquisition.
`respond describe` describes the provisional community, not an accepted atomic
feature. Shared run coverage remains separately readable through Coverage and
Structure; no-target/source-less communities remain visible but create no phantom
tasks. Zero eligible communities cannot produce a ready inventory.

A correction author reads the explicit `RejectionReading` selector for the latest
rejected candidate and feedback. Review packets contain the exact current
candidate and independent review instructions, never automatic rejection history.
Refresh task bindings after every transition. Conflicting retries/stale cursors
fail; an exact previously accepted submission is an idempotent duplicate.

### Filesystem handoff to a harness

`assignment --out NEW_BUNDLE` saves only the current selected native page. It refuses
an existing destination and stages files in a temporary sibling before publication.
`packet.json` holds the ordinary Selection and View and is authoritative; `brief.md`,
`manifest.json`, numbered exact-byte part files, and (when fully delivered on that
page) `candidate.json` are derived reading views. Fragments are explicitly labeled;
no continuation or whole-metadata read is performed automatically. Without `--out`,
the existing display-escaped stdout presentation is unchanged.

Packets and native selections are the sole code-evidence environment for authors
and reviewers; exported parts are permitted. There is no repository-access prerequisite.
URIs and source paths are locators, not permission for direct filesystem access: no
checkout, raw artifact store or prior semantic conclusions may supply fallback evidence.
Navigate claim-critical context through native selections; if insufficient, narrow the
claim or report precise missing context instead of inventing a full body from an identifier.
Export alone does not establish evidence sufficiency or full coverage. Native CLI readers
may internally read retained source objects; this operating contract is not a security
sandbox and introduces no new context selector or capture capability.

The harness, not the CLI, invokes authors and independent reviewers. Successful
`respond` and `submit` JSON acknowledgements include `Receipt.Current`: the submitted record's
current Task/Evidence/CandidateID/ReviewedRevision/Pending at response time, including
exact retries after advancement. This is not global `Next` or an immutable original
transition; grouping receipts omit it. Acquire a new claim for subsequent review/correction;
Current is not permission to bypass allocation. See [the reusable harness procedure](docs/inventory-harness-workflow.md)
for short worker prompts, native response submission and correction loops. This is
mechanical handoff support, not a model runner, autonomous orchestrator or batch API.
Bundle export is optional; native Selection/View packets need no filesystem bundle.
Parallel allocation uses explicit `read --worker --request`; `respond --next` is not implemented.
Request IDs are run-wide and immutable. Successful waiting/blocked/complete results
are persisted too: exact retry returns the original result, even after work changes.
A later poll requires a new request. Allocated requests return their claim's current
active/completed/released/canceled/superseded disposition, never another task.
Conflicting worker, target, or ordinary-versus-targeted reuse fails. Parse, busy and
precommit errors do not record a successful request. A new request returns assignment,
waiting (all globally unfinished tasks—or the exact target—are in flight), complete
(including grouping review), or blocked. Self-review is blocked.
Fence IDs bind immutable run/nonce/request/worker/full Task/allocation position/target/
original outcome fields using the existing digest helper; mutable disposition is separate.
This is canonical data consistency, not authentication or hostile-history security.
Release requires exact active assignment and worker; replacement gets a distinct fence.
Claims have no timeout. Mutating CLI commands may return busy while the writer guard is held.
`Answer.Assignment` and matching Actor/task/revision are required by `submit` too.
Acquisition packet errors preserve the claim in `PostAssignmentError`; retry the same
request or release it. No model is invoked. See the harness workflow for recovery.
Both submission commands emit one JSON schema: `Accepted: true`, `Receipt`, and
`Directory` only, with no implicit context read or unrelated descriptions.
Cancellation after successful submission still attempts that accepted acknowledgement
and exits 1 with a post-submission context diagnostic.
There is no legacy text or compatibility output mode. Failed submission emits no
acknowledgement. Output-device failure can prevent delivery; no second acknowledgement
is attempted. See the workflow's error/exit contract before treating a nonzero exit
as rejection or retrying an answer.

Optional parent guidance is
[lsp-trace-retained-work](cmd/lsp-trace/embedded-skills/lsp-trace-retained-work/SKILL.md),
retrieved with `lsp-trace skills show lsp-trace-retained-work` without configuration,
provider, store or workspace access. Workers use `inventory --help` and native handoffs;
parents must include the core's explicit launch constraints, especially staged grouping
and all-contributor independence. See the
[rule-location checklist](docs/qualification/parent-retained-work-rule-locations.md)
for delivery gaps and unexecuted roles; this guidance does not establish native-only qualification.

## Selected evidence and relationships

Lossless read modes include `Packet`, `Evidence`, `Coverage`, `Structure`,
`StructureRead`, `Discovery`, `Relations`, `Rejection`, `Reviewed`, `Grouping`, `GroupIndex`,
`Index`, and `Export`; select only one mode per request. Metadata does not claim
source validation. Export validates global provider correspondence but reports
`ContentValidation: DEFERRED_NOT_READ`. Packet/source reading verifies the exact
selected object digest, UTF/range projection and selected content. Missing or
corrupt required evidence fails without workspace access or reacquisition.

```sh
lsp-trace inspect DIRECTORY callees Caller --size 1 --json
lsp-trace inspect DIRECTORY callers Callee --file tiny.go --json
lsp-trace inventory read DIRECTORY '{"Discovery":{"Name":"Caller","Page":{"Size":8}}}'
```

Names are exact and case-sensitive. Ambiguity is returned, never silently chosen;
refine with `--file` and, if needed, one-based `--at LINE:COLUMN`. Graph relations
and original provider observations are separate sections. Copy the complete
returned Next command to continue both independently. Low-level `Relations`
selects exact `NodeIDs`, `Direction` (`incoming`, `outgoing`, `both`) and `Kind`
(`graph`, `observations`) with a bound `Page` cursor.

A retained incoming graph edge does not prove an incoming provider query. Default
census up=0 can yield incoming FRONTIER/UNKNOWN; successful empty outgoing uses
remain separately counted even where another traversal marks the node frontier.
Unavailable, partial, unknown, successful-empty and observed-nonempty are distinct.
None establishes repository completeness, runtime behavior, or absence of a call.

### Bounded partition inspection and explicit evidence

`{"Structure":true}` returns the first **actual community** page. It no longer
implicitly returns the whole structural proposal or hydrated provider evidence.
Use one `StructureRead` selector and follow every `Page.Next` as `Page.After`:

```sh
lsp-trace inventory read DIRECTORY '{"StructureRead":{"Kind":"communities","Page":{"Size":8}}}'
lsp-trace inventory read DIRECTORY '{"StructureRead":{"Kind":"roots","Page":{"Size":8}}}'
lsp-trace inventory read DIRECTORY '{"StructureRead":{"Kind":"members","Community":"EXACT_COMMUNITY_ID","Page":{"Size":8}}}'
lsp-trace inventory read DIRECTORY '{"StructureRead":{"Kind":"detail","Page":{"Size":4}}}'
lsp-trace inventory read DIRECTORY '{"StructureRead":{"Kind":"evidence","Page":{"Size":4}}}'
```

Kinds are `communities` (default), `roots`, `members`, `detail`, and `evidence`.
The optional exact `Community` selector is valid only for roots/members. The first
three return partition rows, including unavailable-source dispositions; they do
not infer features. Detail returns the complete stored typed partition-detail
JSON; evidence explicitly hydrates the original provider evidence as reversible
readable JSON. Neither is an implicit side effect of community inspection.
Partition inspection cursors bind the partition and selection, not a caller-invented
grouping. Explicit `evidence` remains available on valid retained failed/canceled
runs even when no partition was prepared; its cursor binds the retained acquisition,
content and selector. Other Structure modes still require a partition. Admission
is unchanged, so unavailable/corrupt retained dependencies still fail closed.

### Reversible readable delivery

Packet root/manifest/dependencies/member-info sections use
`lsp-trace.readable-json.v2`; member bodies remain exact original source bytes.
Explicit detail/evidence uses the same codec. Concatenate each section's decoded
`Content` bytes without separators, checking offsets, total length and whole-section
digest. JSON transport base64 is only the byte carrier, not the presentation.
The typed detail envelope contains its readable document under `Structure`.

The document carries the complete grammar, dictionary, ordered object schemas,
shared source-set values and ordered data. Scalars retain their JSON types:

- `["r",n]` references `dictionary[n]`.
- `["o",n,values]` is an ordered object with keys `schemas[n]`.
- `["a",values]` is an array. All original containers are tagged, so original
  literal arrays resembling these tags cannot be confused with references.
- `["s",n]` references `shared[n].value`, with the exact declared occurrence count.
- `["t",n,...rows]` is a nonempty array of ordered objects sharing schema `n`.
  Each row is a structural list of typed cell values, not a tagged node. Singleton
  tables remain arrays; empty arrays, null, and mixed ordered layouts stay distinct.

Packet metadata uses `lsp-trace.readable-json.rows.v1`: line breaks between actual
structural rows, dictionary entries, schemas and shared definitions are inserted
before native splitting. Record headers identify section-local paths, schema IDs
and exact byte spans; they are not durable source citations. When relying on
metadata, inspect relevant values with their schema/occurrence context. Native parts prefer row line boundaries;
records exceeding the byte/line bound continue explicitly across parts. Nested
records can overlap. Concatenate Content only, not display headers. The renderer
never parses an arbitrary fragment or reconstructs the whole carrier. This
row-aware boundary presentation is new; historical reading units could split rows
and strings. No capacity or semantic-comprehension claim follows.

Only exactly equal canonical serialized `Sources` objects share a value. Distinct
executions, observations, roles, URI/version/observation descriptors and occurrence
multiplicity remain distinct; null/empty and source order are preserved. Original
length/digest checks bind exact reconstructed compact Go JSON; noncanonical input
and invalid UTF-8 carriers are refused rather than normalized. A valid literal
Unicode replacement rune remains valid source content. Source prose remains visible in the JSON.

**Selective reading does not establish unread claims.** Inspect dictionary/schema/
shared values and occurrence roles needed for the claims you make. Hash verification
or following references alone is not comprehension. The formatter's request binds
section digests and lengths instead of duplicating all section bodies; the packet
retains complete delivery for readers who need it.
The same Describe/review lifecycle remains in place. Every available community
member, including non-root contributors, is rechecked at submission and review.
An earlier successful read does not authorize a missing or changed source.

These changes reduce storage and delivery duplication, not the evidence required
for a claim. They do not guarantee a community fits an author's context. Complete
section assembly and retained semantic/numerical replay still occur for each
operation; there is no path/mtime or cross-process verdict cache. No runtime or
memory bound is claimed. Unsupported older-format inventories stay unchanged and
cannot be continued by this format-5 CLI. Conversion is not implemented; no migration
or reacquisition is performed by continuation commands.

## Review and grouping

The host supplies execution-derived actor identity. Reviewer and author must be
distinct executions, not merely different strings. The CLI enforces distinct actor
labels and exact bindings; it cannot establish that a human/model actually read
and understood the evidence. No automatic semantic approval exists.

```sh
lsp-trace inventory read DIRECTORY '{"Grouping":true}'
lsp-trace inventory submit DIRECTORY RUN TASK REV ACTOR answer.json
lsp-trace inventory browse DIRECTORY RUN list --size 20
lsp-trace inventory browse DIRECTORY RUN show EVIDENCE CANDIDATE AUTHORED_REV
lsp-trace inventory export-references DIRECTORY RUN
lsp-trace inventory cancel DIRECTORY RUN
```

Descriptions optionally include `invariants` entries `{statement, kind: "observed"|"intended", evidence: [locator]}` and a separate `questions` string list. Include all useful distinct supported invariants from already inspected evidence, without a count cap or mandatory extra exploration: observations are analyzed-version bounded, intended invariants require cited documented contracts, and unverified questions are not invariants. Original required description fields remain required; old descriptions remain valid.

`submit` accepts the existing `Answer` JSON: `Description` and `Grouping` are exact
bytes encoded as base64 in JSON; alternatively `Review` is an object containing
`Candidate`, `Approve`, and nonempty `Reason`. `Actor` must match the host argument
if included. `ReferenceMembers` declares claim-critical context on descriptions;
review rechecks that context as well as all available community members. Pending
corrections do not replace the exact last-approved description; reviewed content
retains plural source bindings and position encodings.

Group-propose and group-review use `read Grouping` and `submit`, not `assignment`.
Proposal fields are `Groups`, `RejectionConditions`, and `Uncertainty`. Each group
has `id`, `label`, `reason`, and `members` containing exact eligible **reviewed
candidate IDs**, not source/node IDs. Rejection enables correction. Approval
preserves immutable history. Later description transitions invalidate current
grouping without erasing history; regroup against current reviewed candidates. An
active targeted correction counts as unfinished work. A submitted description transition
also fences obsolete active grouping claims as `superseded`; accepted receipts survive.
Numerical structural nominations are not semantic approval or feature identity.

## Configuration and ownership

Use an isolated `XDG_CONFIG_HOME`. The ordinary user TOML is
`$XDG_CONFIG_HOME/lsp-trace/config.toml`, for example:

```toml
artifact_store = "/absolute/existing/ordinary/store"
default_profile = "go"
[profiles.go]
command = "/absolute/path/to/already-installed/gopls"
```

The store must already exist. Only normal user TOML selects it; workspace and
explicit provider-file store settings are rejected. No artifact-store flag exists.
Continuation needs store configuration, not a provider profile or source workspace.
Moving the inventory alone does not move its referenced objects. The cooperating
exclusive writer guard covers mutations before reopen through output, including
worker/request reads and their waiting/blocked/complete outcomes. Ordinary reads,
assignment display/export, browse, export-references and relationship questions
fully validate one coherent published snapshot without acquiring that guard or
saving inventory state. Concurrent publication may leave a reader on the older
snapshot for its entire command. Busy mutations fail, never wait, merge or
automatically retry. On Windows an open reader may refuse snapshot replacement;
failed publication is reported and may be retried after readers close. No power-loss
or hostile-filesystem guarantee is added. Root-close/guard-release errors affect
exit status.

Reserved admission-name comparisons use NFC/lowercase universally. Allowed names,
IDs, digests, URIs and fingerprints are not rewritten. Exact marker lookups remain
filesystem-dependent. Standard Go filesystem APIs do not promise private UID
ownership, native exact-FD installation, hostile-namespace containment, quotas,
CAS/journal semantics or crash durability. Checked staged cleanup and canonical
snapshot hashing/rename remain unchanged. The provider owner manages one foreground
child, not a process tree; successful shutdown gets one second of cooperative grace.

## Repeat acceptance

The current independent-owner acceptance command is:

```sh
env -u GORACE -u GOOS -u GOARCH -u MINIMAL_LIVE_GOPLS \
  GOENV=off GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOWORK=off \
  GOTELEMETRY=off GOPACKAGESDRIVER=off GOFLAGS=-mod=readonly \
  go test ./census ./structure ./refactoring ./inventory ./cmd/lsp-trace \
  ./internal/inventoryconsumer ./internal/acquisition/provider \
  ./internal/publication ./internal/sourceobject
```

The external Python/native-runner procedures below describe the earlier combined
startup harness, not qualification of this clean-break API. They require their own
explicitly authorized adaptation before use; no live provider run is implied by the
controlled checks above. `TestLiveCensusRetainedWorkflow` is adapted but opt-in only.

The current grouped path has controlled, dependency-free `TestGrouped*` fixtures
in `inventory/group_workflow_test.go`. These cover the fresh owner, exact persisted
partition, complete member delivery, offline continuation, rejection/correction,
last-approved visibility, unsupported old snapshots, failed preparation, and
cancellation. Controlled actors are not real independent semantic acceptance.
Current native/external consumers explicitly collect all community/root pages and
all detail/evidence parts before the original exact partition/root checks. Compact
packet metadata is restored with the shared Go codec; source/candidate bytes are
not decoded as metadata. The Python harness builds a test-only Go codec bridge
with the existing native build helper before clearing PATH and passes its absolute
path to its controlled actors. It adds no public CLI command or Python codec.
`TestCurrentFormatOfflineConsumer` exercises current-format collection and the
controlled lifecycle against the maintained isolated Go fixture. Historical v2
fixtures remain historical checks, not current-format producer qualification.
Live native-runner activation still requires the parent's final coordination.
The external workflow consumer now expects plural community evidence; its live
execution remains a later authorized gate. Historical root-oriented fixture
results do not qualify this new contract.

```sh
# From the candidate checkout; Python 3.12+, Go 1.27.4, cached modules,
# and installed gopls v0.23.0 are prerequisites.
python -m unittest discover -s scripts -p test_native_contracts.py -v
python -m unittest discover -s tests/e2e -p "test_*.py" -v
# Set MINIMAL_LIVE_GOPLS to the absolute installed gopls path, then:
python scripts/check_native_contracts.py
```

The shared executable path is **`evidence/('lsp-trace' + GOEXE)`**, using the
standard toolchain's `go env GOEXE` convention, not an OS-specific implementation.
The runner checks target/host toolchain agreement (cross-compilation is not native),
removes stale output before building, then injects absolute `MINIMAL_CLI_BINARY`.
The direct harness queries the toolchain before clearing PATH; actor processes use
only the supplied absolute path. `tests/e2e/test_workflow_binary.py` checks suffix
alignment, offline injection, cross-target refusal and stale-binary removal.
Local and three-OS CI use the same commands above. The single execution owner is
`scripts/check_native_contracts.py`; `scripts/check_checkpoint.py` only forwards
arguments to it. Default qualification requires the pinned provider, named Go
root run/pass events, and both live Go and external CLI workflows. Missing roots,
skips, failures, malformed events, or missing providers fail rather than downgrade.
Runtime checks use strict offline module resolution, local dependency custody and
the unchanged zero-exemption platform guard. The default rejects all untracked Go,
including ignored Go; stage admitted source and move generated Go outside the
checkout first. Local checks never install or download.

For deliberate partial local checks:

```sh
python scripts/check_native_contracts.py --offline-only
```

This reports **NOT-FULL-QUALIFICATION** and does not run either live gate. During development only, `--include-untracked-go` guards
all on-disk Go files rather than requiring index equality. Both flags are rejected
in GitHub Actions; neither substitutes for the final default tracked/live gate.

Each invocation creates a unique `evidence/native/run-*` directory; no manual
cleanup is required. The binary remains outside that run directory. The real
`tests/e2e/workflow_cli.py` process and its separate actors retain raw child
stdout/stderr, inputs and exit statuses at their own process boundaries. The outer
runner captures the harness process, not unobserved grandchildren. CI uploads
run evidence even on failure. See `NATIVE-QUALIFICATION.md` for provenance and limits.

The external harness uses two disposable two-function modules outside the candidate
(one exercises calls and one same-name ambiguity). It removes provider config,
makes source paths unavailable, empties PATH, reads/digests complete selected
packets, exercises relation continuation and rejection/correction/grouping through
fresh CLI processes, and removes/corrupts actual retained objects. Separate
`tests/e2e/workflow_actor.py` processes read their own exact assignments and emit evidence
receipts. Their authored text and approvals are **controlled acceptance examples,
not genuine semantic acceptance of arbitrary repositories**. Pure named classifier
controls cover unavailable/empty/partial distinctions; the live gopls fixture does
not force provider UNSUPPORTED. Named race gates cover acquisition/cleanup/owner
and classifier paths in historical expansion evidence; the consolidated default
does not add a race, full-suite, fuzz or stress run.

`ADMISSION.tsv` records source/declaration correspondence; `ADMISSION.md` explains
admitted support and deltas. Ignored `evidence/` contains logs and extraction aids,
not runtime dependencies. Native Windows hosted results remain pending. Separately
reported tiny clangd/C success is partial, not “any LSP” support: profile
`language_ids = ["c"]` is not propagated by the existing census configuration
adapter. This expansion does not repair that gap or stamp guessed language IDs.
