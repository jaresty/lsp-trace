# Slice05 — frozen retained relationship contract

Status: UNIMPLEMENTED / UNQUALIFIED at freeze. Writer delivery: IMPLEMENTED, bounded offline gates PASS, parent acceptance pending. Parent owns acceptance, ledger, staging, commit and push.

Baseline: `/private/tmp/lsp-minimal-inventory`, `experiment/minimal-inventory`, `00b3983ad6a8a9069b99572a1ed7b7351d3d8a98`, clean before edits. One writer, no agents, no managed session. Original assignment and parent-corrected planner handoff govern. The initial sibling-result lookup failed because this child cannot retrieve its sibling; canonical parent-session agent evidence subsequently supplied and read. No implementation occurred during that administrative block.

## Required outcome

ListCaptureRelationships and InspectCaptureRelationship freshly InspectCapture. Four independent methods: definition, references, incoming, outgoing. No symbol prerequisite, including no-plan/definition-only/reference-only captures. Invalid filters reject; zero rows preserve availability. Capability support, original attempt outcome/reason/error/context stop, raw null/empty/nonempty/malformed and source readability are separate. Missing attempts are never successful emptiness. Global replay corruption fails; consumer-invalid observations remain qualified.

Rows preserve query URI/position, includeDeclaration, Location versus Location[] versus LocationLink[], originSelectionRange, targetRange and targetSelectionRange. Incoming is returned caller -> exact prepared callee with sites in caller URI. Outgoing is exact prepared caller -> returned callee with sites in queried caller URI. Resolve queried call item by Preparation+Item/replayed params, not Attempt.Path. Preserve duplicate rows/sites and selfcalls. No reverse inference, dedup, transitive edges, containment-derived caller, name merge or manufactured symbol.

Canonical versioned occurrence and component tokens bind full Evidence reference including byte length, attempt/method, typed result path, component role and ordinal. Every inspection/read/replay revalidates. Reuse exact slice04 call occurrence locators and subjects unchanged. Definition/reference locations need no subject. Unknown extensions remain opaque. Interpreted malformed/duplicate/hybrid keys deny readable authority. Reuse acquisition DecodeOperationPayload for locations; no parser/provider/replay changes.

Explicit URI must resolve to exactly one selected source; otherwise retain observation without fallback. Use readCaptureSourceView to verify Git identities/digest/length and encoding/bounds/containment. Local Git is required. Deleted workspace source works when retained objects remain. Query points authorize no inferred enclosing excerpt.

## Reader and CLI

Add omitted optional relationship selection and metadata to capture_reading.go, exclusive with source/evidence/symbol, new relationship presentation/cursor versions. Existing source/evidence/symbol bytes remain unchanged. SplitRecords is reused; revisions bind metadata and text, not page size. Replay/Next preserve exact provenance and revalidate freshly. Cancellation returns no successful partial page. CLI retains close-before-output.

Commands:
- census relationships DIRECTORY [--method definition|references|incoming|outgoing] [--attempt ID]
- census relationship DIRECTORY --occurrence TOKEN
- census reading DIRECTORY --relationship-source TOKEN [--size N]

## Write boundary

New census/capture_relationships*.go; census/capture_reading.go and tests; minimal symbol helper/test reuse without semantic changes; cmd/lsp-trace/census_capture.go, census_capture_reading.go and associated tests; narrow main.go routing/help; focused docs/retained-owners.md usage; this plan. No ledger/skills/inventory/refactoring/workcoordination/acquisition/provider/parser/capturegit changes. No source copies, hardcoded Git, configuration bypass, network, acquisition, worktrees or history mutation.

## Qualification

Controlled committed fixtures only, extending existing symbol fixture plans to request definitions/references. Named controls first: independent facets/no documents/no plan/filter-zero; capability/error/cutoff/null-array/malformed; location variants/range roles/includeDeclaration/duplicates/foreign/no subjects; asymmetric cross-file prepared endpoints/sites/selfcalls; exact slice04 subjects/conflicts; canonical/stale/crosscapture/length tokens; actual endpoint and site reading, deleted workspace, missing Git/blob/digest/length, encoding/containment; fresh-process continuation and legacy cursor bytes; strict CLI/output/close/cancel/corruption.

Distinguish private view fault injection from public-path evidence. Preserve failures, including compile failures, without relabeling them behavioral RED. No broad campaign or real-provider claim.

All Go checks use `env -u GORACE -u GOOS -u GOARCH -u MINIMAL_LIVE_GOPLS GOENV=off GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOWORK=off GOTELEMETRY=off GOPACKAGESDRIVER=off GOFLAGS=-mod=readonly`, `-count=1 -timeout=5m`; named checks before ./census ./cmd/lsp-trace and relevant parser/provider/reader regressions. No installs/downloads/live/hosted/MCP/manual jobs.

Deliver candidate binary and unique /private/tmp/lsp-capability-slice05.XXXXXX/{HANDOFF.md,PROCESS.md}, exact logs, RED/GREEN qualifications, limitations and change list. Preserve authority=0, accepted=false, completeness=UNKNOWN, absence=PROHIBITED and ANALYZED_VERSION_UNVERIFIED. Parent acceptance remains pending.

## Executed writer qualification

Evidence and candidate: `/private/tmp/lsp-capability-slice05.MQ7Gvx/`.

- `final-focused.log`: relationship location/direction/availability/token/hostile-wire/source-boundary/selfcall/conflict/private-coordinate controls; CLI fresh-process reading, output/cancellation; existing legacy cursor and shared close-boundary guards PASS.
- `affected-final.log`: full census (72.697s) and CLI (26.571s) PASS.
- `owner-regressions.log`: provider (63.937s), capturegit and inventoryreading PASS. adr0011methodsyntax and sourceposition have no standalone test files; relationship tests and provider result-source tests exercise the relevant decoder/reader paths.
- `vet.log` and `build.log`: PASS. Candidate `lsp-trace` built offline.
- `selection-red.log`: genuine preimplementation shared-reader selection failure. `p1-red.log` through `p6-red.log`: six temporary production counterexamples, restored before final-focused and affected-final runs. They qualify representative predicates, not every assertion or exhaustive minimality.
- `relationships-first.log`: test compile failure from incorrect Reference field spelling; not behavioral RED. `relationships-second.log`: test assumptions corrected for retained no-plan skipped attempts and required digest prefix; not product regressions. Original logs preserved.

Private-view controls cover digest/length corruption, unknown encoding, cutoff metadata, and selected-source invalid UTF-8/code-unit boundaries. They do not claim public replay admission of fabricated carriers. Missing Git/blob, deleted workspace, exact directional source reading, replay and fresh-process continuation use public consumer paths with controlled committed fixtures. Close failure is an injected shared-boundary check, not an actual OS close fault.

No real-provider, live/MCP, hosted, cross-platform, total-memory/runtime bound or exhaustive mutation proof is claimed. No acquisition/parser/provider/capturegit semantics changed; no inventory/refactoring or recursive acquisition was delivered.
