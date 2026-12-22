# Readable assignment/response checkpoint

## Scope

On 2026-12-22, an uncommitted CLI adapter based on `7dc1722e51e6465443320005ce1cb4c6ddcc95ac` was built into a temporary executable and exercised against one record from `cmd/lsp-trace/testdata/inventory-grouped-native.json`. This was a synthetic retained-input exchange, not acquisition, installation qualification, or a production inventory.

`inventory assignment` renders one explicitly selected native packet page. `inventory respond` accepts description bytes or a plain review reason and delegates submission to the existing guarded lifecycle. Existing commands and core schemas are unchanged. The host supplies execution-derived actor identity; distinct strings alone do not establish independent execution.

## Observed exchange

- Run: `e39d2136dd45b3b31a431edded81e9cc`.
- Author execution: `b16b38c3-a359-424`; one assignment call, one page, four parts.
- Independent reviewer execution: `11636338-7c8d-466`; two assignment calls, two pages, five parts; explicit continuation exhausted.
- Neither worker wrote decoding/retrieval code or managed snapshot state. Each wrote only its semantic output. No worker errors, display truncation, or recovery were reported; parent inspected attributable calls and returned artifacts.
- Parent submitted the author's exact description and the reviewer's approval through `respond`, using their execution identities. Both receipts were nonduplicate.
- A fresh guarded `browse show` confirmed authored revision 1, `Pending: false`, and the approved 1,629-byte description.
- Candidate: `sha256:25465db9660a811e99447717b79514b1ad5bf03014af447c61a958d7aaf3c428`.
- Description digest: `sha256:5db0f37a6de6d1da6da976961553f076ebe3ee6c6985812565765acf1d98a679`.

The description was limited to the supplied empty function declaration's source form. Consumer need and wider semantic contribution remained unresolved. Approval did not upgrade synthetic source authenticity or confer stakeholder acceptance. Qualifications remain PROVISIONAL, ANALYZED_VERSION_UNVERIFIED, authority=0, accepted=false, completeness=UNKNOWN, absence=PROHIBITED.

## Timing limits

Recorded UTC milestones: author start 01:12:27, author completion 01:12:55; reviewer start 01:13:36, reviewer completion 01:14:00; parent approval/readback checkpoint 01:14:31. Thus author/reviewer role intervals were 28/24 seconds and author-start-to-readback was 124 seconds, at whole-second timestamp precision. These intervals include worker/tool overhead, not pure reading time. Setup, build, implementation, and final reporting are outside that 124-second interval.

This is not comparable to the earlier four-function trial: different fixture, retained startup, one selected record, no grouping or fresh-consumer stage. No percentage speedup or full-workflow improvement is established.

## Verification

The implementation worker recorded baseline failures and passing named tests for assignment paging, exact response handling, admission/output cleanup, and presentation. Removing body rendering made the presentation test fail; restoration passed.

Parent inspected the implementation and tests and independently passed:

- `go test ./cmd/lsp-trace -run '^(TestInventoryAssignment.*|TestInventoryRespondExact|TestInventoryBrowseParser)$' -count=1`
- `go test ./inventory -count=1`
- `git diff --check`
- Temporary CLI build, retained startup, semantic exchange, and guarded readback.

Go verification used offline module/toolchain controls: `env -u GORACE GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOWORK=off GOTELEMETRY=off`. Those controls are not an OS sandbox. Repository-wide CI remained red at this checkpoint; these checks do not qualify the complete repository.

## Remaining boundaries

- Host discovery, worker launch, and submission handoffs remain manual.
- Additional evidence and correction reads remain explicit generic selections; this exchange did not exercise a semantic correction or evidence-request cycle.
- Native part counts are not hard byte/memory bounds. Metadata and escaping add output bytes; no automatic paging or silent truncation is provided.
- Readable presentation is not exact-byte transport; `inventory read` remains available for lossless JSON.
- Only one of the fixture's two records was reviewed; no grouping or whole-inventory completion was claimed.
- Installed PATH executable was not replaced. Temporary runtime files are disposable, not a permanent evidence store.

Retained parent session: `01a1070d-1392-7797-8214-2c7836f6d572`. Implementation worker: `6a6cb789-d4f7-49c`. This note records a bounded historical checkpoint, not future acceptance of modified code.
