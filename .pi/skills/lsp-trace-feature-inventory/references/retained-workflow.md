# Legacy retained semantic workflow — discontinued

All `lsp-trace census durable` operations are discontinued. This notice replaces
the former active legacy workflow; its historical command recipes are not current
run instructions. Do not execute argv previously advertised by legacy tasks.

## Explicitly lost operations

- Pinned-input `start-retained` startup.
- Existing-store task/work observation, preparation, artifact/result/local-result
  reading, and continuation.
- Packet/record reading and selective `record-packet --reading-dir` delivery;
  readable packet, record, consumer and aggregate views.
- Submit/answer/record-answer, proposal/grouping and review/review-decision,
  including exact-candidate description review and correction.
- `recovery-binding` and `recover-review` reviewer-publication recovery.
- Environment-selected legacy Describe fallback through `LSP_TRACE_CENSUS_STORE`.

The CLI rejects this command family at syntax before opening stores, consuming
stdin or reaching a provider. An existing store is not an exception. Existing
stores and historical evidence are not deleted or migrated. This retirement does
not authorize inspecting protected backing files, replaying claims, converting
schemas, reacquiring source, or switching a pending run to another lifecycle.

## Surviving common workflow

The [common workflow](common-workflow.md) retains `inventory source-start`,
`inventory retained-start`, read/submit/cancel, independent review/correction,
grouping and browse. Common retained-start accepts supplied canonical
mixed-collection bytes, not legacy pinned wrappers, receipts or semantic stores.
It does not migrate or resume an existing legacy run.

No equivalent replacement is claimed for the discontinued capabilities. Source
packet selectivity and bounded complete aggregate grouping remain separate common
workflow gaps. If a required action lacks a supported route, report the exact gap
and stop that action; do not silently substitute acquisition or raw store access.

STEP1 removes CLI implementations only. All internal packages remain pending a
separate dependency-closure decision. Their presence does not restore CLI support.
Ordinary explicit-workspace census acquisition, enumeration-preflight, diagnostic
controls and shared OS/publication primitives remain available.

Retained evidence stays untrusted and source-qualified. Integrity is not reading,
comprehension, independent semantic review, accepted feature identity or completeness.
