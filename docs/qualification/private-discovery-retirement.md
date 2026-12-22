# Private discovery owner retirement

## Scope and decision

This change retires `sessionruntime.RunPrivateDiscovery`, its discovery-window/session/child/retention ownership family, and the tagged `ControlledInventoryPipeFixture`. It does not modernize that owner's deadlines or retain it to replay historical formats. Unknown external consumers of removed exported APIs are not guaranteed compatibility.

The retirement boundary was investigated at base commit `66db5bb906a0d93b0730fd2a23a4024181ce2f88`. No tracked production caller of `RunPrivateDiscovery` was found; tracked callers were tests. Darwin/Linux compilation and imports of the containing package were not treated as proof of runtime reachability. The implementation and qualification below require independent parent review; they are not release acceptance.

## Removed ownership and adapters

- Discovery construction, window, capture, response facts, refusal diagnostics, supplied digests, owned calls/methods, grouping originals, retained methods, slice execution/pricing, and discovery-specific context branches.
- Controlled inventory protocol/fixture and its fixed 16+1 qualification. The shared controlled describe child remains.
- Folder-only candidate/residual/selection/stop machinery, frozen source and private census document/manifest/storage/writer helpers, compact symbol binding, outgoing observation, partition selection and retained grouping transfer.
- `censusPrivateDiscoverySupplier`, the never-produced `productionDiscoveryClient.privateDiscovery` branch, and `AcquireFolderMixed`/`FolderLocationProbePrivate`.
- `Diagnostic.PrivateDiscoveryRefusal` and `Diagnostic.PrivateDiscoveryResponses`, their validators and their serialization bound. The existing strict decoder now rejects these removed JSON fields. The diagnostic version string is unchanged; backward acceptance of these retired fields is intentionally not provided.
- Discovery grant publication hooks, discovery-only child/read/shutdown paths, the unused early-close observation field, and the partition quote observer/default no-op after their last caller was removed.

Secondary deletion was closed by caller/symbol inspection and compilation, not by deleting every file with a matching prefix. Current lower-level wire codecs, managedprocess facilities, and unrelated census discovery/terminal concepts were not swept away merely because their names contain “discovery”.

## Preserved live boundaries

| Boundary | Surviving route / qualification |
| --- | --- |
| Current inventory source acquisition | `inventorySourceAcquire` → server/LSP client → acquisition provider → `inventory.SourceBatch`; CLI inventory and acquisition-provider suites |
| Ordinary census discovery | Initialized acquisition runtime and `productionDiscoveryClient`; ordinary selector guard now checks that surviving client |
| Canonical definition/reference probes | `CanonicalDefinitionProbePrivate`, `CanonicalMixedLocationProbe`, source-bound `observeLocations`; sessionclient/acquisitionengine tests |
| Ordinary initialization | `sessionruntime/initialization.go`; same anonymous schema alias, field decoder, one JSON parse, null/string/type/error/duplicate behavior; extracted tests plus readiness tests |
| Directional evidence | `call_directions_private.go` preserves direction constants; ordinary raw/evidence and original-frame conversion remain; directional tests and incomingops tests |
| Grouping source custody | Live capture variant remains. `ReselectPrivateGroupingTargetV1` and `SelectPrivateDefinitionOccurrenceV1` remain for `internal/targetpacket/private_source_admission.go` |
| Exact token authority | Existing active-session lease tests retain manager/session/generation/nonce identity and callback retirement; no wall-clock lease was invented |
| Resource and transport ownership | Ordinary supply, source matching, cancellation, shutdown joins, cleanup, reap reconciliation, provider accounting, and session lease tests remain |
| Tagged describe stdio | `ControlledDescribePipeFixture`, its shared child, and `TestControlledDescribePipe*` remain |

`TestPrivateDiscoveryOwnerRetired` parses current non-test Go sources in the affected owner/adapter packages, including build-tag-excluded files, rejecting retired owner identifiers. It also checks absence of the two primary owner/fixture files. This is a bounded regression guard, not a whole-program reachability proof.

## Test disposition

After independent review, `TestControlledDescribeDiscoveryCleanupCensus` was relocated from the deleted inventory fixture test file into `controlled_describe_pipe_fixture_test.go`: it qualifies the surviving Describe fixture's joined, bounded zero-member census, not the retired discovery runner.

The remaining removed tests constructed, exercised, or asserted the retired owner: discovery-window/capture/response/refusal/fixed-size/pricing/retention/slice tests; folder/frozen/census storage and partition tests; discovery-specific indexed shutdown, grant-overlay, cleanup timing, and prepared-direct wrappers; compact-symbol and retained-grouping ownership tests; and discovery's retained-directional one-shot token test. Their failing historical expectations were not the rationale for deletion.

Surviving initialization semantics were extracted into `initialization_test.go`. `private_initialization_legacy_json_test.go` retains callback order, first-error, parsed-field and nonmutation checks without discovery diagnostic provenance. Strict diagnostic decoding remains tested in `stopped_diagnostic_test.go`, including duplicate/unknown/trailing input and rejection of removed fields. Shared B4 representation/encoder tests remain even where their names still contain “PrivateDiscovery”. The earlier unexecuted construction-only AST test added during the superseded deadline task was removed.

## Qualification

All Go commands used the offline/local environment:

```sh
env -u GORACE GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOWORK=off GOTELEMETRY=off
```

No live provider, managed LSP session, dependency download, external evidence store, installed executable, CI coverage policy, staging, commit or push was used/changed.

Passing checks:

- `go test ./... -run '^$'` (default compilation, not a full test run).
- `go test -tags=lsp_trace_controlled_describe_fixture ./... -run '^$'`.
- Full tests for `internal/acquisition/provider`, `internal/provider`, `internal/censusresult`, `internal/acquisition/sessionclient`, `internal/acquisitionengine`, `internal/targetpacket`, and `incomingops`, with `-count=1`.
- CLI `TestInventory*`, `TestRetiredConnectedInventorySourceClosure`, the new retirement guard, ordinary selector and production/census-discovery selections.
- Sessionruntime initialization/readiness, active/session lease, supply/document supply, owned-method source, directional, provider-window, cleanup, shutdown-response-budget, reap, split-budget and accounting selections, with `-count=1`.
- Tagged `TestControlledDescribePipe*`, including accepted execution and refusals.
- Focused production-site/barrier AST and B4 encoder/representation guards; no expected-site policy changes were needed.
- `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go test -exec /usr/bin/true ... -run '^$'` for sessionruntime, both commands, acquisition packages, censusresult and incomingops. This compiles but does not execute Linux binaries.
- `go vet` for sessionruntime, CLI, acquisition/sessionclient and censusresult.
- `go test -race` for the selected shared Manager matrix and full acquisition-provider/sessionclient/censusresult suites.
- Formatting and `git diff --check`.

Detailed commands/output and write-set records are retained for this implementation session under `/tmp/lsp-discovery-retirement-R4kYUU/` (`compile-all.log`, `controlled-compile.log`, `linux-compile.log`, `consumers-green.log`, `provider-green.log`, `inventory-green.log`, `runtime-green.log`, `controlled-green.log`, `static-guards.log`, `census-green.log`, `vet.log`, `runtime-race.log`, `provider-race.log`, plus final checks). Temporary paths are review aids, not durable test dependencies.

### Parent verification and independent review

Parent verification passed the full `sessionruntime` suite with `-count=1 -timeout=180s`, plus full inventory, acquisition-provider, acquisition-sessionclient and census-result packages and selected CLI source/cancellation/retirement tests. Independent read-only review found no blocking runtime regression within its inspected scope, and identified the Describe census coverage loss corrected above. The review did not read every deleted line or execute tests; it is not exhaustive proof.

### Residual / excluded claims

The untouched managedprocess `TestFixedBufferCandidatePreEffectGuards/expired` and `TestFixedBufferReadBudgetNoRefund/expired` still fail as reproduced before retirement; the separate record is `residual-managed-expiry.log`. This patch does not change managedprocess lifetime/accounting or fix unrelated supervisor expectations. Earlier discovery-specific failures disappeared with the retired owner, which is not evidence that their old deadline/pricing contract was repaired. No whole-repository full-suite, coverage percentage, live-provider, production deployment, or cross-platform runtime success is claimed.
