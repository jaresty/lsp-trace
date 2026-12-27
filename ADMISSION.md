# Admission ledger — offline common workflow expansion

Candidate parent: `0583518016269fd874f16fa269d3e35fddbe1c63`.
Read-only extraction baseline: `ed95a1381d017ef005874b6f23fd9628cae45fcb`.
All writes remain in this experiment, uncommitted. Original source was obtained
with exact baseline Git paths, not checkout restoration, source links, module
replacement or a hidden runtime fallback. No excluded historical corpus was copied.
The explicitly requested baseline command docs informed the CLI contract only.

## Footprint and correspondence

`ADMISSION.tsv` records 139 Go files: **126 production/checker and 13 tests**,
compared with 108 (97/11) at the parent; 44 local dependency packages versus 34.
The historical explicit-file expansion guard also scanned seven ignored Go
extraction/evidence files: 145 paths. The consolidated default gate instead rejects
untracked Go, including those ignored files; move generated files outside the
checkout before final qualification. Counts are enumeration, not proof of global minimality.

The declaration ledger now records **1096 exact formatted baseline declarations**
and eight explicit deltas/additions: five modified functions, two snapshot test
hooks, and the metadata-only `reviewedReferenceLocator` helper. Formatting
comparison ignores imports and declaration-leading documentation, not declaration
bodies (SHA256 of gofmt-formatted `package p` plus the exact declaration).
Whole-file and newly authored boundaries are separately hashed in the ledger.
`Owner.ReadContext` is deliberately changed from baseline to populate Reviewed
source attribution; submission, relationship, selected-source, semantic validators
and grouping state-machine declarations retain baseline semantics. `grouping.go` owns
current/stale/history behavior; no `grouping_current.go` exists in this baseline.

## Admitted responsibilities

| Admission | Required role |
|---|---|
| Existing acquisition/provider, LSP, transport, source/reference store, config/directory/writer adapters | Real census acquisition, metadata/reference retention, checked cleanup-before-ready, offline admission. |
| `inventory` expanded declarations | Read/Packet/source selection, Submit, review/rejection/correction, grouping proposal/review/current/history, reviewed/group index, discovery and relationship projections. |
| `inventory_workflow.go`, `main.go`, typed `inventory_read.go` | Closed reference-origin CLI parser/lifetime, exact baseline assignment/respond/submit/browse/cancel/export contracts plus the earlier inline read convenience. No whole old dispatcher. |
| `inventory_assignment.go`, `inventory_browse.go`, `inventory_relationships.go`, `census_display.go` | Baseline parsing/presentation/help; no new storage/provider authority. |
| `inspect_relationships.go` | Exact-name offline caller/callee questions, ambiguity/refinement, separately paged graph/observations. Native-input advertising removed; main supplies the operation context. |
| `describerequest`, `targetpacket`, `inventoryreading` additions | Existing unbounded formatter/semantic validators and lossless selected-section assembly, not an LLM execution service. |
| `sourceprojection/core.go`, `sourceposition/offset.go` | Exact existing selected UTF/range projection and validation. Caller: `inventory.referenceRange → sourceprojection.Project`. No live-session or historical derivation adapter admitted; no validator substitution. |
| `provider/grouping.go`, `structuralgrouping`, `directionalraw` | Existing explicit Structure reading and qualified structural nomination from globally replayed provider evidence. |
| `programc`, `graphkernel` | Existing pure structural math and full Gonum graph interface. No native admission/worker dispatcher. Common calls pass zero MaxNodes/MaxOccurrences (unbounded); dormant constants/DTOs are not new quotas. |
| `graphprovenance`, `programcadmission`, `manageddiagnostic`, `workspaceacquisition` declarations | Compiler-required DTOs/constants used by the structural kernel. No private host flow, process wrapper, retained producer or native store restored. |
| `tests/e2e/workflow_cli.py`, `tests/e2e/workflow_actor.py`, classifier test | External CLI acceptance with real acquisition and separate evidence-reading controlled actors; pure unavailable/empty/partial classification controls. |

External dependencies are the original TOML and x/text pins plus baseline
`gonum.org/v1/gonum v0.17.1-0.20260426204603-69ca49f456a7`, already present in local
module cache. Only its two exact baseline sum lines were added. All builds used
GOPROXY/GOSUMDB off, local toolchain, GOWORK off and readonly module mode; no download.

## Explicit behavior deltas and preservation

1. The prior metadata/export-only `ReadContext` guard is removed by restoring the
   baseline read implementation. CLI adds the selected common workflow, not legacy
   source/retained startup, MCP or native Trace.
2. Existing reference-only `reopen` and `Owner.validateSnapshotBatch` remain exact
   experiment adaptations; unsupported origins fail, not migrate. `packetView`
   explicitly refuses non-reference execution instead of importing retained/mixed
   packet producers. Retained DTOs/history compatibility constants remain only
   where required by persisted shapes; no old producer is exposed.
3. Checked `Owner.save` and its two nil-production hooks remain unchanged from the
   parent. Canonical snapshot serialization, digest domains, task/revision/cursor
   binding, source/reference formats and prompt fingerprints are unchanged.
4. Shared configuration/store separation, NFC/lowercase reserved admission-name
   comparison, exact marker lookups, checked object staging, owned direct-child
   cleanup and cleanup-before-ready are unchanged.
5. The new dispatcher shares one checked root/guard lifetime for all commands.
   It parses answer input before opening state, preserves raw description/reason
   bytes, and never infers actor identity or approves automatically. Root close
   and guard-release errors affect success even after a possible state commit.
6. Independent execution is a host obligation. Actor inequality is enforced, but
   strings alone are not proof. Acceptance uses distinct deterministic processes
   that reread actual CLI evidence and explicitly mark every authored claim as a
   controlled example, not genuine repository semantic acceptance.

## Bounded Reviewed-source attribution repair

On base `8c7b3d729cf5a7473f245baf99f1e565e5f8ca4b`,
`Owner.ReadContext` now fills reference-origin `Reviewed.Source` after existing
candidate/revision validation. The pure `reviewedReferenceLocator` resolves the
exact evidence task, root ID, member URI and source identity, refusing missing,
duplicate or inconsistent bindings with `ErrInvalid`. It preserves distinct
ranges, acquisition context and whole-file source digest; it does not invent
privacy, read bodies/global objects, replay a provider or alter snapshots/IDs.
`reviewed.go` adds mapping documentation only; exported declarations are unchanged.

`reviewed_reference_test.go` adds three named controlled metadata/replay tests,
selected by the unchanged central runner model. They cover three UTF encodings,
same-name exact IDs, malformed bindings, selectors, pending correction, immutable
state and object-access traps. The external CLI workflow now compares the locator
to exact exported metadata and verifies fresh Reviewed reopen with source/global
objects removed, plus approved-content preservation during correction. Focused
Go tests and one installed tiny-gopls external CLI workflow passed locally; this
is not a full suite or hosted matrix claim. No Trace/MCP or language-policy change.

Separately, the parent changed `internal/server/pipe_rollback_test.go` to use
repeated `Close` plus `errors.Is(os.ErrClosed)` instead of `Stat` for closed-state
assertion portability. Its whole-file ledger row preserves the baseline digest
and records the new hash as an intentional adaptation. This is a parent-owned
test-only change, not part of the Reviewed-source implementation or a production
cleanup modification.

## Qualification and known limits

Historical expansion records `evidence/expansion-final-check.txt` and
`evidence/expansion-race.txt` describe the prior checkpoint and named race tests;
they do not qualify the subsequently consolidated harness. Historical native
qualification evidence in a separate worktree is not this candidate's result.
`evidence/declaration-correspondence.tsv` records exact declarations.
The shared binary path is `evidence/('lsp-trace' + GOEXE)`, queried through the
standard toolchain before PATH removal, with absolute `MINIMAL_CLI_BINARY` injection
for offline harnesses. Target/host toolchain disagreement refuses native evidence;
failed builds cannot reuse stale output. No OS-specific filename branch is used.
`tests/e2e/workflow_binary.py` and its focused tests own this resolution contract.
`scripts/check_native_contracts.py` is now the single qualification owner;
`check_checkpoint.py` is only a compatibility entrypoint. Named selection, custody,
build and required live gates are not duplicated. The real subprocess e2e harness
and each actor retain raw child outputs under unique `evidence/native/run-*`
directories. Local and CI use the same commands in `NATIVE-QUALIFICATION.md`.
Explicit local offline-only results are not full qualification; CI requires live
execution and default tracked discovery. The final staged combined gate remains
parent-owned and pending this consolidation's integration.

Live acceptance verifies exact selected bytes/digests and missing/corrupt source
failure with provider/source unavailable; named callers/callees, true same-name
ambiguity/refinement, multi-page independent relationship sections, absent symbols,
successful-empty versus incoming unqueried/frontier; exact assignments, rejection,
correction, stale/self-review refusal; grouping rejection/correction/approval and
history-preserving regroup after description changes. Every relevant transition
reopens through a new CLI process. No snapshot is fabricated or directly edited.
Unavailable provider-state controls are pure classifier tests, not live provider
UNSUPPORTED observations. This is one-host evidence, not a general semantic or
cross-platform qualification.

Known compile support includes structural math's generic boundary/DTO types and
non-exposed compatibility constants. No claim of globally smallest closure is made.
Native Windows hosted qualification remains pending. The separately reported tiny
clangd/C success is partial, not any-LSP support: existing profile language IDs do
not propagate through `censusSourceConfig` to `inventorySourceConfig`; no guessed
language stamping or unrelated repair was performed here.
