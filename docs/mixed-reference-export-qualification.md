# Mixed V5 reference export and typed inspection qualification

## Current status: native public cutover and named migration delivered

### Final-review corrections — awaiting parent/reviewer confirmation

The final independent review identified three real integration gaps despite the earlier passing suites. They have now been corrected; checkpoint approval remains with the parent and original reviewer.

1. **One host resolution end-to-end.** Host-issued `operation.HostSession` carries private, immutable canonical identity/generation fields, is excluded from JSON, and can only be constructed through a resolver call. Transport retains canonical request bytes for final equality while passing this execution metadata through the production wrapper to acquisitionengine. Both downstream owners check the binding instead of reapplying aliases. Unbound entrypoints still resolve normally; explicit generation drift and changed bound input fail before production effects. No new source/producer authentication is claimed.
2. **CLI cancellation.** Standalone and acquisition grouping now pass the command context through `HandleContext`, semantic validation and existing context-aware publication. Buffered text and JSON output have cancellation-aware delivery/final-success checks. Synchronous tiny native tests cover cancellation inside compute/validation, staged publication, before/during delivery and final success, plus one standalone-root close and preservation of the helper's borrowed root. No atomic IO or rollback promise is made.
3. **Route-accurate guidance.** Classic V5/snapshot guidance is IncomingV3-only. SliceV3 has native families, root requirements and a native request template. Tests inspect all explanatory Describe fields and execute that actual template through production for its documented native outputs. The incorrect native CLI Graph Provenance deprecation message is removed; the unrelated generic command-route warning is unchanged. Shared acquisition syntax/schema pins were not changed.

New guards are `TestNativeBoundProductionChain`, `TestNativeBindingMismatchBeforeProduction`, `TestHostSessionNotWireAuthored`, `TestCLINativePresentationCancellation`, `TestNativeDescribeWholeResponse`, and `TestNativeDescribeSuccessfulOptions`. The production composition guard uses an ordinary deterministic resolver that differs at call 2 or 3; it is not the earlier fake-executor-only test. Built alias/canonical DIRECT+EXECUTE acceptance remains passing.

RED records: `/tmp/native-review-binding-red.log` (`got=3 want=1`); `/tmp/native-review-cli-red.log` (lost context or success after cancellation); `/tmp/native-review-guidance-red.log` (classic SliceV3 fields and native deprecation message). Final full affected suites pass in `/tmp/native-review-corrections-full-final.log`; focused CLI/built acceptance, race, preservation, vet and default/controlled compile logs are detailed in `/tmp/lsp-v5-public-native-cutover.md`. The strengthened composed-envelope guard also passes under race in `/tmp/native-review-binding-final.log`.

The nine full suites rerun for this correction phase are mcp, mcpcontract, acquisitionops, programcpresentation, publication, operation, acquisitionengine, acquisitionorchestration and incomingops. Earlier 14-package acceptance is not presented as a new run or as evidence that the review findings were absent. Native persistence, source-role read gates/counting, private membership and charge-free ledger owners were not changed; native/mixed preservation selections passed. Dependencies were neither edited nor fetched; the separate Gonum policy review is untouched.

This correction phase read fresh complete Craft output before editing and declared its specification first. Earlier process gaps remain historical; exhaustive assertion-by-assertion counterfactual/minimality qualification is not claimed.

### Native migration baseline and retained guarantees

One exact `lsp-trace.native-acquisition-record.v1` parent backs `lsp-trace.native-retained-manifest.v1` and `lsp-trace.native-community-presentation.v1`. Public mixed production uses direct interruption recording, `CaptureNativeRecord`, and reference-only `ExportNativeReference`, not `CaptureV2 → CaptureMixedV5`. Derived selectors name replay views, not additional persisted authorities.

Grouped MCP host aliases are now resolved by the host before executor invocation. The resulting canonical session ID and unchanged exact generation are frozen for both execution and final delivery correspondence. Built DIRECT and EXECUTE acceptance covers both alias and canonical selectors, with explicit identity assertions. Unit controls reject resolution failure/generation drift before executor effects and prove delivery does not re-resolve mutable host mappings. Binding failures use the existing transport failure mapping; `cancelSuccessfulResponse` is unchanged.

Successful fixtures now use root-backed native capture, admission, grouping, publication, and inspection across grouping/presentation/MCP/acquisitionops/inventory. The success assertions retain large generations, exact protocol numbers, sibling ranges, typed D/R versus CALLS, empty/unavailable distinctions, custody ceilings, classic standalone controls, and pre-effect old-output refusal. CLI standalone grouping accepts `--artifact-store`.

Removed staging surfaces: `BuildMixedV2`, `AdmitMixedV2`, `LoadMixedParent`, `ResolveMixedV2`, `NewMixedResolution`, `ExportMixedReference`, its byte export/publication hook, the no-root mixed fixture branch, legacy grouping adapter/Facts conversion, obsolete static mixed grouping fixtures, obsolete retained-manifest V2/community-presentation V2 resources, and `.tmp-native-contracts`. Closed-DTO tests now own native schema generation and both schema mirrors. Native SliceV3 advertises only native result families; classic standalone presentation remains supported.

### Final verification and exact residual

The final consolidated run passed all 14 requested non-schema packages: groupingv5, programcpresentation, mcpcontract, mcp, acquisitionops, inventory, retainedmanifest, retainedresolver, retainedoperation, retainedprojection, retainedinspection, acquisition, graphprovenance, and publication. Actual built public acceptance, selected-source/count and strict-admission coverage, focused native/cancellation race checks, full retained-owner race checks, affected-owner vet, default/controlled compilation, and both CLI builds passed.

`internal/schema` has one reported residual: `TestFoundationDependencyAndNoticeContracts` / `ASSERT_FOUNDATION_GONUM_NO_REPLACE`. The guard at `community_foundation_test.go:28` rejects any Gonum replacement; `go.mod:16` replaces the pinned dependency with `./third_party/gonum`. Neither the dependency policy nor the guard was changed. This is a concrete dependency-policy conflict, not an obsolete fixture assertion or a native cutover failure. No repository-wide green, full CLI-suite green, live-provider qualification, or controlled-runtime execution is claimed.

Evidence is retained in `/tmp/native-completion-final-suites.log`, `native-completion-public-final.log`, `native-completion-race.log`, `native-completion-retained-race.log`, `native-completion-vet.log`, and default/controlled compile logs. Full current handoff: `/tmp/lsp-v5-public-native-cutover.md`.

### Ownership and qualification limits

Metadata mode performs zero Gets. Semantic admission reads protocol/seed roles without SOURCE_BODY-role Gets; protocol roles may contain snippets, so this is not universal source secrecy. Selected source reads remain membership-checked, integrity-verified, and call-locally deduplicated. Native source/protocol/parent publication remains capture-owned; export only consumes persisted references. Host-owned roots, exact bytes (including the parent newline), optional elected limits, private membership, and cancellation boundaries are preserved.

Published retainedmanifest V1 and live standalone/classic V2 remain. The remaining non-test `CaptureV2` callers are the classic executor branch, private V2 constructor, and standalone fixture constructor. `CaptureMixedV5` still exists for lower-level graphprovenance tests; it has no live caller in the inspected current-source scopes. This is not a claim that all legacy V5 vocabulary has been deleted.

Managed issuance of source version zero remains unqualified; authored native-wire zero-version consumption is tested without weakening the existing managed notification/version gate. Native metadata remains unsigned: a newly stored self-consistent canonical workspace declaration is not producer authentication, and no duplicated legacy workspace declaration is retained solely to detect its alteration.

Native CLI output is the native record (mixed default) or native retained manifest, with `--artifact-store`; grouping requires native-record output. Pretty rewriting is refused. Earlier examples below are historical.

The completion phase retained `/tmp/native-completion-craft.txt`; its earlier read was truncated, and a complete final read does not retroactively establish pre-edit compliance. Exhaustive Craft fit/independence, all-assertion failure/pass witnesses, and minimality are not claimed. Functional acceptance and this process gap require separate adjudication.

## Historical status before native consumer migration

Public stages 3–4 were implemented on top of the uncommitted stages 1–2 at starting HEAD `dceffbd8922301349613882b0b04b3f69330d907`, branch `folder-census-inventory`. The explicit reference path now passes real temporary CLI/MCP binary tests, including DIRECT/EXECUTE export, selected inspection after workspace deletion, and publication. This is not a claim that all repository tests are green; the residual failures below remain explicit.

No commit, push, nested agent, live provider, network request, install, dependency download, or evidence-store migration was performed. Changes stay in existing owners; no package/CI-shard manifest regeneration is needed. Provider-native inventory production code and retained-start were not changed. The additional inventory test exercises its existing reference reader against the same sourceobject identity.

## Process qualification

The compacted record includes a child-local Craft invocation but does not establish complete-output reading before the first resumed edit. The resumed thread's initial claim that this was verified was not warranted. A fresh final Craft build was retained and read completely in `/tmp/mixed-public-final-craft.txt`; it cannot retroactively satisfy that pre-edit gate. Craft's exhaustive all-assertion counterfactual/minimality coverage also remains incomplete: the bounded regression witnesses below must not be represented as a full formal proof. Functional public acceptance and this process gap are separate adjudications.

For the subsequent ingress/publication repair, `/tmp/mixed-reference-boundary-craft.txt` was read completely before the repair's first implementation edit, and `/tmp/mixed-boundary-baseline.log` retains the existing focused baseline. This does not repair the earlier timing gap. Three targeted counterfactuals were executed and restored; exhaustive Craft assertion-by-assertion coverage and minimality remain incomplete.

## Historical public usage — not the staged native route

Create an existing private, owner-controlled artifact directory (mode `0700`). The CLI opens, pins and closes it across acquisition and delivery. MCP borrows its process-owned `--artifact-store` root; no request or manifest may author an artifact root.

```sh
lsp-trace slice --acquisition-version v3 \
  --output-version lsp-trace.retained-availability-manifest.v2 \
  --artifact-store /absolute/private/objects \
  --workspace /absolute/workspace --server /absolute/language-server \
  --language-id go --seed-manifest seeds.json > references.json
```

Use `--output /absolute/reference-selector.json` instead of stdout redirection for the existing immutable CLI publication format. Reference output requires public SliceV3, an artifact root, and no grouping. It is not an alias for `--production-v5`, an incoming route, a private census route, or the old embedded snapshot V1. Incompatible combinations are refused before provider acquisition.

MCP uses `lsp_trace_v3_slice` with the existing `session_id`, exact integer `generation`, and `seed_manifest`, plus:

```json
{"output_version":"lsp-trace.retained-availability-manifest.v2"}
```

`output_selector` selects normal publication. Through `lsp_trace_v1_execute`, put these arguments under `request.arguments` and use `request.operation: "lsp_trace_v3_slice"`.

### Typed inspection

The additive input is `input-inspect-hydrated.v4`; the output is `lsp-trace.mixed-source-projection.v1`. The V4 union preserves the prior V2/V3 and legacy input branches and their existing envelopes.

A metadata request file contains the exact manifest JSON as a **string**, not a filename or an object that a transport might round:

```json
{
  "mode":"MIXED_REFERENCE_PROJECTION",
  "manifest":"<exact contents of references.json>",
  "validation":"METADATA",
  "body":"OMIT",
  "selections":[]
}
```

```sh
lsp-trace inspect request.json --hydrated --mixed-reference-projection \
  --artifact-store /absolute/private/objects --json
```

Add `--output /absolute/projection-selector.json` for immutable CLI publication. Legacy hydration selection/limit/ingress flags cannot be mixed into this mode.

For bodies, use `validation: "SEMANTIC"`, `body: "INCLUDE"`, and explicit selections:

```json
"selections":[{"binding_id":"<binding.id>","observation_id":"<one of binding.candidates>"}]
```

The observation selector is optional only where unambiguous. Omitting it for an ambiguous binding yields an `AMBIGUOUS` row without reading a source object. An explicit observation choice is not proof of the version the provider analyzed. An empty `OMIT` selection lists binding metadata; an empty `INCLUDE` selection does **not** disclose every body.

Optional `limits` members are positive integers: `max_parent_bytes`, `max_source_bytes` (distinct selected objects), and `max_output_bytes`. Omission means no quota. There are no new work budgets or default source byte ceilings. The new V4/reference metadata branch does not inherit the legacy hydrated input-byte ceiling; legacy branches retain it. Real MCP `ServeContext` framing now uses `bufio.Reader.ReadBytes` with an allocation buffer, not a maximum line length. The former 4 MiB Scanner ceiling is removed rather than raised. This permits unbounded line allocation by design; it is not a bounded-memory or arbitrary-size-success guarantee. Existing MCP inline delivery limits still require `output_selector` for large results and are not source-object quotas.

Use the same request as arguments to `lsp_trace_v1_inspect_hydrated`, directly or through `lsp_trace_v1_execute`. MCP `output_selector` and optional `detail` are transport fields, stripped before operation decoding. Mixed publication/error envelopes are separately versioned; V2/V3 envelopes are unchanged.

`lsp_trace_v1_schema_get` supports family `retained-availability-manifest`, version `v2`, and family `mixed-source-projection`, version `v1`. Generic operation validation of the reference artifact is explicitly **shape-only**. The MCP metadata-validation composition additionally checks internal metadata identities/foreign keys and returns `REFERENCE_METADATA_BOUND; SEMANTIC_AND_CONTENT_VALIDATION_DEFERRED`; it does not load a parent or sources and does not publish evidence. Semantic admission and selected content verification belong to the inspection mode above.

## Evidence and storage boundaries

- Acquisition remains `CaptureV2 → CaptureMixedV5`. The reference exporter consumes the exact completed mixed V5 bytes, not only its native graph. V5 itself remains unchanged, including its legacy embedded source bytes.
- `retainedmanifest.BuildMixedV2` derives reference metadata and distinct sources without filesystem access. `AdmitMixedV2` replays the exact parent and rederives every row, identity, order and foreign key. `CheckMetadataV2` is metadata-only admission.
- Distinct source objects are published through `sourceobject.NewUnbounded`, then the exact parent once through `StoreObjectContext` under fixed `mixed-v5-`; the successful manifest is returned last. Parent loading uses the paired `ReadObjectExactContext`, not an ingress helper with a different filename contract. No new store, namespace, hydrated wrapper or duplicate flat parent was introduced.
- Namespace metadata binds plain byte digest/length/schema for `PARENT_V5`, `MIXED_ACQUISITION_V2`, and `NATIVE_GRAPH_V5`. Those digests are not domain-separated receipt/carrier IDs. Original census pointers retain their virtual `/graph` and `/acquisition` roots.
- All same-URI observations remain candidates, including distinct versions with equal bytes, unavailable observations, and post-traversal captures. Unknown identity is not an empty-file identity. No first/latest/equal-hash analyzed-version inference is made.
- Typed bindings retain CALLS caller sites, D target selections, R source occurrences/bindings/gaps, and six sibling `(role, range_role)` pairs. Generic range projection uses `sourceprojection.Project`; D/R are not cast into CALLS caller/callee records. Request, outcome, empty-method, unavailable and omission evidence remains visible.
- Metadata and semantic `OMIT` make zero **external source-object Gets**. Semantic admission necessarily processes embedded legacy parent bytes; it is not de-embedded validation. Selected `INCLUDE` uses a call-local identity cache, including missing-object results, and fetches each distinct selected object once. Unselected external objects are not fetched. Same-URI different versions remain separately selectable.
- Missing parent blocks semantics. Missing selected source produces an unavailable row; corrupt parent/source is an error. There is no workspace/Git fallback. Context-aware final publication and delivery now withhold successful mixed export/projection results when cancellation is observed before their final success decision. This is a checkpoint guarantee, not atomic cancellation/write arbitration; see the precise linearization below. Failed/cancelled export may leave immutable orphans; no rollback deletion or GC is promised.
- Claim ceilings remain authority zero, unaccepted, graph completeness unknown and `ANALYZED_VERSION_UNVERIFIED`.

## Qualification

All Go commands use:

```sh
env -u GORACE GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOWORK=off GOTELEMETRY=off
```

Principal acceptance guards:

- `TestManagedV5ExplicitOutputAndNoDowngrade`: explicit V2 reference success, exact parent correspondence and determinism, generation `9007199254740993`, separate old mixed embedded-V1 refusal, and retained non-mixed V1 builder/inspection checks using real multiline source.
- `TestMixedReferencePreflightBeforeProvider`: missing-root and incompatible-route rejection before runtime effects.
- `TestMixedReferencePublicHandlerSelectionAndBoundaries`: metadata/semantic-OMIT zero Gets; CALLS/D/R/sibling typing and six sibling range pairs; one Get for many selections; ambiguity; missing/corrupt selected object; missing parent; post-Get cancellation.
- `TestMixedReferenceSelectedOnlyAndOptionalLimits`: two distinct same-URI source identities, selected-only lookup, deduplication, positive optional limits, complete-selection preflight and no metadata body disclosure.
- `TestMixedReferenceActualEmptyAndUnavailableEvidence`: real zero-length source retention, actual successful-empty D/R responses with no invented D/R edges, and source-unavailable acquisition/capture. It does not manufacture impossible URI-less D/R rows to satisfy an availability enum.
- `TestMixedSnapshotAndProviderInventorySharedSourceObject`: shared identity, shared physical store, and reading through the existing provider-reference inventory reader without a duplicate object.
- `TestMixedReferenceBuiltCLIAndMCPDirectExecute`: real temporary default binaries and controlled fake LSP; CLI export and publication; MCP DIRECT/EXECUTE export and publication; CLI/MCP selected inspection after deleting the workspace; both inspection publication routes; schema retrieval; metadata-only validation; typed missing-parent error. The genuine mixed fixture separately qualifies nonempty D/R and version ambiguity without live providers.
- `TestMixedReferenceDecodeExactNumbers`: decoder-only exact-number and metadata-object checks; this is explicitly **not** evidence about real framing or input quotas. The previous oversized helper-only test and its misleading wire-coverage name were removed.
- `TestMixedReferenceDirectExecuteExactGeneration`: actual `ServeContext` DIRECT/EXECUTE requests with a 16-byte allocation buffer preserve generation `9007199254740993`.
- `TestMixedBoundaryServeFraming`, `TestMixedBoundaryServeWriteError`: small normal requests span allocation buffers; CRLF, multiple lines, notifications, final unterminated lines, malformed/empty lines, EOF, reader errors and writer errors preserve their framing behavior.
- `TestMixedBoundaryPublicationCancellation`: existing publication owner, deterministic pre-effect/install/readback/final callbacks, no successful cancelled receipt, immutable orphan allowance, borrowed-root usability and terminal-operation compatibility.
- `TestMixedBoundaryServeCancellation`: actual `ServeContext` DIRECT/EXECUTE export and metadata projection, normal-success controls, cancellation after execution, before publication, after exact readback, and immediately before inline/publication response encoding. Projection requests also carry exact uint64 maximum `18446744073709551615`. Retained export/projection owners execute against a genuine mixed fixture; this is boundary qualification, not live acquisition.
- `TestMixedBoundaryCLIPublicationCancellation`: real CLI publication owner with deterministic staged/install/final callbacks; installed selectors remain after cancellation and no successful return is reported.
- `TestMixedReferenceRegisteredSchemaCopies`: registered V4/envelope and artifact public copies match; invalid body/metadata combinations, zero limits, null limits and caller-authored roots are rejected.
- Preserved stage-1/2 guards cover correspondence tampering, candidate preservation, deterministic retention, storage order, parent identity, unavailable dependencies and cancellation.

Retained logs:

| Record | Meaning |
|---|---|
| `/tmp/mixed-public-baseline.log` | Original old-snapshot success assertion fails before public changes |
| `/tmp/mixed-public-final-focused.log` | PASS — focused mixed/reference and migrated public acceptance |
| `/tmp/mixed-public-final-full.log` | FAIL — full affected-owner run, including both commands and inventory; exactly four residual failures below |
| `/tmp/mixed-public-final-race.log` | PASS — focused race verification, including public process acceptance |
| `/tmp/mixed-public-final-vet.log` | PASS — affected-owner vet |
| `/tmp/mixed-public-final-compile.log` | PASS — default and controlled-describe-fixture compilation |
| `/tmp/mixed-public-dedup-counterfactual.log` | Removing the cache made the selected guard fail with `gets=20`; cache restored |
| `/tmp/mixed-public-process-extended.log` | Earlier green real-process export/inspection/publication/schema/error exercise |

Earlier internal records remain `/tmp/mixed-ref-final-focused.log`, `/tmp/mixed-ref-owner-suites.log`, `/tmp/mixed-ref-race.log`, `/tmp/mixed-ref-vet.log`, `/tmp/mixed-ref-stores.log`, and the correspondence/candidate/cancellation counterfactual logs named in the prior session. All mutants were restored. These are bounded behavioral witnesses, not exhaustive proof.

## Final publication and delivery linearization

- `Publisher.PublishContext` and `Operation.PublishContext` extend the existing publication owner; old `Publish` APIs remain background-context wrappers. Checks precede publication effects and follow installation, exact readback and storage-accounting completion. Installed orphan bytes remain accounted for. Neither API closes a borrowed root or removes an installed target on cancellation.
- MCP now applies a **common operation-success invariant**. Existing admission owners decode and validate the request and select the canonical operation; cancellation does not reparse schema, mode, output-version, or EXECUTE arguments. Successful execution is checked before proceeding to publication. `cancelSuccessfulResponse` checks produced typed results at call return and again in `ServeContext` immediately before encoding. The optional source-free host observers remain configured before serving. Final publication uses `PublishContext`.
- Mixed CLI inspection obtains the existing signal context instead of inventing `Background`; export already has a signal context. Both pass their context into immutable final publication and check before stdout delivery. The CLI publication owner checks after staging/readback, immediately before and after selector installation, and after directory synchronization.
- The **last context check** is the success/delivery decision. Cancellation after that decision, including during an encoder/write or syscall, cannot retract already-started delivery. There is no instantaneous cancellation/write atomicity, syscall preemption, interruption of a blocked reader, or rollback guarantee. Existing caller responsibilities for transport interruption and root lifetime remain unchanged.
- A cancelled success becomes JSON-RPC `-32800` with no successful result, rather than silent response suppression. Existing RPC, domain and publication failures remain deliverable. An EXECUTE wrapper's `SUCCEEDED` means dispatch completed; its typed `DelegatedIsError` identifies a failed operation, which remains deliverable without changing the delegated error envelope. Publication-owner failures whose cause is `context.Canceled` or `DeadlineExceeded` map to the common cancellation response rather than inventing stages in frozen publication-error schemas.
- No lifecycle success is exempt. `Server.Shutdown` cancels execution; actual operation errors and cancellation responses may still be delivered, and clean input EOF remains a graceful nil return. A success racing with shutdown is converted to cancellation. Closing a blocked reader is still the host's responsibility. Existing graceful-shutdown and operation-33 parity tests pass unchanged.
- The former `mixedReferenceCall` raw-input classifier, `response.contextBound` marker, and duplicated schema normalization were deleted. Alias normalization remains admission-owned. The earlier narrow repairs below are historical steps, superseded by this common invariant.

### Historical boundary-repair verification records

All commands used the offline environment above. No stress-size ingress payload was used in the new guards.

| Record | Result |
|---|---|
| `/tmp/mixed-boundary-baseline.log` | PASS — existing focused MCP/publication guards before repair |
| `/tmp/mixed-boundary-final-focused.log` | PASS — new boundaries, exact numbers, built CLI/MCP DIRECT/EXECUTE acceptance, original managed-V5 success and legacy cancellation parity |
| `/tmp/mixed-boundary-final-owners.log` | Four unchanged residual failures below; full publication, MCP, MCP command, contract, retained inspection/operation/projection/resolver, acquisition and inventory owners pass |
| `/tmp/mixed-boundary-final-race.log` | PASS — focused cancellation, framing, public process and acquisition acceptance under race instrumentation |
| `/tmp/mixed-boundary-final-vet.log` | PASS — affected-owner vet |
| `/tmp/mixed-boundary-final-compile.log` | PASS — repository default compilation and controlled-describe command/acquisition compilation |
| `/tmp/mixed-boundary-framing-red.log` | Expected FAIL — substituting a single buffer fragment for growing line assembly breaks small real requests |
| `/tmp/mixed-boundary-publication-red.log` | Expected FAIL — discarding the publication context exposes successful cancelled receipts |
| `/tmp/mixed-boundary-delivery-red.log` | Expected FAIL — removing the final encoding checkpoint exposes cancelled success delivery |

All three counterfactual changes were restored before final passing verification. These are bounded regression witnesses; no exhaustive Craft proof is claimed.

### Historical metadata-validation version-alias correction

A subsequent review identified that the cancellation classifier recognized only the short `v2` schema version, although real validation also accepts `lsp-trace.retained-availability-manifest.v2`. The interim `mixedReferenceCall` repair recognized both existing spellings and trimmed surrounding schema-reference whitespace consistently with the schema owner's private normalization. That local classifier has since been removed by the architectural reset; its RED/GREEN records remain historical. Accepted aliases, schema APIs, schema bytes, limits and quotas remain unchanged.

`TestMixedReferenceValidationAliasCancellation` uses the actual `operation.ValidateHandler` and MCP metadata-validation composition, with no artifact store or synthesized successful result. Its 24 deterministic cases cover DIRECT/EXECUTE, short/full/padded version spellings, normal success, cancellation after real validation before call return, and cancellation in `BeforeResponse` before encoding. Call-return cases inspect `callContext` independently so the wire guard cannot mask a missing return check; normal and preencoding cases run through `ServeContext`. Inputs are ordinary fixture manifests, not oversized traffic. Normal controls verify the metadata-only qualification.

Fresh `/tmp/mixed-reference-alias-craft.txt` was read completely before edits. The new matrix was run against the old classifier before the production fix: normal validation passed, while full/padded aliases returned success after cancellation at both boundaries. This supplies a specific RED/GREEN witness, not exhaustive Craft coverage or a new cancellation linearization guarantee.

| Record | Result |
|---|---|
| `/tmp/mixed-alias-existing-baseline.log` | PASS — existing boundary guards before this correction |
| `/tmp/mixed-alias-red.log` | Expected FAIL — accepted full/padded aliases bypass cancellation; short-alias and normal controls pass |
| `/tmp/mixed-alias-green.log` | PASS — all 24 actual validation-operation matrix cases |
| `/tmp/mixed-alias-full-mcp.log` | PASS — complete `internal/mcp` suite |
| `/tmp/mixed-alias-public.log` | PASS — built CLI/MCP DIRECT/EXECUTE acceptance, original managed-V5 success, and legacy operation-33 parity |
| `/tmp/mixed-alias-race.log` | PASS — alias matrix under race instrumentation |
| `/tmp/mixed-alias-vet.log` | PASS — MCP vet |

All Go commands used the offline environment above. Final diff/format checks passed. The four broader residual failures below were not repaired or reclassified by this narrow correction; a fresh repository-wide suite was not run for it. Earlier process limitations remain explicit.

## Common cancellation architecture reset

Fresh `/tmp/mixed-common-craft.txt` was read completely before reset edits. Relevant transport/gateway and lifecycle tests were inspected first. Their meaningful constraint is preservation of **failure** envelopes, not permission to deliver cancelled operation successes. No new lifecycle-success exception was required.

Production changes for this reset are confined to `internal/mcp/transport.go`: delete the input classifier and marker; check successful execution before publication; apply the shared typed-result cancellation decision at call return and preencoding; map typed publication-context failures to cancellation. Existing schema admission and context-aware publication implementations are not rewritten.

`internal/mcp/common_cancellation_test.go` adds actual `SchemaGetHandler` DIRECT/EXECUTE cases for compact inline results, artifact content, and immutable publication. Deterministic callbacks cover normal success, call-return cancellation, preencoding cancellation, shutdown, and publication readback. Published orphan presence and borrowed-root usability remain checked. Actual `ValidateHandler` failures are preserved through pre-cancelled contexts, cancellation after the handler, preencoding cancellation and shutdown, directly and through EXECUTE. Existing alias tests remain input-equivalence regression coverage using real validation; they no longer inspect a marker or depend on alias-aware cancellation logic.

The earlier mixed/alias tests' silent-suppression expectations were intentionally replaced by assertions of an explicit cancellation response (or a genuine operation failure). They still reject successful artifacts, metadata and receipts after cancellation before the decision. This is a documented delivery-contract change, not a weakened success assertion. Existing general lifecycle/parity expectations were not edited.

The new ordinary-operation guard was run before the production reset: normal controls and actual validation-error preservation passed, while cancelled ordinary successes failed at call return, preencoding and shutdown. The delivered common implementation passes these guards and the retained alias/publication regressions. This is bounded RED/GREEN evidence, not exhaustive process or minimality proof.

| Record | Result |
|---|---|
| `/tmp/mixed-common-baseline.log` | PASS — existing mixed/publication/lifecycle guards before reset |
| `/tmp/mixed-common-red.log` | Expected FAIL — ordinary successes bypassed the previous mixed-only policy; normal and error-preservation controls passed |
| `/tmp/mixed-common-focused.log` | PASS — ordinary operations, validation aliases, mixed export/projection/publication, and cancellation/lifecycle guards |
| `/tmp/mixed-common-owners.log` | PASS — full `internal/mcp` and `internal/publication` suites |
| `/tmp/mixed-common-public.log` | PASS — original managed-V5 success, built CLI/MCP DIRECT/EXECUTE acceptance and operation-33 parity |
| `/tmp/mixed-common-race.log` | PASS — focused common/mixed cancellation, publication, CLI/MCP public acceptance and acquisition guards under race instrumentation |
| `/tmp/mixed-common-vet.log` | PASS — MCP/publication/command/acquisition vet |
| `/tmp/mixed-common-compile.log` | PASS — repository default compilation and controlled-describe command/acquisition compilation |

All Go commands used the stated offline environment. No nested agents, commits, pushes, network/provider activity, dependency installation or historical-store access was used. Diff and formatting checks passed. No fresh full-repository test run or exhaustive proof is claimed; the broader residuals below remain separate from the passing reset verification.

## Addressed residual: reviewed V2 schema pin

`retainedmanifest.TestR01PredecessorSchemaBytesAndReadersRemainIndependent` now pins `e700509d687c3b732cf78c0c8cf0fbdd96b5a90d2741b60bec30ac3166793fef`. Before editing, the old digest `cf36372444c7203d29ce836acfcdda78a8a884ea6733122c0aa3159aa9d0ea03` was verified against `cd7172c77`, the current digest against HEAD, and the following committed schema diffs were inspected:

- `b1e98e9ed`: mixed CALLS/D/R policy/evidence and paired method outcomes.
- `29f963287`: request diagnostics, references observations and omissions.
- `4246561ca`: optional `max_requests`, removing its former 100000 maximum.

The pin was stale relative to these intentional contracts; restoring old schema bytes would reject currently supported inputs. Only the V2 expected digest was updated, with this provenance recorded in the test comment. The other three digest guards remain unchanged. No production schema or validation code changed, no new schema copy was created, and `schema.BytesFor` continues to read the single tracked embedded V2 file.

The reflection-only reader assertion was replaced using the existing controlled mixed fixture, whose workspace is deleted before return. Its extracted V2 carrier is admitted directly by `graphprovenance.ValidateFor`, without a retained manifest, artifact store, V5 parent or parent identity supplied to the reader. The fixture exercises a legacy explicit request budget. Negative budgets fail structural admission; over-budget usage passes structure but fails semantic validation with `invalid shared usage`. Existing `TestOptionalRequestBudgetCapture` supplies omitted/100001 acceptance through the V2 and V4 public readers. Here 100001 is elected budget metadata, not a large acquisition: the fixtures execute only ordinary small controlled requests. Existing envelope/cardinality and semantic bounds remain intact.

Fresh `/tmp/mixed-v2-pin-craft.txt` was read completely before edits. The stale pin failed before correction; the strengthened guard and full retainedmanifest suite pass afterward. Existing focused tests also passed: `TestV2CaptureVertical`, `TestV2IndependentRoundtripAndIdentity`, `TestV2AdmissionTamperGuards`, `TestMixedV4V5ExactCarrierAndProjection`, `TestV4EveryAcquisitionOmissionReasonRoundTripsExactly`, `TestV4RejectsStrictAndSemanticMutations`, and `TestV3EmbedsExactAdmittedV2AndUnavailableDiagnostics`. Acquisition coverage includes `TestBudgetAccounting`, typed/replay-bound sibling omissions, `TestPartialAcquisitionFreezesHistoricalGraphDiagnosticAndTypedAccounting`, `TestReferencesObservationFirstRejected`, and the controlled `TestFrozenSymbolFirstFailedRecord`, `TestFrozenSymbolRetainedExchange`, and `TestFrozenSymbolPairedResponses` diagnostic checks. No historical evidence stores were used.

| Record | Result |
|---|---|
| `/tmp/mixed-v2-pin-red.log` | Expected FAIL — old V2 pin against current committed schema |
| `/tmp/mixed-v2-pin-green.log` | PASS — reviewed pin and standalone reader/schema/semantic bounds |
| `/tmp/mixed-v2-pin-retainedmanifest.log` | PASS — full retainedmanifest suite |
| `/tmp/mixed-v2-pin-graphprovenance.log` | PASS — focused budget, reader, mixed-relation, omission and diagnostic guards |
| `/tmp/mixed-v2-pin-acquisition.log` | PASS — focused budget, omission, diagnostic and references-observation guards |

All Go checks used the offline environment stated above. Diff and formatting checks passed. This resolves one of the four historical failures recorded earlier, not the three remaining failures below. No repository-wide green or exhaustive proof is claimed; no commit or push was performed.

## Remaining full-suite failures

1. `schema.TestFoundationDependencyAndNoticeContracts`: `ASSERT_FOUNDATION_GONUM_NO_REPLACE`. The test and `go.mod`/`go.sum` are unchanged; the checked-in replacement conflicts with the existing assertion. No dependency or notice changes were made.
2. `cmd/lsp-trace.TestProductionV5DiscoveryWithOmissionsRejectsWithoutLoss`: unchanged old expectation requires an omission-bearing V5 refusal, while the command returns a mixed V5 result. This is not the new reference selector. The old expectation was not rewritten.
3. `cmd/lsp-trace.TestRootHelpBoundsFolderCensusByPlatform`: unchanged help expectation requests three retired census guidance strings. The root-help implementation and this test were not modified.

Final `git diff --check` and `gofmt -l` were clean. HEAD remains the starting commit; all changes remain uncommitted.

The last two failures were exposed by the expanded full CLI run; a separate pre-edit full CLI execution was not retained. No claim is made that all legacy CLI acceptance is resolved. The explicit mixed-reference public path and its targeted qualification are separate from these residuals. Default/controlled compilation and focused public tests are not substitutes for a green full suite.
