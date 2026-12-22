# Shared mixed structural grouping reset

## Scope and ownership

This reset implements mixed grouped-Slice delivery, not merely a V5 adapter checkpoint. It does not qualify mixed source snapshots or semantic feature identities.

| Responsibility | Active owner |
|---|---|
| Occurrence accounting, exact endpoint joins, missing-source exclusions, identity-only exclusions, eligible-unit policy | `internal/structuralgrouping` |
| Exact rational pair weights, directed Leiden, PageRank and boundary measurements | Existing Program C numerical kernel; `ComputeStructuralCandidate` accepts explicit parameters |
| Source/provider record adaptation | `internal/acquisition/provider/grouping.go` |
| Validated retained mixed-seal adaptation | `internal/censusacquisition/shared_grouping.go` |
| Fully revalidated mixed V5 adaptation | `internal/groupingv5/adapter.go` |
| Inventory proposals | Consume the shared result, retaining their independent description/review/correction lifecycle |
| Public mixed presentation | `internal/programcpresentation/mixed.go`, consuming the shared result |

The policy remains `CANDIDATE_RAW_CALL_SITE_DR_NONIDENTITY_UNIT_V2`. Views do not implement a second eligibility, weighting, partitioning or boundary algorithm. Presentation admission replays the original evidence through the same owner and requires exact correspondence.

### Retirement and compatibility

- Census occurrence/projection entry points are now historical DTO adapters and direct delegations, not a second policy implementation.
- Removed the uncalled `programc.ProjectFolderMixed` and `PartitionFolderMixed` path and its exclusive acquisition-taking helper. `FolderMixedWitness`, its predecessor DTO and historical root-local numerical witness remain for existing compatibility tests/readers; they are not an active mixed acquisition projector.
- Replaced the blanket mixed grouping/snapshot rejection with the independent mixed **snapshot** rejection. Grouped mixed Slice now publishes the original V5 and returns the versioned mixed presentation.
- Classic CALLS-only Program C projection and presentation v1 remain separate compatibility behavior. They are not a duplicate mixed-policy owner.
- Historical retained grouping v1/v2 still replay through their explicit version choices. New inventory retained projections use v3; no historical native seal is fabricated or rewritten.
- Technical-community-register v1 remains a classic graph-only consumer and is not newly qualified for mixed input. Snapshot consumers remain unchanged. No blanket migration/qualification of pre-reset provider inventory snapshots is claimed.

## Evidence and identity contract

The shared result owns exact evidence bytes and their digest. Mixed V5 admission retains the original envelope/profile and nested acquisition carrier; it does not rewrite D/R as CALLS or weaken schema/replay validation.

Each source observation retains namespace, URI, language, revision, content digest, position encoding and available witness identity. Actual request IDs/order and per-execution URI-to-supply bindings remain explicit. A repeated native node ID at revisions 7 and 8 produces distinct qualified endpoints. Repeated observations of the same qualified endpoint are not extra endpoint identities.

For source/provider records without a reported document version, content SHA-256 is the revision discriminator and version presence is `NOT_REPORTED`. Inventory source units likewise do not invent document version 1.

Missing language does not reject an otherwise admitted carrier or become a guessed language. It prevents the affected endpoint from becoming a numerical unit while preserving the source and raw occurrence evidence. Failed joins have explicit exclusions, including `SOURCE_IDENTITY_INCOMPLETE`, `SUPPLY_BINDING_UNAVAILABLE` and `SOURCE_REVISION_BINDING_AMBIGUOUS`. No source revision is guessed for an unbound URI.

Each raw CALL site is one eligible unit. Independently bound, nonidentity D/R occurrences are one unit each. Identity-only D/R remains evidence with zero weight. Observed-empty, unavailable, unresolved and source-less evidence remain distinguishable. Repeated uses do not multiply an execution's raw ordinals.

## Versioned results and delivery

- Shared input: `lsp-trace.structural-grouping-input.v1`.
- Shared result: `lsp-trace.structural-grouping-result.v1`.
- New retained inventory wrapper: `lsp-trace.retained-workspace-mixed-grouping.v3`.
- Public mixed presentation: `lsp-trace.community-presentation.v2`, with a closed registered JSON schema and semantic replay validation.

The mixed presentation deliberately has no `cross_community_calls` field. Typed relation dispositions remain available in JSON and text. Boundary measurements are copied from the numerical kernel into the shared result; empty classic V5/profile bindings are not republished as mixed custody. The enclosing result binds measurements to evidence, input and parameters.

Seed, resolution, numerical node/unit bounds and boundary top-k are explicit. Public presentation currently selects resolution 1 explicitly. Zero numerical bounds mean no additional computation cap, not unbounded acquisition. Original acquisition limits remain in the retained evidence. Top-k is a maximum selection; effective bounded requests are also visible in boundary measurements.

CLI JSON/text/path/stdin and standalone presentation publication support v2. MCP Program C and grouped Slice admit v2, including direct/execute parity; classic v1 envelopes remain registered. Existing transport size limits still apply.

All structural results retain `PROVISIONAL`, authority 0, accepted false, analyzed-version-unverified, completeness unknown and absence prohibited. A successful structural computation cannot bypass inventory semantic review or correction.

## Controlled qualification

No live provider acquisition, installed binary replacement or dependency downloads were used. Go verification used:

```text
env -u GORACE GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOWORK=off GOTELEMETRY=off
```

### Positive and adverse cases

- Controlled mixed V5 agrees with independently assembled normalized shared-core facts: three repeated CALL sites, one nonidentity D and one nonidentity R contribute pair mass 5/1. Two identity-only and three unresolved/source-less exclusions remain evidence. Raw mass is two call entries, four sites, three definitions and three references.
- A strictly opened native retained mixed carrier agrees with normalized shared-core endpoint/disposition/occurrence facts and Program C math. Its v3 wrapper exactly reopens and matches its embedded shared result.
- Missing language, partially missing language, changing revisions and unbound ambiguous revision choices are covered without discarding other valid observations.
- Rebound carrier mutations, profile stripping, replayed node/order/binding/ordinal mutations and presentation relation/weight/seed/source/acceptance/unknown-field tampering fail admission.
- Seed 19, nondefault resolution, node/unit bounds, deterministic replay and canceled presentation execution are tested.
- Source inventory CLI tests retain successful reading, semantic review, grouped content and replay-tamper assertions, while checking content-based revisions and `NOT_REPORTED` document versions.
- Direct CLI and MCP tests retain successful presentation, exact evidence/parameter checks and publication/transport assertions.

Twelve temporary counterfactuals were individually applied, produced assertion failures (not compilation failures), and restored: retired projector restoration; invented language; revision folding; guessed ambiguous source; dropped repeated CALL sites; weighted identity-only D/R; forced seed 1; ignored node bound; forced resolution 1; ignored occurrence bound; D/R relabeling in a view; false semantic acceptance. These establish sensitivity for those interventions, not exhaustive mutation coverage.

### Final verification outcome

Full package suites passed for structuralgrouping, groupingv5, censusacquisition, acquisition/provider, programcpresentation, retainedcontext, communityregister, operation, mcpcontract, mcp and inventory. Focused CLI roots matching `Inventory|ProgramCLeiden|Grouped|CommunityRegister` passed.

The two focused public tests `TestManagedV5AdmitsAttemptedExpansionWithNoExactSiblingRelations` and `TestManagedV5DoesNotRequestOptionalSiblingExpansion` passed. `TestManagedV5ExplicitOutputAndNoDowngrade` passed its grouping and exact-publication assertions, then failed its unchanged snapshot-success assertion at `acquisitionops/executor_test.go:588`:

```text
ASSERT_MANAGED_V5_SOURCE_SNAPSHOT_SUCCESS:
OUTPUT_VERSION_INCOMPATIBLE: source snapshots have no qualified mixed-relation projection
```

It is not reported as a passing test. Mixed snapshots remain unsupported by design.

Two other full-suite failures remain separately visible:

- Program C `TestStage7COnlyAuthorizedTestFileAndExactOwners`: the pre-reset baseline already failed this one-authorized-file dirty-tree guard on the adapter file. The reset now fails the same guard on its first changed tracked file. The guard was not weakened.
- Schema `TestFoundationDependencyAndNoticeContracts`: `ASSERT_FOUNDATION_GONUM_NO_REPLACE`. The same exact assertion appears in the supplied CI failure inventory for Linux and Darwin; dependency policy was not changed.

Session-local commands/output and counterfactual records are retained under `/tmp/lsp-trace-grouping-reset/`. They are supporting session artifacts, not durable external qualification or independent semantic acceptance.

Affected-package `go vet`, `git diff --check` and formatting checks passed. HEAD remains `748e709bd`; no changes were staged or committed.

The generated CI shard manifest includes the two new packages and passes deterministic accounting. The shard policy and generator were not changed; normal deterministic rebalancing accounts for the larger generated diff.

## Parent-review boundary repair (`reset-boundary-repair-1`)

The preceding delivery qualification was insufficient in two concrete ways. Independent reviewer `c411f502-e9ef-42f`, retained under parent `01a1070d-1392-7797-8214-2c7836f6d572`, executed MCP direct and canonical execute requests with seed `9007199254740993`; both returned `COMPLETE` with seed `9007199254740992`. The CLI preserved the requested seed.

The reviewer also identified a presentation-admission gap: permitted artifact identity plus an envelope containing a string was not validation of that string's presentation. Local RED regressions then demonstrated successful delivery of forged v2 with no result, schema-valid semantic tampering, incomplete v1, independently valid other-evidence results, wrong seed/top-k results and mismatched grouped context. An additional RED demonstrated admission of duplicate v1 `seed` members with equal values. These were actual defects, not unrelated baseline failures.

### Repair ownership and limits

- `mcp.decodeClosed` now uses `json.Decoder.UseNumber` through ordinary and canonical gateway decoding. The existing bounded-family decoder already retained numbers. Source evidence strings are not parsed/reformatted by transport.
- The affected diagnostic, timeout and source-only normalization consumers accept exact JSON numbers through a bounded comparison helper. That helper is not used for seeds, generations, evidence or forwarded arguments. Existing small numeric defaults remain unchanged.
- Presentation-specific native numeric decoding rejects uint64 overflow and invalid numeric types before executor invocation. It does not impose a 53-bit range. The existing schema/operation validators use number-preserving JSON-schema decoding; tests cover large integers and large nonintegral values. The schemas' nonnegative-integer declaration is not itself a uint64 overflow gate.
- `mcp.validatePresentationDelivery` runs before successful artifact publication/inline delivery. `programcpresentation.ValidateJSONContext` applies closed schema, duplicate-member and semantic validation; `ValidateForRequest` additionally replays the original request input and compares the complete typed presentation. Neither validator rewrites the bytes subsequently delivered.
- Standalone v1/v2 outputs must match original input evidence and requested seed/PageRank/hub options, not merely self-consistent embedded claims. Valid other CALLS evidence and valid alternate mixed evidence fail substitution checks.
- Mixed grouped outputs must match seed/top-k, session/generation and the retained request's mode, root locator/ID/depth, required-target sequence, limits and expansion choice. Empty target sequences are compared by their elements, not nil-versus-empty allocation identity.
- Classic grouped presentation v1 lacks embedded input. `operation.Result.PresentationInput` now carries the producer's exact original V5 internally, is excluded from JSON serialization, and grants no custody authority. Missing input fails closed. Replay and available session/generation/options are checked. Classic V5 does not retain the mixed request carrier: its absent original manifest cannot be reconstructed or independently matched, and no such qualification is claimed.
- Invalid outputs return `OUTPUT_VALIDATION_FAILED` without content or publication receipt. This does not promise rollback of already performed acquisition effects. The existing engine publication of validated original V5 remains separate from presentation-success delivery.
- Context-aware admission propagates cancellation through mixed replay and checks it around legacy synchronous computation. It does not claim that every underlying synchronous parser/kernel is preemptible.

No schema version, admitted uint64 seed range, snapshot policy, numerical grouping policy or installed binary was changed in this repair. The shared decoder's bounded consumers were updated; this was not a general transport redesign.

### Repair guards and outcomes

`internal/mcp/presentation_boundary_test.go` covers direct and canonical execute, standalone Leiden and grouped Slice: seeds above 2^53 and maximum uint64, exact evidence strings and content, one executor invocation, invalid numeric/no-effect cases, forged/tampered/unknown-member presentations, classic duplicates, valid substitutions, both top-k parameters and observable grouped context. Old parity fixtures now use genuine matching presentations and assert success, rather than passing because two equally invalid envelopes happened to match.

`presentation_executable_test.go` builds temporary CLI and MCP executables offline and verifies exact CLI/MCP output parity, both large seeds, original evidence bytes and overflow rejection on direct/execute routes. No managed provider is provisioned. `groupingv5/testdata/mixed-v5-numbers.json` is a controlled fixture whose retained acquisition parameter tokens contain `9007199254740993` and `18446744073709551615`; it supplements rather than replaces the original fixture.

`mcpcontract/presentation_numbers_test.go` checks exact shared-schema/operation number validation. `programcpresentation/request_validation_test.go` checks canceled and nil contexts for classic/mixed admission.

Nine narrowly targeted counterfactuals were applied and restored: float decoding (reproducing the defect in the actual executable), missing overflow preflight, evidence-string trimming, missing output admission, self-consistency without request binding, admitted duplicate members, missing session binding, missing manifest binding and duplicate executor invocation. Their intended assertions failed; compilation failures were not counted as witnesses. This is targeted sensitivity evidence, not exhaustive assertion-level mutation coverage.

Final restored full suites passed for `internal/mcp`, `internal/mcpcontract`, `internal/operation` and `internal/programcpresentation`. Focused CLI grouped/Leiden tests, complete groupingv5/structuralgrouping suites and both independently passing public acquisitionops grouped tests also passed. Session records are `/tmp/lsp-trace-grouping-reset/boundary-red.log`, `boundary-counterfactuals.json`, and `boundary-final-*.log`. Affected-package `go vet`, formatting and `git diff --check` passed. The combined public test was rerun: grouping/publication again reached the unchanged line-588 snapshot assertion, which failed with `OUTPUT_VERSION_INCOMPATIBLE: source snapshots have no qualified mixed-relation projection`. The unrelated dirty-tree/dependency-policy failures remain separately recorded above and were not changed in this repair; no success assertion was weakened to conceal them. Final HEAD remained `748e709bd`, the index was empty, and no commit or push was performed.

### Remaining readable-view limitation

Mixed text output remains sparse: it does not yet provide full names/locations, source-exclusion explanations or the complete metrics available in the typed JSON result. No cosmetic renderer redesign was mixed into this boundary repair. These tests do not establish live-provider qualification, fresh acquisition authenticity, absent classic manifest context or semantic feature acceptance. Parent review retains final acceptance.
