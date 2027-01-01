# Capability slice 14 — fresh successor reacquisition

Frozen writer14 plan, base `1e91224ca852d73690b4bd20a4a705ee1eb4bd6d`, branch `experiment/minimal-inventory`. Owner explicitly selected fresh successor, not incremental execution or cross-session observation reuse. Parent proposal: ROOT `01a1070d-1392-7797-8214-2c7836f6d572`, child `9c482f85-a681-42c`, final event `da8b8280a3c7ab14572ab2823bc9692946f1e5aac29d989cc123bc34a1a5bd12`.

This historical plan is reconciled below for current guard and qualification requirements. Slice 14 remains pending independent review and exact-final-revision hosted qualification; local results alone are not acceptance.

## Contract

```
census restart PREVIOUS_DIRECTORY NEW_DIRECTORY --request ID --previous SNAPSHOT_TOKEN --authorize-fresh [--fresh-scope SCOPE (--queries PLAN|--symbols-only)]
census restart --recover NEW_DIRECTORY --request ID
```

Ordinary capture and shared capture-v3 carriers remain unchanged. Inspect exposes an exact-byte predecessor snapshot token and successor state without launching a provider. Strictly validate supported manifests and retained references; retain exact predecessor bytes and their digest/length. Legacy acquiring means outcome unknown and invocation unavailable; only explicit fresh scope plus plan/symbols-only is admitted. No fabricated attempts. Terminal same-selection retains intent only and requires identical freshly prepared Git/source pins, files, plan, depths, exploration and elected limits. Explicit fresh intent reports known differences or unavailable comparison.

A store-scoped request-keyed immutable reservation binds canonical destination, predecessor snapshot/reference, normalized new invocation and pins, authorization mode, non-secret provider selector and fresh execution identity. Destination sidecar names the exact store/reservation. Existing no-replace publication and existing exclusive destination guard remain algorithmically unchanged. Only the invocation creating a previously absent reservation may launch. Existing reservation, including absence of any manifest, never authorizes retry.

## Context binding recipe

`provider.Scope.Context` is documented as a caller label, not a managed-session grant. Set only Context.ID to a stable digest of versioned request intent (request, canonical destination, predecessor token, mode, provider selector and new normalized scope/plan with Context.ID empty). Preserve other context fields; do not invent managed session/generation/encoding. Reservation identity is computed later over the full detached prepared invocation and exact predecessor snapshot, and is not an input to Context.ID. Recovery validates the actual retained invocation against the complete reserved invocation. No hash cycle or context reinterpretation is allowed.

## Publication and recovery

Hold the store-scoped request guard from request admission and the new destination's writer guard from destination admission through preparation/reservation/execution/terminal publication/receipt. Never lock, take over or remove the predecessor's guard. Stale guards do not permit automatic age/PID takeover. Cleanup only current owned transport/readers; no arbitrary-grandchild reaping guarantee. Publish a deterministic immutable receipt before stdout, after capture terminal publication and transport cleanup. Receipt binds reservation identity, exact terminal manifest identity, retained capture reference and actual outcome. No clocks or random acknowledgement fields.

Recovery is read-only, config/provider-free, and does not require the current workspace or Git. A valid receipt and validated actual capture return identical CLI receipt bytes; stored canonical JSON has no trailing LF and CLI output adds one LF. Missing receipt plus valid terminal capture reconstructs the same receipt without writes, even with a stale guard. Valid absent/acquiring capture reports UNKNOWN and possible prior consumption; recovery returns nonzero, while inspect may return zero for readable UNKNOWN. Absent capture inspection preserves canonical DEFERRED / NOT_EVALUATED / NOT_ADMITTED qualifications without synthesizing a manifest, snapshot token, invocation, state or evidence. A valid sidecar-before-request reservation is incomplete UNKNOWN only after retained intent validation and without contradictory capture/receipt. Before a sidecar exists, recovery can be unavailable. Invalid correspondence or corrupt capture rejects; missing dependencies are not successful UNKNOWN. Process-crash recovery is not power-loss durability. Failed/canceled terminal evidence stays failed/canceled; missing usable evidence is unavailable, never success. Recovery never removes guards or touches prior PIDs. Another attempt requires new request, destination and authorization. Budgets are independent per new request with no new default caps or cumulative/reset claim.

## Owned files

- New `census/capture_restart.go` and focused same-owner tests/helpers.
- New `cmd/lsp-trace/census_restart.go` and process tests.
- Minimal prepare/execute extraction in `cmd/lsp-trace/census_capture.go`.
- Detached invocation accessor/binding support in `internal/acquisition/provider/capture.go`; no walker changes.
- Necessary capture inspection fields/handler, main routing/help, small README/native capture documentation.

No changes to publication/workcoord/guard algorithms, shared carrier schema, inventory/structure, broad storage architecture or environment reproduction. Ask before expanding scope.

## Acceptance set 14W

P1 strict lineage/request/selection admission; P2 fresh single-launch execution; P3 exact provider-free recovery; P4 owned lifecycle and compatibility. Independent counterexamples: accepted altered predecessor, redispatched reservation, unchecked receipt reference, removed predecessor guard respectively.

Offline actual compiled CLI and private test peer, with fake provider dispatch counters and fresh recovery processes:

- terminal same-intent and explicit-fresh legacy acquiring; old bytes unchanged and no inherited observations;
- interruption after reservation before launch, during requests, after terminal before receipt, after receipt before stdout;
- identical published/reconstructed receipts, zero recovery provider starts, unknown no redispatch;
- request/destination/intent conflicts and strict token/manifest/ref/context/invocation/pin/receipt tampering, unknown/duplicate/null fields and digest/length mismatch;
- stale guard unchanged, unrelated process untouched, owned cancellation/cleanup failure preserved;
- same-selection changed Git refuses before launch, explicit-fresh differences disclosed;
- provider config removed on recovery, failed/canceled references retained, no implicit plan for legacy acquiring;
- stdout failure followed by recovery without execution.

Private test-only fault seams, no runtime public/hidden fault switch. Preserve all failed command records. Run focused normal/race provider/census/CLI restart and inspection tests plus counterfactual guards first. After all final edits, run `python3 scripts/check_native_contracts.py --include-untracked-go` on a fresh external HEAD archive plus the exact candidate overlay, with before/after source manifests. The archive flag changes custody only, never test selection, and is forbidden in CI.

The mandatory runner provides automatic fixtures, complete Python discovery, the real installed-gopls workflow, complete Go discovery and unfiltered `go test -json -count=1 -timeout=10m ./...`. Every actual test/subtest skip is a failure. Preserve automatic root accounting, zero platformguard exemptions, 10-minute package and 20-minute job budgets, and all raw receipts; do not hardcode global root counts or introduce allowlists. Use installed tools and offline local Git fixtures only: no installation, external provider network access, or hosted dispatch in this local step. Preserve the runner's native-target checks and offline environment rather than unsetting its prerequisites. Exact-final-revision hosted qualification still requires all 24 workers and aggregation, separately authorized by the parent.

## Delivery and stop conditions

Unique `/private/tmp/lsp-slice14.XXXXXX` evidence directory. Handoff includes exact commands/results/matrix/scopes/fingerprints/binary. No agents/network/live/MCP/install/worktrees/history edits/config outside fixtures/jobs/stage/commit/push. Fixture-only Git commits permitted. Parent independently reviews and accepts/updates ledger/commits/pushes. Stop only for concrete safety or scope blocker; do not weaken context semantics or recovery validation.
