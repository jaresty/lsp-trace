# Capability slice 04 — frozen implementation contract

Status at creation: **UNIMPLEMENTED / UNQUALIFIED**. Current writer status: **IMPLEMENTED; NAMED OFFLINE CONTROLS PASS UNDER THE PARENT-CORRECTED CONTRACT; PARENT ACCEPTANCE PENDING**. The original blocked records and failed empty-PATH-success assertions remain under `/private/tmp/lsp-capability-slice04.BMgCez/` and `resumed/`. The parent corrected that criterion to match accepted slice02; this is not an unchanged GREEN. Current evidence and candidate are under `/private/tmp/lsp-capability-slice04.BMgCez/successor.b3t4t2/`. Controlled main/run document/call fixtures now establish shared-ID equality; no real-data cross-channel or server-analyzed-version claim is made. The frozen requirements remain governing inputs, not permission to redesign. Parent owns independent acceptance, the final qualification ledger, commits and pushes.

## Baseline and ownership

- Repository: `/private/tmp/lsp-minimal-inventory`.
- Branch: `experiment/minimal-inventory`.
- Clean baseline: `0b19673075d0517eee84c2f353d47de6e687ad76` (verified before this document).
- Skill cleanup already committed; do not change those files.
- One source writer, no delegated agents, no engineering commits/pushes, no ledger edits.
- No functional authorized managed MCP session; do not start one.
- Parent partially adopted planner `4d0e6091-5fed-44b` under receipt `20261230031222-1309`, after checking `census/capture_reading.go` and `capture_source.go`. This is supplied provenance, not a claim of independent inspection here.

## Parent acceptance-environment correction

On the second resume the parent corrected the new empty-PATH success requirement: it contradicted accepted `docs/qualification/capability-slice-02-plan.md:49`, which states unavailable Git is an explicit failure, permits deleted worktree source when recorded Git objects remain available, and forbids working-tree/network/provider/recapture fallback. Source-bearing symbol identity, extent, reading and resume success tests require existing local Git available through the normal offline environment, with providers absent. They must include deleted workspace files. Separate empty-PATH negative tests retain observations/availability with explicit source-unavailable qualification and reject source reading with the Git-unavailable cause; evidence-only reading and help remain Git-independent. No capturegit changes, hardcoded Git path, subprocess workaround, new configuration or bypass is authorized.

This is a requirement revision, not an unchanged GREEN. Preserve the original failed artifacts under `/private/tmp/lsp-capability-slice04.BMgCez/resumed/`. Missing Git must not substitute for digest/length or missing-blob causes; those controls run with Git available. Success must reach cross-channel main/run equality, readable opaque/flat/nested extents, exact reconstruction and fresh-process provenance-preserving continuation. Remaining named hostile-wire, invalid-UTF8, stale/cross-capture/changed-selection and CLI error controls remain required.

## Required outcome

User-visible observed occurrence → qualified capture-scoped subject → resumable exact source excerpt. An occurrence-only listing is not an acceptable substitute. Shared subjects express source correspondence, **not semantic identity or cross-capture identity**.

## 1. Capture symbol service

Add `census/capture_symbols.go` (adjacent decoder/model files only if necessary), exporting `ListCaptureSymbols(ctx, manifest, Dependencies, request)` and `InspectCaptureSymbol(ctx, manifest, Dependencies, occurrenceToken)`, with private view-based helpers for composition. Every public operation begins with `InspectCapture`.

Global evidence/replay failures fail the operation. Individual decoding/source limitations remain visible without rewriting capture outcomes. Consume nested and flat documentSymbol observations and callHierarchyItem occurrences from prepare/incoming/outgoing result shapes as applicable. No supported method is mandatory. Preserve method/attempt availability: unsupported, error, unqueried, null, empty, nonempty, even when filters return zero rows. Do not silently drop foreign or malformed observations. No grouping or inventory prerequisite.

## 2. CLI

In `cmd/lsp-trace/census_capture.go::runCapture`:

- `census symbols DIRECTORY [--path PATH] [--name EXACT_NAME]`
- `census symbol DIRECTORY --occurrence TOKEN`

Name matching is exact and case sensitive. Path filtering uses a canonical selected relative path and rejects paths outside selected scope. Without a path filter, retain foreign/unselected observations with unresolved qualifications. Analyze correspondence over admitted observations before filtering.

In `census_capture_reading.go::parseCaptureReadingArgs`:

- `census reading DIRECTORY --symbol TOKEN [--size N]`

Maintain strict arity, duplicate/mixed-selector rejection, output/close failure handling, and existing close-before-output behavior. No fallback flags, acquisition, or raw-store CLI bypass.

## 3. Occurrence and subject identity

An occurrence token has strict canonical versioned encoding binding the full capture Evidence reference (ID, digest, byte length), attempt ID/method, and typed result-tree index path. Identical rows still receive distinct tokens. Revalidate every use; a token confers no authority.

A shared subject ID is a versioned canonical hash of: capture Evidence reference; retained repository identity; full selected Git Source identity; exact name; numeric LSP kind; replay-established encoding; exact selectionRange. Exclude method, index, and outer extent so matching document/call occurrences share a subject while preserving individual provenance and extents.

Issue a subject only for exactly one selected source and valid selection. Duplicate names at different selections do not merge. Retain all candidates and make ambiguous correspondence explicit. Flat SymbolInformation lacks selection evidence: allow occurrence/location excerpts only, never invent an identifier range or selection-based subject. Differing outer extents on the same subject are explicit conflicts, not first-match canonical extents. A valid explicitly chosen occurrence remains readable despite sibling extent conflicts, with the conflict qualification retained.

## 4. Raw-wire consumer and custody

Use a small raw-wire decoder, not `internal/lsp.DocumentSymbol.UnmarshalJSON` (drops flat URI), acquisition `decodeSymbolRows` (drops foreign URIs/rejects opaque fields), or `structure.BindMembers` (grouping/first match).

Preserve attempt/query/preparation/item/result-tree locators, variant, URI, reported ranges, encoding/basis, source-resolution status/candidates/limitations. Supporting raw observations remain accessible through exact evidence locators; do not duplicate complete raw method responses in each row/page. Unknown extensions are opaque.

Detect duplicate required keys and mixed/hybrid/incompatible variants. Retain diagnostics/evidence but deny readable extent to ambiguous shapes. Consumer limitations on individual observations must not globally reject unrelated observations.

Hierarchical URI comes from the original attempt document. Flat/call explicit URI must resolve exactly to a selected source. Never read foreign paths or widen scope. Validate both extent and selection against verified bytes with `sourceposition.Offsets`, plus selection containment. Unsupported/unknown negotiated encodings, invalid UTF-8/code-unit boundaries, inversions, and out-of-document positions deny readable extent. Missing/corrupt source is unavailable, not absent symbol or empty text.

Preserve capture outcome and `ANALYZED_VERSION_UNVERIFIED`: Git bytes do not prove which version the server analyzed. Preserve authority=0, accepted=false, completeness=UNKNOWN, absence=PROHIBITED, and the existing `CaptureQualification` literal validated by `InspectCapture`.

## 5. Shared reader composition and compatibility

Extend `CaptureReadingSelection` in `census/capture_reading.go` with an omitted optional symbol field. Symbol/source/evidence modes are mutually exclusive and checked by `validCaptureReadingSelection`.

`ReadCaptureReading` uses a fresh shared inspected view, resolves the selected occurrence, calls `readCaptureSourceView` for text, and uses existing `inventoryreading.SplitRecords`. Existing `capturegit.Resolve` validates commit/path/blob plus digest **and length** and supports deleted workspace files; no working-tree fallback.

Use replay-established Encoding/EncodingBasis with no caller encoding override in symbol mode. Compact page metadata includes occurrence, optional subject, supporting locators, source identity, extent basis, ambiguity/conflicts/limitations; no unbounded raw payload duplication.

Revision binds all symbol provenance, selection, and text identities, but excludes page size. Replay/Next preserve the symbol selection and never downgrade to bare source. Preserve existing source/evidence JSON, revisions, and v1 cursor bytes via omitted fields. Use symbol-only presentation/cursor versions and validate mode/version combinations. If optional fields alter old JSON, isolate symbol serialization rather than invalidate old readings.

Respect cancellation; errors must not produce partially successful pages. Retain close-before-output.

## 6. Acceptance matrix — executed controlled-fixture results

Only isolated offline, committed fixture repositories were used; the engineering checkout was not a capture fixture. Existing `sourceFixture` and `readingFixture` still finish before queries. New `captureSymbolFixture` follows their isolated repository setup but executes controlled in-memory responses before Finish. The existing CLI peer fixture now optionally returns a test-only documentSymbol response. Neither fixture is real-server evidence.

| Case | Required observation | Executed guard / result |
|---|---|---|
| Document-only, prepare-only, no symbols | No mandatory supported method; explicit availability including unattempted methods | `TestCaptureSymbolsAvailability` PASS |
| Filter returns zero rows | Availability remains visible | `TestCaptureSymbolsSharedSubjects`, `TestCaptureSymbolsCLIProcess` PASS |
| Nested/flat/foreign URI | Retain observations and exact qualifications; no scope widening | `TestCaptureSymbolsDecoder` PASS |
| Duplicate names and identical rows | Distinct occurrences, no name-only merging | `TestCaptureSymbolsCorrespondence` PASS |
| Unambiguous main/run document/call observations | Equal shared subject IDs under controlled evidence | `TestCaptureSymbolsSharedSubjects` PASS, with workspace source deleted |
| Ambiguous correspondence and conflicting extents | Explicit qualification; selected valid extent remains readable | `TestCaptureSymbolsCorrespondence` PASS |
| Duplicate required keys, hybrid/mixed shapes | Retain evidence, deny ambiguous readable extent | `TestCaptureSymbolsDecoder`, `TestCaptureSymbolsCallWrappers` PASS |
| Opaque extension | Accepted without changing interpretation | Decoder and both call-direction opaque controls PASS |
| Invalid encoding and selection containment | No readable extent | `TestCaptureSymbolsEncoding`, decoder coordinate controls PASS |
| Invalid UTF-8 source | Explicit invalid-UTF8 error and no text | `TestCaptureSymbolsInvalidUTF8` PASS; selected-source consumer unit control, not a provider-observed symbol |
| Missing Git blob, digest and length mismatch | Source unavailable, specific failure, no text; blob restoration succeeds | `TestCaptureSymbolFreshIdentity` PASS with Git available; mismatch checks exercise private view qualification after a controlled identity mutation |
| Missing Git | Retained observations/availability, explicit unavailable cause, no source page | `TestCaptureSymbolsMissingGit`, CLI missing-Git checks PASS with empty PATH |
| Stale occurrence, cross-capture token and changed selection | Reject stale binding/revision and mixed selection | `TestCaptureSymbolFreshIdentity`, `TestCaptureSymbolsCrossCaptureAndSelection` PASS |
| Restart/resume | Exact reconstructed text and preserved symbol qualification | `TestCaptureSymbolReadingResume`, `TestCaptureSymbolsCLIProcess` PASS; CLI re-execs a fresh test process for Replay/Next |
| Legacy source/evidence cursors | Literal golden v1 bytes unchanged; no symbol fields in old JSON | `TestCaptureReadingLegacySymbolCompatibility` and existing source/evidence regressions PASS |
| Strict CLI selectors, close/output errors | Fail closed, close before success output | Symbol parser/route tests and `TestCaptureSymbolCloseBeforeOutput` PASS; injected close faults exercise the shared output boundary, not a real OS close failure |
| Cancellation/global evidence corruption | No partial successful page | Cross-capture/cancellation tests, fresh-identity corruption control and existing capture/reading regressions PASS |

Evidence directory: `/private/tmp/lsp-capability-slice04.BMgCez/successor.b3t4t2/`. `affected-final.log` passes `./census ./cmd/lsp-trace`; `capture-regressions.log` passes targeted provider replay/capability/outcome checks; `reader-regressions.log` passes capturegit and inventoryreading (sourceposition has no standalone test files). `final-witnesses.log` retains exact negative causes and named restored passes. Four temporary production counterexamples—shape denial, subject hashing, symbol metadata and close-error propagation—each failed their guard and were restored. No exhaustive fault, allocation or performance campaign was performed.

Build isolated committed fixtures before reading. Per the parent correction above, exercise source-success readers with normal local Git available and removed workspace files; use `PATH=''` separately for explicit Git-unavailable negative controls and Git-independent evidence/help checks. Keep controlled-fixture evidence distinct from real-data qualification.

## Authorized write boundary

### Parent scope amendment on resumed assignment

The parent explicitly authorized `cmd/lsp-trace/main.go` to add `args[1] == "symbols" || args[1] == "symbol"` to the existing census dispatch condition, routing to `runCapture`. Direct root-help additions for these commands and focused CLI routing tests are also authorized. No broader dispatch refactor. This resolves the earlier preimplementation scope blocker; the original blocked handoff remains historical. The existing untracked plan is authorized writer output, not unrelated dirty state. All other requirements and boundaries remain unchanged.

- `census/capture_symbols*.go`, new adjacent decoder/tests as needed.
- `census/capture_reading.go` and test additions.
- `cmd/lsp-trace/census_capture.go`, `census_capture_reading.go`, direct tests/help.
- Focused symbol usage in `docs/retained-owners.md`.
- This frozen slice04 plan only under qualification documentation.

Do not change inventory/refactoring/workcoordination/acquisition-provider semantics, skill cleanup files, protected workspace, or qualification ledger. No generalized symbol/graph framework. Exported census services are intended for later slices 06/12. Counters/runtime/allocation campaigns are excluded.

If incoming/outgoing evidence cannot preserve correspondence, stop and report the exact shape/locator rather than inventing edges or relaxing assertions. Report contract ambiguity before expanding scope.

## Required execution and delivery

Child-local prospective nn/Bar routing precedes substantive phases; current-source investigation, Craft implementation, and documentation audit remain separate. Full build output and completed public artifact-level derivations precede mutations. No private reasoning belongs in process records.

Retain focused RED/GREEN assertions first, then affected `./census ./cmd/lsp-trace` and relevant capture regressions, gofmt and diff checks. Avoid exhaustive repository tests. Use:

```
env -u GORACE -u GOOS -u GOARCH -u MINIMAL_LIVE_GOPLS GOENV=off GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOWORK=off GOTELEMETRY=off GOPACKAGESDRIVER=off GOFLAGS=-mod=readonly
```

Tests use `-count=1 -timeout=5m`. No downloads, installs, new worktrees, network, live LSP/MCP/managed or hosted runs, Git configuration/fetch, retained evidence/job mutation. Private disposable fixture Git commits are permitted only as existing tests require; engineering/protected history remains unchanged.

Deliver a unique `/private/tmp/lsp-capability-slice04.XXXXXX/` containing `HANDOFF.md`, `PROCESS.md`, exact command/log references, changed files, counterexample controls, scope limits, proposed (not applied) ledger text, and a candidate binary if successfully built. Stop after bounded implementation/tests; parent independently verifies and commits.
