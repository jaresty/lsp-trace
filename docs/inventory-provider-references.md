# Provider-reference inventory evidence

The public workflow is `census SCOPE DIRECTORY` followed by directory-only common
inventory operations; see [canonical commands and recovery](inventory-directory-cli.md).
Canonical census reuses the existing source-provider acquisition and common
reference owner. Provider result-payload evidence is not relabeled as a native
wire carrier or public mixed V5 adapter. No historical state is migrated.

## Host/API and CLI

Census supplies globally configured dependencies to ReferenceBatch / NewReference,
then reopens through the same common owner. Metadata reopening admits the parent
artifact and reference shape, not semantic replay or source-content validation.
Validated export/Structure, packets and new submissions check global semantic
correspondence; selected source dependencies are additionally checked for content.
Missing required evidence refuses without workspace/provider fallback. The
provider-reference accounting and deferred-validation distinctions below apply.

The host opens an existing absolute directory as a pinned `publication.Root`, creates `sourceobject.Store` with `sourceobject.NewUnbounded(root)`, and injects `inventory.ReferenceDependencies`. `ReferenceBatch(ctx, recordJSON, deps)` validates the input provider record and retains native evidence references. Use `NewReference` for acquisition and `ReopenReference` with the same host-pinned dependencies thereafter. Snapshots cannot select store roots. The host owns root lifetime and keeps it open until acquisition retires.

Operation owners use `ReadContext`, `ReopenContext` / `ReopenReferenceContext`, and `Submit` with the caller context. `Read`, `Reopen`, and `ReopenReference` remain explicitly background-context convenience wrappers. The reference reader forwards the same context to source stores implementing `GetContext` (including the production `sourceobject.Store`); older synchronous `Get` callbacks are not preemptible, but cancellation is checked before and after them. Metadata-only reads still perform zero source Gets. Observed cancellation before delivery refuses a view, and before snapshot replacement refuses a submission without advancing its revision. Synchronous I/O is not atomically cancelable: cancellation does not roll back an already completed snapshot replacement or retract bytes already written to an output stream.

Canceled acquisition retains its existing terminal-recording/drain behavior: metadata-only cleanup uses a context without cancellation so partial observations can be recorded and roots/writer admission remain owned until acquisition retires. This is not a successful packet, export, or submission route.

```sh
lsp-trace census SCOPE DIRECTORY
lsp-trace inventory read DIRECTORY RUN selection.json
lsp-trace inventory export-references DIRECTORY RUN [MEMBER ...]
```

Optional byte policies precede the command. Normal user TOML supplies the single
absolute `artifact_store`; the inventory directory contains only state/reference files.
Moving it alone does not move its evidence; `--artifact-store`, source-start and retained-start are not public dispatches.
Existing CLI writer admission spans reopen, validation and mutation. Bare
`read DIRECTORY` discovers the saved Run and one metadata entry with Page.Next;
it includes grouping only when run-wide pending descriptions are zero.

`Selection.Export` returns `View.References`. Nil `Members` exports all bindings, including empty source files without tasks. A non-nil list selects exact member IDs, their sources, and matching task selectors. Unknown or duplicate IDs fail. Export returns metadata, not source bodies, exact protocol tokens, or formatted prompts.

### Optional explicit caller policies

A directory command selects **no application byte quota** by default. The earlier carrier/object/read defaults were new policies, not inherited limits; they are removed. No replacement flags are mandatory.

| Host option | When omitted | When supplied |
|---|---|---|
| `--carrier-max-bytes` | No carrier quota | Positive byte quota for input record JSON and retained acquisition metadata artifact |
| `--source-object-max-bytes` | No object quota | Positive byte quota for each source, aggregate native-state, or exact protocol-token object |
| `--source-read-max-bytes` | No read quota | Positive byte quota for distinct requested object bytes per call: global dependencies plus selected sources |

`ReferenceDependencies.MaxCarrierBytes`, `.MaxObjectBytes`, and `.MaxReadBytes` are `*uint64`: **nil = omitted**, nonnil positive = explicit policy, nonnil zero = invalid. CLI flags reject zero, negative, malformed, duplicate, or uint64-overflowing inputs. `View.ReferencePolicies` reports the inventory-level choices using null versus positive values, not every policy of an injected store or publication root; it is not persisted snapshot authority or a validation receipt. For example, `limit := uint64(4096)` and `MaxObjectBytes: &limit` selects only that object quota; the other fields can stay nil.

The CLI uses `sourceobject.NewUnbounded` and applies supplied object policy in the inventory owner. Existing `sourceobject.New(root, positiveLimit)` callers retain their bounded behavior, including rejecting zero. Hosts may deliberately inject a separately bounded store; that is an additional host-selected policy, not an implicit default.

There is **no reconstruction allowance, multiplier, inferred work currency, huge unlimited sentinel, or replacement hidden ceiling**. Representation constraints remain: source envelope allocation and publication lookahead must fit machine int/int64; aggregate byte addition must fit uint64. Exact identity and declared length are independently verified. The ordinary publication owner's `ReadObjectFileExactContext` / `ReadObjectExactContext` use expected length as an integrity condition, not a configured quota. Existing strict bound-file publication APIs remain unchanged. Missing/corrupt classification, cancellation checks, and checked descriptor cleanup remain in force.

**Admission timing:** supplied carrier limits reject already-materialized input before provider decoding, and metadata before publication; reopen rejects an over-limit declared artifact before reading it. Input JSON marshaling and aggregate native-state encoding still materialize their output before its exact size is known. Object quotas preflight all retained objects (including native state) before any object is published. Global read quotas preflight distinct global identities before Gets; packet selection preflights its additional sources; other selected resolution checks each next object before its Get. A quota does not promise preallocation control over JSON encoding, parser/replay state, or source acquisition. Synchronous encoding/syscalls are not preemptible; cancellation is checked at operation boundaries and during publication stream reads.

Unbounded means absence of an application byte quota, **not memory safety, bounded RSS, infinite storage, or guaranteed successful allocation**. OS/runtime capacity, filesystem errors and representation checks still apply. The reference route does not provision a storage quota or import old worker limits. Policies refuse rather than truncate and never imply acquisition completeness.

## Ordinary local artifact storage

Unconfigured artifact directories and their regular files may be readable by other users. The application does not chmod user roots and does not promise confidentiality, exclusive ownership, or protection from another writer modifying files. Choose filesystem permissions appropriate for the source data yourself. Digests establish byte integrity, not producer authentication.

Ordinary immutable objects use a pinned Go `os.Root`: exclusive sibling staging, complete write and verification, checked close, hard-link installation without replacement, checked staging cleanup, and exact final readback. Same-content collisions succeed only after exact verification; conflicting bytes never overwrite the winner. A filesystem without hard-link support returns an error; there is no rename fallback. Success does not claim directory-sync crash durability. Cancellation or cleanup failure after installation may leave a complete object, but does not return success.

Retired accounted/quota namespaces are refused by the ordinary-object path; they do not trigger a private/accounted backend fallback. Inventory's cooperating O_EXCL writer exclusion remains unchanged; stale locks are not automatically broken. Windows/Linux cross-compilation alone is not native runtime qualification.

## Provider-record library representation: persistence and ownership

These are the provider-reference formats used by canonical census. The unused
native-preparation inventory origin has been removed, not retained as a recovery
or conversion alternative.

The existing inventory envelope version 2 now carries `lsp-trace.inventory-provider-reference.v3`. Its publication-owned acquisition artifact is `lsp-trace.inventory-provider-acquisition.v3`, containing `lsp-trace.provider-native-references.v2` and a structural selector projection. Selected formatting uses `inventory-provider-selected-reading.v3`. Prior uncommitted reference formats are not migrated.

| Evidence | Retained representation |
|---|---|
| Supplied source content | One raw `sourceobject` object per digest and byte length; bindings carry path, URI, and language |
| Observation params and non-supply results | Exact byte objects, preserving whitespace and original token digest |
| Successful local `source/prepareDocument` result | Native source binding; the adapter-generated Source JSON is not retained or regenerated |
| Scheduler state | Native typed metadata with source bindings; bound params and typed operation results are freshly derived from observation objects |
| Invocation scope, files, request | Typed inputs checked for semantic correspondence, not a byte-perfect legacy input envelope |
| Scope, files, discovery, observation metadata, errors, failure | Native state in the existing sourceobject store |
| Inventory state | Acquisition identity, source bindings, ranges, selectors, format identity, and semantic history; no per-task source copy or prompt cache |
| Structural proposal | Derived on explicit Structure reading, not trusted from a persisted producer proposal |

No legacy outer-record identity, token substitution recipe, source re-encoding cache, or canonical-envelope reconstruction is needed on read. Outer JSON formatting is not an interoperability promise for this new representation. Embedded `Record.Validate()` remains available and is used when importing a record.

**Qualified source deduplication:** supplied source bytes are shared across URIs by content identity. Adapter-generated complete-source supply copies are replaced with native bindings. Opaque protocol tokens, provider data, names, errors, and native metadata can contain snippets or differently encoded source text. They are retained honestly in the same sourceobject owner; this is not substring deduplication or a claim that every source-looking byte occurs only once.

Revision remains `CONTENT_SHA256`, managed document version remains `NOT_REPORTED`, and provider-analyzed source version remains unverified. Consistent retained evidence is not an authenticated historical/provider receipt.

Objects publish before the acquisition artifact and inventory snapshot. Failure can leave unreferenced immutable objects. No GC, lease, automatic rollback deletion, or historical-store recreation is provided.

## Semantic validation seam

The provider owner shares `Evidence.validateContentsWith(sourceValidation)` between embedded and referenced evidence. Embedded validation checks supplied source bytes directly. Reference validation checks native source/supply bindings; actual source bytes are a separate selected dependency.

`ValidateRetained` freshly verifies the native-state object and exact protocol objects, checks observation order/identity and typed invocation correspondence, derives operation values from tokens, and invokes the shared discovery and scheduler replay. Replay checks target denominator, scope/context, scheduled requests, outcomes, graph/ranges, and execution correspondence. The inventory then rederives its structural selectors and compares them with the stored projection. It does not accept stored projection fields as validation truth.

The current discovery ordering and scheduler replay genuinely require **global native-state and protocol-token dependencies**. `provider.GlobalReferenceObjects` enumerates their distinct identities; validated reads expose them as `View.ReferenceGlobalDependencies`, and export also returns `GlobalDependencies`. Source content is not a global dependency. Identical bytes can share an object identity across roles, so a token dependency may incidentally have the same identity as a source object.

There is no persistent validation cache. Caches only deduplicate object retrieval within one call. `ReferenceEvidence` is a transient provider-owned result, not a deserializable authorization receipt.

### Provider-record operation boundaries

This table applies to the provider-record library representation only. Native
census metadata replay has the different global-read boundary stated above.

| Operation | Validation and sourceobject access |
|---|---|
| Reopen; index, coverage, grouping, approved/rejected-history metadata | Snapshot/artifact shape and binding checks; zero sourceobject Gets. `REFERENCE_METADATA_BOUND; SEMANTIC_AND_CONTENT_VALIDATION_DEFERRED` |
| Structural Export | Fresh global semantic validation; no source content resolution. `ContentValidation = DEFERRED_NOT_READ` |
| Structure | Fresh global semantic validation and grouping derivation. Native evidence is returned as `View.ReferenceEvidence`, not a reconstructed `View.Source` |
| Describe packet | Fresh global validation plus root and explicitly selected source bodies; unrelated source objects are not fetched |
| Review packet | As above, also selects the candidate's declared `ReferenceMembers` automatically |
| Explicit Evidence / AdditionalReading | Explicitly selects all context members for the task; this can require all their source objects |
| New description or review | Fresh global validation, mandatory root content, and declared candidate context; no cached validation truth from state |
| Group proposal/review | Fresh global validation and source dependencies of the reviewed descriptions it uses |
| Exact duplicate submission | Existing idempotent acknowledgement; no new semantic admission |
| Cancellation | Does not require source retrieval |

Completed global validation is labeled `GLOBAL_SEMANTIC_CORRESPONDENCE_VALIDATED; SOURCE_CONTENT_VALIDATION_SELECTED_ONLY`. `View.ReferenceContentVerified` lists source URIs actually verified and range-projected by that call; it is not an analyzed-version or semantic-acceptance claim. Export leaves this list empty.

Partial acquisitions use the shared local-correspondence checks and are labeled `PARTIAL_LOCAL_CORRESPONDENCE_VALIDATED; GLOBAL_REPLAY_NOT_COMPLETED`. They preserve observations but authorize no assignments or grouping. They do not claim successful global replay.

Missing or corrupt global dependencies block validated export, Structure, packets, and new submissions. Missing unrelated source objects do not block structural export or a root-only packet/submission. Missing/corrupt **selected or declared** source objects fail explicitly. Provider-record metadata can still reopen with unavailable objects and discloses deferred checks; native-preparation metadata must replay its required global evidence. There is no workspace or provider fallback.

## Selected content and lifecycle

`PacketRequest.Members` selects context bodies; nil requests only the root. Full membership metadata remains visible. `Answer.ReferenceMembers` declares claim-critical context for a description; it persists only member IDs with the candidate. The root is always required. CLI callers can supply this field through `submit ... ANSWER_JSON`; the convenience `respond ... describe` command is root-only. Review cannot replace the candidate's declaration with a different selection. Declared members must have source bindings, and their bytes and ranges are checked again before a new review is admitted. The system cannot infer undeclared dependencies from prose or replace independent semantic review.

The existing `inventoryreading.Assemble`/`Split` and Describe formatter assemble transient delivery. `sourceprojection.Project` owns UTF-8/16/32 and multiline range semantics. Metadata uses `CONTENT_DEFERRED`, distinct from a missing source binding (`UNAVAILABLE`). Selected delivery distinguishes `COMPLETE`, `EMPTY`, unavailable, and not-delivered. Empty sources remain exportable without creating empty-root Describe tasks. Structural task eligibility uses declared source length and server-reported ranges; actual bytes and range validity remain deferred until content selection, so metadata is not evidence of source completeness or absence.

Request identity includes acquisition, selector/format, selected delivery, and current task/revision. Page identity includes state and selection. Exact candidate bytes, independent reviewer identity, correction history, stale tasks/cursors, idempotent/conflicting retries, and cancellation retain the existing state machine.

## Before/after invariants

| Previous intermediate route | Native route |
|---|---|
| Reconstruct the canonical provider envelope on every validated read | Validate native references through shared provider semantic checks |
| Token recipes recreate local supply JSON and original record bytes | Native source bindings replace local serialization; real protocol bytes remain exact |
| Reconstruction work allowance | Removed; only explicit caller object/read/carrier policies remain |
| All acquisition sources loaded for replay | Global metadata/tokens plus selected source content |
| Export implicitly verifies all source content | Structural export explicitly defers content verification |
| Structure returns a reconstructed legacy record | Structure returns an explicit native evidence view |
| Metadata-only admission must not claim replay | Preserved, with explicit semantic/content-deferred labeling |
| Host root, publication/sourceobject ownership, selected assembly, semantic lifecycle | Preserved |

## Qualification limits

Controlled peers and tiny functional fixtures only; no live provider qualification, stress experiment, or semantic acceptance. Provider tests check semantic equivalence, exact protocol bytes, native supply de-embedding, source binding, observation/input/scope/range/scheduler correspondence, missing/corrupt dependencies, and global-versus-selected reads. Inventory/CLI tests cover metadata zero-Gets, publication reuse, workspace-independent reopen, selection, deferred export, declared-context submissions/reviews, forged projection rejection, source ranges, candidate bytes, correction/cursors, and cancellation/root lifetime.

The full CLI suite previously had two failures independently reproduced at the starting HEAD: `TestProductionV5DiscoveryWithOmissionsRejectsWithoutLoss` and `TestRootHelpBoundsFolderCensusByPlatform`. This change does not claim to fix them. Native-reset test records are `/tmp/lsp-trace-native-*.log`; optional-policy corrective records are `/tmp/lsp-trace-noquota-*.log`; older reconstruction-phase logs do not qualify the native implementation. Independent review remains incomplete, and no parent acceptance is claimed.
