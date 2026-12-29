# Capability-independent redesign ledger

## Authorization and boundaries

Owner-approved work: implement the fourteen user-facing slices below; qualify and commit after each slice; keep this ledger. Backward compatibility of the current inventory/structure formats is not required. No push is requested.

Engineering checkout: `/private/tmp/lsp-minimal-inventory`.
Branch: `experiment/minimal-inventory`.
Starting HEAD: `06c22f4a1d9570f634e58773aef0a9a76154b795` (clean at intake).
Protected checkout `/Users/schwa/dev/lsp-trace` and frozen/live-trial evidence are not mutation targets.

Every LSP method is optional. Preserve source digest AND byte length, original observation and invocation correspondence, strict decoding, explicit unknown/unsupported/unqueried/policy-refused/failed/partial/empty/nonempty/conflicting states, selected scope, cancellation and cleanup, immutable terminal evidence, and independent review. No silent recapture, workspace fallback, scope expansion, or semantic approval. No generic queue or workflow engine.

## Per-slice delivery rule

1. Establish one user-visible outcome and exact acceptance conditions.
2. Use one implementation writer at a time; parent owns integration and acceptance.
3. Retain assertion-specific RED/GREEN evidence, then run affected-package/CLI tests, relevant contract checks, formatting and diff checks; use focused race/vet checks where applicable.
4. Record exact commands, outcomes, limitations and evidence paths here or in a linked slice receipt.
5. Commit only the accepted slice and its ledger/receipt. Commit identity is recorded in the next ledger update; the slice's own commit is discoverable from the uniquely named commit subject, avoiding a self-referential hash.
6. Do not begin the next slice after a failed gate. Changes in scope or acceptance criteria must be made explicit.

Qualification levels must remain distinct: named tests, affected-package acceptance, native offline-only qualification, development live qualification, tracked live qualification, and hosted platform qualification are not interchangeable. No earlier-revision pass qualifies a new revision. Missing prerequisites are blockers, not permission to install or weaken checks.

## Slice status

| Slice | User-visible outcome | Required acceptance boundary | Status | Commit / receipt |
|---|---|---|---|---|
| 01 | Capture available evidence and explain outcomes | Independent retention across capability combinations and query outcomes; no false graph/symbol readiness | Investigation | Read-only planner `6c9f039d-db38-4b4`; implementation not started |
| 02 | Read an exact retained source range | Verified bytes and explicit extent without symbols, grouping or inventory | Planned | — |
| 03 | Stop reading and continue later | Exact replay/resume, changed-selection rejection and fresh source validation | Planned | — |
| 04 | Find a symbol and inspect its supported extent | Source-bound correspondence; explicit unresolved, limited and conflicting evidence | Planned | — |
| 05 | Inspect relationships with their actual meaning | Distinct definition/reference/incoming/outgoing evidence and availability | Planned | — |
| 06 | Submit a grounded inventory description | Exact evidence binding, durable submission and idempotent receipt; not approval | Planned | — |
| 07 | Independently review a description | Exact candidate, independent reviewer, stale/retry protection | Planned | — |
| 08 | Resume inventory work | Accurate pending/blocked/eligible state after interruption and lost acknowledgement | Planned | — |
| 09 | Correct a contribution without erasing history | Explicit revision/supersession, new review and dependency invalidation | Planned | — |
| 10 | Request structural grouping suggestions | Named policy prerequisites; provisional results or precise insufficiency | Planned | — |
| 11 | Build and review a semantic inventory | Groups over exact reviewed contributions, independent review and preserved history | Planned | — |
| 12 | Inspect a refactoring candidate with evidence | Shared symbols/source reading; no inventory task or custom source joins | Planned | — |
| 13 | Record and resume refactoring review | Domain-specific dispositions, durable replay/correction; no code-change approval | Planned | — |
| 14 | Safely resume interrupted acquisition | Authorized restart admission, explicit uncertain attempts, immutable publication and cleanup | Planned | — |

## Qualification policy

Use offline Go commands with installed toolchain/cached dependencies only:

```sh
env -u GORACE -u GOOS -u GOARCH -u MINIMAL_LIVE_GOPLS \
  GOENV=off GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local \
  GOWORK=off GOTELEMETRY=off GOPACKAGESDRIVER=off GOFLAGS=-mod=readonly \
  go test <named-or-affected-package-selection>
```

Native qualification entry points are maintained in `scripts/check_native_contracts.py` and `NATIVE-QUALIFICATION.md`. Read actual current selectors rather than relying on historical counts in prose. Preserve existing guards and add required coverage for new public contracts. Do not remove or modify preserved evidence to make a tracking preflight pass. Any supported development-only qualification flag must be recorded with its exact qualification limitation.

No live provider, managed MCP, new acquisition, installation/download, hosted run or push has been performed for this redesign at ledger initialization.

## Intake record

- Baseline clean checkout confirmed with `git status --short` and `git rev-parse HEAD`.
- Existing qualification documentation and `go.mod` read; module is `lsp-trace`, Go requirement is `1.27.4`.
- Slice 01 precise acquisition/admission integration plan is the next checkpoint.
- All slice implementation and acceptance results remain pending.

## Baseline qualification — before slice 01

Evidence: `/private/tmp/lsp-capability-baseline.crj0nplb/commands.json` and numbered stdout/stderr files.

| Command | Result |
|---|---|
| `python3 -m unittest discover -s scripts -p test_native_contracts.py -v` | PASS — 14 tests |
| `python3 -m unittest discover -s tests/e2e -p 'test_*.py' -v` | PASS — 27 tests |
| `go test ./census ./structure ./refactoring ./internal/acquisition/provider` | PASS — all four packages |

The offline Go environment above was applied. No live/hosted/native-full qualification is claimed. The setup commit contains only this ledger and is not a delivered product slice.
