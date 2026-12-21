# Inventory cleanup checkpoint and remaining retirement ledger

## Snapshot and fixed finish line

This checkpoint is based on `641cd16b91250e481971a3f1122f124366dbfdb4` on
`folder-census-inventory`, plus the explicitly manifested working-tree changes.
It is not a completed portability migration. The private handoff packet records
baseline/final path lists, modes, SHA-256 identities, HEAD deletion identities,
complete patches, source import sites, and command logs. Line references below
refer to this checkpoint, not an evergreen source index.

**Final boundary:** one portable snapshot-native inventory, with `source-start`
as its public acquisition entry and common read/submit/cancel contracts, without
`inventorysuccessor`, `applicationinventory`, or displaced inventory custody and
lifecycle closure. Retain ordinary source acquisition and plain acquisition /
enumeration capabilities; an existing legacy caller does not establish that its
controller is required. Shared value/algorithm extraction must preserve an
identified retained capability, not perpetuate old lifecycle entrypoints.
Whole CLI/MCP build portability is a separate, larger gate. Neither a core build
nor one fewer import establishes that terminal boundary.

## What this checkpoint contains

- Semantic V2 parsing/canonicalization and bounded/unbounded validation now live
  in `internal/describerequest/semantic_v2.go`; worker error classification uses
  its sentinels. The shared `Group` DTO has exactly `id`, `label`, `reason`, and
  `members`. Catalog wrappers retain `ErrNativeCatalogV3` at their boundary.
- Retained member selection moves to `internal/retainedcontext/member.go`.
  Exact canonical slash-path identity no longer folds case by GOOS. Fresh
  provider acquisition checks `os.SameFile` aliases before discovery/supply.
  This is a filesystem preflight observation, not race-proof or atomic custody;
  retained replay does not consult today's filesystem.
- Public native-carrier `inventory start` is removed; native comparison setup
  remains test-only. Writer tests exercise production `source-start` with a
  controlled stdio peer. New-route dependency guards exclude the displaced
  inventory owners, but do not assert an entirely lifecycle-free closure.
- The whole `internal/inventoryview` reader and the three published-file routes
  (`census inventory`, durable `inventory-context` / `inventory-consumer`) are
  retired. Local `censusDisplaySafe` and consumer-view helpers preserve still-used
  terminal behavior without retaining that reader package.
- The final correction deletes `census_inventory_read_test.go`: its only test
  expected the retired reader to succeed. It failed with `unknown census command;
  use inventory read` before deletion. Existing `TestRetiredInventoryReadingRoutes`
  covers early rejection with nil dependencies; no duplicate guard was added.

The final candidate contains 74 paths: 34 modified, 20 deleted, 20 untracked.
The incoming candidate had 72 paths (34/19/19); this pass adds only the obsolete
reader-test deletion and this document. Of the 20 deletions, 18 are the complete
published-reader/attachment source-and-test family, one is the production native
startup adapter moved to a test fixture, and one is the unbounded parser test
moved from worker to contract. No production correction was made in this pass.

## Bounded qualification

All Go commands use `env -u GORACE GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local
GOWORK=off GOTELEMETRY=off`. Tests use `-count=1`.

| Gate | Observed result |
| --- | --- |
| `go test` and `go test -race` on `./inventory ./internal/describerequest ./internal/retainedcontext ./internal/acquisition/provider` | Pass |
| CLI `-run '^(TestInventory.*\|TestRetiredInventory.*\|TestCensusDisplayEscapingPreserved\|TestConsumer.*\|TestRecordDependencies.*\|TestPacket.*)$'` | Pass, including source/grouped/read/writer, retired-route and terminal-display checks; subprocess-only helper test skipped in the parent process |
| CLI `-run '^(TestRecordView.*\|TestSemantic.*)$'` | Pass |
| Worker `-run '^(TestRecordV2.*\|TestResponseRecordV2HostEnrichmentAndRawCustody\|TestSuppliedTerminalResponseParsing)$'` | Pass |
| Catalog `TestGroupMembershipCatalogBoundary` | Pass |
| Census `TestReconcileSeedUsesExactCanonicalWorkspaceIdentity`, `TestDiscoveryPathIdentityHasNoCaseFolding` | Pass |
| `TestSelectedSourceFilesDistinctCaseOnSupportingFilesystem` | **Skipped:** test volume does not support distinct case-only filenames |
| Candidate Go files: `gofmt -l`; `git diff --check` | Pass; no formatting changes needed |
| Native `go build` of `./cmd/lsp-trace ./cmd/lsp-trace-mcp` | Pass |
| `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/lsp-trace` | Pass, cross-compilation only |
| `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build` of the four core/provider packages above | Pass, cross-compilation only |
| Same Windows environment, whole CLI build | **Expected failure:** legacy `inventorysuccessor` references undefined `inventoryNativePermitV1`, `NativePrepCursor`, `PrepPeak`, and `publication.CommitBoundFile`; no stubs added |

The deleted reader test is not a passing test. Package tests, controlled peers,
and compilation do not establish real-provider behavior, independent semantic
acceptance, MCP integration, foreign-platform runtime behavior, or repository-wide
correctness. No full repository or Program C suite was run. No historical store
was migrated or mutated. Broad initial searches inadvertently returned historical
backup/evidence matches; these were excluded from the source conclusions and
packet. The ledger uses live source paths and offline dependency listing only.

## REMAINING — finite workflow batches, not next-import chasing

All bare filenames below are under `cmd/lsp-trace/`. `DELETE` is the intended
future disposition of the displaced workflow, **not permission to delete now**.
`RETAIN/EXTRACT` preserves a named capability, not its current entire package.
`UNRESOLVED` requires symbol-level classification during that batch. Each batch
must remove its exclusive tests/fixtures or replace only genuinely retained
capability tests; never restore an obsolete success contract to make tests green.

| Batch / intended disposition | Current roots and dependency sites | Exit condition / remaining blocked capability |
| --- | --- | --- |
| 1. Caller-HOST connected bridge — DELETE (implemented in working tree; see addendum below) | `census_runner.go:167–177`; `census_command.go:139–146`; `census_caller_host_settings.go:155–220` calls `runCensusInventoryBridgeConfig`. Exclusive bridge/cursor/diagnostic family: `census_inventory_bridge_private.go`, `census_inventory_cursor_private.go`, `census_inventory_discovery_diagnostic.go`, `census_inventory_stopped_diagnostic.go`. Connected claim `claimCensusInventoryConnectedQ` is called by `private_host_application_inventory_v3.go:48`; also account for qualified-preparation root `census_application_qualified_cli_private.go`, explicit private-config dispatch at `census_runner.go:310` / `census_inventory_private.go`, `census_application_*_private.go` plan/IO/progression/terminal/verify dependencies, `census_inventory_qualified_admission_private.go`, `census_inventory_cohort_private.go`, and unavailable-platform branches. | Retire flags, dispatch, settings export/rebind, connected claims, cursor custody and exclusive diagnostics together. Account for `census_caller_host*_test.go`, bridge/cursor/stopped-diagnostic tests and `census_inventory_qualified_claim_private_test.go`. No connected entry or dangling claim helper; ordinary enumeration must remain independently usable. Shared helper decisions remain UNRESOLVED until this batch. |
| 2. Ordinary/folder inventory owner — DELETE; plain acquisition/enumeration RETAIN | Direct successor imports: `census_owned_inventory.go`, `census_ordinary_linux_v1.go`, `census_first_folder_darwin.go`, `census_folder_acquisition.go`, `census_folder_preparation.go`, `census_folder_selected.go`, `census_folder_controller.go`, `census_partition_controller_darwin.go`, `census_prepared_terminal_darwin.go`, `census_candidate_seal_darwin.go`, `census_capacity_diagnostic.go`. | Remove legacy owner creation/acquire/seal/controller/partition/preparation/terminal/capacity contract and owner-exclusive tests, including folder inventory and ordinary Linux tests. Preserve new `inventory_source.go` provider route and plain enumeration/acquisition by their own tests, not by keeping the old inventory controller. Darwin/Linux siblings must agree on retirement. |
| 3. Durable describe/read/assignment workflow — DELETE | Direct successor imports: `census_durable_describe.go`, `census_durable_inventory_start.go`, `census_start_retained.go`, `census_semantic_io.go`, `census_record_reading.go`, `census_record_view.go`, `census_record_dependencies.go`, `census_record_assignment.go`, `census_consumer_view.go`. Supporting application-owner roots include `census_durable_inventory.go`, `census_durable_arguments.go`, aggregate/packet views, reviewer recovery, trusted routes, configured environment, scope-job and `application_inventory_v3.go`. | Retire start-retained/task/read/submit/assignment and old store budgets/custody together, accounting for record/semantic/consumer/packet tests. Preserve snapshot-native read, exact content and display escaping where a retained command still requires them. Local display helper does not justify retaining durable lifecycle. |
| 4. Private source/host owner — DELETE | Direct successor imports: `private_source_start.go`, `private_source_prepare_describe.go`, `private_source_complete_describe.go`, `private_source_rd_prepare.go`, `private_source_host_application.go`, `private_source_failure_diagnostic_v1.go`, `private_ready_provisioning.go`, `private_host_application_inventory_v3_owner.go`. Additional host startup/finalization/publication/IO/transport imports remain in `private_host_application*.go` and `private_host_product*.go`. | Retire old prepare/complete/ready/host/failure transports and exclusive pipe fixtures/tests. Do not confuse these with the retained new SOURCE route. Close `internal/privatehostproductv3/application_inventory_v3*.go` dependencies; exact reusable values remain UNRESOLVED. |
| 5. Displaced internal lifecycle closure — DELETE, with explicit retained-value extraction only | `internal/applicationinventory` and `internal/inventorysuccessor` (including `sourcecontinuation` / `sourceoperator`); `internal/inventoryworkflow/{workflow,qualification_subject,multiseed_checkpoint_v2,multiseed_qualification_subject_v2}.go`; `internal/privatehostproductv3/application_inventory_v3*.go`. Catalog `native_v3.go` also names `sourcecontinuation.BoundSelectedDescriptionV3` through reflection, not an import. | Batches 1–4 alone are insufficient: no remaining production or test-only owner closure may silently keep this workflow alive. Retire lifecycle-exclusive suites; migrate only named neutral contracts with equivalent tests. Remove the reflective binding dependency or retire its consumer. Do not delete whole shared packages merely from names. |
| 6. MCP/acquisition package edge — private managed grouping DELETE; ordinary acquisition RETAIN/EXTRACT | `cmd/lsp-trace-mcp/{census_runtime,trace_executor}.go` → `acquisitionops` / `internal/acquisitionengine` → `internal/acquisition/sessionclient/definition_exchange.go` → `internal/adr0011methodresult/private_managed_grouping_input.go` → `inventorysuccessor`. The façade aliases request/input/error types and delegates binding/acquire/issue operations. | Close this separate package-level path before claiming whole-executable retirement. Split/delete the displaced managed-grouping façade and its exclusive reservation tests without weakening ordinary definition exchange. Exact shared symbols and required retained operation tests are UNRESOLVED; a package import does not show each operation calls this façade. |
| 7. Packet/projection/runtime and grouping chains — RETAIN/EXTRACT; lifecycle symbols UNRESOLVED | `inventory/api.go` and `inventory/source.go` → `targetpacket`; `describerequest/{request,private_source_request,retained_reference_request,retained_reference_request_v4}.go` → `targetpacket` / source projection; `targetpacket/private_source_admission.go` and `sourceprojection/live.go` → `sessionruntime`. Separately `censusacquisition/{mixed_collection_publication,mixed_collection_replay,workspace_observation_evidence}.go` → publication/sessionruntime; `inventory/source.go` and `censusacquisition/mixed_grouping.go` → Program C. | Preserve portable source observations, source-position/packet values and structural grouping mathematics where required by SOURCE/read. Separate old publication/session ownership rather than declaring all transitive runtime code essential. Need symbol-level extraction/deletion disposition plus bounded core/source tests. This is distinct from batch 6 and from the retired reader. |

Batches 1–4 enumerate all **30 current CLI production files** directly importing
`inventorysuccessor` or a subpackage (bridge and stopped diagnostic plus 28
others). Supporting non-import callers and application-only roots are listed
separately. The packet's `retirement-import-sites.txt` retains exact current code
reference lines, including the catalog reflection edge; `dependencies.txt`
records the native production package closure. This is a finite family ledger,
not an assertion that every symbol has already been classified.

## Batch 1 working-tree addendum (baseline `409ad038f219f3daa8565b6c3f7debcfc14ba2ea`)

This is a subsequent implementation disposition, not a revision of the historical
checkpoint results above. Batch 1 was explicitly authorized. No staging, commit,
push, network, installation, live provider/server, MCP service, or historical-store
operation was performed. Batches 2–7 remain open.

### Accomplished scope

- Removed parser registration, option fields and dispatch for `--caller-host`,
  `--caller-host-attempt-config`, `--save-caller-host-settings`,
  `--private-inventory-bridge-config`, `--private-inventory-config`,
  `--private-inventory-qualified-prepare-config`, and
  `--private-inventory-scope-preview`. All now fail at syntax, before dependencies.
- Deleted these 17 production files: `census_caller_host_settings.go`;
  `census_inventory_{bridge_private,cursor_private,discovery_diagnostic,stopped_diagnostic,private,cohort_private,qualified_admission_private,unavailable}.go`;
  `census_application_{fullplan,io,plan,progression,qualified_cli,qualified_plan,terminal,verify}_private.go`.
  Removed their exclusive success/failure fixtures and tests, including the
  private fixture-admission test; no obsolete success assertion was restored.
- Removed private fresh-runner construction and the exclusive
  `runCensusPrivateInventoryPartition` adapter. Removed settings export/rebind,
  discover/setup/register/wait/respond/run/fail/finalize bridge dispatch,
  connected claims, cursor storage, qualified preparation/admission/cohort,
  private plan/IO/progression/terminal/verification, and unsupported-platform
  implementations as one family.
- The ordinary folder controller is a separate batch-2 caller of
  `private_host_application_inventory_v3.go`. Its connected claim/permit and
  completion hooks are gone. Connected provenance and source authorization are
  explicitly rejected before journal/owner access, including the shared
  finalizer's locator boundary. Ordinary controller behavior is not replaced
  with synthetic admission; its existing round-trip/disabled/owner-route tests
  pass. Shared host finalization otherwise remains in batch 4.
- Direct CLI imports of `internal/censussourcecontinuation`,
  `internal/inventoryscope`, and `internal/retainedpartialprogramc` are gone and
  guarded. This is a **direct CLI source boundary**, not absence from transitive
  executable dependencies. `inventorysuccessor` and other ledger families remain.
- Updated current CLI help and census command documentation. The internal
  terminal-discovery document explicitly marks its CLI contract retired without
  rewriting its old account as a new observation.

### Shared-symbol decisions

- `censusInventoryRelatedPathsPrivate` was a filesystem observation, not a pure
  algorithm. Its surviving `private_host_product_v3.go` preflight is preserved as
  `hostProductRootsRelated` in `private_host_root_separation.go`: no-follow
  identity/ancestry checks, fail-closed unavailable roots and close errors.
  Dedicated tests cover siblings, equality, both ancestry directions, symlinks,
  and missing roots. No bridge, cursor or lifecycle helper was relocated.
- `censusInventoryDigest`, `censusInventoryMarshal`,
  `censusInventorySourceRevision`, and `censusPrivateDiscoveryLimits` remain in
  place for the still-open ordinary/folder/durable families (not a final retention
  decision). The bounded marshal/limit test remains. Unused connected decode,
  hash-validation and context helpers were removed.
- Two ordinary-owner tests shared an in-memory pipe child and starter type with
  the deleted private-inventory fixture. Only those minimal neutral test types
  remain in `census_paid_pipe_darwin_test.go`; the private configuration, source
  fixture, server implementation and semantic workflow do not. The unrelated
  private-host test now declares its own policy/preparation values instead of
  constructing a retired private-inventory config.

### Bounded evidence and remaining exceptions

Command scripts, command lines, logs and cross-build output are outside the repo
at `/tmp/lsp-batch1-evidence/` (`verify.sh`, `final-verify.sh`, `*.command`,
`*.log`). All Go invocations use the offline environment specified above.

- `red.log`: new retirement guards failed against the original registered flags
  and connected symbols. `import-counterexample.log`: deliberately reintroduced
  imports failed the source guard; the temporary file was removed.
  `controller-counterexample.log`: disabling provenance rejection failed all
  seven controller/finalizer action checks; rejection was restored.
- `guards-final.log`, `cli-final.log`: retirement, SOURCE, grouped inventory,
  writer/process collision, cancel/submit, ordinary core acquisition,
  enumeration/preflight, and retained controller checks pass. Subprocess helper
  tests skip only in their parent process. These are synthetic/offline checks,
  not real-provider or semantic qualification.
- `core.log`: inventory, describe-request, retained-context and provider packages
  pass. `enumeration.log`: preflight, enumeration-projection and request packages
  pass. `race-final.log` and `core-race.log`: focused CLI SOURCE/grouped/writer,
  retirement, cancellation, inventory and provider race checks pass.
- `native-final.log`: native CLI and MCP compilation pass.
  `linux-final.log`: whole Linux amd64 CLI cross-build passes.
  `windows-final.log`: whole Windows amd64 CLI still fails in
  `internal/inventorysuccessor/private_discovery_operation_v2.go:103`
  (`inventoryNativePermitV1`), `prepared_peer_head.go:91` (`NativePrepCursor`),
  `prepared_price.go:7,19,55` (`PrepPeak`, `NativePrepCursor`), and
  `first_pending_partition.go:202` (`publication.CommitBoundFile`). No stubs or
  build tags were introduced to conceal this remaining ledger-family closure.
- The original broader `cli.log` is **not green**: `TestBareOwnerFirstRetainedUnit`
  and `TestRetainedPaidCompletionFailure` stop with
  `PROVIDER_CONFIGURATION_REQUIRED` before invoking their controlled providers;
  `TestCensusHelpSurfacesHaveExactSupportedFlagParity` expects census first while
  top-level help currently starts with inventory. Those unrelated tests were not
  deleted or weakened. Their baseline status was not re-established in this run;
  final focused selection excludes them and does not supersede their failures.
- `gofmt` and `git diff --check` pass. No full-repository suite was run.

Batch-1 implementation and its focused guards are complete for parent diff review;
this is not blanket CLI-suite acceptance or whole-executable lifecycle retirement.
The three broader test exceptions and Windows closure remain explicit, alongside
all open work in batches 2–7.

## Completion gate and stop

For each authorized batch: enumerate actual dispatch and direct callers, identify
exclusive tests, decide retained shared symbols explicitly, remove the whole
exclusive workflow, and check both core and CLI/MCP dependency closures. The
ledger closes only when all seven batches are discharged and no displaced owner,
old custody/lifecycle, or legacy-only fixture remains in the intended product
closure. Retained capabilities must still have executable tests. Whole Linux /
Windows CLI build status is reported separately; foreign runtime remains a
separate qualification. Do not reinterpret a build failure as permission for stubs.

This checkpoint does not start any of those batches. Parent inspection and an
explicit-path local commit are the next handoff, not further workflow deletion.

## Batch 2 working-tree addendum (baseline `7f8ea06cc3be25330060b55dbab02f4fb995b50f`)

This subsequent authorized implementation does not revise the historical
checkpoint or batch-1 observations above. HEAD was unchanged and the initial
worktree was clean. No staging, commit, push, network/install, live provider,
MCP/LSP service, or historical-store mutation was performed. Controlled stdio
peers and temporary test stores were used. No new resource quota or portability
stub/build tag was introduced.

### Removed public and call boundaries

- Removed both ordinary creation paths: runner → `runCensusOwnerStart` /
  `startWithConstruction`, and runner folder resolution/preparation → native
  catalog folder branch → folder acquisition/controller. Bare and positional
  folder inventory now reject at syntax, rather than becoming plain acquisition.
- Removed `--durable-describe` creation as the concrete inseparable batch-3 edge:
  it used the same removed folder controller. The separate durable
  task/read/submit/result/prepare and `start-retained` dispatch remains.
- Removed the ordinary operation interceptor and its status/acquire/seal,
  inspect-retained, next-range, prepared-range, verify-prepared,
  terminal-prepared, prepare-describe, prepare-source-page and verify-ranges
  implementation. Those operation slots reject before store IO, including
  leading-store syntax. Operand values are not blanket-banned; batch-3 `prepare`
  is not confused with the retired preparation operations.
- Removed nine registered owner flags: interpreter, reviewer, semantic-window,
  storage-bytes, acquisition-bytes, acquisition-batches, acquisition-queries,
  completion-byte-limit and completion-packet-limit. Removed exclusive option
  fields, owner view/refusal schema producers, caller framing/service DTOs and
  diagnostic carriers. Updated main/census help and current command documents.
  No separately registered JSON schema belonged to the removed inline owner
  view; shared census operation/continuation schemas remain for later families.
- Explicit `--workspace` acquisition still reaches `runCensusCore` and its
  existing manager lifecycle. Enumeration-preflight still returns independently
  before provider setup. The explicitly gated metadata-only scope-job and its
  job-status route remain batch-3 debt; they do not restore folder acquisition.

### Files and shared-symbol disposition

Removed 25 production files directly under `cmd/lsp-trace/`:

```text
census_caller_env.go
census_candidate_seal_darwin.go
census_capacity_diagnostic.go
census_capacity_diagnostic_other.go
census_configured_environment.go
census_configured_environment_fixture_darwin.go
census_discovery_budget_private.go
census_durable_inventory_start.go
census_first_folder_darwin.go
census_first_folder_linux.go
census_folder_acquisition.go
census_folder_controller.go
census_folder_other.go
census_folder_preparation.go
census_folder_preparation_other.go
census_folder_selected.go
census_folder_workspace.go
census_ordinary_linux_v1.go
census_owned_inventory.go
census_owned_inventory_other.go
census_partition_controller_darwin.go
census_prepared_terminal_darwin.go
census_storage_quota.go
census_trusted_routes.go
ordinary_profile_v1.go
```

Also removed 86 CLI owner/producer-exclusive test files and the two files in
`testdata/retained-failure-helper`. Exact paths and before/after identities are
in the external manifest, not inferred from a filename glob. The removed tagged
historical durable producer explicitly disabled the ordinary dependency and
used the fallback folder controller; its dependent process fixtures were retired
rather than restoring that producer. Independent record/semantic/consumer and
snapshot-native tests remain. No deletion is counted as a passing test.

- `censusCallerHello`, `censusFolderInventoryRequest`, default caller declaration,
  and the durable creation helpers had no independent surviving production
  callers after creation retirement. No whole controller or compatibility wrapper
  was retained to preserve them.
- The batch-1-retained digest/marshal/source-revision/discovery-limit helpers and
  minimal paid-pipe fixture lost their last callers in this batch and are removed.
- `censusDefaultConfigDirectory`, `censusOwnedDirectory`, `censusPathWithin`,
  durable store open/preflight helpers and operation diagnostic reason helpers
  remain for batch-3 store selection and metadata-only scope jobs. The one-item
  durable store opener and read/submit function remain; its creation function is
  gone. `freezeCensusSelection` remains for the metadata-only scope job.
- The slice-depth test retained its independent slice arm. Its only shared wire
  dependency was the initialize response: the exact reply is now local, with
  canonical private temporary directories. No folder acquisition/controller
  fixture was moved. Its controlled stdio functional selection passes.
- The private-host readiness/order test no longer asserts that the deleted
  folder controller exists; its private-host route/readiness assertions remain.
- No internal lifecycle packages were deleted. `inventorysuccessor`,
  `applicationinventory`, private host, MCP managed grouping, and the
  targetpacket/sourceprojection/publication/sessionruntime/Program-C chains are
  still later ledger work, not claimed necessary forever or fully retired.

### Snapshot-bound verification

Evidence is outside the repository at `/tmp/lsp-batch2-evidence/`.
`verify.sh`, command files and logs record the offline Go environment:
`env -u GORACE GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOWORK=off GOTELEMETRY=off`.
Tests use `-count=1`; cross-builds are compilation only.

| Gate | Result |
| --- | --- |
| Initial `red.log`; final guard definitions over isolated baseline archive in `final-guards-red.log` | Expected RED: old creation syntax and exclusive production symbols/import sites remain |
| `operations-red.log` against the same baseline archive | Expected RED: all 22 operation/leading-store cases miss syntax-stage rejection |
| `focused.log` | PASS: retirement/operand guards, exact help flag parity, retained workspace/core acquisition, enumeration/preflight, SOURCE/grouped/read/submit/cancel and CLI writer/process-collision checks |
| `retained-consumers.log` | PASS: durable start-input cancellation/schema/decoration, record/semantic readers, common API retained-native/selected approval, scope jobs, native catalog, private-host readiness and CLI process help |
| `core.log` | PASS: inventory, describerequest, retainedcontext, acquisition/provider, censuspreflight, censusenumerationprojection and censusrequest packages |
| `race.log`, `core-race.log` | PASS: focused CLI retirement/enumeration/core cancellation/SOURCE/grouped/writer selection; inventory and provider packages |
| `tagged-compile.log` | PASS: controlled-describe-fixture tagged CLI test compilation, no test execution |
| `slice-fixture.log` | PASS: retained slice-depth functional cases with controlled stdio peer only |
| `native.log` | PASS: native whole CLI and MCP build |
| `linux.log` | PASS: whole CLI Linux amd64 cross-build |
| `windows.log` | FAIL, baseline-matched: the same six diagnostics for inventoryNativePermitV1, NativePrepCursor, PrepPeak, publication.CommitBoundFile in inventorysuccessor |
| `git diff --check`, changed Go formatting | PASS |

The Windows log is byte-for-byte equal to `baseline-windows.log`, produced from
`git archive` of the baseline with the same offline configuration. No stubs or
build-tag exclusions conceal it. Native core/CLI/MCP dependency listings retain
the later lifecycle closure explicitly.

`baseline-known-failures.log` reproduces both prior
`PROVIDER_CONFIGURATION_REQUIRED` failures (`TestBareOwnerFirstRetainedUnit`,
`TestRetainedPaidCompletionFailure`), and both census-first help assertions.
The first two are exclusive removed-owner tests, not repaired successes. Help
now preserves exact supported flag parity while asserting inventory-first and
one retained explicit-workspace census entry. A scope-job syntax test passed on
baseline (`baseline-scope-syntax.log`) but retained an obsolete bare-folder
success assertion; only that assertion was changed to require retirement, with
all candidate isolation and functional checks preserved. Intermediate vet
newline and unused-import errors were corrected; they are not baseline defects.

`changed-manifest.tsv` records each changed path, status, original mode/blob and
SHA-256, and final mode/blob and SHA-256. `deleted-production.txt` includes the
standalone test provider as a non-`_test.go` file; the 25 CLI-production count above
excludes that fixture. `deleted-tests.txt`, `manifest-summary.txt`, and the final
patch provide exact accounting. The manifest is generated after this addendum.

Batch 2's ordinary/folder owner removal is ready for parent diff review, not a
commit or blanket acceptance. Batches 3–7 remain open. No full-repository suite,
live-provider qualification, independent semantic acceptance, MCP service
integration, or foreign-platform runtime qualification is claimed.
