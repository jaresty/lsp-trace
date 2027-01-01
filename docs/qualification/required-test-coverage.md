# Required-test coverage ledger

## Governing disposition

All tests are required. The previous selected-root/lane contract is superseded by
one full entrypoint. The latest explicit owner decision retires exactly two
frozen dataset-specific proof roots and their exclusive helper, rather than
moving them to an optional suite or requiring a historical bundle. Product
requirements remain covered by existing current capture-v3 guards, with the three
narrow independent-oracle strengthenings below. The current-native comparison and
separate current paired-cost guards remain required. No tag, test allowlist,
optional target or production legacy adapter is introduced. Local verification
does not establish hosted qualification; see `historical-replay-transition.md`.

The repair input is engineering HEAD
`f4a77f7ab6299c8d2e6e2d3d5c66608458842c53` plus reviewed selected-stream patch
SHA256 `e35b34677d51bfe31b5bec93d64f8eb7900f7389b9f9837058463dc848ba3926`.
The source assertion map's sections 1–7 and full-runner contract govern this change;
its proposed historical splits were explicitly rejected.

## Seven repaired roots

| Root / source seam | Retained or strengthened assertion; fixture change |
|---|---|
| `TestCensusCleanupFailureAndCancellation`, `inventory/census_owner_test.go` | All legacy census capture/reopen, failed/canceled structure/inventory refusal and rewritten-manifest rejection remain. Only refactoring receives its own real `CaptureIndependent` fixture. Cleanup error is injected before `Finish`; outer capture cancellation occurs before `Finish`, with completed provider cleanup independently owned so final Git checks preserve qualified sources. The fixture verifies injected error, terminal/evidence and fresh `InspectCapture`; a completed positive report and nonempty terminal pairs prevent vacuous checks. Both terminals must remain `PARTIAL`, unscored and unadmitted. |
| `TestIndependentDependencyFreshness`, `inventory/independent_admission_test.go` | Legacy census/structure assertions and missing/changed/length/identity mutations remain. Modern analysis has an independent positive capture. Its actual immutable `CaptureCarrier.State` identity is decoded and targeted; fresh inspect, projection and analysis each must hit that identity and refuse. Unwrapped analysis succeeds after every mutation. |
| `TestSelectedCapacity`, `internal/capturegit/selected_stream_test.go` | Always constructs 5,989 native Git bindings and requires successful preload, exact count, every requested key and exact empty payload. The same always-running test measures the old aggregate launch, records start/wait outcomes, and bounds/waits that diagnostic process. Host-specific argument capacity is not a universal product failure requirement. No separate optional diagnostic target. |
| `TestConsumerCodecBridge`, `internal/inventoryconsumer/codec_bridge_test.go` | Explicit Python IPC operation names and file protocol remain. With no IPC environment, the same error-returning file helper performs real build/restore and typed-detail restore, comparing canonical bytes with Unicode, escaping, nested data and a large integer lexeme. Malformed representation, bad detail version, unknown/missing operation, equal paths and incomplete paths refuse without changing input/output. Genuine Python native bridge tests still execute. |
| `TestRetainedInput`, `internal/readablejson/compact_test.go` | Existing exact Build/Restore comparison remains. `workflow_cli.py` exports native-codec-restored canonical root bytes only after complete membership/digest/length checks. Runner verifies nonempty bytes and generation receipt and supplies `LSP_TRACE_READABLE_INPUT`. Missing standalone setup is fatal, not a skip. No frozen provenance is invented. |
| `TestLiveCensusRetainedWorkflow`, `cmd/lsp-trace/workflow_test.go` | All real Git/gopls capture, native partition/reading, cleanup, missing/corrupt carrier/object, offline replay and residue checks remain. Runner resolves installed absolute gopls and pins v0.23.0; no installation or controlled-provider substitute. Missing standalone setup is fatal. |
| `TestTriageReviewNativeLifecycle`, `cmd/lsp-trace/refactoring_review_process_test.go` | Full fresh-process lifecycle, exact retained bytes/history, self-review rejection, pending-correction visibility and missing-source/report behavior remain. The runner injects the freshly built candidate as both binary variables; controlled-peer qualification is not live-provider qualification. Missing standalone setup is fatal. |

## Exact retirement and retained current assertions

| Disposition | Scope and evidence |
|---|---|
| Retired: `inventory.TestOfflineBlockedCommunity` | Only the historical format-3 dataset proof: run `db0fb5ed8708f7dc0865a20bb35c50df`, frozen snapshot/manifest pins, exact 7,192,154-byte dependency document and linked 657-part/104-body reconstruction. `inventory/offline_compact_test.go` and its exclusively called `offline_table_reading_test.go` helper are removed. No shared current helper is removed. |
| Retired: `main.TestOfflineTableAssignmentWindows` | Only the five saved historical Views, one-part shape and measured window fit. The other two test bodies in `inventory_table_reading_test.go` remain byte-identical. |
| Preserved historical evidence | Original source in Git, exact pins and prior replay receipts in `historical-replay-transition.md`. The dataset was actually replayed previously; that is not a new current regression guarantee. No historical suite has been moved to optional execution, and no old archive/binary/source fixture bundle is required. |
| Required: `TestInventoryReadLifetimeNative` | Fresh current binary, full native first-claim/retry/continuation/explicit-selection stdout parity; only direct initial Assignment.ID/Nonce normalization. Exact retry identity and fixture-owned selected body, positive Git calls in every operation and claimed-snapshot nonmutation. |
| Required: `TestReadLifetimePairedMetrics` | Separate current ordinary/scoped paths, strictly fewer Git calls in EACH mode, exact Views/cursors and cleanup. Observed 28→9 per mode is not a paired-native cost benchmark; native current operations separately observed positive counts. |

## Existing current coverage, with three strengthened oracles

| Guarantee | Mandatory guard and independent basis |
|---|---|
| Ordered members/roots, descriptors, manifest, all sections and exact bytes | `TestCurrentFormatOfflineConsumer`, `TestTablePacketCompleteOriginals`: genuine retained capture with controlled provider and real Git; full ordered membership, nonroot bodies, metadata and `6+2*members` current section denominator. |
| **Strengthened ordered dependencies** | `TestCurrentFormatOfflineConsumer` independently derives typed `CaptureUnits`, `CaptureRoots`, `RelationshipAvailability` and `SymbolAvailability` from `structure.DeriveCapture` on the captured reference, preserving upstream order and selecting exact endpoint/root membership. Nonempty fixture checks and typed equality precede exact serialization comparison. Expected values never call `groupContext`. |
| **Strengthened large-body oracle** | `TestPreciseSelectionEvidence/fragments-and-status` compares `reader.body` to the independently constructed `func a() { /*` + 1,700 repetitions of `λ captured bytes ` + `*/ }` fixture literal, then retains that expected byte slice for contiguous offsets, total, digest and multi-fragment reassembly. A consistently corrupted reader and fragment stream must fail. |
| **Strengthened capture-derived terminal content** | `TestInventoryPreciseSelection/terminal-render-and-bundle` requires actual terminal output to contain the exact terminal-safe escaped native part from the captured View, for selected member and root metadata; no invented/reserialized View oracle. Existing exact JSON/binary export and no-false-promise guards remain. |
| Unicode, multiline, row boundaries, continuation and overflow | Unchanged `TestTableAssignmentRows`, `TestAssignmentEconomicalMetadata` and `TestReadingRowsAndContinuations`; exact content, no raw ESC, View nonmutation and complete file-first fallback. The overflow case intentionally exceeds 50 KB; no universal display-size promise. |
| Exact captured extents and native body oracle | `TestCaptureNestedInventoryReading` literal bodies/identifier; real gopls/native external `workflow_partition.check_packet` compares complete native bodies to fixture-owned `EXPECTED_BODIES`. |
| Unknown, unavailable and empty distinctions | Existing `TestPreciseSelectionEvidence`, `TestPreciseSelection`, `TestSourceFirstPresentation` and external unknown-member refusal; unavailable companions are controlled injection, zero-width/identifier ranges genuinely captured. No unavailable/unknown state is silently empty. |
| Nonmutation and current lifecycle | `TestGroupedDescribeWorkflow`, `TestCaptureNestedInventoryReading`, `TestSourceFirstPresentation`, `TestInventoryWorkCLI` preserve named retained acquisition/snapshot/claim observations. This does not claim an exhaustive byte census of all Git/storage files. |

The historical retirement changed 423−2=421 roots. The separately reviewed native
literal-path portability fixture adds one guard; the partition change adds no Go
roots. The runner discovers its actual denominator rather than trusting arithmetic.
All remaining Go, Python and real-workflow checks remain mandatory.

## Runner guard transition mapping

| Previous guard concern | New committed guard / preserved coverage |
|---|---|
| Named root/package selector membership, exact old cardinality, added regression tuple manifests, capture selector generated methods | `FullSuiteContracts` exercises unfiltered native discovery across arbitrary/new packages, duplicate names in different packages, Example and Fuzz roots; every discovered binding must have one run and terminal. Only the two explicitly authorized dataset roots above are retired. Current counts come from discovery, not stale constants. |
| Six/seven shards, alternation, additive lane membership, regex anchoring and empty-lane refusal | The default retains exact `go test -json -count=1 -timeout=10m ./...`; old selection options/constants remain refused/absent. CI partitions the entire dynamic discovery with generic index/count flags, package-local exact regexes and explicit build-only commands. No root register or allowlist exists. |
| Missing/misplaced/duplicate roots, malformed events, skipped/failed subtests, missing package passes | Each arbitrary discovered tuple is faulted independently; run/terminal omissions, duplicates, wrong packages, unknown roots/actions, bad output, build failure, unfinished subtests and package failures are rejected. No-test package skips require an empty discovered root set. Full failure counts persist before the runner raises. |
| Every lane's provider/native/custody/build/discovery preflight | `MainContracts` exercises those same refusal classes for the single entrypoint. Genuine installed provider version and digest, full dependency custody, target/host match, fresh shared binary and source guards remain. |
| Live Go followed by Python workflow | Workflow is required before Go to generate the native fixture; discovery follows generation so new evidence packages cannot escape accounting. Go live and triage roots execute inside the one full command. Python failure does not suppress Go. |
| CI Python preflight wrapper propagation/raw receipts | Both discoveries and the real workflow move inside the runner, with durable `Recorder.capture` receipts. Empty Python suites, skips, expected failures and nonzero exits cannot qualify. Main guards assert all stages and continued Go execution after Python/fixture failures. |
| 24-worker matrix and aggregate | Eight dynamic partitions per OS (24 workers), same full-setup entrypoint; unchanged budgets/provisioning, always-upload evidence, and raw-receipt exact union verification in addition to matrix-result rejection. |
| Raw bytes, started receipts, encoding/newlines, input/check semantics, launch/timeout/decoding failure, primary-error preservation, large output, live blocked child evidence, native resolver capture | The entire `DurableRecorderContracts` class is retained unchanged. Main-status failure preservation and unrelated-CWD e2e import/refusal checks also remain. |

## Automatic exhaustive partition qualification — DRAFT

Input: `b8384e6e4906f51a574de1e90023498abce98c83` plus separate portability patch
SHA256 `7345cdbc3b802e0d277eb867a8e2c90702498f6f9de8547fd55f5eb0abbce5b0`.
No production behavior changes. Eight package-local sorted-root round-robin shards
per OS are a bounded response to measured native Windows cumulative runtime, not
an optional suite, hand-maintained partition, OS exception or timeout increase.

Retained hosted run `53116075160`, attempt 1, is incomplete on Windows: census
completed 44 roots totaling 574.85s and CLI completed 42 totaling 589.74s before
10-minute package alarms. The 20-minute job cancellation prevented the complete
inventory tail from executing. The interrupted census root was 25s old in native
Git process wait, and CLI coordination was 10s old in its child wait; these stacks
do not establish deadlock. The existing diagnosis and raw events remain external
under `lsp-trace-recovery-_prtiepf/hosted-53116075160-attempt1`.

Completed cohorts alone cannot predict the unobserved tail or maximum unobserved
root. Package-local round-robin reduces accumulated package work but does not split
an individual root, promise a balanced runtime, or guarantee the 20-minute job cap.
Every shard repeats prerequisite/workflow/Python overhead and all package builds.
Real Linux/macOS/Windows receipts and all 24 artifacts with per-OS unions are still required
before hosted qualification. Local archive verification must not be relabeled as
hosted success. Exact local counts, timing projections and source hashes belong in
the external delivery report, so this DRAFT ledger does not presume a future result.

Committed `PartitionContracts` covers new-root inclusion, same names across packages,
Example/Fuzz seed selection with a real temporary Go module, exact root ownership,
empty build coverage, and synthetic worker mutations for missing/duplicate/extra
roots, raw terminals, missing shards/packages, catalogs/source/revision mismatch,
generated source custody, Python skips and malformed duplicate JSON action keys.
Portable ordering guards and the durable recorder class remain preserved.

### Aggregate acceptance repair (v2, still DRAFT)

Independent review of the four-shard candidate held aggregate acceptance: mutually
agreeing source hashes were not bound to expected Git objects (F1), raw failed or
missing prerequisites could be ignored (F2), and concatenation erased package
receipt/interpreter/order boundaries (F3). The prior local 422-root/2,817-descendant
execution remains supported; it is not retroactively invalidated or relabeled.

The v2 checker independently binds all source paths and bytes to the aggregate's
exact Git commit; CI checks out unconverted Git bytes uniformly on every OS. Local
archive checking instead requires an explicit trusted source root outside artifacts
and is forbidden from claiming CI custody. Go and qualification views must match
the independent source manifest. A retained recursive discovery snapshot is matched
against raw generated package file inventory; an empty source report cannot satisfy
a test-bearing generated package. Later fixture files remain separately recorded.

All top-level numbered records now belong to the fixed successful prerequisite,
Python, discovery and package sequence. Missing guards, failed commands, unowned
records and orphan streams refuse. Raw Python identity, full interpreter argv,
Go/native environment, dependency custody, provider version and fresh binary digest
are verified. Each package stdout is checked against its own command and assigned
roots before union; workflow-before-discovery ordering is mandatory in aggregation.
Committed `AggregateAcceptanceContracts` retains healthy controls and F1/F2/F3
counterexamples, including uniformly wrong hashes, path traversal, source-view and
snapshot omissions, prerequisite failures, unknown commands, binary corruption,
wrong interpreter, swapped streams and moved workflow receipts.

The actual retained Windows maximum root is provider `TestCaptureExact`: **330.16s**.
The CLI's 185.40s maximum is not the global maximum. Across all packages the 280
completed roots total 2,764.43s; 142 of the new 422 roots have no completed Windows
measurement. Sorted modulo-eight ownership gives observed shard sums
488.16/540.98/259.59/235.91/461.64/197.84/437.54/142.77 seconds, versus a four-shard
maximum of 949.80s. Eight is the smallest alternative evaluated with materially more
headroom, not proof that all smaller counts fail or that eight meets deadlines.
The indivisible maximum root, unmeasured tail, repeated workflow/Python setup,
53 package invocations per worker and changed contention still require hosted
qualification. The 10-minute package and 20-minute job limits remain unchanged.

## Prior verification (historical, not rewritten)

The external baseline was 423 roots: 413 pass, 2 fail, 8 skip. The first repaired
full Go execution reached all 423: 420 pass, 3 fail, 0 skip; all 2,814 subtests
passed. Python discoveries, genuine IPC, real workflow and platformguard passed.
That attempt also exposed discovery occurring before the workflow added a no-test
Go evidence package; the runner correctly refused the unexpected package. A new
ordering guard failed before the repair and passed after moving discovery behind
fixture generation. Raw evidence preserves the initial accounting failure rather
than recasting it as an accepted run.

The corrected local Darwin/arm64 Go 1.27.4 run discovered and accounted for 56
packages and all 423 roots: **420 pass, 3 fail, 0 skip**. All **2,814 subtests
passed**, with zero subtest skips. The 36 no-test package terminals are separately
accounted for (including generated evidence packages); they are not test skips.
The sole full Go command took 225.071 seconds by its first/last event timestamps
and exited 1 for exactly the three obligations above. Platformguard, all 29 script
unit tests, all 63 e2e support tests (including genuine IPC), real workflow and
native fixture validation passed. A focused run of all seven repaired roots also
passed. No timeout or build failure occurred, and budgets were not increased.
Final delivery records identify both full attempts and exact artifact hashes.
That prior run remains failed. It is not reclassified by the later retirement.

## Current delivery verification

The current external candidate starts from reviewed combined patch SHA256
`b601dd0eb0341fc76310fb27b338f28646d2345cd6439595fc74c0c187d1b651`,
not the continuation containing unwanted historical preparation. Its production
changes, seven repaired roots, checker duplicate-event fixes and native comparison
are retained. Independent source inspection confirms the narrow three-oracle gaps.

Three isolated production-path mutants were actually run: drop a selected capture
unit, corrupt the large reader body while fragments share the corruption, and omit
the terminal-rendered native part. Each fails its strengthened existing test; each
restored copy passes. Final source is never mutated for these negative controls.
The 2027-01-01 Darwin/arm64 local run completed one unfiltered
`go test -json -count=1 -timeout=10m ./...`: **421 discovered/attempted/passed roots,
0 failed, 0 skipped; 2,817 passed subtests, 0 failed, 0 skipped**. All 53 package
terminals are accounted for: 20 test packages and 33 no-test packages, including
the generated workflow package. No Fuzz or Example root was present in actual
discovery. No package or generated source was excluded. All **31 script tests**,
**63 e2e support tests**, genuine workflow, canonical native-section export and
zero-exemption platformguard passed. The three changed roots also passed bounded
race verification; no full race campaign was run.

Evidence: external delivery directory
`/Users/schwa/dev/lsp-trace-recovery-_prtiepf/externalminimal-zoer_v42`, full receipt
`src/evidence/native/run-udzje_2i/status.json`, raw Go `013.stdout`/`013.stderr`,
command `013.json`, Python/workflow `008.*`–`010.*`, fixture `native-root.json` and
its receipt, `command-timings.json`, `full-run-time.json`, `mutant-results.json`
and raw `logs/`. Full runner wall time was 276.557 seconds; the Go event span was
215.085 seconds. Go 1.27.4 and installed gopls v0.23.0 were used offline; timeout
budgets were not increased. The local archive custody flag selected no tests;
status is exactly `all-tests-passed-untracked-source`, not hosted qualification.

Current native operations observed positive 9/9 calls in each equivalent process;
separate current paired guards observed 28→9 in each mode. Full raw stdout parity
and fixture body assertions passed. These remain distinct guarantees.

Patch/custody hashes and clean replays are recorded in the external delivery
report. This ledger is ready for parent review, not a claim of parent acceptance,
engineering application, commit, push or hosted success.
