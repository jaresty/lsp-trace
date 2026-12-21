# Inventory skill/product reconciliation — first checkpoint, corrected route map

Baseline: `7f8ea06cc3be25330060b55dbab02f4fb995b50f` plus existing uncommitted
batch2 cleanup. This documentation checkpoint changes no product mechanics, tests,
historical stores or cleanup evidence. It is not consumer-complete acceptance or
a delivered inventory. **Hold batch3 removal of surviving capabilities until their
replacement is consumer-complete and parent-checked.** See the separately maintained
[cleanup checkpoint](qualification/inventory-cleanup-checkpoint.md); its historical
claims are not rewritten here.

## Two active routes, not one capability set

- **New common snapshot route:** `lsp-trace inventory source-start/read/submit/cancel`.
  Source-start invokes the configured provider. Retained-only startup, selective
  source-packet delivery and bounded aggregate grouping are gaps **in this route**.
- **Supported limited legacy retained route:** `census durable start-retained`,
  task/work, selective V4 record-packet, aggregate-view, exact-candidate review,
  record-answer/answer and result survive batch2. They retain their own contracts.
  This is temporary support pending replacement, not common snapshot functionality
  or automatic historical-artifact conversion. Ordinary acquisition-owner creation,
  acquire/seal/range operations remain unavailable. The old standalone published
  inventory reader and attachment surface are retired, not the retained semantic route.

For suitable pinned input, explicitly offer the legacy route instead of declaring
all retained-only CLI startup unavailable. Do not silently switch an existing run,
reacquire, migrate, or open protected stores. Source and semantic authority ceilings
remain unchanged.

## Evidence scope

Current source inspected: `cmd/lsp-trace/inventory.go`, `inventory_source.go`,
`census_start_retained.go` (direct retained V4 initialization),
`census_durable_inventory.go` (surviving dispatch), `census_retired_owner.go`,
`inventory/{api,read,packet,grouping}.go`, and legacy `task_contract.go`/task decoration.
`docs/census-semantic-cli.md` supplies the exact retained startup/reading/submit
contracts; actual advertised tasks remain authoritative over stale older paragraphs.

The parent reports independent reviewer `8afd9190` functionally exercised a
synthetic ordinary-binary retained start → task/work → selective record-packet →
bounded aggregate-view and exact-candidate rejection twice/revision approval.
This is **parent-reported independent controlled evidence**, not a test run or
transcript adjudication by this documentation writer, not real-provider qualification,
and not coverage of every legacy variant. Source inspection here establishes route
mapping, not a fresh runtime pass. Existing test names below were located in current
source; none was run here. Proposed names are scenarios, not implemented tests.

## Capability and acceptance matrix

| Capability | New common snapshot support / gap | Legacy survival / removed boundary | Acceptance evidence still needed |
|---|---|---|---|
| Source startup | source-start connects provider and SourceBatch. | Removed ordinary acquisition-owner startup/acquire/seal/range routes are not restored. | Separately authorized source qualification; no live run here. |
| Retained-only startup | Batch/RetainedInput API/fixture support; no retained-only **inventory** CLI start. | **Active** `census durable start-retained` validates one exact pinned mixed seal and creates fresh V4 semantic work without provider execution. | **Proposed `RetainedOnlyConsumerLifecycle`** for common replacement: source unavailable/provider forbidden → unchanged supplied input → snapshot → independent review → reopen. Preserve working legacy route until replacement. |
| Discovery/accounting | Revision-bound index/coverage pages; API default one index entry, CLI default Grouping. Existing `TestReadIndexPaginationReopen`, `TestReadCoverageSummaryAndExplicitPages`. | **Active** task/work and exact Binding navigation, under existing task contracts. | Distinguish page exhaustion, pending descriptions, grouping, unavailable records and coverage. |
| Exact selected packet | Task-bound parts; source MIXED_FOLDER assembles all members and rejects nonempty Members/Sections. Retained fixture supports selection. Existing `TestPacketNativeAssignment`, `TestRetainedPacketAdapter`, `TestReviewerSelectedEvidenceWitness`. | **Active** selective V4 record-packet materialization for eligible Describe/DescriptionReview, with exact bytes/manifest and native limits. No raw fallback; V3 is not eligible for this delivery. | **Proposed `SourcePacketSelectiveConsumer`** for common source path: many members, select one, exclude unrelated bodies, preserve exact selected bytes/qualifiers/full membership and empty/unavailable states; stale continuation rejects. Do not generalize fixture support to production. |
| Complete bounded grouping | Grouping returns current/unassigned/descriptions/proposal/feedback/history together; no aggregate pagination. | **Active** aggregate-view on pending GroupDecision/Reviewer with bounded encoded pages and pinned complete representation. It cannot read common snapshots. | **Proposed `GroupingCompleteBoundedContinuation`** for common replacement: several pages cover exact current proposal/descriptions/qualifications/history, complete reconstruction, correction rejects stale continuation. Index paging is not this witness. |
| Independent review/correction | Candidate-bound common Decision; explicit rejection, prior approval retained, stale group history. Existing `TestRetainedExactRevisionCorrection`, `TestRejectionReadIsolationAndCancellation`, `TestGroupingCurrentMembershipCorrection`, `TestGroupingExactRevisionAndRejection`. | **Active** optional exact-candidate DescriptionReview with its own closed decision; final Reviewer requires complete replacement NativeDecisionV3 view. Parent reports controlled rejection/revision/approval exercised. | Separate actual semantic reviewer execution and parent exact-byte/coverage checks; immediate reviewed-content delivery. Tests do not accept meaning. |
| Retry/continuation | Exact accepted retry idempotent; conflicts stale; reopen does not replay acquisition. Existing `TestLifecycle`, `TestConcurrentDuplicateAndRejectedCorrection`, `TestCancelAndInterruptedAcquisition`. | **Active** task observation and explicit continuation; legacy single-submit/CAS/UNCERTAIN_SPENT rules remain. Never import common Duplicate retry semantics. | Ambiguous output → observe; no automatic replay. Common explicit exact retry and legacy no-predecessor-replay are different contracts. |
| Consumer results | Grouping/evidence expose content but can be large. | **Active** advertised result and, only where advertised, corrected-catalog read. **Retired** standalone published reader/attachments; InventoryPath does not restore them. | **Proposed `ResultsOverviewItemSource`**: bounded overview → item → exact retained source, limits/unknowns visible, no acquisition or silent dump. Report any remaining terminal consumption gap by profile. |
| Human-readable / no-write | Human-readable common consumer presentation and strict no-write contract remain unresolved decisions; common read uses sidecar and may persist interruption. | Bounded readable record-view/aggregate-view survive; reads may persist accounting and record-packet writes private files. Retained-only ≠ no-write. | **Proposed `ReadMutationDecision`**: explicitly decide mutation contract; if strict no-write is adopted, witness no snapshot/guard/accounting writes. Do not assert user acceptance of an unmade decision. |
| MCP / conversion | Common workflow not MCP-integrated; no automatic migration. | Legacy support is limited compatibility, not conversion authority or all-variant qualification. | Separate integration decisions; preserve protected stores and historical bytes. |

## Current recipes (not executed here)

Common:

```text
lsp-trace inventory source-start SNAPSHOT SOURCE_JSON
lsp-trace inventory read SNAPSHOT RUN selection.json
lsp-trace inventory submit SNAPSHOT RUN TASK REV ACTOR answer.json
lsp-trace inventory cancel SNAPSHOT RUN
```

Common Description/Grouping fields are base64 exact JSON bytes; common Review is
a candidate-bound decision. Submit without filename consumes stdin; `-` is special
only for read. Source-start requires separate acquisition authorization. See
[common workflow](../.pi/skills/lsp-trace-feature-inventory/references/native-pi-workflow.md).

Legacy retained, only with appropriate authorized input/store:

```text
lsp-trace census durable start-retained --store NEW_PRIVATE_STORE --timeout 30s
lsp-trace census durable task RUN --store EXACT_STORE
lsp-trace census durable work RUN --store EXACT_STORE
```

Startup consumes the strict pinned-input JSON on stdin. After startup, prefer actual
advertised record_packet/aggregate_view/record_answer/answer/result argv. The
[active retained workflow](../.pi/skills/lsp-trace-feature-inventory/references/retained-workflow.md)
contains exact request examples, complete-reading obligations and distinct legacy
review/retry rules. A common gap can justify offering that route, not silent switching.

## Acceptance discipline

Preserve exact bytes, independent semantic review, correction lineage, unassigned
items and uncertainty. Structural nominations never accept identity. Stop an action
when its selected route cannot supply complete claim-critical input; report the
specific gap and available alternative without pretending it is a common replacement.
Legacy lifecycle obligations remain binding while running legacy; they do not
become new-product authority. No tests, provider runs, implementation changes,
staging, commits or pushes were performed in this documentation pass. Parent checks
and consumer-complete replacement evidence remain necessary before further removal.
