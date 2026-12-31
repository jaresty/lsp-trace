# Independent retained owners

Optional parent guidance for existing inventory or selected retained-report pair triage:
`lsp-trace skills show lsp-trace-retained-work`. Workers use `inventory --help` or
`refactor work --help` and native handoffs, with the parent's explicit launch constraints.
See the [rule-location checklist](qualification/parent-retained-work-rule-locations.md) for
mandatory delivery limits. Accepted08 coordination and separate readers do not establish
pending04/06/12 integrations, native-only all-role qualification, or semantic acceptance.

## Independent capability capture (slice 05a, experimental v3)

```
lsp-trace census capture /absolute/scope /absolute/new-capture
lsp-trace census capture /absolute/scope /absolute/new-capture --queries queries.json
lsp-trace census inspect /absolute/new-capture
lsp-trace census source /absolute/new-capture --path src/main.py --start 0:0 --end 1:0 --encoding utf-16
```

Flags may precede or follow the two capture positionals. Only `--queries` is
accepted; exploration/depth flags are refused. The normal user TOML selects the
artifact store and capture provider. Inspect needs only the artifact store; it does
not consult the retained workspace or resolve/start a provider. An explicit v2 query
plan authorizes finite mixed-edge recursion; no plan means document-symbol capture only.

Capture writes **capture.json**, not the legacy **census.json**. Its immutable schema
is `lsp-trace.census-capture.v3`; the detached provider invocation/state use
`lsp-trace.provider-capture.v3`. Incompatible experimental carriers are explicitly refused, not migrated. This carrier does not construct
`MixedExecutionResult`. Inventory startup now consumes capture v3 directly; legacy
census/structure commands remain separate. Refactoring now consumes exact capture-v3 references and emits self-bound v2 reports; incompatible old inputs are refused.

Capture requires one existing Git repository with tracked files clean against exact
HEAD before provider startup and after owned cleanup. All untracked and ignored
files may exist, but do not thereby become source. Selected committed regular-file
blobs are read and bound before initialization/DidOpen; source bodies are not copied
into the object store. Missing blobs or invalid bindings fail preparation even without
a query plan. Git postcheck failure retains a failed diagnostic carrier and original
LSP evidence where publication succeeds. Capture-specific
replay checks canonical relative roots (or `.`), lexical enumeration membership,
and the enumerator's exact slash-delimited pruning policy without reading a
workspace. Source digest identities require lowercase SHA-256 hexadecimal syntax.
No configuration resolver, environment recorder, configuration-file store, or
`--analysis-input` option is added. Language IDs and existing selection policy remain
metadata. Untracked `go.work`, arbitrary configuration, environment, dependencies and
provider defaults may influence analysis without being interpreted or captured as
configuration evidence; analyzed version remains unverified. Committed selected
configuration filenames follow ordinary source policy. With no query plan,
only advertised document symbols are requested; the other methods carry explicit
`no-query-plan` reasons. Zero advertised capabilities is valid source capture, not
semantic readiness. D/R positions never come from symbols or preparation.

A plan is strict JSON (unknown internal fields, duplicate keys and trailing data
are refused). Example, with the actual source digest and byte length substituted:

```json
{
  "version": "lsp-trace.capture-queries.v2",
  "downDepth": 2,
  "upDepth": 1,
  "queries": [{
    "path": "x.go",
    "digest": "sha256:<64 lowercase hex digits>",
    "byteLength": 21,
    "encoding": "utf-16",
    "position": {"line": 1, "character": 5},
    "definition": true,
    "references": true,
    "includeDeclaration": true,
    "prepare": true,
    "incoming": true,
    "outgoing": true
  }]
}
```

Coordinates are zero-based and validated against retained source at acquisition;
UTF-16 surrogate-splitting positions are refused. References require an explicit
`includeDeclaration`; directions require explicit preparation. An invalid source
binding/position refuses the whole plan before provider dispatch, preserving already
retained source and a failed diagnostic where available. Invalid plan syntax fails
before destination creation. The client offers only UTF-16. An absent server encoding
uses the separately labeled LSP 3.17 UTF-16 normative default; a conflicting or invalid
selection refuses positional queries. An explicit empty `--queries` value is a
preflight error, not an omitted plan. Absent/unadvertised, false/unsupported,
invalid/unknown and supported advertisements remain distinct.

Initialization params/result and each observation's params/result have exact object
references; result tokens retain opaque extensions. They are JSON payload bytes,
not frames, transport IDs, original error envelopes, or authenticated provenance.
Mandatory protocol values are checked independently of internal projection fields;
legal opaque extensions such as a DocumentSymbol `flat` value remain preserved.
A transport error has zero result-token bytes; JSON `null` is a result, not an
absent error result. Prelaunch/refused states have no initialization or encoding
observation. Local context stops use typed canceled/deadline metadata, separately
from RPC cancellation codes. `Attempted` means RequestResult was entered, not that
a wire frame was sent; an independently recorded stop boundary binds that distinction
in replay. The boundary retains its typed cause and exact diagnostic, including
error wrappers. Finalization cannot overwrite that execution stop; final typed
causes are separately retained in `FinalContextStops`, including both cancellation
and deadline when cleanup joins them. The final failure diagnostic is not normalized
or discarded. Stops before unqueried entries and at completion cannot become success.
Observed initialization and its replay use exact lowercase protocol keys. Opaque
case-distinct extensions such as `Capabilities`, `DefinitionProvider`, and
`PositionEncoding` neither replace the actual fields nor change support/encoding.
Legacy `Initialize` behavior is unchanged. Prepared-item authority likewise uses
only exact lowercase `uri`; an opaque `URI` cannot authorize or suppress a query.
Directional params preserve the original item bytes and extensions at the
`RequestResult` input boundary. Transport framing is not retained; controlled
fixtures separately check the dispatched item's protocol values and extensions.
Incoming/outgoing item queries bind the exact preparation result or prior call-result
`from`/`to` item locator and preserve opaque item data. A recursive call item is not
re-prepared. Relationship projection/reading use v2 and expose the supplied observation as
`Query.Item`, whose locator identifies the real preparation or call result. No `Prepared`
compatibility alias or fabricated preparation record is emitted. Each direction remains
independent of ordinary method errors in the other.

### Mixed-edge recursion

Every explicit seed starts independent down and up BFS traversals. Down uses requested
definitions and outgoing calls; up uses requested references and incoming calls. Each
relationship step consumes one hop; preparation and source loading consume none. Depth
zero dispatches no relationships, depth one queries the seed only, depth two also queries
first-hop anchors. Reached anchors never switch traversal direction. D/R use exact returned
Location starts or LocationLink target-selection starts, without inferred symbol ownership.

`Traversals` retains seed, direction, depth, parent use, exact originating occurrence,
operations/reuse links and frontier/refusal reasons. `Attempts` retains each actual operation
and independent outcomes. Exact operation keys include provider context, method/direction,
params, encoding and pinned repository/source digest AND length. Visited convergence retains
links to the earlier expansion; duplicate observations/sites and natural caller-to-callee
orientation remain intact. No reverse availability or complete-graph claim is inferred.

Without `explorationRoots`, admission remains selected-only. Explicit exploration roots
must contain selected roots and remain within the same workspace and pinned repository;
existing exclusions, pruning and language policy apply. Recursive admission and replay
use capture's scope-relative slash-prefix directory pruning, not legacy component-name
matching: `generated/nested` excludes that subtree, not `generated/nested-near`, and
`generated` does not exclude `other/generated`. Explicitly named pruned file/root inputs
remain refused; a same-named regular file encountered in a directory walk is not a pruned
directory. Reached support records retain causal origins and independent source/supply
receipts in `SupportSources` and `Anchors`.
They are not new seeds or selected sources. The current directory-only CLI selects its
ordinary directory scope; narrower caller-supplied API selection is not widened by the plan.
Qualified symbol/relationship component reading can resolve expressly retained support
blobs, labeled `verified-support-source`; ordinary source and symbol-path selectors remain
selected-only. Reading pages derive `SourceVerification` from the resolved symbol or
relationship component: `verified-selected-source` yields `VERIFIED_SELECTED_SOURCE_ONLY`;
`verified-support-source` yields `VERIFIED_SUPPORT_SOURCE_ONLY`. This distinction is part
of the revision-bound metadata on initial, Replay and Next pages. Plain source selectors
remain selected-only. Replays/continuations freshly inspect evidence and resolve exact Git
bytes. These explicit support rules qualify the historical selected-only reader descriptions
below; they do not add selection or acquisition authority.

The existing optional API `MaxRequests` budget is honored without a new default cap;
execution/request timeouts and caller cancellation remain explicit. Legacy scheduler
node/path/evidence/message limits are not a claim of capture enforcement. In particular,
the existing JSON-RPC framing reader has no response-byte resource quota, and finite depth
does not bound total branching, retained bytes, or memory. No new transport/quota framework
is introduced. Acquisition restart remains separate; repeated finalization returns the
same immutable terminal evidence.

Inspect freshly checks all global invocation/state/protocol references, recomputes
traffic, dependencies and method outcomes, and checks the terminal manifest binding.
Source-body reads and source-content/coordinate-receipt verification are explicitly
**DEFERRED**, not silently treated as verified content. It performs no mutation,
recapture, workspace fallback, or consumer-readiness evaluation.

The independent `census source` command freshly validates global capture/original
references, requires clean retained Git admission and postcheck, and resolves only
the requested selected committed blob. It verifies commit/path/blob/mode correspondence,
SHA-256 digest and byte length, validates whole-body UTF-8, then returns an exact
half-open UTF-8/16/32 range with byte offsets and identities. Provider failure alone
need not prevent reading. Later dirty/deleted workspace source is not a fallback or
a dependency. Local Git objects must remain available: capture does not pin them,
fetch them, guess relocated repositories, or provide self-contained export. See
[capture-source.md](capture-source.md) for range syntax, layouts and limits. Its v2
carrier heading is historical; the v3 admission contract above supersedes those version
statements. The range syntax and local-Git requirements are unchanged.

Lifecycle is `acquiring` then `completed`, `failed`, or `canceled`, with terminal
publication after owned provider cleanup. Ordinary method RPC errors and invalid
method payloads remain method evidence and need not make the transport lifecycle
fail. Initialization, fatal transport, cancellation, cleanup and publication errors
are not successful capture. Interrupted `acquiring` reads as `interrupted` without
rewriting it; there is no retry/resumption. Destinations are exclusive creations.

All outputs retain `ANALYZED_VERSION_UNVERIFIED`, authority=0, accepted=false,
completeness=UNKNOWN and absence=PROHIBITED. Consumer readiness is NOT_EVALUATED;
symbols, graphs, numerical grouping, inventory and refactoring are NOT_ADMITTED.

## Capture-owned reading foundation (slice 03)

`census reading DIRECTORY --source PATH --start L:C --end L:C --encoding utf-16`
or `--evidence` opens a bounded selection. `--after TOKEN [--size N]` resumes or
replays using only the directory and saved cursor. The initial page supplies its
own `Replay` cursor. `census read` remains the separate legacy command.

The census reading owner reuses source authority, `readablejson.Build/Reading`,
and `inventoryreading.SplitRecords`, not task-oriented assembly. It validates one
consistent inspection per request; source mode additionally verifies the selected
Git blob. Evidence mode projects that inspection without Git/source access and
keeps verification DEFERRED. Exact parts, producer spans, digest/length and fixed
presentation versions bind the revision. See [capture-source.md](capture-source.md).

This remains a reading component, separate from shared inventory/refactoring CLI
coordination. Cursors allocate no claims, grant no read credit or work authority,
and do not restart acquisition. Existing inventory task/candidate fences remain.

Slice08 added `refactor work` for explicitly selected retained-report pairs.
Slice12 admission requires a self-bound v2 report from a completed capture; historical reports/jobs are not rewritten. Both production domains use `internal/workcoordination` decision helpers;
each domain retains its own snapshot, eligibility, identities and completion.
Slice13 extends the same triage owner to strict v3 contribution/review/correction
history, without changing report v2 or the shared coordination algorithms. Initial
pair bindings and submission history replay to current tasks, pending candidates,
latest approvals and feedback; historical claim eligibility is rechecked at its
submission prefix. Exact payload bytes survive persistence and retry. Old jobs
reject rather than migrate. Explicit targeted corrections preserve prior approval
until replacement approval, while ordinary claims leave approved pairs settled.
The triage owner validates report content, not old census/graph admission or source
truth. Review approves only the exact investigation record, never code changes,
equivalence, authenticated independence or source-reading credit. Source unavailability
can block the separate slice12 reader without preventing report-content review.
See [refactoring-work.md](refactoring-work.md) for native selectors, lossless history
reading, passive worker-driven claim/read/submit/release and current-state retries.

## Capture symbol observations and selected reading (slice 04)

```sh
lsp-trace census symbols /absolute/capture-directory
lsp-trace census symbols /absolute/capture-directory --path src/main.py --name main
lsp-trace census symbol /absolute/capture-directory --occurrence OCCURRENCE_TOKEN
lsp-trace census reading /absolute/capture-directory --symbol OCCURRENCE_TOKEN --size 1
lsp-trace census reading /absolute/capture-directory --after READING_CURSOR --size 2
```

These are offline consumers of **capture.json v2**, not acquisition, grouping,
inventory or refactoring commands. They use only the normal user artifact-store
selector; provider settings are unnecessary. No supported symbol method is mandatory.
List output retains method support and availability (including unqueried, error,
null, empty and nonempty) even when an exact, case-sensitive name filter yields zero
rows. `--path` must be a canonical selected relative path, not an absolute path or a
scope expansion. Without that filter, foreign/unselected and malformed observations
remain visible with their limitations. Correspondence is evaluated before filtering.

An **Occurrence** token identifies one retained result-tree observation: the complete
capture evidence reference, attempt ID/method and typed array/field path. Identical
rows at different indices remain different occurrences. `Locator` retains attempt,
query, preparation and item ordinals; `ResultPath` starts at the original method
result, then follows `children`, `from` or `to` as applicable. The bound original is
available through `census inspect`'s `State.Attempts[Locator.Attempt].Result`; original
payload bytes are not repeated in every symbol row or reading page. Tokens are
strict versioned navigation data, not authentication or authority.

An optional **Subject** hashes capture evidence, retained repository and complete
selected Git source identity, exact name/kind, replay-established encoding and exact
selection range. Matching document/call observations can share it without merging
their occurrence provenance or outer extents. It is **source correspondence only**,
not semantic identity or a cross-capture identifier. Duplicate names at different
selections stay distinct. Multiple candidates and differing outer extents are
explicit qualifications; no first-match canonical extent is chosen. A valid explicitly
chosen occurrence remains readable despite sibling extent conflicts.

Nested document symbols inherit the original attempt document URI. Flat
SymbolInformation and call items use their exact explicit URI, which must resolve
to exactly one selected source before source access. Flat information has no selection
range: it may provide a location excerpt but never an invented identifier range or
selection-based subject. Duplicate interpreted keys, mixed/hybrid shapes, invalid
coordinates, unsupported encoding and invalid UTF-8 deny readable extents while
retaining diagnostics. Unknown extensions remain opaque in original evidence.

**Source-bearing qualification and reading require local Git available through the
normal environment and the retained repository/objects still present.** The existing
resolver verifies commit/path/blob/mode, digest and byte length. Deleted workspace
source is supported; workspace bytes, network, providers and recapture are never
fallbacks. Missing Git or objects leaves observations and availability visible, with
explicit source-unavailable limitations and no readable source page. Presence of
`Repository`/`Source` metadata alone is not verification; consult `SourceResolution`
and `Readable`. Evidence-only reading and help remain Git-independent. This follows
[accepted slice02 P2](qualification/capability-slice-02-plan.md#p2--committed-source-custody-and-local-resolution).

Symbol reading composes the existing source reader and bounded text splitter under
one freshly inspected capture view. Encoding comes from replay; there is no symbol-mode
encoding override. Parts reconstruct the exact reported extent, while compact page
metadata preserves the occurrence, optional subject, supporting locators, source
identity and ambiguity/conflicts/limitations. `Replay` and `Next` retain the symbol
selection across process restarts; page size is not revision material. Symbol-only
presentation/cursor versions do not change existing source/evidence v1 JSON or
cursors. Mixed selectors and incompatible mode/version pairs are refused. Stores
close before success output; read, close, cancellation and output failures are errors.

Controlled offline fixtures exercise this behavior; they are not real-project or
server-analyzed-version evidence. The existing capture qualification remains literal:
**authority=0; accepted=false; completeness=UNKNOWN; absence=PROHIBITED;
ANALYZED_VERSION_UNVERIFIED**. Neither a readable extent nor a shared subject admits
semantic inventory/refactoring work or establishes later slice06/12 integration.

## Capture relationship observations and selected reading (slice 05)

```sh
lsp-trace census relationships /absolute/capture-directory
lsp-trace census relationships /absolute/capture-directory --method incoming --attempt capture-3
lsp-trace census relationship /absolute/capture-directory --occurrence RELATIONSHIP_TOKEN
lsp-trace census reading /absolute/capture-directory --relationship-source COMPONENT_TOKEN --size 1
lsp-trace census reading /absolute/capture-directory --after READING_CURSOR --size 2
```

These offline capture-v2 consumers require no document symbols, prepared call items
for definition/reference queries, grouping or inventory. `--method` accepts only
`definition`, `references`, `incoming`, or `outgoing`; `--attempt` selects a retained
relationship attempt ID. Invalid filters fail. Availability remains visible even
when filters yield no rows. It separately records capability advertisement,
original attempt outcome/reason/error/context stop, raw result shape and component
source readability. Raw `null` and `[]` remain distinct despite both original
capture outcomes being `empty`. A missing retained attempt after interruption is
not successful empty evidence; no-plan skipped attempts retain `no-query-plan`.

Definition rows preserve the original query URI/position and the reported
`Location`, `Location[]` or `LocationLink[]` variant. Link components distinguish
`target` extent, `target-selection` and optional `origin-selection`; the origin
hint never replaces the query. References retain reported locations and
`includeDeclaration`, not inferred caller functions or call edges.

Incoming rows mean returned caller → exact prepared callee. Outgoing rows mean
exact prepared caller → returned callee. `call-site` components use the caller URI
in both directions, not the attempt's source path. The queried prepared item is
selected by exact preparation/item locators. Duplicate rows/sites and selfcalls
remain separate observations; no reverse availability, deduplication, transitive
edges or name/containment identity is inferred.

Use a row's `Occurrence` for inspection and a component's `Token` for reading.
These canonical versioned tokens bind the complete evidence reference, attempt,
method, typed result path, and component role/ordinal. Call endpoints reuse exact
slice04 occurrences/subjects, including conflict qualifications; definition and
reference locations do not manufacture symbols. Interpreted malformed shapes
remain diagnostic observations without readable authority. Opaque extensions
remain in original evidence, not copied into each row.

Component reading composes the same selected-source reader and text splitter.
URI resolution must identify exactly one selected source; foreign/unselected
locations remain observations with no fallback. Local Git, retained objects,
digest/length checks, replay encoding, range bounds and selection containment are
required for readable text. A query point does not authorize an inferred enclosing
excerpt. `Replay`/`Next` freshly revalidate and preserve relationship/component
provenance; page size is not revision material. Relationship-only versions and
omitted optional fields leave existing source/evidence/symbol cursors unchanged.
Mixed source/evidence/symbol/relationship selectors are refused. These commands
acquire no new evidence and grant no semantic acceptance or recursive graph scope.

## Commands and authority

| Command | Owner and effect |
| --- | --- |
| `census [--explore-root REPOSITORY] SCOPE CENSUS_DIRECTORY` | Acquire through the existing provider; publish `census.json` and native retained evidence only. |
| `census read CENSUS_DIRECTORY` | Strictly read the manifest and freshly validate retained diagnostic evidence. |
| `census symbols DIRECTORY [--path PATH] [--name EXACT_NAME]` | Freshly inspect capture v2 and list qualified observations plus method availability; no inventory prerequisite. |
| `census symbol DIRECTORY --occurrence TOKEN` | Revalidate one exact observation and its source-correspondence qualifications. |
| `census relationships DIRECTORY [--method METHOD] [--attempt ID]` | Inspect independent retained definition/reference/incoming/outgoing observations and availability. |
| `census relationship DIRECTORY --occurrence TOKEN` | Revalidate one exact relationship occurrence without inferring edges. |
| `census reading DIRECTORY --relationship-source TOKEN [--size N]` | Read one verified reported component through the shared reader, retaining relationship provenance across continuation. |
| `census reading DIRECTORY --symbol TOKEN [--size N]` | Read the selected verified Git extent with occurrence/subject metadata and resumable symbol selection. |
| `structure derive CENSUS_DIRECTORY STRUCTURE_DIRECTORY` | Require a ready bound census; retain provisional numerical structure and `structure.json`. |
| `structure read STRUCTURE_DIRECTORY` | Verify exact census correspondence, policies, roots, source/member bindings, and deterministic numerical detail. |
| `inventory start CAPTURE_DIRECTORY INVENTORY_DIRECTORY [--subject OCCURRENCE_TOKEN ...]` | Directly admit capture v3, derive actual rooted numerical communities or explicitly selected subjects, and create independent task/assignment/semantic state. `--structure` is rejected. |
| `refactor CAPTURE_DIRECTORY --direction outgoing\|incoming [--structure-capture STRUCTURE_JSON]` | Version-2 exact capture-reference report over selected-file function/method subjects; no inventory or implicit partition. Optional capture-community context must freshly revalidate and cover every candidate uniquely. |
| `refactor read REPORT_JSON --occurrence TOKEN [--after TOKEN] [--size N]` | Fresh complete-report revalidation followed by the shared committed-Git occurrence pager; reported candidate/neighbor occurrences only, with selected/support role inferred from evidence. |

Explicit `census read` includes `Native`, the freshly validated provider reference
view (original diagnostic observations and source identities, not source bodies).
Explicit `structure read` includes `Numerical`, the validated canonical structural
document. Capture/derive outputs remain compact manifests/results. No pagination or
silent truncation is applied to these explicit diagnostic views.

Only normal user TOML selects `artifact_store`. No command has an alternate store
flag. Offline commands do not resolve provider profiles, launch providers, or use
workspace fallback. Capture source-bearing readers invoke existing local Git; they
fail explicitly when it is unavailable. Paths in evidence are retained locators, not live-file access.
All destinations are exclusive creations; existing directories are never adopted,
overwritten, automatically retried, or migrated. Inventory mutations retain existing
host writer admission. Readers do not mutate their selected input.

The host injects store capabilities, never deserializes them. Every object is bound
by exact digest and byte length. Global native state/protocol dependencies are
verified afresh; source bodies remain selected-only dependencies. There is no mutable
validation verdict cache. Numerical/readable detail uses the existing artifact store,
not another storage framework.

## Shared acquisition envelope

Default capture uses `SCOPE` as workspace with roots `["."]` and selected-only queries.
Explicit `--explore-root REPOSITORY` instead uses the canonical repository workspace
and requires a contained scope. Its relative scope remains the entire initial discovery
selection and inventory target boundary; the repository is not enumerated as seeds.
Execution may explore reached dependencies inside the explicit envelope at the existing
requested depths (defaults down=1/up=0). Source exclusions, prunes, language denials,
canonical URI containment and live symlink checks remain enforced. Incoming evidence
requires actual incoming observations, not reversed outgoing edges.

The retained scope records `ExplorationRoots` separately from `Roots`. One deterministic
admission policy governs live execution and complete/partial semantic replay. Replay
uses recorded policy, metadata and causal receipts, not the current workspace. Explored
sources retain absolute returned-source descriptors and AFTER_RESULT receipts; successful
preparation is separately recorded BEFORE_QUERY and never creates discovery source rows.
A dependency without a prior captured returned source cannot be supplied under this
representation. Capturing returned bytes alone does not permit execution queries.

Inventory and refactoring consume the same census, with no consumer-specific acquisition
policy or independent recapture. Exploration does not strengthen qualifications:
`ANALYZED_VERSION_UNVERIFIED`, authority=0, accepted=false, completeness=UNKNOWN,
absence=PROHIBITED.

## Census terminal qualification

`census.Capture` persists `acquiring` before invoking its callback. That callback
returns `provider.Record` and an error only after provider/transport cleanup. Valid
returned evidence is retained with a non-cancelable cleanup context even if the work
context ended. The immutable evidence artifact includes `ready`, `failed`, or
`canceled` and its safe failure classification. Manifest fields must agree with that
bound outcome. `census.Open` supports diagnostics; `census.OpenReady` additionally
requires a ready outcome and no provider-record failure. Legacy structure derivation uses this library boundary. Inventory instead uses
exact capture-v3 admission and freshly recomputed capture projection.
There is no public outcome-less record-import function.

A process interrupted while `acquiring` is read as `interrupted` without rewriting
or resuming it. Retention/publication failure is not success. Content-addressed
orphan objects may remain after failure; this is not a GC or crash-durability promise.
Provider error strings are not copied into terminal metadata; original observations
remain the diagnostic source. Zero discovered targets retain provider rejection
semantics. Zero eligible inventory tasks is distinct from census/structure validity.

## Capture inventory (combined 10+06 implementation candidate)

Inventory snapshot format 6 retains the immutable capture reference and a digest-and-length
bound compact capture detail object. Reopen does not consult mutable `capture.json`; it
freshly calls `structure.RevalidateCapture` and compares selector/source metadata exactly.
Older inventory snapshots are refused, not migrated. `Preparation` is selector metadata,
not an assertion that a numerical partition exists.

Default startup admits only actual kernel communities with `DescriptionEligible=true`.
`StructureRead` kind `roots` returns `CaptureRoots`, one row per original seed, including
duplicates and explicit unresolved/conflicting/unavailable reasons. Support-only groups
remain inspectable but have no Describe task. Insufficient grouping produces a failed
startup disposition and no synthetic singleton work.

Repeatable `--subject` selects exact selected-source occurrence tokens without numerical
partitioning. Duplicate canonical subjects and support-only selectors reject; an explicit
occurrence can choose a readable conflicting extent. Packets retain source/extent
provenance. Every selected body uses the shared exact-reference committed Git reader;
submission freshly validates required members and declared context. Legacy discovery and
relationship selectors disclose unavailable and point to capture detail/evidence.

Native process tests cover startup, paging, retry, completed claims, next description and
independent candidate reading. This is not semantic acceptance or full legacy-suite
migration. Source-file deletion is covered while retained Git remains available; complete
workspace-directory deletion was not qualified because separate Git directory admission
is unsupported by the unchanged shared Git owner.

## Legacy structure and independent inventory lifecycle

Structure uses the existing directed occurrence-weight policies and default seed=1,
resolution=1. Root joins require native identity plus the original execution witness;
qualified endpoint IDs never substitute for native node IDs. Numerical detail remains
canonical and reversibly readable. Reopen rederives its input from original global
census replay, defeating coherent input-plus-math substitutions as well as missing,
changed, or corrupt dependencies. Structure contains no Describe selectors, task IDs,
assignments, or semantic formatting fingerprint.

Inventory owns eligible Describe selectors, task/assignment fences, review,
correction, and later semantic grouping. It does not acquire. All existing mandatory
member and selected-source freshness checks still apply. Numerical communities are
not accepted feature identities. Independent semantic review is still required;
actor strings alone cannot establish real execution independence.

## Refactoring eligibility and state

Policy `CAPTURE_EXACT_SELECTED_SUBJECT_DIRECTION_NEIGHBORS_V2` selects qualified
selected-file function (kind 12) and method (kind 6) shared subjects. This is not
inventory seed-root eligibility. Shared Git source verification establishes exact
occurrences, not authenticated provider custody. Every occurrence and distinct extent
is retained; conflicting extents have no default reading selector. Support-only
subjects may be neighbors, never candidates. Nonfunction and source-unbound exclusions
are disclosed; eligible counts are not repository-wide denominators. The projection
is not a numerical partition, hidden Leiden computation or historical parity claim.

For the selected direction, each retained call attempt uses shared exact
Preparation/Component/Item/result-path query attribution, including successful empty
arrays, and its original outcome/error/stop/raw-shape and relationship evidence. Incoming reads incoming result `from`; outgoing reads outgoing
result `to`. Graph edges, D/R results, call sites, and opposite-direction observations
cannot substitute for a missing set. Duplicate entries are set-deduplicated while
entry ordinals remain in evidence bindings. Reused/local uses do not multiply native
observations. Duplicate observation identities are refused; contradictory complete
sets are `CONTRADICTORY` and unscored. Partial/excluded endpoints never become an
empty complete set. Self endpoints remain ordinary observed neighbors.

States distinguish `ABSENT`, `UNAVAILABLE`, `FAILED`, `PARTIAL`, `OBSERVED_EMPTY`,
`OBSERVED_NONEMPTY`, and `CONTRADICTORY`. Only complete selected-direction sets in
`completed` captures authorize comparison. Null, missing, skipped and refused attempts
are not empty arrays. Failed/canceled captures retain diagnostic states but suppress
scores. Missing/corrupt dependencies fail; source readability never substitutes for
provider observational availability.

## Pair and family contract

Without structure, scope is `ALL_ELIGIBLE_PAIRS`. Optional `--structure-capture`
requires freshly revalidated capture-community context with the identical exact
capture reference and scope becomes `CROSS_COMMUNITY`. Every candidate must have one
unique membership; missing or duplicate membership is rejected, never filled. Same-community
pairs remain present as `NOT_COMPARED`, including when they lie inside a family.

Each pair carries canonical subject IDs, names, all occurrence/source locators,
states, shared neighbor IDs/names, intersection/union counts and score when known.
Candidate records preserve exact shared attempt and occurrence evidence. The report
Revision binds canonical content with digest and byte length; fresh source reading
recomputes the whole report before using the shared exact-reference source pager. Unknown pairs
are `UNASSESSED` with null/omitted numeric values. Two observed-empty sets have
`OBSERVED_EMPTY_UNION` and no defined Jaccard score; they do not form an edge.

The edge rule is **Jaccard >= 0.5 AND shared neighbors >= 2**, independently per
direction. Installed Gonum `topo.ConnectedComponents` forms deterministic families.
All candidates, including isolates, remain represented. Families expose all internal
pair indices, qualifying pairs, and gaps (below-rule and unassessed pairs included).
A chain is not a clique, common abstraction, equivalent behavior, or permission to
change code. Similarity edges never enter Leiden's weights. There is no scoring
index, persistent cache, automatic refactor, weighting, multihop or RDF expansion.

JSON contains every pair and family; there is no silent cap. `EligibleCount`,
`PairCount`, and `Truncated:false` disclose the output denominator. Quadratic pair
cost is explicit; no runtime/memory bound is promised.

Across all views: **authority=0; accepted=false; completeness=UNKNOWN;
absence=PROHIBITED; ANALYZED_VERSION_UNVERIFIED**. Acquisition completion is only
scope-qualified. Integrity and structural overlap are not semantic comprehension.
