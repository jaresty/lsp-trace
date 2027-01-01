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
6. By default, executes exactly one unfiltered command:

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

`.github/workflows/minimal-contracts.yml` runs eight exhaustive execution partitions
on each of Ubuntu, macOS and Windows (24 workers), with `fail-fast: false`, unchanged
20-minute job and 10-minute Go-package budgets. All use the same entrypoint with
`--shard-index 0 --shard-count 8` (indices 0–7); neither flag selects a test family.
The default command above remains unfiltered. Every worker performs all native
prerequisites, both complete Python suites, and the real workflow before discovery.

Each package's discovered root names are sorted and assigned round-robin. Each
worker invokes every discovered package with an escaped, anchored regex containing
only that package's assigned roots. A package with no assigned roots is built with
explicit `-run '^$'`, never an omitted filter. All-package build coverage is repeated
and disclosed, not counted as test execution. Package-level no-test skips remain
distinct from test/subtest skips; a test-bearing package may not skip even when its
assigned root subset is empty. New roots enter the next discovery automatically.

The stable `minimal-contracts / native-qualified` aggregate downloads all 24
artifacts and reruns the receipt checker through the same entrypoint's `--aggregate`
mode. It requires the exact candidate commit, all expected OS/shard indices,
identical per-OS source and discovery catalogs, actual command receipts and raw Go
starts/terminals, exact disjoint root union, all package builds, Python summaries,
and the native export receipt. Missing, duplicate, unknown, skipped or failed work
fails qualification; successful job status alone is insufficient. Clean tracked CI
source is hashed before generation. The aggregate independently enumerates the exact
commit with `git ls-tree` and hashes each `git show REV:path` byte payload. It requires
all worker source paths/digests, Go-source views and qualification-source views to
match those bytes, not merely one another. Both worker and aggregate checkout steps
set `core.autocrlf=false` and `core.eol=lf` before checkout on every OS; the checker
performs no text or binary newline transformation. Dirty or nonidentical aggregate
checkout bytes fail. These Git settings are confined to hosted job environments.

Local archive verification must explicitly provide an independent source directory:

```sh
python3 scripts/check_native_contracts.py --aggregate /outside/artifacts \
  --shard-count 8 --expect-platform darwin --include-untracked-go \
  --expected-source-root /trusted/candidate/source
```

The explicit local source root is forbidden in CI, must be outside the artifact
set, and cannot claim a Git revision. It is an input trusted by the caller, never
a path selected from worker reports. Local archive custody stays separately labeled.

Every top-level numbered command is required, uniquely owned and checked against
the fixed runner sequence, including Git, Python identity, provider version, native
Go environment, dependencies, platformguard, binary resolver and fresh build. No
unreferenced failed/successful command or orphan stream is ignored. Full interpreter
paths and argument lists are checked; workflow must precede discovery and tests.
Each Go package stream is validated independently against its package assignment
before union. The freshly built binary is retained inside the native artifact and
rehash-bound to the native export receipt; artifacts therefore include that binary.

Only the current `evidence/native/run-*` prefix is canonicalized. Generated packages
and roots remain in discovery. Before discovery, generated Go bytes are recursively
copied into `_discovery-go`, a directory Go excludes from `./...` but artifact upload
retains. Its complete file inventory must equal the manifest and the generated
package Dir/GoFiles/CgoFiles/TestGoFiles/XTestGoFiles/ignored-Go inventory from raw
`go list` evidence. Additional fixtures created by tests have a separate final
manifest; they do not silently enlarge or shrink the discovery denominator. Native
fixture JSON remains per-run evidence, not a byte-equality claim across workers.

Existing hosted toolchain/provider installation and module download remain explicit
prerequisite provisioning; local runtime remains offline. Repository policy must
require the aggregate; this patch does not configure branch protection. Any current
test failure or skip must keep CI red. Eight shards are a measured-runtime
response, not a demonstrated deadline guarantee; hosted qualification remains DRAFT.
See the required-test coverage ledger for the retained Windows timing limits.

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
upload step; sharded native evidence now includes the built CLI for digest checking. Counts and raw records, not exit zero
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
