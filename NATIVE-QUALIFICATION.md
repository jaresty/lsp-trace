# Native qualification (experimental): all tests required

**All current tests are required.** The owner explicitly retired the two frozen,
dataset-specific proof roots; they were not moved to optional execution. Current
capture-v3 packet, body and renderer coverage remains mandatory and is strengthened
at three existing seams. The current native comparison is required. No tags, test
allowlists, fabricated historical artifacts or legacy production adapters are
introduced. Local verification is not hosted Linux, macOS or Windows success.

## One local and CI entrypoint

Prerequisites: Python 3.12+, Git, native Go 1.27.4, cached candidate module
dependencies, and installed `golang.org/x/tools/gopls v0.23.0`.

```sh
python3 scripts/check_native_contracts.py
```

The runner resolves an explicit absolute `MINIMAL_LIVE_GOPLS`, or installed gopls
on PATH, verifies its exact version, and records its path and executable digest.
It never installs, downloads, substitutes a controlled provider, or erases an
inherited cross-compilation target. `check_checkpoint.py` forwards to this same
owner. There are no `--lane`, `--offline-only`, package or root selectors.

The command:

1. Verifies source custody, native target, offline dependencies for `./...`, and
   the unchanged zero-exemption native platform guard.
2. Fresh-builds one CLI through `workflow_binary`, ignoring inherited binary
   overrides and removing stale output first. It supplies that same absolute
   executable as `MINIMAL_CLI_BINARY` and `TRIAGE_REVIEW_BINARY`.
3. Runs all `scripts/test_*.py` and `tests/e2e/test_*.py` through unittest discovery.
   Empty test discovery, skips, expected failures and unsuccessful exits fail the
   phase. The genuine Python-to-Go codec IPC tests are included.
4. Executes the real `workflow_cli.py` once. After complete native root-section
   membership, digest and length checks, the native codec restores exact canonical
   bytes to the runner-selected `LSP_TRACE_READABLE_INPUT`. Python does not
   reserialize those bytes. The generation receipt binds the current binary digest,
   section identity, encoded length/digest, roots, and native length/digest.
5. After fixture generation, runs `go list -json ./...` and
   `go test -list . -json ./...` to discover the complete package/root denominator.
   Discovery follows generation because saved workflow evidence can itself contain
   Go files. No generated package is silently excluded. Test, Example and Fuzz seed
   roots are included; benchmarks are not default `go test` executions.
6. Executes exactly one unfiltered command:

   ```sh
   go test -json -count=1 -timeout=10m ./...
   ```

   It accounts for the entire JSON stream even on nonzero exit: exact discovered
   root runs and terminals, package starts/terminals, unfinished subtests,
   duplicates, unexpected bindings, malformed records, build failure and all
   actual test/subtest skips. A package-level `skip` is allowed only when discovery
   found no test roots there; it is reported separately, not as a passed test.

Python failures remain recorded and do not suppress the subsequent full Go run.
The full entrypoint prepares all supported current fixtures automatically. Bare
`go test ./...` without that setup reports missing prerequisites as failures, not
skips. Root counts are discovered, never pinned to an old selection count. See
[the coverage ledger](docs/qualification/required-test-coverage.md).

## Explicit historical retirement and current comparison

`TestOfflineBlockedCommunity` and `TestOfflineTableAssignmentWindows` are retired
by owner decision. The exclusive `offline_table_reading_test.go` helper is removed;
`TestTableAssignmentRows` and `TestAssignmentEconomicalMetadata` remain unchanged.
Exact frozen digests, 657 original parts and five measured renderer windows are
preserved as historical evidence, not reclassified as current guarantees. There
is no optional historical suite and no fixture-bundle prerequisite. The original
source remains in Git and external replay records remain preserved; see
[the transition record](docs/qualification/historical-replay-transition.md).

`TestInventoryReadLifetimeNative` uses the freshly built current binary for full
native first-claim/retry/continuation/explicit-selection parity, direct-only claim
ID/Nonce normalization, exact captured body, positive per-operation Git counts and
snapshot nonmutation. Separate current `TestReadLifetimePairedMetrics` requires
ordinary/scoped reduction in each mode (observed 28→9). This composition is not a
paired-native cost benchmark, nor a claim that current tests reproduce frozen
dataset-specific digests or counts.

## Custody, target and executable

Default platformguard inventories the complete tracked Go set; a disk-versus-index
check rejects untracked Go, including ignored Go. Before a default rerun, move
prior generated `.go` evidence outside the checkout; preserve the raw records.
For an external archive or local unstaged development only,
`--include-untracked-go` inventories **every on-disk Go file** instead. It changes
source custody, not test selection, and is rejected by GitHub Actions. A successful
local archive result would be labeled `all-tests-passed-untracked-source`, never
tracked or hosted qualification. Consult the dated run receipts for actual results.

Source links, replacement module directives, wrong GOMOD and local dependencies
escaping the candidate fail. The status records Go-source and qualification-file
digests. Dependencies are resolved under GOPROXY=off, GOSUMDB=off,
GOTOOLCHAIN=local, GOWORK=off, GOTELEMETRY=off, GOPACKAGESDRIVER=off,
GOFLAGS=-mod=readonly and GOENV=off. GOOS/GOARCH must equal GOHOSTOS/GOHOSTARCH.

`workflow_binary.py` resolves `evidence/('lsp-trace' + GOEXE)` using the native Go
suffix convention, not OS-specific dispatch. The Python readable bridge likewise
fresh-builds the actual native consumer test binary before PATH removal, ignores
inherited bridge overrides, and hands its absolute path to controlled actors.
There is no Python codec or new product CLI codec command.

## CI and evidence

`.github/workflows/minimal-contracts.yml` runs one full-entrypoint job on each of
Ubuntu, macOS and Windows, with `fail-fast: false`, unchanged 20-minute job and
10-minute Go-package budgets. Existing hosted toolchain/provider installation and
module download remain explicit prerequisite provisioning; local runtime remains
offline. The stable `minimal-contracts / native-qualified` aggregate depends on
all three jobs and refuses failure, cancellation, skips and unknown results.
Repository policy must require that aggregate; this patch does not configure
branch protection. Any current test failure or skip must keep CI red.

Each admitted attempt creates `evidence/native/run-*`. Initial status is persisted
before commands; phase results, discovery, native fixture receipt, Go return code,
pass/fail/skip counts, failing roots and no-test packages survive failure. Numbered
receipts retain argv, cwd, started/completed/error state and return code, with
separate raw stdout/stderr files. Binary file handles go directly to children;
already-written bytes survive a blocked child or runner termination. Receipt
replacement is atomic. Persistence failure never hides an earlier command error.

The recorder preserves binary/text, encoding/newline, input, checked-exit and
partial-output semantics and rejects incompatible redirection. This is not a disk
quota, power-loss guarantee, child-buffer flush guarantee, or observation of
unrecorded grandchildren. The workflow and each actor independently record their
own child boundaries. CI uploads evidence on failure when Actions can run the
upload step; the built CLI is not uploaded. Counts and raw records, not exit zero
alone, determine qualification.

## Qualification limits

The live workflow uses real installed gopls and disposable native Git modules,
complete selected packets, source/provider-free replay, object corruption/refusal,
and separate controlled author/reviewer processes. Their text and approval are
controlled examples, not genuine semantic acceptance, completeness, arbitrary-LSP
support or production behavior. Existing controlled capture, retained reading,
coordination, correction, adjacency, range and publication guards remain in full
discovery without changed product semantics. Historical format-3 material is not
migrated or admitted by the current product.

Assignment `--size 1` bounds parts, not terminal display bytes. Escaping and headers
can exceed 50,000 bytes even for one native part. Historical five-window fit does
not prove a universal bound. Save full output to fresh files and read consecutive
bounded windows to EOF, then follow native `Page.Next` with identical selections.
Native JSON and complete retained section bytes remain authoritative; file creation
or a displayed prefix is not a semantic reading receipt.
