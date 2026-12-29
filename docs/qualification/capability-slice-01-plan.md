# Slice 01 — independent capture and inspection

Status: parent-selected implementation contract; implementation/qualification pending.
Baseline: `d05b477c1bba7fa7e3d1f15282dde75d0c4e1ceb`, branch `experiment/minimal-inventory`.
Source behavior is unchanged from `06c22f4a1d9570f634e58773aef0a9a76154b795`; the intervening commit adds the delivery ledger.

## User interaction

```
lsp-trace census capture SCOPE DIRECTORY [--queries PLAN.json]
lsp-trace census inspect DIRECTORY
```

Flag placement may follow existing flag-parser conventions, but help and tests must show the actual accepted invocation. Existing `census SCOPE DIRECTORY` and `census read DIRECTORY` remain operational while consumers are migrated in later slices. They do not convert or accept the new carrier. This is staged replacement, not a compatibility promise.

Capture independently retains selected source and available observations. Inspect validates retained observation/state correspondence offline, with no provider configuration, workspace reads, source-body fetch, recapture or mutation. It explicitly reports source-content verification deferred. A retained source reference alone is not verified readable content.

## Required contract

### P1 — independent source and method evidence

- Use existing canonical scope, language/filter/pruning rules. No exploration/depth flags on this new path; reject them explicitly.
- Retain selected source before DidOpen. A supply/method failure must not erase already obtained source. Initialization or transport failure is not successful capture; preserve valid partial progress where available.
- Without a query plan, capture selected source and request document symbols only when advertised. Other methods are explicitly unqueried, not empty.
- A strictly decoded, versioned plan supplies selected relative path, expected source digest AND byte length, zero-based position, position encoding, requested definition/reference/preparation methods and desired call directions. Reference requests explicitly bind includeDeclaration.
- Definitions and references use those positions directly, independent of symbols/preparation. No guessed or symbol-enumerated D/R positions.
- Preserve raw initialization params/result and capability advertisements. Distinguish explicit unsupported, absent/unadvertised, invalid/unknown and supported. Never collapse missing initialization into unsupported. Only advertised supported requests execute; the reasons for skipped requests remain visible.
- Explicitly negotiate/record encoding. The initial contract can offer UTF-16 only; a conflicting server selection refuses positional queries rather than reinterpreting coordinates. Document any normative default separately from an observed advertisement.
- Incoming/outgoing requests depend on exact preparation observation ID and item ordinal, not the other direction. Preserve original opaque item data. A failed incoming request must not suppress an otherwise authorized outgoing request, and vice versa.

### P2 — custody and independent replay

- Introduce a distinct immutable capture schema in census, with a new provider capture result that does NOT construct MixedExecutionResult.
- Do not relax provider.Record, ValidateRetained, partial discovery/scheduler lifecycle, OpenReady or existing consumer validators.
- Reuse census.Lookup, sourceobject/publication, strict JSON and existing source/path policy helpers where their exact contract fits.
- Detached original invocation binds scope, enumeration, query plan, initialization and source identities. Retain exact protocol params/results as objects, including invalid result shapes. These are original JSON result tokens, not wire frames or transport envelopes.
- Replay recomputes outcomes and dependency correspondence rather than trusting stored labels. Reject unknown internal fields, duplicate keys, trailing data, duplicate/missing observation IDs, impossible order/dependencies, invalid ordinals, changed params, inconsistent source bindings, digest/length mismatch and terminal-manifest/reference mismatch.
- Strictness applies to internal admission records. Do not discard legal opaque LSP data or arbitrary protocol extensions by projecting them through lossy structs.
- Method result validation must recognize legal method-specific shapes, including singleton definition Location and definition LocationLink arrays; malformed data is retained as failed/invalid evidence, not observed empty. Do not claim unobserved partial-progress support.

### P3 — scope and request authority

- Query only selected, successfully supplied source and exact authorized positions/preparation items. Reject invalid/out-of-scope plan entries before dispatch; define the published refusal/diagnostic explicitly.
- Validate a prepared item's URI against selected query scope before directional dispatch; a returned item is not automatic execution authority.
- Returned locations/items remain observations. No returned-source reads, endpoint resolution, recursive traversal, inferred reverse edges or scope growth.
- Enumerated selected files remain distinct from semantic targets and supporting observations.

### P4 — lifecycle

- Separate publication/lifecycle status, source retention, capability state, per-query attempt/outcome and consumer readiness.
- Preserve unqueried reasons, unsupported/unknown support, policy refusal, method failure, cancellation and successful empty/nonempty results. Preserve partial capture diagnostics without inventing method partial-result evidence.
- Ordinary method-level RPC errors may coexist with a terminally completed capture; fatal initialization/transport/cancellation/cleanup errors must not become success. Document this distinction.
- Exclusive destination ownership and immutable terminal publication follow existing census/publication semantics. Publish terminal outcome after owned cleanup. Inspection of interrupted capture is truthful and read-only. No retry/resumption is added.
- Fresh reads validate required retained global objects; no cached semantic verdict replaces correspondence checks.

### P5 — qualification honesty

Always retain analyzed-version-unverified, authority=0, accepted=false, completeness=UNKNOWN and absence=PROHIBITED qualifications using existing spelling where applicable. Capture validity is not readiness for symbols, graphs, numerical grouping, inventory or refactoring; readiness is explicitly not evaluated/not admitted.

### P6 — delivery and acceptance

- One writer; parent owns acceptance, ledger and commits.
- No push, external service, installation/download, real provider run, managed MCP provisioning or preserved-evidence mutation.
- Controlled framed fake-provider/re-exec fixtures are authorized; do not run gopls/live acquisition.
- Retain persistent assertion-specific RED and GREEN records. Compilation failure or unknown-command refusal alone is not an acceptable behavioral RED. When a baseline cannot exercise a new API, use a compiling seam or isolated counterfactual on the implemented artifact and restore it before GREEN.
- Do not claim a test assertion was exercised if an earlier failure prevented its execution. Use separately named assertions/subtests and retain per-assertion counterfactual records for the governing properties.
- User-visible docs/help, strict failures and restart/inspection behavior are part of this slice.

## Writer ownership

Allowed additions: `census/capture*.go`, `internal/acquisition/provider/capture*.go`, `cmd/lsp-trace/census_capture*.go` and corresponding tests.
Allowed targeted modifications: `internal/lsp/types.go`, `internal/lsp/client.go` and their tests for additive observed initialization/capabilities; `cmd/lsp-trace/main.go` dispatch/help; `scripts/check_native_contracts.py`, `scripts/test_native_contracts.py`, `NATIVE-QUALIFICATION.md`, and user documentation such as `docs/retained-owners.md`.

Keep old initialization behavior stable. Existing provider-private helpers may be reused unchanged. Stop and report if implementing this contract requires changing existing discovery/coordinator/retained validators, broadening shared publication semantics, or other files outside this boundary. Small additional capture-specific files in the named packages are permitted; existing owner semantics outside these allowances are not.

Parent exclusively owns this plan and `docs/qualification/capability-redesign-ledger.md`. Writer reports results in a fresh `/private/tmp/lsp-capability-slice01.*` directory, including HANDOFF.md, exact changed paths and logs; do not commit or stage files.

## Persistent test families

- `TestCaptureCapabilityMatrix`: 16 advertised combinations, exact traffic, valid source even at zero capabilities, separate readiness.
- `TestCaptureMethodOutcomes`: each method's legal empty/nonempty/null, error and malformed shape; absent/false/invalid capabilities; unqueried reasons; preparation refusal; opposite directions independent.
- `TestCaptureExplicitPositions`: D-only/R-only; digest/length, encoding and coordinate validation; no guessed queries or out-of-scope requests.
- `TestCaptureStrictReplay`: original invocation/capabilities/params/results, source identity, labels, item ordinal, terminal state and reference-length corruption; include coherently rehashed contradictions.
- `TestCaptureLifecycle`: initialization, supply, transport, cleanup and publication failures; cancellation, existing destination, interrupted inspect and immutability.
- `TestCaptureCLI`: production dispatch via controlled provider fixtures; offline inspect with removed workspace/empty provider PATH; no manifest mutation; old-consumer rejection and old-path regression.

These names are required qualification entry points; subtests may supply the detailed assertions. Add all new package roots to the existing selector without removing old roots. Update selector-count assertions and qualification prose accurately.

## Commands

Apply to every Go invocation:

```
env -u GORACE -u GOOS -u GOARCH -u MINIMAL_LIVE_GOPLS \
 GOENV=off GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local \
 GOWORK=off GOTELEMETRY=off GOPACKAGESDRIVER=off GOFLAGS=-mod=readonly
```

Inner-loop (select a narrower named subtest where appropriate):

```
go test ./census ./internal/acquisition/provider ./cmd/lsp-trace -run '^TestCapture(CapabilityMatrix|MethodOutcomes|ExplicitPositions|StrictReplay|Lifecycle|CLI)$' -count=1
```

Acceptance:

```
go test ./internal/lsp ./internal/acquisition/provider ./census ./cmd/lsp-trace ./structure ./inventory ./refactoring
go test -race ./census ./internal/acquisition/provider ./cmd/lsp-trace -run '^TestCapture' -count=1
go vet ./internal/lsp ./internal/acquisition/provider ./census ./cmd/lsp-trace
python3 -m unittest discover -s scripts -p test_native_contracts.py -v
python3 -m unittest discover -s tests/e2e -p 'test_*.py' -v
python3 scripts/check_native_contracts.py --offline-only --include-untracked-go
git diff --check
```

Use gofmt on changed Go files. Parent stages accepted files and decides whether tracked-only preflight is compatible with preserved existing ignored fixtures; never delete evidence or weaken the guard to obtain a label. Record the actual native mode. Offline qualification is NOT full/live/hosted qualification.

## Source basis and limits

Read-only planner: `6c9f039d-db38-4b4` in parent session `01a1070d-1392-7797-8214-2c7836f6d572`; recommendations partially adopted after parent source inspection. Parent directly checked `provider/source_validation.go:37-70`, `provider/retained_record.go:134-199`, `internal/lsp/client.go:17-33`, `internal/lsp/types.go:128-137` and `cmd/lsp-trace/main.go:47-70`.

An attributable transcript lookup paired a source-validation read call with unrelated test output; that returned body was not used as supporting production evidence. Parent directly read the actual file. Planner disclosed an initial Bar help-before-list violation; later builds were inspected, not treated as repairing the earlier violation. No tests were executed by the planner. Parent baseline evidence is recorded in the delivery ledger.
