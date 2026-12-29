# Slice 03 — restartable selected evidence reading

Status: accepted for offline-qualified delivery; parent receipt `20261229233444-0154`. See the ledger for exact verification and remaining qualification limits.
Baseline: `2f181a40a393c11c6da932bf270c99522c1f4f85`, `/private/tmp/lsp-minimal-inventory`, branch `experiment/minimal-inventory`.

## Outcome and context

A person or savant opens a bounded selected evidence presentation, saves its cursor, stops, and resumes or replays it in another process without reconstructing the selection. This is the reading component of the shared evidence-backed work model, not completion of work coordination. See the ledger's original-conversation links and shared-coordination checkpoint.

Reading, work/review and acquisition continuations remain distinct. Slice 08 will exercise shared CLI claim/submit/recover mechanics through inventory and a bounded refactoring consumer. A reading cursor is not a claim, review acknowledgement, acquisition authorization or proof of reading.

## Existing implementation references

Parent inspected these current owners; source inspection is not execution qualification:

- `census/capture_source.go`: `ReadCaptureSource` validates global originals, clean retained Git gates, exact selected blob, whole-body UTF-8 and requested offsets. Reuse its source authority, not a filesystem fallback.
- `census/capture.go`: `InspectCapture` returns verified `CaptureInspection`, with source verification deferred. `CaptureManifest.Evidence` binds the retained carrier.
- `internal/inventoryreading/assembly.go`: `Split`/`SplitRecords` preserve exact concatenation and empty sections, use UTF-8 boundaries and producer-known row spans. Reuse splitting, not inventory's task-oriented `Assemble`.
- `internal/readablejson/reading.go`: `Reading` formats a complete reversible projection; `RecordsForPart` supplies intersecting row/schema context without parsing fragments. Use the existing `Build`/`Reading` producer pipeline after reading its actual contract.
- `inventory/read.go`: `pageWindow` separates page size from revision/offset and rejects invalid/stale navigation.
- `inventory/packet.go` and `packet_local_test.go`: selected dependency/presentation binding and task-local continuation. Preserve existing task/candidate fences; do not modify inventory to remove them.
- `cmd/lsp-trace/census_capture_source.go`: strict offline source CLI pattern and existing coordinate parser.
- `cmd/lsp-trace/main.go`: `census read` already belongs to legacy retained reading. Do not overload it for experimental capture.

## P1 — concrete surface and selection

Add one experimental capture-owned command:

```text
lsp-trace census reading DIRECTORY --source PATH --start L:C --end L:C --encoding utf-16 [--size N]
lsp-trace census reading DIRECTORY --evidence [--size N]
lsp-trace census reading DIRECTORY --after TOKEN [--size N]
```

Source mode selects one explicit range using the same canonical workspace-relative path, half-open coordinates and supported UTF-8/16/32 encoding contract as slice 02. Evidence mode selects a reversible readable projection of the verified `CaptureInspection`; it is not exact original wire bytes, a new semantic interpretation, symbol resolution or grouping.

Initial requests require exactly one complete mode. Continuation carries its complete original selection in the token and needs no repeated range/encoding flags. If explicit selectors accompany `--after`, require one complete mode that matches the token exactly; reject partial, conflicting or mixed modes. Unknown/duplicate/missing/empty options fail. Size is a positive integer when supplied, defaults to one part, and is navigation rather than selection identity. Use overflow-safe bounds; do not silently cap or skip content. Preserve existing `census source`, `census inspect`, `census read` and inventory command behavior.

## P2 — exact presentation and page envelope

Use a small concrete census-owned reading representation, not a provider registry or generic workflow framework. Provide the normalized selection, capture identity, qualification/verification labels, presentation/revision identity, returned position, total parts, a replay cursor for this page's starting position, and an optional next cursor. Callers can save the initial page's replay cursor as well as later cursors.

Parts identify their section, exact text, section digest AND total byte length, and byte offset. Source mode returns exact selected source text with the full source/range/repository metadata already supplied by slice 02. Evidence mode returns readable projected inspection content with producer-known intersecting record/schema spans. Spans are presentation-local context, not durable semantic citations. An oversized record can span parts; do not parse an individual fragment as a whole document.

Use existing splitting with fixed 16,384-byte and 1,000-LF limits per part; bind those values and the formatter/grammar/reading versions into presentation identity. Concatenating parts in order reconstructs each complete section byte-for-byte, including UTF-8/CRLF and empty source. An empty available section has one empty part; unavailable evidence is never fabricated as empty content. Page size counts parts, not lines, records, review credit or work completed.

## P3 — cursor binding, replay and validation

Use a versioned, strictly decoded stateless cursor carrying selection, revision and starting part offset. It is navigation data, not an authenticated execution capability. Do not store mutable reading sessions, secretly advance a cursor, publish new capture artifacts, or encode launch instructions. A small JSON/base64 encoding is a reversible implementation choice; strict shape/field/type validation must not be weakened.

Revision must bind the exact retained capture identity (including digest and length), mode and full selectors, ordered section identities/content/metadata, source path/range/encoding and repository/commit/blob/mode/content identity where applicable, and presentation/splitting versions. Page size and offset are excluded from selection revision. Different capture evidence, selectors, modes or presentation revisions cannot exchange cursors. Reject malformed, wrong-version, negative, overflowing or beyond-end offsets. End-of-selection is explicit and yields no next cursor; exhaustion makes no review-completion claim.

Every call freshly validates global originals. Source mode additionally validates the selected Git blob, digest AND length and requested range before returning any part, including replay. Compose from one consistent verified capture/source identity: avoid silently mixing an earlier inspection with a different source read. A minimal internal helper extraction from `ReadCaptureSource` is permitted if needed to reuse the validated inspection without duplicate custody paths; preserve its public behavior and tests.

Evidence-only mode must remain Git/source-body independent, just like inspect, and retain source verification DEFERRED. Source mode qualifies only the named source. Missing/corrupt originals or selected source produce an error, not successful empty output. Later workspace edits/deletion do not change retained source. Unrelated source availability or work claims/submissions/reviews do not become reading dependencies. New selected task/candidate fences belong to later domain integration; existing inventory fences remain unchanged.

With identical selection, incoming cursor and size, reopening produces the same page while dependencies validate. Reusing the same token replays its position; Next advances. Changing size starts from the same saved offset with no gaps. A failed read changes no durable state and can be retried after availability is restored. Cancellation and output/close failures remain explicit; no success-shaped partial page on validation failure.

## P4 — composition and prohibitions

No claim allocation, worker identity requirement, submission, read-credit accounting, semantic acceptance, LSP startup, acquisition restart, network fetch, workspace fallback, recapture, configuration discovery, export store or registry is added. Preserve `ANALYZED_VERSION_UNVERIFIED`, `authority=0`, `accepted=false`, `completeness=UNKNOWN`, `absence=PROHIBITED` and current consumer-readiness ceilings. Projected inspection references do not confer read or acquisition authority on arbitrary paths.

The later coordination checkpoint must demonstrate this interaction through inventory and refactoring: stable worker/request claim → assignment/evidence → read/resume → domain response → lost acknowledgement → exact retry recovers the committed result. Slice 03 supplies only the read/resume component. Shared coordination must keep domain-specific eligibility, judgments and completion distinct; it is not implemented here.

## Bounded acceptance and evidence

Use representative behavioral tests, not a new assertion-count target or wholesale mutation campaign:

1. Multi-part source and projected inspection reconstruct exactly; offsets, digest/length, UTF-8, oversized record spans and empty content are correct.
2. Fresh process/reopened dependencies can replay the initial and later saved positions, continue using only directory/token, and change page size without gaps.
3. Changed capture, selectors, source identity, encoding, mode or presentation reject old tokens; malformed/partial/conflicting selectors and invalid cursor offsets fail.
4. Removing a selected blob or corrupting a global original after page one makes resume fail; restoration permits retry. Workspace edits/deletion do not substitute content; unrelated blob availability does not become a dependency.
5. Evidence mode works without Git/provider access, retains deferred source verification and preserves failure/availability distinctions; source mode retains source admission gates even for failed provider captures.
6. CLI remains strictly parsed, legacy command routing unchanged, no reading-state writes/provider launches. Cancellation and output failure are explicit.
7. Existing inventory task-local continuation tests remain green, including unrelated-task stability and selected-task invalidation.

Obtain targeted compiling behavioral RED for newly introduced boundaries, then fresh final-byte GREEN. Reuse unchanged existing tests/evidence; do not enumerate a separate mutation for every repeated assertion. Test focused reader packages first, then affected census/CLI and reused readablejson/inventoryreading/sourceposition packages plus inventory task-local regression. Focused race/vet, Python contracts/e2e, formatting/diff and native offline remain final delivery checks. Keep qualification levels honest; no hosted/live claim from local passes.

Use the ledger's offline Go environment, installed toolchain/cached dependencies, `-count=1`, Go timeout `5m` and adequate outer timeout. Controlled isolated Git repositories/fake providers only; never use the engineering checkout as a capture fixture.

## Ownership and handoff

One implementation writer; parent owns this plan, ledger, acceptance, staging, commits and pushes. Allowed production changes: new census capture-reading owner, new CLI reading adapter, minimal capture dispatch/help; a necessary minimal internal extraction in `census/capture_source.go` only as described above. Add focused tests, native selectors/contracts, and update `docs/capture-source.md`, `NATIVE-QUALIFICATION.md` and `docs/retained-owners.md` as needed. Existing splitting/formatting APIs should be used unchanged; report a concrete mismatch before expanding into those implementations or unrelated owners. No new dependencies, worktrees, nested agents or protected-checkout writes.

Preserve all prior handoffs/evidence. Produce one external handoff with narrow patch, changed paths/final hashes, representative RED/GREEN references, exact gate commands/results, and remaining limitations. Stop at a stable candidate for parent acceptance. The parent will commit/push the accepted slice under standing authorization.
