# Historical mixed V4/V5 compatibility checkpoint

## Current boundary after producer retirement

The text and verification below describe the 2026-12-22 checkpoint, not a current public output route. The embedded `CaptureMixedV5` producer has been removed. Current public trace/slice production uses native acquisition records and native retained references. Historical mixed-V5 admission (`validateForV5` → `validateMixedV5`), the paired schema fields, classic V5, V4, and shared native projection/custody helpers remain supported; their retirement is a separate decision.

Historical admission and graph-only rejection tests use the fixed `internal/graphprovenance/testdata/historical-mixed-v5.json` fixture, constructed independently of the removed producer. The shared mixed acquisition fixture remains for native tests. The old producer test named below was split into `TestMixedV4ExactCarrierAndReplay` and `TestHistoricalMixedV5AdmissionAndProjection`; the command consumer rejection test is now `TestHistoricalMixedV5GraphOnlyConsumersReject`. These names do not revise the historical test record below.

## Historical scope

This repair retains public mixed acquisition rather than reverting it to CALLS-only traversal. V4 admits the existing mixed acquisition fields under a closed schema and retains deterministic replay validation. V5 declares `MIXED_RELATION_ACQUISITION_V2_V1` and carries exact admitted V2 bytes, including definitions, references, gaps, omissions, requests, and targets. The optional profile and carrier must appear together.

Mixed V5 admission checks carrier schema, digest, session and generation, replay, the complete deterministic native graph projection, and the complete source projection. Declaration-bearing sibling evidence is recovered from retained-request replay because V3 native serialization omits `document_symbol`. The existing V5 envelope ceiling remains unchanged.

The enrichment records executor assertions; it is not authentication. In particular, this unsigned format cannot detect stripping both optional mixed members into an independently valid classic V5 artifact. Classic constructors remain compatible.

Prepared-root custody checks and single consumption remain in place. Preparations for another URI delegate to the original supplier rather than reusing root evidence. Mixed grouping and source-snapshot production remain rejected; graph-only consumer entry points also reject declared mixed input. This checkpoint does not qualify those consumers.

## Parent verification, 2026-12-22

Offline Go environment: `env -u GORACE GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOWORK=off GOTELEMETRY=off`. These settings are not an OS sandbox. Tests use controlled providers; no live acquisition was performed.

The parent reran and passed these focused tests across `acquisitionops`, `internal/graphprovenance`, and `cmd/lsp-trace-mcp`:

- `TestManagedMixedV5RetainsOmissionsAndSiblingDeclarations`
- `TestMixedV4V5ExactCarrierAndProjection`
- `TestMixedV5EnvelopeLimitUnchanged`
- `TestPlainMixedV4AndClosedV5SnapshotAdmission`
- `TestPublicMixedV5DirectGraphOnlyConsumersReject`
- `TestPublicMixedPreparedRootDelegatesOtherDocument`
- `TestRealTraceToRealAcquisitionProducesAdmittedV5ForPositionAndSymbolRepeated`
- `TestFR23V3RealProcessCLIAndMCPByteParityGenerationOne`

The parent also passed uncached full package tests for `internal/acquisition`, `internal/acquisitionauthority`, `internal/acquisitionengine`, `internal/acquisitionorchestration`, `internal/graphprovenance`, `internal/programccompose`, and source-snapshot V2–V6. Source-snapshot V1 compiled but has no tests. Diff whitespace checks passed.

## Unresolved acceptance

Broader acceptance remains open. Parent baseline checks at `be237d7f4` and candidate checks both failed `TestFR20InvalidManifestNoLaunch` and `TestOperation33RealRegistryGatewayParity`. The gateway failure changes from early output-version rejection to PARTIAL output, so the baseline failure is not evidence that the candidate's new behavior is correct.

Three acquisitionops tests still expect grouped mixed output to succeed. The candidate passes their earlier plain-output assertions but retains the explicitly unqualified grouping rejection. Those tests were not weakened or rewritten to declare public failure successful.

The worker additionally reported a repository-diff-sensitive Program C test and `ASSERT_FOUNDATION_GONUM_NO_REPLACE`; this checkpoint does not independently resolve those broader contracts. There is no repository-wide green or Windows qualification claim.

The separately pushed Windows repair at `be237d7f4` passed hosted vet/build in run 50952959565, but retained inventory runtime tests still fail with `discovery replay: canonical absolute workspace required`. That retained-path portability issue is separate from this mixed-envelope checkpoint.
