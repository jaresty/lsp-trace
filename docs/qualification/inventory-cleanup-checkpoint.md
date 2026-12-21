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
| 1. Caller-HOST connected bridge — DELETE | `census_runner.go:167–177`; `census_command.go:139–146`; `census_caller_host_settings.go:155–220` calls `runCensusInventoryBridgeConfig`. Exclusive bridge/cursor/diagnostic family: `census_inventory_bridge_private.go`, `census_inventory_cursor_private.go`, `census_inventory_discovery_diagnostic.go`, `census_inventory_stopped_diagnostic.go`. Connected claim `claimCensusInventoryConnectedQ` is called by `private_host_application_inventory_v3.go:48`; also account for qualified-preparation root `census_application_qualified_cli_private.go`, explicit private-config dispatch at `census_runner.go:310` / `census_inventory_private.go`, `census_application_*_private.go` plan/IO/progression/terminal/verify dependencies, `census_inventory_qualified_admission_private.go`, `census_inventory_cohort_private.go`, and unavailable-platform branches. | Retire flags, dispatch, settings export/rebind, connected claims, cursor custody and exclusive diagnostics together. Account for `census_caller_host*_test.go`, bridge/cursor/stopped-diagnostic tests and `census_inventory_qualified_claim_private_test.go`. No connected entry or dangling claim helper; ordinary enumeration must remain independently usable. Shared helper decisions remain UNRESOLVED until this batch. |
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
