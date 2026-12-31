# Native qualification (experimental)

This is qualification wiring, not a claim that hosted Linux, macOS, or Windows
has passed. Hosted status must be checked against the exact pushed revision; it is
not established by local support tests or this document. MCP is excluded. Require
the stable `minimal-contracts / native-qualified` aggregate through repository
policy. It depends on the entire native matrix and fails unless that matrix's
result is `success`; failed, cancelled, skipped and unknown results cannot qualify.
A lane's success is never full qualification. This change does not configure
branch protection; the parent/repository owner must require the aggregate.

## Same local and CI commands

Prerequisites: Python 3.12+, Git, Go 1.27.4, cached candidate module dependencies,
and installed gopls v0.23.0. Set `MINIMAL_LIVE_GOPLS` to its absolute executable path.
From the candidate checkout, all three operating systems run:

```
python -m unittest discover -s scripts -p test_native_contracts.py -v
python -m unittest discover -s tests/e2e -p "test_*.py" -v
python scripts/check_native_contracts.py
```

The compatibility command `python scripts/check_checkpoint.py` calls the same
owner with the same arguments; it is not another test implementation. The main
owner holds `PACKAGES`, `TEST_NAMES`, `TEST_PATTERN`, `PORTABLE_REGRESSION_ROOTS`,
and `LIVE_TEST`; it does not parse another runner's source. The 19 added
package/test tuples are declared once in `PORTABLE_REGRESSION_ROOTS`, from which
their selected names are derived. The current explicit selection is 214 non-live
test names and 221 package-qualified non-live roots in nineteen packages, with
`LIVE_TEST` separate: 222 roots per OS, 666 across three OS worker sets. Names shared
by packages (capture lifecycle and replay) produce distinct package-qualified roots.
The previous selection was 195 names, 202 qualified non-live roots in seventeen
packages, or 203 including live per OS and 609 across three OS worker sets.
These are selection counts, not observed native passes.

The six existing non-live process shards retain their prior memberships; the added
tuples are removed **before** applying these rules:

- `core`: all packages except `inventory` and `cmd/lsp-trace`, preserving package order;
- `cli-a`, `cli-b`: sorted CLI package-qualified roots, alternating even/odd positions;
- `inventory-submission`: exactly inventory's `TestSubmissionOperation`;
- `inventory-a`, `inventory-b`: remaining sorted inventory roots, alternating positions.

The appended `portable-regressions` shard runs exactly the 19 added tuples in seven
packages. `internal/testgit` and `internal/sourceposition` are appended to the global
package list; the original seventeen keep their order. Every lane, including `live`,
requires the discovered tuples bearing an added name to equal the explicit manifest:
missing roots, a name moved to another package, and an extra same-name package binding
fail before test execution. The existing nonempty-package and global name checks remain.

The partition must be disjoint and cover global discovery exactly, including
same-named roots in different packages. Each shard uses its exact escaped, anchored
root selector, `-count=1`, and explicit `-timeout=10m`, with unchanged
run/pass/package/no-skip validation. Empty groups are omitted for `all`; explicitly
requesting an empty shard fails. This is process partitioning, not faster assertions.

`--lane` accepts only `all` (default), those six shard names, `portable-regressions`,
or `live`. Unknown lanes
and `--lane live --offline-only` fail before evidence creation or subprocess launch.
Every lane retains global native-target, dependency, source custody, pinned provider,
platformguard, fresh-build and all-package discovery checks (the explicit local
offline exception still omits provider/live requirements). Non-live lanes run only
their selected shard; `live` runs the existing live Go root followed by the Python
e2e workflow. The regression lane runs neither the live Go root nor the Python
workflow. Local `all` runs the six existing nonempty shards and the regression shard
once each sequentially, then that same live sequence; `all --offline-only` retains
the existing partial local semantics.

CI runs the three OS values crossed with eight lanes: 24 independent workers, each
with the existing 20-minute job budget and `fail-fast: false`. Automatic push and PR
triggers, manual dispatch, both Python preflight stages and always-upload evidence
remain. The actual workflow owner is `.github/workflows/minimal-contracts.yml`.
The original 21 workers remain; the parent-approved addition appends one regression
worker per OS. Artifact names include OS and lane. The aggregate depends on all 24
workers, not a single lane or only the live workers. No product-fixture,
process-manager or thread-pool change is made.

### Added portable and range coverage

Nine runnable portable roots are selected: `internal/testgit`'s `TestForwarding`
and `TestWaitOwnershipObservation`; `internal/capturegit`'s
`TestReadScopePriorPolicyCompatibility`, `TestReadScopeConcurrent`, and
`TestReadScopeActiveCancellation`; inventory's `TestReadLifetimeOwnership`,
`TestReadLifetimeContextBoundary`, and `TestReadLifetimePairedMetrics`; and
`cmd/lsp-trace`'s `TestInventoryClaimRawNormalization`.

Ten range roots are selected: `internal/sourceposition`'s `TestNestedExtent`;
census's `TestCaptureSymbolsNestedIdentity`, `TestCaptureSymbolsCorrelationRepeatedGroups`,
and `TestCaptureSymbolsEncoding`; structure's `TestCaptureNestedObservedExtents`,
`TestCaptureNestedProjectionPermutations`, `TestCaptureCrossingObservedExtents`, and
`TestCaptureNestedVersionRevalidation`; and inventory's
`TestCaptureNestedInventoryReading` and `TestCaptureNestedOldPolicyCursor`.
All package identities use the `lsp-trace/` module prefix in the manifest.

**Held comparison: one of ten portable roots remains uncovered.**
`TestInventoryReadLifetimeNative` is deliberately not selected. It is opt-in and
needs `INVENTORY_LIFETIME_CANDIDATE` and `INVENTORY_LIFETIME_BASELINE` with an exact
native-binary provenance contract that is not established here. Missing inputs
cause a skip, which this runner rejects; supplying the candidate as both inputs
cannot establish the required strict Git-cost reduction. No arbitrary ancestor
binary, baseline build, test weakening, or substitution is introduced. Thus this
increment selects nine of ten portable roots plus all ten range roots, not the
held native comparison.

Python support tests use mocked discovery/execution to check each added tuple's
missing/misplaced/duplicate discovery, execution failures, receipt boundaries,
unchanged old partitioning and the 24-worker aggregate. They do not execute these
native roots and are not native or hosted qualification. Timing sufficiency and
three-OS runtime behavior remain unqualified until the exact revision runs in CI.

Splitting work does not prove the budgets sufficient and does not increase any
non-live process timeout. In historical Windows run `52638072698`, the inventory
package reached 600.048 seconds while the latest reported subtest took about one
second; that observation did not establish an assertion failure. The parent also
reported a Windows single describe taking 9m26s; product performance investigation
is separate. Current hosted qualification and timing sufficiency remain unknown.

The independent capture additions are `TestCaptureCapabilityMatrix`,
`TestCaptureMethodOutcomes`, `TestCaptureExplicitPositions`, `TestCaptureStrictReplay`,
`TestCaptureLifecycle`, `TestCaptureCLI`, `TestCaptureObservedInitialization`, and
`TestCaptureRepair`, `TestCaptureExact`, and `TestCaptureQualification`. Exact-key
protocol authority, case-distinct opaque extensions, wrapped/joined stop custody,
and independently selectable governing assertions supplement the original families.
The repair root exercises source-root/pruning correspondence,
error/result exclusion, unstarted initialization, typed local stops, committed-source
independence from source publication, protocol types/extensions and empty query-plan preflight.
Slice02 adds twelve roots: `TestCaptureGitAdmission`, `TestCaptureGitResolve`,
`TestCaptureGitObjectFormat`, `TestCaptureGitSelection`, `TestCaptureSource`,
`TestCaptureSourceIdentity`, `TestCaptureNoConfiguration`, `TestCaptureLanguageNeutral`,
`TestCaptureSourceCLI`, `TestCaptureSourceArguments`, `TestCaptureNoConfigSubsystem`,
and `TestCaptureNoAnalysisInput`; `internal/capturegit` is the sixteenth package.
Isolated Git fixtures cover tracked-clean gates, masking flags, committed selection,
SHA-1/SHA-256 Git identities, missing/corrupt objects, read-only boundaries and exact
ranges. Python source and arbitrary ignored/untracked configuration fixtures use the
same Git/range path with no Go executable on PATH. No configuration resolver,
environment recorder, analysis-input option or extra configuration storage is added.
The lexical no-config source guard is bounded, not proof of arbitrary program behavior.
Slice03 adds seven capture-reading roots for exact source/evidence parts, complete
stateless cursors, fresh dependencies, unavailable evidence, strict arguments and
fresh-process CLI replay. Existing formatter/splitter and inventory task-local
continuation tests remain regression controls; no task/candidate fence is removed.
The reading helper entrypoint is re-exec infrastructure, not a selected test root.
Slice08 adds six roots covering shared coordination decisions, retained-report
pair triage, strict report admission, fresh original custody, and independent
CLI-process recovery in both inventory and triage. The re-exec entrypoints are
infrastructure, not behavioral roots. Inventory retains its existing assignment, independent-review,
correction, task-local reading and admission regression roots. Triage acceptance
means a saved non-approving response, not approval of refactoring or source truth.
These tests do not create worktrees or exercise live linked-worktree layouts.
They use controlled framed fixtures/re-exec, never a real language server. A local
`--offline-only --include-untracked-go` result is development/offline evidence,
not full, live, tracked-only or hosted qualification. This includes the
seven parallel-reading/publication/packet-local roots and saved-operation recovery
(92 to 100), then `TestEmbeddedSkillCommand` (100 to 101). The latter checks canonical
embedded bytes, argument/output failures and the executable's production main under
an unrelated working directory, empty PATH and invalid config using controlled re-exec.
Nine operation-scoped delivery roots (101 to 110) cover single full admission,
public-read and dependency freshness, artifact refusal, cancellation, continuation
byte identity, current authority, claim persistence, immutable-input binding and
actual CLI delivery/export. Embedded-skill checks also pin nonredundant delivery and
staged-grouping procedures; these publication guards do not prove semantic reading
or actual context continuation.
Seven claim-bundle roots (110 to 117) cover describe/review delivery, output failures,
committed-request and publication retries, grouping/no-work lifecycle, and preflight
nonmutation. Bundles reuse the returned View and preserve exact evidence bytes.
The same seven roots also cover optional claim `--size`: unchanged author/review
defaults, positive explicit part counts, strict preclaim parsing, same-request sized
replay and publication recovery, selection-copy isolation, one-read delivery,
export/continuation bindings and truthful nonpacket dispositions. No new roots.
One submission-operation root (117 to 118) covers differential describe/review,
revision/correction and grouping, full-admission counts, fresh acquisition/partition
and every resolved object, selected sources/context, strict deep state binding,
public Submit freshness, one-shot concurrency/failure/duplicates, save rollback and
pre/postcommit cancellation. Existing CLI receipt and workflow roots exercise
submit/respond delivery. Counts establish the eliminated second admission, not timing.
Three precise-selection roots (118 to 121) cover nil/null/empty presence, exact
selector cursor bindings, stable union before resolution, requested bytes and
fragment/status distinctions, fresh dependency refusal, separate candidate orientation,
native JSON/flag reads and bundles, terminal renderer honesty, exact executable
continuations, empty-companion export refusal and consumer guidance pins. Fixtures
are controlled; no real-inventory or timing claim follows.
Ten owned-adjacency roots (121 to 131) add `internal/retainedpath` and
`internal/acquisition`. Direct tests cover frozen byte-for-byte connect equivalence
(PathWork 23 on six nodes/seven edges/two targets), positive Incoming paths,
non-nil execution boundaries, cancellation/admission order, independent proof
before and after Search, forged group/occurrence witnesses, returned-occurrence
isolation, mutable ordinary APIs, and separate handles/connect invocations.
The frozen test-only oracle is bound to `a52e0704542c2523718be099d51eec8996ac1611`;
it does not call candidate search/proof/indexing helpers. Value types, Budget.Tick
and PathInput are shared unchanged contracts, not independent oracle coverage.

`TestOwnedAdjacencyOverlay` runs from the ordinary test selector. Its small Go
child driver reads the current maintained sources and fails closed unless each
instrumentation seam has exactly one match. It writes only to `t.TempDir`, uses
Go overlays, and selects only a generated child test under an explicit child
sentinel (the driver refuses recursive execution). One overlay counts actual
Indexes entries: the frozen baseline constructs four pairs and connect constructs
one. The other initializes the actual connect-local budget to MaxInt-1 after
budget selection, then checks the actual overflow error, MaxInt usage, target
work 1/0, and empty incomplete witnesses. No production counters, hooks, or cached
proof conclusions are introduced. Child Go commands are offline and bounded;
Go's executable lookup and filepath APIs avoid platform-specific shell commands.
The overlay children are normal builds, including when the outer test uses race
instrumentation; direct package race tests exercise the uninstrumented code.

OwnedPaths requires sequential exclusive ownership of transferred inputs and is
scoped to one connect. These synthetic guards do not establish concurrent-handle
safety, arbitrary mutation safety, exhaustive equal-key unstable-sort permutations,
exact wall-time deadline equivalence, or new performance measurements. Instrumented
constructor counts are not proof of uninstrumented semantics; direct tests supply
the separate semantic checks. The cache does not span connects or commands.
Six targeted-grouping roots (131 to 137) cover exact proposal/review claims,
current eligibility and author exclusion, rejection nonmutation, immutable retry
bindings, ordinary-versus-targeted arbitration, release/cancel and historical-prefix
admission, CLI claim bundles/submissions/reopen, and writer-guard output lifetime.
The existing correction root now covers ordinary and targeted claims at both grouping
stages; existing skill/help roots pin the new capability and current binding rules.
Targeted grouping uses existing snapshot format 5 and unchanged fields; no migration
is added.
The native current-author exclusion and stronger procedural all-contributor rule are
unchanged. These controlled tests do not exercise ACTIVE or establish semantic review.

The selector unit test pins membership and the actual changed count.
`internal/readablejson` and `internal/inventoryreading` remain selected packages.
The optional saved-artifact tests `TestRetainedInput`, `TestOfflineBlockedCommunity`
and `TestOfflineTableAssignmentWindows` are not default qualification roots.
`TestConsumerCodecBridge` deliberately needs file arguments and is not a no-skip
root; its package is built and exercised by the Python support tests instead.

`TestRetainedInput` remains unchanged and opt-in via `LSP_TRACE_READABLE_INPUT`;
it skips when that external artifact is absent. Parent disposition excludes it
from the default selector. Skip rejection remains unchanged. Selector unit checks
do not constitute a full native pass.

Local commands never install/download. The Python readable support stage requires
Go and cached module dependencies: `prepare_bridge` fresh-builds the native Go
consumer test binary, not a Python codec. Each qualification entry call ignores
inherited `MINIMAL_READABLE_BRIDGE`, enforces the offline variables below, clears
GORACE, and validates native GOOS/GOARCH before building. The shared native helper
supplies GOEXE and removes stale selected output; there is no OS-name branch.
Only after a successful build is its absolute path passed to child actors. Actors
use `codec_bytes` with that path after PATH removal; they do not call
`prepare_bridge` again. Unit tests mock hostile environment/override/native suffix
and ordering cases; the current-carrier support tests also build and exercise the
real bridge. These are not hosted or live-provider qualification claims.

Hosted prerequisite setup explicitly installs the pinned toolchain/provider and
module dependencies before crossing the offline qualification boundary.

Default `all` mode requires the exact `golang.org/x/tools/gopls v0.23.0` version
output, the instrumented live Go test, and the external CLI workflow. Each CI lane
also requires that provider/version check, even when it runs only non-live roots. Missing providers,
nonzero exits, absent/extra selected test roots, zero roots, missing package passes,
malformed JSON/events, and any skipped or failed test/subtest fail qualification.

`--offline-only` is a deliberate local partial check: custody, guard, build and
named non-live tests run, but neither live workflow runs. Its status is
`offline-only-passed-NOT-FULL-QUALIFICATION`, never a full pass. An optional local
`--include-untracked-go` flag passes every on-disk Go file to the guard, including
ignored Go; a live result with this flag is labeled development-only, not tracked
qualification. GitHub Actions rejects either flag for every lane. A successful
single lane is labeled `lane-passed-NOT-FULL-QUALIFICATION` (or the offline-only
partial label), never `passed`; only tracked `all` with live completion retains the
local `passed` status. No CI case becomes compile-only.

The snapshot open-reader tests assert portable publication behavior rather than
branching on runtime OS: either replacement succeeds with the old descriptor coherent,
or a rename failure leaves persisted/in-memory state unchanged and a retry succeeds
after readers close. No test exemption or weakened guard is used. Hosted Windows
execution is still required; local tests or cross-compilation do not establish it.
The correction/restart fixtures prove native CLI mechanics with stable workers and
saved exact responses, not actual model restart or an autonomous savant grouping trial.

## Custody, target and executable

Default platformguard uses the complete Git-tracked Go set without explicit-file
bypass. A separate disk-versus-index comparison rejects all untracked Go,
including ignored extraction/evidence Go. Stage admitted files and move generated
Go outside the checkout before the final default gate. Source links, replacement
modules/directives, wrong GOMOD and local dependencies escaping the checkout fail.
`go list -deps -test -json` includes the named test consumers.

Build/runtime use GOPROXY=off, GOSUMDB=off, GOTOOLCHAIN=local, GOWORK=off,
GOTELEMETRY=off, GOPACKAGESDRIVER=off, GOFLAGS=-mod=readonly, and GOENV=off.
Inherited GOOS/GOARCH are retained and compared to GOHOSTOS/GOHOSTARCH: mismatches
fail, rather than being silently erased or accepted as cross-compilation.

`tests/e2e/workflow_binary.py` is the single resolver/fresh-build helper. It queries
GOEXE, checks target/host agreement, and chooses the absolute
`evidence/('lsp-trace' + GOEXE)` path outside the evidence run directory. Stale
output is removed before build. The owner ignores inherited binary overrides,
exports its selected `MINIMAL_CLI_BINARY`, and passes it unchanged to the e2e
harness and actors before PATH becomes empty. Direct harness use resolves a native
path unless explicitly given an absolute already-built binary. Suffix unit tests
are contracts, not three-OS runtime qualification.

## Assignment text and bounded file display

Assignment text headers are presentation aids, not a second transport. Content
pages retain root context and task/section identity but do not repeat every
member ID or every complete record span. The mandatory manifest and native index
retain exact membership; `inventory read` with the same Packet selection returns
complete `Packet.Members` and `Packet.Parts[].Records` JSON. Boundary continuation
headers remain visible. All Content bytes, dictionary definitions, schema columns,
shared values, nested rows, executions and fields must still be read across every
required part. A middle window alone is not self-contained evidence.

`--size 1` bounds native parts, not display bytes. Headers and terminal escaping
can exceed a tool's 50,000-byte window even for one 16,384-byte part. Five saved
offline first/middle/root/member Views measured below that display ceiling after
the economical-header repair; this is not a universal bound or current Owner
admission. Saved format-3 data remains unsupported and is not reopened/migrated.

When fit is unknown, fetch directly to a new file, without passing its full stdout
through the display tool (substitute exact current bindings and selection):

```sh
lsp-trace inventory assignment DIRECTORY RUN TASK REV EVIDENCE KIND --size 1 > assignment.txt
lsp-trace inventory read DIRECTORY RUN selection.json > assignment.json
```

Keep the full files. For a deterministic bounded display, read one consecutive
4,096-character window at a time, incrementing WINDOW from 0 until EOF. This is
local file viewing, not another native pagination scheme. UTF-8 windows are at
most 16,384 content bytes; use a fresh output file so offsets cannot mix revisions.
The example preserves LF/TAB and long lines, never clips an oversized line:

```sh
python3 -c 'import sys
with open(sys.argv[1], encoding="utf-8", newline="") as f:
    for _ in range(int(sys.argv[2])):
        f.read(4096)
    text = f.read(4096)
sys.stdout.buffer.write(text.encode("utf-8"))' assignment.txt WINDOW
```

An empty window ends this file, not the assignment: follow the native Page.Next
with the identical selection for every later part. The JSON view, not escaped
text or its headers, supplies exact raw bytes and full span metadata. Do not treat
file creation, a prefix, or measured display fit as a reading/semantic receipt.

## Raw evidence and fixture limits

Every admitted runner attempt creates a unique `evidence/native/run-*` directory,
including failed attempts; repeated invocations do not require deleting old evidence.
Invalid options have no evidence directory. Initial `status.json` is persisted before
the first command, with `started`, lane, mode and empty planned/validated roots.
Later status retains revision, dirty diff/status, qualification-file hashes, native
toolchain, provider identity and binary digest. Global `discovered_roots` are distinct
from lane `planned_roots`, `validated_roots` and `completed_shards`. The compatibility
`selected_roots` field contains only validated roots, never a planned success claim.
Shard completions and live-Go completion are persisted before proceeding; a passed
Go root with a failed/pending Python workflow is not a successful live lane.

Before each launch, numbered receipts record argv, cwd, `status: started` and
`returncode: null`, and both raw `.stdout`/`.stderr` files exist. Binary file handles
are passed directly to the child, rather than PIPEs buffered until return. Receipt
updates use same-directory atomic replacement. Already-written raw bytes remain
available during a blocked command or runner kill; a `started` receipt or null return
code means completion is unknown, never success. An ordinary launch/timeout/capture
error is recorded explicitly. Returned nonzero codes survive checked exceptions;
decoding errors retain the actual code and raw output. Final persistence failures
must not replace an earlier command exception.

The recorder supports separate PIPE capture and `capture_output=True`, binary and
text results, encoding/error/newline semantics, input and checked exits; incompatible
stream destinations or conflicting capture/text options are rejected, not silently
rewritten. Raw evidence is not clipped or decoded/re-encoded. Returning full
CompletedProcess streams still requires memory proportional to output after exit;
there is no output quota, streaming framework or assertion that arbitrary output
fits disk/memory. This protects emitted bytes, not data buffered inside a child,
power-loss durability, unobserved grandchildren, or delivery after runner/disk loss.
CI always uploads `evidence/native/` when Actions can execute the upload step, even
after failure, using distinct OS+lane names; a hard runner loss can prevent upload.
The built executable is not uploaded.

The owner launches the real `tests/e2e/workflow_cli.py` with `sys.executable` as a
subprocess. No runpy or subprocess monkeypatch is used. The harness and each actor
use `workflow_receipts.py` to preserve their own raw child stdout/stderr bytes,
stdin when present, argv, cwd and status, including expected failures. The parent's
capture covers only its immediate Python child. Actor receipts are separately
attributable; they are not inferred from a parent's stdout log. Assertions and
actor evidence summaries remain in `workflow/workflow-cli.txt`.

The sole e2e implementation uses isolated disposable Go fixtures outside the
checkout, real census, provider/source-free replay, exact selected bytes, paging,
relationship distinctions, rejection/correction/grouping, and missing/corrupt
object controls. Separate deterministic actor processes read their own packets.
Their claims/approvals are controlled examples, **not genuine semantic acceptance
of arbitrary repositories**, completeness, or arbitrary-LSP support.

Historical native reports in a separate qualification worktree, and earlier
expansion logs, qualify only their recorded artifacts. They are not current
candidate evidence and are not copied or rewritten here. Combined staged/live
qualification is deferred to the parent's final gate; hosted results remain
pending. This consolidation does not run a full suite, race suite, stress test,
provider installation, or another live loop.
