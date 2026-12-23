# Explicit final Reviewer publication recovery — v4 reference-plan checkpoint

**The authorized retained-run recovery and separate native Result read-back succeeded after independent review and an isolated real-size rehearsal.** The run advanced from spent Reviewer sequence 20 to Published sequence 21, preserving GroupDecision sequence 19 and the original Reviewer identity. The corrected catalog matched the reviewed bytes exactly. Of 306 pre-existing store files, only the run head changed; the other 305 remained byte-identical. Recovery used retained store objects, without protected original-source seal or provider access. Publication remains provisional, not feature acceptance or deployment authorization.

The implementation qualification sections below retain their original fixture-only scope. They are not, by themselves, evidence of the later real-size execution.

## Product goal and compatibility

Correctness, useful delivery and reference-based efficiency are the goals—not a guessed recovery allowance. Recovery uses the existing observational caller mechanism for verification and publication. There is no fixed byte allowance, attempt quota, internal 30-second operation deadline, or replacement verifier introduced to fit a cap. The caller controls context cancellation/deadline; the CLI follows explicit `os.Interrupt` where supported, context cancellation and protocol shutdown. SIGTERM now retains OS-default behavior, with no application cleanup guarantee. This deliberately supersedes the former SIGINT/SIGTERM promise; existing locks and crash-recovery rules are unchanged. Arithmetic overflow still refuses.

The recovery wire is **lsp-trace.reviewer-publication-recovery.v4**. v1/v2/v3 intents and requests are incompatible and refused unchanged. No migration or silent reinterpretation occurs. Binding output is **lsp-trace.reviewer-recovery-binding.v3**, and diagnostics are **lsp-trace.reviewer-recovery-diagnostic.v2**; historical schema files remain unchanged.

The canonical request fields, in order, are Binding, RecoveryID, Reason, Quiescence, Answer, AnswerSHA256, Corrected. BytesPerOperation and MaxOperations no longer exist and are rejected. Answer is base64 of the exact original reviewed bytes, never normalized or regenerated. Corrected names the already-existing exact catalog, never a replacement. See [native CLI contract](census-semantic-cli.md#explicit-final-reviewer-publication-repair).

## Authority and validation preserved

Only the existing exact-description-reviewed incremental portable discovery CLAIMED final Reviewer profile is supported. PreparedPartitionOwner and the other previously excluded cross-store/acquisition/stream profiles remain unsupported. No source acquisition or provider access is added.

Control admission validates the canonical request, exact current head identity, request/intent match and exclusive operation lock. A new intent records a requested transaction, **not successful semantic admission**. Its durable attempt begins before full dependency validation. Malformed/control-mismatched requests still produce no intent; semantic/dependency refusal may persist only intent/initialization-admission/attempt/failure observations, never alter original inputs, create a plan, advance the head or publish output. A wrong immutable request cannot be replaced by a later request.

Full verification retains historical acceptance, state/order, exact candidate/decision/raw history, approval-to-description identity, retained descriptions, proposed catalog, exact answer reapplication, immutable evidence, corrected-object equality, proposal view and semantic lineage. Dependency mismatch refuses. Context, observation overflow and accounting failures are not relabeled BINDING.

All parser, identifier, path, privacy, symlink/hardlink and pre-effect reference checks remain. Individual JSON payloads retain the decoder-derived 8 MiB bound; intent 512 KiB; request/head 128 KiB; ordinary control records 4 KiB. The frozen reference plan is bounded at 256 KiB (head plus five fixed-name references), not an aggregate bound on artifact bytes. Existing limited constructors and ordinary publication bounds retain their explicit contracts. These structural bounds are not logical-work quotas.

## Durable attempt/work accounting

- An immutable intent stores the exact request, original claimed-head bytes, original state reference and original-first-failure UNKNOWN qualification. It stores no prepaid credit.
- An append-only begin record (the retained filename prefix is debit) binds version, intent, preceding tip digest, operation, ordinal and previous acknowledged observation totals. It counts one attempt before payload work, not permission to skip verification.
- The fixed-size CAS tip references the current begin and optional acknowledged finish. It also retains the independent Plan acknowledgement.
- A finish record binds the attempt digest, observed logical bytes and RETURNED/FAILED outcome. Only a CAS-acknowledged finish contributes to ObservedOperations and ObservedBytes.
- Operations counts retained attempts; UnobservedOperations counts attempts without acknowledged finishes. ObservedBytes is the known sum of logical work requests from acknowledged finish observations—not actual bytes allocated, physical I/O, successful execution, a grant, or a claim that missing work was zero.
- Cancellation or process death leaves an unfinished attempt unobserved. A finish written before its tip acknowledgement remains unobserved if interrupted. No refunds or fabricated zero observations occur.
- A begin written before tip CAS is adopted as a distinct unobserved attempt before a new attempt starts; it is never silently reused.
- Ordinary access reads the fixed admission record, one tip, its current begin and optional finish, plus at most one immediately succeeding orphan begin. It does not scan historical attempts or a caller MaxOperations. Historical records remain available for a separate explicit audit; the current tip is a checkpoint, not an exhaustive historical audit.
- A missing/corrupt acknowledged begin, tip or finish refuses ACCOUNTING while admission exists. A malformed admission record always refuses; absence permits only exact first-prefix examination, never reconstruction of later accounting.

### Exact-prefix initialization protocol

While holding the existing per-run lock, persist: (1) immutable intent; (2) deterministic begin 1, bound to the intent; (3) exact tip 1 with no finish/plan; (4) immutable `admitted` record binding version, intent digest and first-begin digest. No semantic/payload verification or ledger advancement precedes admission. A new intent is forbidden if prior admission/tip/first-begin/plan controls already exist.

If admission is absent, an identical-request resume first verifies every present initialization control against this exact canonical prefix, including prefix ordering. Finish 1, begin 2, any plan or output prevents initialization. A malformed prefix is not repaired. Only missing suffix records may then be created. Actual subprocess exits after each of the four persistence points are tested. Resuming an existing intent retains begin 1 as unobserved and starts a distinct operation after admission: the resumed recovery plus Result report three attempts, two observed, one unknown. The bootstrap prefix represents one pending attempt; incomplete metadata repair is not reported as an observed semantic operation or known-zero work.

Once admission exists, missing tip is accounting loss, not permission to reset. If admission alone is deleted while the exact pending first prefix remains, that state is indistinguishable from the pre-admission cut: it may re-admit the same pending first attempt, retaining its unknown work, not zeroing counts. A finish, second begin, plan, advanced tip or output prevents this path. Partial deletion of progress controls cannot reset earlier totals. Admission is a private-store integrity marker, not authentication or semantic authority.

Original Used, Work, Packets, SemanticNS and deadlines remain frozen. The plan report retains its attempt-start accounting snapshot, verified against the exact referenced begin. Returned Result includes the current acknowledged finish totals. Later attempts never rewrite the immutable report or manifest.

## Publication, readback and crash safety

The independent CAS Plan acknowledgement still pins exact plan digest/length, intent, deterministic successor TaskID and complete head digest. A candidate is not authority. An acknowledged missing/changed plan cannot regenerate. Expected state ID **and Bytes** are checked before opening that target. Original catalog/report/manifest references are likewise checked before target reads.

The persisted plan binds five fixed-name content-addressed artifact references and the head's report/manifest references. Catalogs and the report reuse existing object custody; only the derived inventory projection needs a new blob. Materialized bytes are not serialized in the plan, and Report is not duplicated. Reopening checks artifact ID and Bytes against original state/review bindings and the manifest before opening each target; the independent plan acknowledgement pins the control's exact digest/length. Full semantic verification remains mandatory. The five exact artifacts and manifest publish through the existing owner. A fresh observational publication counter preserves deterministic manifest accounting, while its observed logical work is included in the attempt. Full readback and byte comparison remain mandatory. Partial, extra, wrong, linked or aliased output refuses untouched.

There is one normal Published successor, preserving GroupDecision → original Reviewer → Published lineage (including 19 → 20 → 21 when that is the original sequence). No READY reset, lease renewal, second Reviewer or original Submit replay occurs. Stable locks do not fence legacy binaries; quiescence is an unauthenticated operator attestation.

Task remains bounded metadata-only observation of intent/plan acknowledgement/receipt. It does not verify artifact integrity or start an attempt. Result starts an independently recorded attempt and fully verifies plan, historical dependencies, projection, manifest and output—even after a prior successful Result. Ordinary Read/Submit remain refused on recovered heads.

Public errors preserve cancellation, deadline, arithmetic overflow and accounting identity. Diagnostics remain sanitized and retry=false. No partial report is returned if finish accounting cannot be acknowledged.

## v4 repair verification scope

Private logs: `/tmp/lsp-trace-recovery-repair.fI6xM7mb/`. Actual initialization cuts, cancellation, admitted-control corruption/loss, and an actual projection-blob cut resume/refuse as specified. A legitimate authored-source fixture publishes and fully reads back three catalogs totaling 7,016,557 bytes: their former embedded artifact encoding is 9,361,505 bytes, while the reference control is 3,318 bytes. This is full recovery plus Result, not a synthetic reservation-only probe.

One shared CLI argument parser governs dispatch and timeout selection. Operation-first, machine-first, and store-first forms have the same policy. Recovery and recovered Result retain caller context; ordinary operations retain their prior 30-second policy. At the original v4 checkpoint, the native machine-first held-open input test remained active past 32 seconds, then returned CANCELED on SIGTERM. That historical observation does not qualify the current signal contract: current graceful cancellation uses Interrupt/context/protocol shutdown, not SIGTERM. Unit policy guards also cover cancellation and explicit earlier/later caller deadlines; native recovered Results exercise both leading option forms.

Restored behavioral counterfactuals cover creator-only initialization, old 8 MiB embedded transport, removal of exact artifact/state pre-open checks, and raw-argument timeout selection. Delivered gates: owner/narrative/native 160 PASS; owner focused race 151; CLI/input/native 96; CLI/input focused race 63; ordinary record/review 17; publication/context 41. These gates have zero failures/skips; counts include subtests. Five-package vet and diff checks passed. Combined full censusresult/schema retains 2,284 PASS and the pre-existing ASSERT_FOUNDATION_GONUM_NO_REPLACE failure; the combination is not GREEN. The native binary built inside race suites is not itself race-instrumented. Earlier failure records remain; see the private HANDOFF for exact commands and source checksums. The earlier repetition test means 35 total attempts (one recovery plus 34 Results), not 35 Results. No real retained-run execution or exhaustive power-loss qualification is claimed.

## Historical v3 verification scope — not the current initialization/plan format

Private logs: /tmp/lsp-trace-recovery-v3.ag2VyUyO/. Baseline RED records the former work cap, internal deadline and v2 version. Additional tests cover logical work above 64 MiB without allocating that payload, caller deadlines/cancellation, observation overflow, unchanged explicit limited constructors, old-wire refusal, interrupted/orphan accounting and repeated fully verified Result beyond the former operation cap. Existing native lifecycle, exact manifest/readback, independent plan acknowledgement, state ID+Bytes, tamper and subprocess crash tests remain in scope.

Subsequent parent qualification completed an isolated real-size recovery and full native Result, then the authorized original-store recovery and full native Result. Both reached Published sequence 21 with a confirmed recovery receipt. The delivered inventory contains eight reviewed descriptions, seven records in six provisional groups, and one unresolved record. Authority remains 0, Accepted remains false, completeness remains UNKNOWN, absence remains PROHIBITED, and Feature/Consumer remain UNRESOLVED. The richer offline record-2 draft was not substituted. Exhaustive syscall/power-loss and all-assertion mutation coverage are not claimed.

### Delivered v3 gates and counterfactuals

All listed passing gates have zero failures/skips; counts include subtests.

| Gate | PASS records | Log |
|---|---:|---|
| Owner/narrative and mandatory native lifecycle | 141 | owner-delivered.log |
| Owner focused race | 132 | owner-race-delivered.log |
| CLI/input and selected existing CLI contracts | 82 | cli-final.log |
| Full censusresult and provisionalfeaturecatalog packages | 2236 | contracts-final.log |
| Existing record/review regressions | 17 | ordinary-final.log |
| CLI/input focused race | 49 | cli-race.log |
| Catalog budget focused race | 3 | budget-race.log |
| Publication/context compatibility | 41 | publication-final.log |

Five-package vet and git diff --check passed. The ordinary binary built inside the native lifecycle test is not claimed race-instrumented. Full schema retained 122 PASS and the one pre-existing ASSERT_FOUNDATION_GONUM_NO_REPLACE failure; no dependency or foundation test was changed.

Restored counterfactuals: 64 MiB constructor (counter-quota-red.log); 32-attempt cap (counter-operation-cap-red.log); historical scan (counter-scan-red.log); obsolete request fields (counter-old-fields-red.log); weakened unrelated limited budget (counter-limited-red.log); fabricated known interrupted work (counter-unknown-red.log); removed intent version guard (counter-version-red.log); removed expected state ID+Bytes precheck (counter-state-red.log); collapsed overflow identity (counter-overflow-red.log); omitted Result attempt (counter-result-attempt-red.log). Each failed behaviorally and was restored before delivered gates.

The explicit 19→20→21 test uses one authored record with eight rejection/re-author transitions and one approval. It proves sequence/identity preservation, not real eight-root retained-V4 replay. Its two setup failures are retained as lineage19-green.log and lineage19-restored.log (despite their historical filenames); stage-labeled lineage19-diagnostic.log identified missing fixture wait/cursor preparation. Only fixture setup was corrected. Production guards were unchanged; lineage19-final.log and delivered gates pass.

## Historical v2 qualification archive — not the v3 contract

The following commands/results and qualification text are retained as historical v2 evidence. Their allowance/debit semantics, schema versions and then-current status are superseded above. They do not qualify v3.

All Go commands use:

```sh
GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOWORK=off GOTELEMETRY=off
```

Named acceptance:

```sh
go test ./internal/applicationinventory -run '^(TestReviewerRecovery.*|TestPortableNarrative.*|TestDescriptionReviewTransition|TestRecordIndependentOrder)$' -count=1 -v
```

Focused concurrency:

```sh
go test -race ./internal/applicationinventory -run '^(TestReviewerRecovery.*|TestPortableNarrativeFinalPublicationReadback)$' -count=1 -v
```

Compatibility/static gates:

```sh
go test ./internal/publication -run '^(TestRecoveryCompletion.*|TestReviewerOperationLock.*|TestTimedCompletionRejectsLateProof|TestTimedCompletionKilledWriter|TestReadVerifiedBoundFileCheckedContext|TestReadVerifiedBoundFileCheckedCleanupContext)$' -count=1 -v
go test -race ./internal/publication -run '^(TestRecoveryCompletion.*|TestReviewerOperationLock.*|TestReadVerifiedBoundFileCheckedContext|TestReadVerifiedBoundFileCheckedCleanupContext)$' -count=1 -v
go vet ./internal/applicationinventory ./internal/publication ./internal/provisionalfeaturecatalog ./internal/inventorysuccessor/sourcecontinuation
git diff --check
```

Earlier v2 corrective results (historical; the state-reference test adequacy claim was subsequently found vacuous and is superseded below; PASS records include subtests): owner named suite **102 PASS / 22.975 s**; owner race **93 PASS / 32.189 s**; publication/context compatibility **41 PASS / 6.604 s**; publication/context race **36 PASS / 2.617 s**; existing record/review regression **17 PASS / 1.476 s**. All had zero failures and zero skips. Vet and diff check returned exit 0. Exact output is in the private `correction-*-final.log`, `correction-publication-race.log`, `correction-existing-regression.log` and `correction-vet.log` files below. No native CLI integration or behavior test was performed in the corrective phase; the earlier command-package compile-only check is not current CLI qualification.

Latest public-entry/state-fixture checkpoint: **124 inventory PASS records / 29.069 s**, **115 inventory race PASS records / 39.047 s**, **17 ordinary regression PASS records / 2.730 s**, and **41 publication/context PASS records / 6.534 s**. Counts include subtests; all had zero failures and zero skips. Vet passed across the same four affected packages. Exact records are `entry-owner-final.log`, `entry-race-final.log`, `entry-existing-regression.log`, `entry-publication-final.log`, and `entry-vet.log`. This checkpoint supersedes the earlier state-test adequacy claim, not the retained historical logs.

The existing-fixture regression command was:

```sh
go test ./internal/applicationinventory -run '^(TestRecordRejectsLegacyDispatchBeforeMutation|TestRecordLegacyAndSharedPolicy|TestRecordCASAndInterruptedClaims|TestRecordCompletionStructure|TestRecordOrdinaryPreparation|TestRecordIndependentOrder|TestRecordBindingAndCancellation|TestDescriptionReviewTransition)$' -count=1 -v
```

### Corrective RED/GREEN evidence

`correction-red.log` records the uncorrected owner failing both plan identity cases, both state-reference read-order cases, all three initial admission cases, and metadata-only Task observation. These executable failures preceded the production corrections.

The corrective implementation was also subjected to three individually restored counterfactuals:

- Remove payload reservation → `P2 payload read before reservation 1 <nil>` (`correction-payload-counterfactual.log`).
- Trust the unacknowledged plan's TaskID → `P1 unacknowledged substitution published` (`correction-successor-counterfactual.log`).
- Omit Result debit → `P3 tampered Result was not charged <nil>` (`correction-debit-counterfactual.log`).

The context hook records entry to named target-read/expensive phases; no huge allocation, provider request, or real store is needed.

**State-test vacuity correction:** the earlier fixture rewrote the ledger tip through `map[string]any`. Its alphabetic field order differed from canonical `reviewerRecoveryTip` order, so `strictInventory` rejected the tip before reaching the malformed state reference. Earlier state-case GREEN results—and the earlier state RED cited as delivered-guard adequacy—must not be used as proof of that guard. Those logs are retained as history, not deleted or relabeled.

The fixture now uses typed `reviewerRecoveryTip` and `reviewerRecoveryPlanAck`, marshals canonical bytes, and explicitly asserts that `recoveryAck` reopens successfully and identifies the mutated plan digest/length and head digest before invoking `loadRecovery`. `entry-and-fixture-red.log` records the new precondition exposing the old fixture. `state-precheck-red.log` records both canonical acknowledgements reopening successfully and both state-target guards failing after removal of **only** the expected state ID/Bytes comparison. Production was restored before GREEN.

**Public-entry RED:** `entry-and-fixture-red.log` also records public Task/Result reaching the generic reader for oversized or missing-control cases, Result losing caller context, and ordinary Result entry losing caller context. `ordinary-blanket-cap-red.log` records the accepted ordinary-large-head fixture failing under a temporary blanket 128 KiB ceiling. That mutation was restored; the delivered ordinary ceiling is the existing decoder's 8 MiB limit.

Earlier owner-phase behavioral RED witnesses, restored before its GREEN:

- Remove exact pre-effect binding comparison → `P1 refusal changed store`.
- Bypass full output verification → `P5 unknown output accepted`.
- Route recovered Result through ordinary reservation → `P6 recovered Result durable inventory unavailable, stale, expired, corrupt or spent`.

Raw session logs are under `/tmp/lsp-trace-review-recovery.2acHCz/` with private modes. This is bounded synthetic qualification, not real-store or semantic-content acceptance. No commits or pushes were made.

## Native CLI checkpoint evidence

The restored implementation passed these named gates (PASS records include subtests; all listed passing gates had zero skips):

| Gate | PASS records | Package time | Log |
|---|---:|---:|---|
| Owner/narrative, including mandatory native subprocess lifecycle | 134 | 35.876 s | `cli-owner-final.log` |
| Owner-family race | 125 | 44.147 s | `cli-owner-race.log` |
| CLI admission/decoration/diagnostics and selected existing CLI contracts | 78 | 0.438 s | `cli-contract-final.log` |
| New diagnostic schema/direct consumer plus existing operation diagnostic contracts | 16 | 0.203 s | `cli-schema-targeted.log` |
| Existing record/review regressions | 17 | 2.299 s | `cli-existing-owner.log` |
| CLI recovery unit race | 45 | 1.542 s | `cli-unit-race.log` |

Four-package vet (`cmd/lsp-trace`, `applicationinventory`, `censusresult`, `schema`) and diff checks passed. The native lifecycle builds an ordinary native CLI binary even when its parent Go test runs with `-race`; the parent owner and dedicated CLI unit race gates do not claim race instrumentation of that separately built native binary. EOF/cancellation is additionally exercised through the real descriptor-based dispatcher with a short context, rather than a production timeout override or fixture environment bypass.

**Broader gates are not all green.** `cli-schema-final.log` records the full `censusresult` package passing, but the full `schema` package failing `TestFoundationDependencyAndNoticeContracts` at `ASSERT_FOUNDATION_GONUM_NO_REPLACE`. The unchanged `go.mod` contains a local Gonum replace, and that dependency/test was not modified. `cli-returned-contract.log` records all four selected older controlled Describe contract tests failing during fixture startup with `original M/P/S schedules=0 want=2`, before the returned operations under test. That acquisition-fixture failure was not repaired or represented as a passing regression gate. The new recovery subprocess fixture is independent of that transport and executed successfully. Parent review must retain these qualification limits.

## Remaining checkpoint / qualification limits

- Native dispatch, bounded canonical stdin, direct exact-store argv, metadata-only status/eligible repair advertisement and closed sanitized diagnostics are implemented. See [census-semantic-cli.md](census-semantic-cli.md#explicit-final-reviewer-publication-repair) for the exact commands and canonical request field order.
- `TestReviewerRecoveryNativeCLI` always builds and executes the real CLI against authored disposable stores. It creates the original CLAIMED Reviewer at the private corrected-stored test cutpoint, inspects binding, executes advertised repair argv, verifies identical-request convergence and frozen lineage/evidence, observes Task without debit, separately charges Result, and rejects old Submit and recovered Read. It covers malformed/oversized requests, argv/request mismatch, explicit-store/alias/wrong-store refusals, unsupported prepared-owner profiles, busy locks, unknown output, exhausted allowance and candidate-only resumption. No optional external fixture or production environment bypass is used.
- `TestCensusRecoveryInput`, `TestCensusRecoveryNoEOF`, `TestCensusRecoveryArgumentAdmission`, `TestCensusRecoveryDecoration`, and `TestCensusRecoveryDiagnostics` cover exact answer bytes, cancellation/EOF before store work, all decoration paths, and closed private diagnostics. `TestReviewerRecoveryDiagnosticSchema` checks the new published schema against its Go decoder. Binding success output is also validated against its published schema by the native test.
- The separate `lsp-trace.reviewer-recovery-diagnostic.v1` schema preserves existing diagnostic versions unchanged. Its bounded cause is INPUT, CONFIG, BINDING, UNSUPPORTED, OUTPUT, BUDGET, BUSY or UNCONFIRMED; retry remains false. The typed unsupported prepared-owner refusal is now preserved through original binding inspection instead of being collapsed to BINDING.
- CLI RED evidence: `cli-baseline-red.log` records the missing native binding dispatch; `cli-expanded-green.log` is retained despite its failure exposing the unsupported-to-BINDING collapse; `cli-run-binding-red.log` rejects removal of argv RunID matching; `cli-read-fence-red.log` rejects reintroduction of read through direct semantic/reading decoration. Counterfactual source edits were restored before final qualification.
- Capacity at real retained-run size has not been measured; the explicit 64 MiB operation allowance, 8 MiB payload/parser ceiling, and smaller control bounds may refuse larger cases. No actual-store inspection was performed to choose larger limits.
- Crash tests cover the named durable boundaries and real process exits around publication/head CAS, not every filesystem syscall or power-loss ordering.
- The full repository suite was not run; focused named owner, compatibility and race gates are the evidence here.
- The formal all-assertions mutation matrix is not exhaustive. Successful owner coverage and the specific RED witnesses above must not be presented as exhaustive fault proof.
