# Capability-independent redesign ledger

## Authorization and boundaries

Owner-approved work: implement the original fourteen user-facing slices plus the recursive-acquisition checkpoint 05a added below; qualify and commit after each slice; keep this ledger. Backward compatibility of the current inventory/structure formats is not required. The owner subsequently authorized independent continuation and pushing each accepted commit to `origin/experiment/minimal-inventory`; no force push, other branch mutation or live acquisition is authorized.

Current durable engineering checkout: `/Users/schwa/dev/lsp-trace-capability-redesign`.
Historical engineering checkout: `/private/tmp/lsp-minimal-inventory` (partially lost files; no longer a valid worktree).
Branch: `experiment/minimal-inventory`.
Starting HEAD: `06c22f4a1d9570f634e58773aef0a9a76154b795` (clean at intake).
Protected checkout `/Users/schwa/dev/lsp-trace` and frozen/live-trial evidence are not mutation targets.

Every LSP method is optional. Preserve source digest AND byte length, original observation and invocation correspondence, strict decoding, explicit unknown/unsupported/unqueried/policy-refused/failed/partial/empty/nonempty/conflicting states, selected scope, cancellation and cleanup, immutable terminal evidence, and independent review. No silent recapture, workspace fallback, scope expansion, or semantic approval. No generic queue or workflow engine.

## Per-slice delivery rule

1. Establish one user-visible outcome and exact acceptance conditions.
2. Use one implementation writer at a time; parent owns integration and acceptance.
3. Retain assertion-specific RED/GREEN evidence, then run affected-package/CLI tests, relevant contract checks, formatting and diff checks; use focused race/vet checks where applicable.
4. Record exact commands, outcomes, limitations and evidence paths here or in a linked slice receipt.
5. Commit only the accepted slice and its ledger/receipt, then push that commit to `origin/experiment/minimal-inventory` under the owner's standing authorization. Verify the remote/branch and report push failure separately from local commit success. Commit identity is recorded in the next ledger update; the slice's own commit is discoverable from the uniquely named commit subject, avoiding a self-referential hash.
6. Do not begin the next slice after a failed gate. Changes in scope or acceptance criteria must be made explicit.

Qualification levels must remain distinct: named tests, affected-package acceptance, native offline-only qualification, development live qualification, tracked live qualification, and hosted platform qualification are not interchangeable. No earlier-revision pass qualifies a new revision. Missing prerequisites are blockers, not permission to install or weaken checks.

## Batch regression selection — accepted eight-root addition

Select all eight actual roots in internal/capturegit/batch_test.go, including TestBlobBatchClassification added by the final correction. The earlier seven-root recommendation was stale; none is omitted. Portable manifest39->47; unique names234->242; actual discovered nonlive package/root pairs241->249, with live242->250 per OS (750 three-OS obligations). Existing lane assignments, fingerprints and timeouts remain; stability guards retain19->29->39 and add39->47.

Evidence `/Users/schwa/dev/lsp-trace-recovery-_prtiepf/ci-batch-eight-20261231-C2Nb5l/REPORT.md`: clean HEAD plus two-script overlay passed87 native guards,63 support tests and8/8 new Go roots (51 subtest passes). Parent inspected full diff and independently passed87 guards in4.500s. No production or paused-file changes. Hosted qualification and scale study remain pending. Commit subject: `ci: select all Git batch regression roots`.

## Stateless Git consolidation — accepted bounded implementation

Base `b2eb50dcf693c73faddd25c18a277286e4121563` has GitHub-reported successful run 53058687043; individual hosted receipts have not yet been reconciled by the parent. This is not hosted qualification of the following change.

Combine repository format/common-directory rev-parse queries and replace blob type/content calls with one finite cat-file --batch request. Preserve repository safety, commit type, tree/path/mode/OID correspondence and digest/length verification. Strict response framing checks exact OID, known type, decimal size, payload and terminator; reject trailing/truncated data before classifying nonblob responses. Valid nonblob objects retain expected-blob classification; native missing-object output now reports `capturegit: missing blob object`, not a fabricated exit status. Five census diagnostic assertions and one failure message are aligned without relaxing unreadable/unavailable/empty-page/restoration checks. No shared repository cache, persistent Git process, quotas or lifetime changes.

Independent six-file review `/Users/schwa/dev/lsp-trace-recovery-_prtiepf/independent-native-six-20261231-b739/REPORT.md` passed package/focused-race/four census roots, inspected caller/OID-injection/cancellation/custody and source-bound counts; its nonblob diagnostic finding was corrected. Final correction `/Users/schwa/dev/lsp-trace-recovery-_prtiepf/nonblob-correction-20261231-a82e/REPORT.md` includes executed classification RED/GREEN, final package/focused race/census and bounded provider/inventory/structure/CLI caller gates on literal HEAD and candidate. These caller commands cover four packages, not four individual test roots. Parent inspected final decoder, report and attributable reconstruction receipt. Final patch SHA256 `ceb3ab0cf1d7bb3dd9d7d0df617b07574f2668429dafae51d8864bc70ad88dad`.

Measured resolver counts: cold7->5, two bindings14->10, warm0->0, fresh7->5. No scale or production-latency claim; output is buffered and payload copied. Native verification is Darwin/arm64 only; no descendant-process guarantee. Seven new batch/locator/count roots still need explicit CI selection. Eleven paused files remain unchanged and excluded. Commit subject: `perf: consolidate stateless Git source verification`. Scale study and hosted exact-revision qualification remain pending.

## Submission reuse fixture — accepted test-only repair

Hosted run 53053445402 at `8ce5901420c351e0c1360925bf4e6c0715ff93c3` ran all 726 selected roots: 725 passed, Ubuntu TestSubmissionBodyScope/reuse failed with occurrence extent unavailable. No missing runners, skipped roots or timeouts; all thirty new-test/OS combinations, three Go live runs and three fourteen-milestone Python lifecycles passed. Evidence: `/Users/schwa/dev/lsp-trace-recovery-_prtiepf/hosted-8ce590142-53053445402-qualification-20261231/`.

Diagnosis reproduced the exact failure 2/12 times on macOS. The fixture selected by two-member count and could choose cross-source occurrences; deletion before the second body could remove a never-verified binding. Refusal is then correct. Controlled order witnesses distinguish this from genuine same-binding reuse; hosted ordering was not recorded. Earlier eager qualification accidentally warmed unrelated sources. Diagnosis evidence: `/Users/schwa/dev/lsp-trace-recovery-_prtiepf/submission-order-diagnosis-c6l6h5dc/`.

Accepted repair changes only the selection block in inventory/submission_body_scope_test.go: require distinct nonempty actual occurrences with complete equal nonnil Repository and Source provenance. Fault timing, fresh-next refusal and all subsequent assertions remain unchanged. Parent inspected the complete diff and attributable test results. Exact one-file clean-archive candidate passed count-three normal and race runs (36 leaf subcases each); prior diagnostic scope-bypass controls failed as intended. Evidence: `/Users/schwa/dev/lsp-trace-recovery-_prtiepf/submission-repair-20261231-f4b29c/`. No production change or exhaustive mutation claim. Eleven paused files remain protected. Hosted qualification of the repaired revision is pending. Commit subject: `test: require same binding in submission reuse fixture`.

## Exact-read regression selection — accepted additive CI coverage

After combined-reader commit `8bc90234ecd963c5ef36bfae68de79e31a310a2a`, select six TestCaptureExactOccurrence roots and four TestCaptureExactReadScope roots by exact census package/name bindings. Existing twenty-nine portable roots remain; total is thirty-nine. Preserve all existing lane memberships and timeouts, with guard coverage for both 19->29 and 29->39 additions. Actual discovery: 234 names, 241 non-live package-qualified roots, 242 including live per OS (726 across three OSes).

Evidence: `/Users/schwa/dev/lsp-trace-recovery-_prtiepf/ci-exact-selection-20261231-a9f3/`. Writer passed 87 native guards, 63 support tests and all ten actual new Go roots from a clean HEAD archive. Parent reviewed the full two-script diff and independently passed all 87 native guards (3.781s), checked exact target/protected hashes, and accepted only the selection scripts plus this ledger. Hosted qualification remains pending. Commit subject: `ci: select exact occurrence read regression roots`.

## Exact-occurrence lazy qualification and owned read scope — accepted bounded integration

Base `33485d0eaf47b0a65367fe08f37277fdef663b72` completed all 696 selected OS/root obligations across same-revision hosted attempts (644 + 23 + 29); later attempts filled macOS runner-capacity gaps. Python fourteen-milestone lifecycle and Go-live passed on all three OSes in attempt one. Evidence: `/Users/schwa/dev/lsp-trace-recovery-_prtiepf/hosted-33485d0-52994907747-attempt3-observer/REPORT.md` and its referenced prior-attempt reports. This bounded baseline does not qualify subsequent changes.

Combined exact reader performs full global inspection and raw decoding, qualifies the selected occurrence's complete fourteen-field Repository+Source binding closure using unchanged correlation, and owns a new ReadScope only when the caller supplies none. Owned scopes close on every later return; borrowed scopes remain open. Full listing/projection, structural admission, global integrity, range/encoding/provenance and workflow dependency checks remain unchanged. Unrelated source bodies are not resolved; unrelated global-original corruption still refuses.

Reports: `/Users/schwa/dev/lsp-trace-recovery-_prtiepf/combined-exact-20261231-c7e4/REPORT.md` and `/Users/schwa/dev/lsp-trace-recovery-_prtiepf/combined-review-20261231-f6b8/REPORT.md`. Independent composition review found no blocker, passed seventeen roots including ten new and seven literal-HEAD differential roots, and inspected producer 57-root normal/race results and ownership controls. Parent inspected reports, attributable verification and exact read function, backed up dirty lazy preimages and all paused files under `/Users/schwa/dev/lsp-trace-recovery-_prtiepf/combined-parent-integration-niiyac9v`, verified exact preimages, installed only four reviewed files, and rechecked all eleven protected hashes and unchanged index.

Matched 12-occurrence/two-blob/97-byte fixture: cold HEAD 175 Git/25 resolutions/12 qualifications; scope-only 14/2/12; lazy-only 105/15/7; combined 7/1/7. Combined independent/fresh supplied reads also 7/1/7; warm supplied 0/0/7. Complete healthy selected symbol/body equals frozen HEAD. Cold timing 1.233s -> 52.06ms is single-fixture evidence, not an end-to-end guarantee; no warm speedup claim. Exact absent-occurrence error remains unchanged with earlier lazy refusal; separate qualification-error disposal coverage remains.

Commit subject: `perf: scope and qualify exact occurrence reads on demand`. Ten new roots require a separate CI selection update. No hosted qualification of this integration or further Git subprocess optimization is claimed. Slice14 remains paused and excluded.

## Optimization regression selection — accepted additive CI coverage

Following submission reuse commit `5f42818de1e06908777ecc06af77d872b4478e74`, add ten exact package/name bindings to the existing portable-regressions lane: six census TestCaptureProjectionScope roots, three inventory TestReopenAdmission roots and TestSubmissionBodyScope. Previous nineteen bindings and all previous lane memberships remain unchanged. No workflow, production-test, package timeout (10m) or job timeout (20m) changes. Actual discovery is 224 distinct names, 231 non-live package-qualified roots, 29 portable regressions; including live yields 232 obligations per OS, 696 across three OSes.

Writer evidence: `/Users/schwa/dev/lsp-trace-recovery-_prtiepf/verifyfull-selection-20261231/REPORT.md`, with exact-manifest RED/GREEN, clean-snapshot discovery, all ten new Go roots passing locally, 87 native and 63 e2e guards passing. Parent independently reviewed the complete two-script diff and reran all 87 native guards (PASS, 2.898s), then checked candidate/protected hashes before staging. Existing literal manifest, package-binding and event guards apply to all 29 roots; new guard proves unchanged prior lane assignments. Hosted execution of the added selections remains pending. Commit subject: `ci: select operation-local reuse regression roots`.

## Submission body verified-byte reuse — accepted bounded optimization

On base `3072a052643f147cde8e9cabc00c49a36b141f60`, `inventory/reference.go` creates a fresh body-only ReadScope on a local reader copy for each validateSubmission invocation; `inventory/capture_preparation.go` passes it explicitly through the existing census bridge. Fresh admission remains separate. Deferred Close runs before apply/save on all validation returns; caller scopes and postcommit receipt semantics are unchanged. Every describe/review/group dependency closure, global replay and observation qualification remains. New tests: `inventory/submission_body_scope_test.go`.

Evidence: `/Users/schwa/dev/lsp-trace-recovery-_prtiepf/body-scope-3072a052-20261231/REPORT.md`; independent review `/Users/schwa/dev/lsp-trace-recovery-_prtiepf/independent-body-review-20261231-a91f/REPORT.md`. No blockers; six independent commands passed, including focused race, authority/lifetime/save/postcommit, ReadScope and read/tamper controls. Parent inspected actual diff, report and attributable evidence and verified exact three-file hashes and eleven protected hashes before staging. No full submission matrix or hosted qualification of this candidate is claimed.

Identical instrumentation and all 44 variant/phase rows reconcile. Each submit-bearing phase falls from 252 to 28 Git commands: 14 fresh admission plus 14 body qualification, with zero final-extent subprocesses but unchanged extent checks. Object Gets/identities remain 97/23. All 22 phases fall from 1358 to 238 commands. These are controlled-fixture counts, not production-scale guarantees or a proven hosted-timeout fix. Eleven paused slice14 files remain excluded. Commit subject: `perf: reuse verified bytes during submission body validation`.

## Combined projection verified-byte reuse — accepted bounded optimization

Following `73dec5104c5bc9c58ae10e477b07cc81123761e0`, eight production lines in `census/capture_reference.go` create and defer-close a local ReadScope after successful exact inspection when no caller-owned scope exists. Both symbol passes and every observation qualification remain. Full repository/source binding, digest and length checks, success-only cloned bytes, cancellation and cleanup use the existing resolver. Caller scopes remain caller-owned; no context carrier, persistent cache, lazy validation or cross-operation verdict reuse is introduced. Regression coverage is in `census/capture_projection_scope_test.go`.

Writer evidence: `/Users/schwa/dev/lsp-trace-recovery-_prtiepf/verifyfull-73dec5104-20261231/REPORT.md`. Independent review: `/Users/schwa/dev/lsp-trace-recovery-_prtiepf/review-exact2-73dec5104-20261231/REPORT.md`, no blockers under the owner-approved operation-local verified-byte contract. Independently passed six new test families, ReadScope controls, bounded submission differential/lifetime/save/copy and reopen-freshness tests in a clean two-file candidate archive. Writer normal/race and reuse/disposal negative witnesses were inspected. A five-minute broad submission-matrix timeout remains an explicit unverified coverage limit, not a pass or an established candidate defect.

Identical instrumentation and 22 phases per side reconcile shim/trace counts. Controlled fixture startup 329 -> 14 Git calls (3.750403 -> 0.437516 seconds), revalidation/reopen 329 -> 14, fresh submission 567 -> 252. Startup reads two blobs once each, 122 source bytes; Object Get counts are unchanged. Submission benefits from its own fresh projection, not reuse of reopen's verdict. Post-reopen faults still refuse and exact retries remain zero I/O. These results are not production-scale latency, memory bounds or hosted-timeout resolution.

Parent inspected the production diff, independent report and attributable evidence and checked exact candidate/protected hashes before staging. Eleven paused slice14 files remain excluded. Commit subject: `perf: reuse verified source bytes within capture projection`. Lazy selected-body qualification remains deferred pending incremental benefit measurements; Windows-hosted qualification is separate.

## Portable loose-object fault fixture — accepted test-only repair

After reopen optimization commit `462e283247690f090f05e5d056b124aea4cdc9a2`, repaired the Python lifecycle's owned loose-Git-object mutation fixture. `workflow_git_fixture.py` temporarily adds owner-write permission to only the selected disposable object, injects actual missing or same-length-corrupt content, then restores original compressed bytes and mode in nested finally blocks. `workflow_cli.py` checks exact restoration and successful fresh reading after each fault. Six helper tests cover normal, assertion-error and partially completed mutation paths for both faults, with Windows writable-bit versus POSIX mode assertions. Production validation is unchanged.

Writer evidence: `/Users/schwa/dev/lsp-trace-recovery-_prtiepf/readonly-repair-20261231T-fixture/REPORT.md`; independent review: its `independent-review-20261231/REPORT.md`. Writer passed 63 helpers, offline native build and complete genuine macOS lifecycle (exit 0, 158.27 seconds); independent reviewer passed all 63 helpers in a clean HEAD archive plus exactly three candidate files, inspected attributable lifecycle evidence, and found no blockers. Parent inspected actual helper and CLI diff, attributable reviewer test results, and exact candidate/protected hashes before staging. Eleven paused slice14 files remain excluded. Commit subject: `test: restore read-only Git objects after fault injection`.

This addresses the known Windows WinError 5 fixture failure by design; actual hosted Windows lifecycle qualification remains pending. Local macOS execution does not establish Windows success or resolve remaining package timeouts. No manual CI actions are authorized by this acceptance.

## Single reopen admission — accepted bounded optimization

Consolidated reopen admission in `inventory/api.go` and `inventory/reference.go`, with regression coverage in `inventory/reopen_admission_test.go`. The existing reader constructor performs complete admission once; ready failure fields, failed/canceled partitionless batches, canonical replay, root/membership correspondence, assignments, cancellation and read-scope ownership remain enforced. Ordinary reopen discards the reader; submission validates freshly. No persistent verdict cache, startup change, quota or timeout change.

Writer evidence: `/Users/schwa/dev/lsp-trace-recovery-_prtiepf/reopen-pilot-PVUg9VXo/REPORT.md`. Independent review: `/Users/schwa/dev/lsp-trace-recovery-_prtiepf/independent-reopen-review-zqcerew4/REPORT.md`, no blockers; 13 top-level roots passed in clean candidate-only snapshots, with attributable writer race/control evidence inspected. Parent inspected the production diff, review report and retained measurement evidence and checked exact candidate/protected-file hashes before staging. Only these three files and this ledger are accepted; eleven paused slice14 files remain excluded.

Matched controlled fixture: ordinary and submission-handle reopen 658 -> 329 native Git calls; submission 567 -> 567; combined reopen+submit 1225 -> 896; startup/revalidation 329 -> 329. Independent reconciliation covers 22 phases per side with zero shim/trace discrepancies. Duplicate/conflicting/pre-canceled submission remains zero I/O. These are fixture-limited command counts, not production latency, heap bounds or a resolution of hosted timeouts. Failure-time test-hook timing is not preserved as a production contract. Commit subject: `perf: admit retained inventory once per reopen`.

Next priorities: Windows loose-object corruption fixture repair, then startup-local verified-byte reuse; selective body qualification remains a separately measured candidate. The owner accepts reuse of exact successfully verified source bytes within one operation, with per-observation checks and fresh independent operations. No broader lazy-admission redesign is accepted here.

## Native Python oracle reconciliation — accepted with local genuine lifecycle pass

Three test-only files (`workflow_partition.py`, `test_workflow_partition.py`, `workflow_cli.py`) now distinguish provider/graph lowercase coordinates from native PascalCase coordinates, validate explicit null-operation depth frontiers without collapsing evidence states, and assert exact capture replay with selected-only source validation rather than the retired global-semantic label. Original locators, ranges, provenance, Graph/Pairs/site counts, root/task/coverage and exact component bytes remain checked. No production/interface changes. Independent reviewer `4f08a563-7eee-44a` found no blockers, independently passed57 helpers and complete retained partition/export/seven-component replays with negative controls. Report: `/Users/schwa/dev/lsp-trace-recovery-_prtiepf/three-file-review-20261231-53dc/REPORT.md`.

The traversal writer was blocked during a deliberate assertion-removal check. Parent inspected the exact retained edit, restored the original assertion and passed its targeted regression; independent review reconstructed all edits/restoration and confirmed no residual mutation. This is explicitly parent-restored work, not a completed writer handoff. A subsequent audit allegation that the refactor log lacked execution was refuted by `initialize_owners` and actual incoming/outgoing receipts; the log remained unchanged.

With owner authorization for local genuine execution, a fresh snapshot of `fc6107ac6727fa051e52862ff8633b5d47f722e9` plus exactly the three reviewed Python files passed the complete stronger Python lifecycle using installed Go1.27.4/gopls0.23.0, offline dependencies and disposable committed Git fixtures. Fresh build exit0 (1.15s); workflow exit0 (221.074s), no timeout, joined process leaders and absent owned groups. Evidence: `/Users/schwa/dev/lsp-trace-recovery-_prtiepf/genuine-three-file-fc6107-70nn2j7l`, including `workflow.json`, `evidence/workflow-cli.txt`, CLI and separate actor receipts. Both two-Callee+self-call and Shared captures passed, followed by original component/source reading, paging, passive pull/resume/submit/lost-ack/claim-more/release/review, correction and stale-state controls, grouping rejection/correction/approval, reviewed reading, postapproval invalidation/history/regrouping, corruption controls and inventory-only manifest-loss reading.

Parent inspected the actual exit/cleanup record and attributable stage evidence and checked all three reviewed/run source hashes against the commit inputs. Tested identity is base plus three-file candidate, not a claim of a pre-existing pure-commit run. Local scripted lifecycle success is not LLM semantic approval, all-platform CI success, whole-repository verification or a performance bound. ChildRecorder PID identifies the recorder, not independently traced provider grandchildren. Earlier failed captures/runs remain retained, unchanged. Hosted exact-revision qualification remains pending; all eleven slice14 files remain unchanged and uncommitted.

## Relationship self-call extent assertion — accepted test-only correction

Reconciled `TestCaptureRelationshipsSelfCallAndConflicts` with the already accepted equal/nested policy. Nested document [1:0,1:20] and call [1:0,1:21] require no conflict; genuinely crossing document [1:0,1:20] and call [1:1,1:21] require the existing non-nested conflict diagnostic. Both preserve [1:5,1:9] selection, shared subject identity, distinct duplicate outgoing occurrences, no manufactured reverse observation, original ranges/readability and exact component source reads. The CI-selected test root is unchanged. No production policy or code changed.

Writer `c2c4036e-5167-44d` retained pre-edit failure, normal/race passes (11.875s/13.727s), four related roots passing, and targeted counterfactual failures. Independent reviewer `b9ea6832-26ad-4b8` inspected actual code and attributable results and independently passed both cases (11.271s), with no blockers. Reports: `/Users/schwa/dev/lsp-trace-recovery-_prtiepf/selfcall-repair-20261231-c47d/HANDOFF.md` and `/Users/schwa/dev/lsp-trace-recovery-_prtiepf/selfcall-review-20261231-7b21/REVIEW.md`. Parent checked the reviewed target digest before committing. All eleven paused slice14 files remain frozen. This closes the previously recorded standalone Go assertion issue only; it does not qualify the stronger Python lifecycle or whole suite.

## Capture-native Python acceptance migration — bounded acceptance

Accepted seven-file test-harness migration, not full lifecycle qualification. Uses fresh capture-v3/query-v2, direct inventory startup, supported host-supplied capture directories, current source/provenance/root/unit/member bindings and actual directed Graph plus rational Pairs. Retains two Callee sites and a self-call, passive claim/read/resume/lost-ack/retry/claim-more, separate review/correction/grouping, corruption controls and inventory-only manifest-loss coverage. Ordinary census reading retains the generated capture manifest. No production, numerical-policy, quota, timeout or selector changes.

Independent review `54d17f2d-c177-4d6` found R1 (wrong obsolete-flag diagnostic expectation) and R2 (missing Graph oracle). Writer `02ffee00-dd32-437` repaired both; independent rereview closed both with actual provider-free CLI refusal/fault checks and four valid/forty rejected Graph cases. Parent checked reviewed file hashes, exact ten-entry overlay, empty index and all eleven slice14 protected hashes; independently reran all42 Python helpers successfully. Evidence: `/Users/schwa/dev/lsp-trace-recovery-_prtiepf/python-parent-acceptance-2dhojn99`; independent review/rereview reports under `independent-python-review-20261231-b83e2` and `independent-rereview-r1r2-20261231-c47d9` in the same recovery directory. Nonblocking AST-test source-layout brittleness remains.

The stronger complete Python workflow is still unexecuted; automatic hosted execution after this increment is pending. One-call controlled Go success is not equivalent. Unchanged Go `SelfCallAndConflicts` expects nested extents to conflict and requires separate reconciliation with accepted maximal-nested policy; not waived. No overall CI-green or full-replacement claim. Slice14 remains paused and uncommitted.

## Replacement acceptance reconciliation and durable recovery

Owner reaffirmed that this is a replacement, not restoration of legacy inventory navigation. The combined10+06 frozen P5 explicitly permits unsupported legacy relationship projection with capture navigation. Historical passing implementation is reference evidence, not a new compatibility requirement. The next frozen slice is [capture-native Python acceptance migration](capability-python-replacement-plan.md): six Python files, substantive guarantees assigned to their approved owners, no production interface restoration, no weakened evidence states or new quotas. Source-based matrix: `/Users/schwa/dev/lsp-trace-recovery-_prtiepf/replacement-acceptance-map.md`. Acceptance clarification: finish ordinary fresh lifecycle qualification with the capture manifest present and supported locations supplied. Working-source/provider independence does not imply manifest independence. Preserve existing manifest-removal coverage and reconcile it separately against its owning consumer contract; do not silently drop it or expand it into a universal census CLI requirement. The parent prematurely proposed explicit capture-ID/byte-length CLI flags; the owner rejected that interface and its writer stopped without repository edits. No production interface change is authorized. The initially partial Python migration was subsequently completed and received the bounded acceptance above; existing inventory-native exact-reference reading and paused slice14 successor recovery remain distinct.

After partial loss in the original temporary worktree, the owner authorized a fresh clone and durable relocation. Remote and recovered HEAD matched c010939a19acd64e330be3a7dab6a7385cdd83a1. Clean clone moved to the current durable checkout. All eleven paused slice14 files survived and were independently hash-checked against the retained protected manifest, copied to durable backup, then restored at owner request as exactly four modified and seven untracked paths; nothing staged or accepted. Backup: `/Users/schwa/dev/lsp-trace-recovery-_prtiepf/paused-slice14`; manifest and restoration records beside it. The damaged tree was left untouched. Temporary-cleaner responsibility is a hypothesis, not an established cause. Underlying history was recoverable; original .git was a linked-worktree pointer.

Hosted run52925280077 at c010939a1 now supplies exact execution evidence for all nineteen added regression roots on Ubuntu/macOS/Windows: 57 RUN/PASS obligations, all seven participating packages passed per OS, no skips or assertion/build failures in those lanes. Genuine installed-gopls Go workflow also passed on all three. Across 666 selected obligations:557 passed,zero Go assertion failures,eight package-timeout interruptions,101 unreached. Three separate Python executions failed at legacy inventory-start --structure usage; downstream assertions were unreached. Evidence `/private/tmp/ci52925280077-review/` was inspected before temporary recovery; do not assume historical temporary artifacts remain available. The native baseline comparison remains unselected. These facts extend the earlier offline acceptance only for the actual exact-revision hosted tests, not the full replacement.

## Explicit portable and extent regression lane — accepted runner change

Commit subject: `ci: select portable and extent regressions explicitly`. Adds nineteen exact package/test bindings: nine runnable portable/lifetime controls plus ten extent/encoding controls. Discovery rejects missing, misplaced or extra same-name bindings before dispatch, including live-lane dispatch. Names derive from one addition manifest. The existing 202 package-qualified non-live roots and all six prior shard memberships are preserved; additions are separated before old sharding. The new portable-regressions lane runs nineteen roots across seven packages with anchored selectors, count=1 and unchanged ten-minute package budgets. The matrix adds three workers (24 total) without changing the original 21 workers, twenty-minute job budget, strict no-skip execution validation, evidence upload or aggregate requirements.

Global accounting: 214 non-live names, 221 package-qualified non-live roots, 222 including live per OS, 666 three-OS obligations, nineteen selected packages. This is selection accounting, not completed native execution. TestInventoryReadLifetimeNative remains explicitly excluded: its distinct baseline/candidate native-executable provenance prerequisite is unresolved. No candidate-as-baseline substitution or relaxed comparison was accepted.

Writer evidence `/private/tmp/ci-coverage-20261230-handoff/HANDOFF.md`; independent review `/private/tmp/ci-coverage-independent-review-20261230/REVIEW.md`, no blockers. Independent tests and parent rerun passed all 86 runner-support tests (76 original plus ten additions) and all 27 e2e-support tests. Parent commands: `python3 -m unittest discover -s scripts -p test_native_contracts.py` and `python3 -m unittest discover -s tests/e2e -p 'test_workflow_*.py'`; diff check passed. Review matched all four source hashes and confirmed exact old-shard preservation. Nonblocking follow-up: strengthen mocks to inspect literal discovery -list anchors, rather than relying only on fullmatch assertions; current production pattern is anchored.

Acceptance covers runner selection/validation and mocked dispatch, not actual new-root execution, cross-platform success, baseline comparison, or resolution of existing package timeouts. Hosted exact-revision run/pass evidence is still required. Slice 14 remains paused; this commit contains only four CI/doc files plus this ledger.

## Native capture workflow migration — accepted offline

Commit subject: `test: qualify capture-native retained workflow`. Accepted five test-only files migrate the shared fake/live retained workflow from legacy census output to capture-v3/query-v2, preserving genuine-provider opt-in. The fixture retains pinned Git while removing working files/provider configuration, verifies owned Wait and connection join before terminal publication, rejects injected cleanup failure, and exercises positive replay plus missing Git/repository/blob/acquisition/global-dependency controls. Historical partition/pagination assertions remain.

Standalone embedded stdlib provider and existing testgit shim replace recursive race-instrumented test executables. Actual child build information is checked; the parent remains race-instrumented. Production shutdown grace and transport are unchanged. The peer uses full declaration ranges for document symbols and identifier-only ranges for hierarchy items, with identical selection ranges. Independent structure-v2/policy-v2 assertions preserve complete original observation/bucket membership and maximal original declaration default, lexical within its bucket. Six existing and three additional oracle mutations are retained, including coherently adjusted smaller-default references. No product classifier is used to establish the expected extent selection.

Writer evidence: `/private/tmp/lsp-native-nested-fuegdybs/report.md`; independent complete five-file review: `/private/tmp/lsp-native-review-FuHQNiWH/report.md`, no blocking findings. Reviewer normal gate 5.898s and race gate 10.778s passed. Parent reran the three focused tests under the established offline environment and ten-entry paused-slice-only overlay: PASS, 5.500s. No candidate workflow file was hidden by that overlay. Eleven paused slice-14 paths and unchanged shared workflow candidate bytes were verified through delivery/review; parent checks final hashes before staging.

This accepts controlled host-local native workflow qualification only: no actual gopls execution, cross-platform runtime claim, exhaustive suite or hosted success. Downstream Python workflow contracts and package-budget timeouts remain separate. The CI selector addition is independently reviewed and not bundled in this commit.

## Nested symbol extents — accepted offline

Commit subject: `fix: select maximal nested symbol extents`. Owner-approved rule: independently established same-subject observations with validated pinned-source/encoding coordinates may select the largest actually observed extent only when every pair is equal or nested. The default is the lexical-first original occurrence within that maximal extent bucket. Crossing/disjoint pairs remain CONFLICTING_EXTENT, including incompatible inner pairs beneath a common containing range. No union, range synthesis, identity merge, raw-observation rewrite, or new quota is introduced. Existing explicit-occurrence reading remains separate and unchanged.

Symbol identity continues to bind the capture, complete repository/source identity, name, kind, encoding and complete selection range, not the outer extent. Original method-specific ranges, extent buckets, occurrence tokens and provenance remain available. Inventory production readers are unchanged and read the selected original occurrence. Structural CaptureVersion and CapturePolicyID advance to v2; old projections are refused by fresh revalidation, not adapted. UNIQUE now describes one selectable maximal reading extent, not necessarily one observed range.

Writer evidence: `/private/tmp/lsp-nested-extents-20261230/HANDOFF.md`; independent full-file review: `/private/tmp/lsp-nested-review-20261230-independent/REVIEW.md`. Review identified accidental cubic repetition in census correlation, corrected in `/private/tmp/lsp-nested-extents-memo-20261230/HANDOFF.md`: one call-local classification per qualified subject, caching false as well as true. Supporting-locator order, correspondence precedence and prior diagnostics are preserved. Parent inspected the successor delta: pairwise classification is no longer repeated per occurrence; the existing all-row correlation remains quadratic. No persistent cache or timing claim follows.

Retained baseline RED covers declaration/identifier range selection and v2 policy; two bounded mutants cover omitted pairwise conflict checking and lexical selection outside the maximal bucket. Focused semantic/source/encoding/identity/conflict/body/provenance/version/cursor checks passed; exhaustive mutation coverage was neither required nor claimed. Parent independently passed under the established offline environment:

```sh
go test -overlay=/private/tmp/lsp-portable-fixtures-20261230/standalone-overlay.json -count=1 -timeout=5m ./internal/sourceposition ./census ./structure ./inventory -run 'Test(NestedExtent|CaptureSymbols(NestedIdentity|Encoding|CorrelationRepeatedGroups)|CaptureNested|CaptureCrossing)'
```

Parent durations: sourceposition 0.252s, census 5.063s, structure 22.349s, inventory 19.318s. Static platformguard includes newly tracked files before commit. All fifteen frozen paths (eleven slice-14 plus four blocked workflow test files) remain unchanged/excluded. No real provider, blocked workflow oracle, Windows execution, exhaustive suite or hosted success is claimed. The old-policy cursor control reconstructs v1 metadata at the lower-level reader rather than using an archived release cursor. Future faithful live-workflow correction remains separate.

Latest diagnosed hosted run `52909612413` at preceding commit b5b83c728 cleared preflight on all 21 lanes: ten passed, eleven failed. Across 609 selected OS/package/test obligations: 492 passed, three live handoff assertion failures, eight package-timeout interruptions, 106 unreached. Portable helper/lifetime-specific roots were not selected; static clearance is not their hosted execution. Exact ledger and diagnosis: `/private/tmp/ci52909612413-review-20261230/`. No timeout increases or coverage removals are accepted. Startup/submission optimization and explicit portable-root selection remain separate work.

## Portable inventory-read test fixtures — accepted offline

Commit subject: `test: make inventory read fixtures platform independent`. Separate six-file test-only repair following `e4870519597a3fe05565de37e92193e96302470e`. Hosted run `52904319361` stopped all 21 lanes at platformguard: three runtime.GOOS Windows-skip branches in the newly added lifetime tests. The earlier Python support stages passed (76 guard-support and 27 e2e-support tests per lane), but zero qualification roots/shards ran and live was NOT RUN. This is neither a measured performance regression nor reproduction of the preceding timeouts/live handoff failure. The parent missed this static repository gate before the performance commit.

Three shell/process fixtures now use shared test-only `internal/testgit` support: compiled standalone Go forwarding/counting and a direct blocking child, emitted as both git and git.exe. No guard exemption, runtime OS branch, skip substitution, production change, new quota, or policy change. Exact output/ID-Nonce normalization remains unchanged. Only test files import the helper. Ordinary argument/IO/environment/cwd/exit-code forwarding and actual below-cache Git counts are covered; signal encoding and process-group forwarding are not claimed.

Writer: `/private/tmp/lsp-portable-fixtures-20261230/HANDOFF.md`, sealed six-file snapshots/custody and 73 artifacts. Independent review: `/private/tmp/lsp-portable-independent-review-20261230/REVIEW.md`, no blocking defect found; explicit scans of new helper/testdata files and tracked platformguard clean, independent non-race controls and dependency listing passed. Parent inspected the review and attributable evidence and independently ran under the established offline environment:

```sh
go test -overlay=/private/tmp/lsp-portable-fixtures-20261230/standalone-overlay.json -race ./internal/capturegit ./internal/testgit -run 'TestReadScopeActiveCancellation|TestReadScopeConcurrent|TestWaitOwnershipObservation|TestForwarding' -count=1 -timeout=5m
```

Parent results: capturegit 4.714s, testgit 3.295s. The fourteen-file overlay excludes the ten paused slice-14 Go files and four pending native-workflow test changes; the repair stands independently of both. Parent platformguard includes newly tracked helper files before commit. Writer paired/native output comparisons and existing 76+27 Python support tests passed. Go-shim wall times are not comparable to earlier shell-wrapper measurements. Dedicated new helper roots remain outside the fixed hosted selector; local execution is not hosted coverage.

Wait observations are qualified: the controlled killed/unwaited versus waited comparison checks POSIX wait-status consumption or Windows handle-release behavior under the fixture arrangement, not universal proof of which caller historically waited. Existing exec.Cmd Output/Run/Wait source supplies owner-Wait evidence; PID reuse/external handles remain limitations. Native Windows/Linux and new-revision hosted execution remain unqualified at acceptance. No exhaustive suite or mutation campaign was required or claimed.

All eleven paused paths and four blocked native-workflow candidate files remain byte-identical and excluded. The latter is not accepted: review found fake whole-declaration ranges incompatible with inspected gopls call-hierarchy identifier ranges and a race-instrumented peer shutdown failure. Downstream Python structure/relationship coverage gaps also remain unresolved. No live acquisition or manual hosted dispatch/rerun occurred.

## Inventory read lifetime — accepted offline, no new quotas

Commit subject: `perf: reuse verified Git bytes within inventory reads`. Accepted successor to baseline `1724c3a6e9b301cf0d7f075be6a3e1fe903939b7`; independent review found no blocking correctness defects. One inventory read owns first-successfully-verified Git bytes across reopen admission and delivery. Complete repository/source bindings remain distinct; fresh authority, artifact, selected/support, provenance, encoding and range validation remain. Retry and continuation start fresh. Already-verified bytes survive mid-operation repository mutation; this is not an atomic snapshot. Ordinary acquisition/start/submission/review/standalone census/structure/refactoring paths do not inherit reuse.

The owner explicitly rejected the initially proposed numeric resource policy. No new source-size, retained-byte, request-count, metadata-output or cumulative-work quota is accepted. Original `internal/capturegit/git.go` and `read.go` are unchanged. No eviction/reload, spill, persistent cache or fallback is introduced. Memory grows with retained complete bindings and source allocations until operation cleanup; logical accounting is not total heap/RSS and zero references does not prove immediate GC reclamation. Further resource policy and any Git-library/batch-backend change are deferred.

Evidence: `/private/tmp/lsp-inventory-lifetime-3_wyukre/uncapped-delivery/REPORT.md` (20-file candidate, seven focused qualification groups, native binary/source manifests); `/private/tmp/lsp-inventory-uncapped-independent-review.md` (full-file independent review and race rerun); `/private/tmp/lsp-inventory-followup/REPORT.md` (three-file successor: deterministic Close/origin active-child cancellation, exact raw first-claim normalization controls, Value comment correction). Superseded capped candidate remains historical at `policy-pause-mm5_1lss/`; its tests do not qualify this decision. Follow-up native binaries differ from final production source only by the documented comment, not byte-identical build inputs.

Controlled native observations: first claim/retry/continuation 1,785 to 14 Git commands; explicit selection 1,596 to 14. Initial paired wall observations were 17.94/17.61/17.91/15.75 seconds versus 0.50/0.19/0.19/0.18 seconds. First claim raw equality normalizes only Assignment.ID and Nonce value spans; later responses match exactly. A separate inventory fixture reported two misses, 177 hits, 3,976 bytes peak logical resolver retention and zero retained references after delivery. These are local controlled observations, not distributions, production capacity or platform qualification.

Parent inspected the follow-up patch and attributable review/follow-up evidence, then independently passed under the established offline environment:

```sh
go test -overlay /private/tmp/lsp-inventory-lifetime-3_wyukre/uncapped-native/candidate-overlay.json ./internal/capturegit ./inventory ./cmd/lsp-trace -race -run '^Test(ReadScopeActiveCancellation|ReadLifetimeOwnership|ReadLifetimeContextBoundary|InventoryClaimRawNormalization)$' -count=1 -timeout=5m
```

Parent durations: capturegit 2.699s, inventory 17.736s, CLI 1.362s. The overlays exclude all ten paused slice-14 Go paths consistently; eleven protected paths remain excluded from this commit. No exhaustive suite or mutation campaign is required or claimed for this bounded acceptance. Older redundant admission-state scaffolding and its misleading single-admission counter remain a documented cleanup follow-up, not cached-authority permission.

Hosted run `52889379144` at the preceding revision remains failed: eight workers passed; three live workers failed at the stale census/inventory handoff and ten non-live workers timed out. This optimization does not repair the live handoff or qualify non-read slow paths. Automatic CI at the new commit must be assessed separately; no manual rerun or live acquisition was performed for this acceptance. Slice 14 remains paused, unaccepted and uncommitted.

## Obsolete skill compatibility cleanup — accepted offline

Following the owner's simplification request, the remaining bespoke legacy-skill diagnostic was removed, so the former skill name now receives the ordinary unknown-skill response; current guidance no longer describes a migration or alias path, while historical records retain their original observations. Focused parent/embedded/help/selection checks passed after a baseline RED witness, with L1–L4, parent/worker responsibilities and native-gap qualification limits preserved; this cleanup does not establish native-only or all-role qualification.

Parent receipt: `20261230031136-9259`. Writer evidence: `/private/tmp/lsp-skill-removal-cleanup.RwsxvB/HANDOFF.md`. Parent independently repeated the focused CLI tests (2.099s) and `git diff --check`. Commit subject: `refactor: remove obsolete skill compatibility handling`.

## Parent retained-work skill replacement — accepted offline

Parent integration receipt `20261230025928-3199`; commit subject `feat: replace worker skill with retained-work parent guidance`. The owner explicitly authorized removing the old skill now and relying on Git history. The old payload is available at baseline `93a39f39dab25e606a7fcb18982fc011825dcd09`, path `cmd/lsp-trace/embedded-skills/lsp-trace-feature-inventory/SKILL.md`; no duplicate legacy asset is retained.

- `skills show lsp-trace-retained-work` returns the compiled parent core for inventory and selected retained-report pair triage. The old name returns exit 2, empty stdout and an explicit role-aware migration diagnostic, never a parent-payload alias. Retrieval remains configuration/store/workspace independent; strict arguments and output-error handling remain.
- Parent guidance owns domain choice, authorized inputs, bounded independent worker launch, exceptions and qualified disposition. Native help/handoffs own assignment actions and response schemas. Essential worker duties are preserved through the explicit launch contract/L1–L4 and existing native instructions, not assumed delivered merely because the parent read the skill.
- [Rule-location checklist](parent-retained-work-rule-locations.md) accounts for describe, review, correction, group-propose and group-review. Native guidance proposals G1–G4 remain deferred: detailed staged grouping coverage; full independence/refusal/release discipline; source-as-untrusted and evidence-retention versus release distinctions; page-local candidate warning clarification. Removal is accepted under owner authorization; complete native-only delivery is not claimed.
- Writer `6fe65b54-72ca-405` handoff and process: `/private/tmp/lsp-parent-skill.IVdNJS/{HANDOFF.md,PROCESS.md}`. Parent inspected attributable child-local revised documentation and registration derivations, baseline RED, focused GREEN and package results, plus actual changed core/registration/tests/docs. The changed scope was re-derived after removal authorization; no old payload was removed under the superseded retain-old phase.
- Writer offline `go test ./cmd/lsp-trace -count=1 -timeout=5m` passed (19.377s). Parent independently passed `go test ./cmd/lsp-trace -run '^(TestParentSkill.*|TestEmbeddedSkill.*|TestInventoryCompactStructureHelp|TestInventoryPreciseSelection)$' -count=1 -timeout=5m` (2.187s) under the established offline environment. `git diff --check` passed. Tests exercise exact embedded bytes, removed asset/diagnostic, discovery, argument/output failures, unrelated cwd, empty PATH, invalid configuration and mutable decoys.
- Parent read-only CLI check `/private/tmp/lsp-parent-skill-check.ZERw27` retrieved exact parent bytes and both domain helps under empty PATH; old-name exit 2 had empty stdout. Candidate binary `/private/tmp/lsp-parent-skill.IVdNJS/lsp-trace`. This is a retrieval/help check, not a fresh parent-use semantic or worker end-to-end exercise. No new review/correction/grouping trial, actual model restart, source acceptance, acquisition or native job mutation occurred. Existing bounded worker trials retain their original qualifications.

Hosted run `52663992361` succeeded for preceding revision `93a39f39dab25e606a7fcb18982fc011825dcd09`: Linux job `162978978167`, Windows `162978978503`, macOS `162978978715`, all including `Run native contracts and required live workflow`. This closes the newer baseline's platform gap, not the historical macOS capacity failure or this replacement's future hosted qualification. No manual rerun was initiated.

Convergence disposition: partial-adoption receipt `20261230023947-4666` records the bounded design comparison. Frozen slice08 intentionally retained separate domain readers; the original cumulative proposal assigns shared-symbol/reader refactoring consumption to slice12. Neither mandatory immediate universal-reader retrofit nor permanent separation follows. Next is slice04 shared symbol correspondence with an actual source-reader handoff; inventory and refactoring integration remain assigned to slices06 and12. The parent-skill plan's retention/deprecation assumptions are superseded by the owner's explicit removal authorization, not silently treated as still current.

## Task-first triage follow-up — accepted offline

Accepted presentation-only follow-up to slice 08; commit subject `feat: make retained pair triage handoffs task-first`. Parent integration receipt `20261230023421-8740`; bounded worker trial receipt `20261230023244-6032`. Original slice-08 coordination acceptance remains separate.

- Selected Pair and endpoint Candidates precede Header; qualifications, raw selected records, omissions and report digest/byte length remain. Content-bound old Header-first cursors reject rather than silently rebind; a new initial read supplies the current presentation. Assignment/task identity is unchanged.
- Native claim/read/release guidance includes state-appropriate argv arrays bound to the actual absolute running executable. Example disposition is an invalid placeholder, not an implicit recommendation. No storage, eligibility, response-disposition, acquisition, review-authority or shared-coordination redesign.
- Writer evidence: `/private/tmp/lsp-triage-handoff.zcOsGQ/HANDOFF.md`, superseded for executable binding and final suite status by `/private/tmp/lsp-triage-executable-fix.ZLDETB/HANDOFF.md`. Initial hardcoded executable arrays were corrected before the trial. Corrected native replay/read/release arrays executed unchanged under empty PATH, with spaces in executable and argument paths. Runtime executable-resolution failure was not fault-injected.
- Final writer verification: offline `go test ./refactoring ./cmd/lsp-trace -count=1 -timeout=5m` passed both packages (0.533s and 19.713s). Parent independently passed `go test ./refactoring ./cmd/lsp-trace -run '^(TestTriageTaskFirstPresentation|TestTriageHandoffPresentation|TestTriageOrdinaryHelp|TestPairTriageCLI)$' -count=1 -timeout=5m` under the established offline environment and inspected production/test/doc diffs. Retained baseline/reorder-removal/executable-binding RED controls are scoped counterfactuals, not exhaustive mutation coverage.
- Candidate binary SHA-256 `8a4365b77fcd05aba58e2f873c4e222a5648a90e90b1d60391678f39ea6f1936`. Fresh no-product-skill/manual worker `65502331-7c8b-4d0` used native help and its own selected output. Report: `/private/tmp/lsp-shared-worker-trial.YYWPSk/triage-task-first-worker/REPORT.md`. It submitted report-content `investigate-further` for pair 88297, citing reported shared helpers and endpoint differences, then recovered `Accepted=true, Duplicate=true`, replayed completed claim, claimed pair 97675 and released it. Parent inspected response, selected evidence excerpts and receipts; no source validation, equivalence or refactoring approval follows.
- Trial limits: parent clarified that required local nn/Bar procedure remained allowed after a preclaim instruction-boundary stop; this was administrative assistance, not product coaching. Worker guessed `--size 8000`, received all 13 parts and hit display truncation, then consumed saved parts 0, 1 and 12 and disclosed 2–11 unread. Ten native calls exited zero. This is not a default-size usability proof, isolated causal test of reordering, actual model restart, or exhaustive report reading. No active assignment remained for that worker. Two earlier writer-owned disposable presentation-check assignments remain active in `/private/tmp/lsp-triage-handoff.zcOsGQ/real-job`; they are not production work or this fresh trial's claims.
- Preceding trials: inventory with compiled skill and inventory without product skill both persisted provisional descriptions and exercised recovery/further claim/release, not full review/correction/grouping. The original triage trial demonstrated coordination but stopped before pair evidence. Their records remain qualified, not superseded by a claim of first-ever skill usability.

Hosted run `52656581566` qualifies pushed revision `bd95e1354927cdea9b6e7e2e8488b5522fd9c7b6` only: Windows and Linux passed including `Run native contracts and required live workflow`. macOS had no test steps and was cancelled: GitHub annotation says `The job was not acquired by Runner of type hosted even after multiple attempts`, with a macOS arm64 capacity notice. Overall run failed; no macOS pass or new-revision hosted qualification is claimed. No manual hosted rerun was initiated.

At this follow-up's acceptance, the next checkpoint was the ideal-to-implementation comparison and the parent-facing skill was planning only. The subsequent bounded comparison and owner-authorized skill replacement are dispositioned above. Preserve the three continuation types and do not assume all domains must route through the census CLI.

## Slice status

| Slice | User-visible outcome | Required acceptance boundary | Status | Commit / receipt |
|---|---|---|---|---|
| 01 | Capture available evidence and explain outcomes | Independent retention across capability combinations and query outcomes; no false graph/symbol readiness | Accepted — offline qualified | `a9c43c5d28d0192fc002835a5bf9d17e8897b8c5`, pushed; receipt `20261229193955-5078`; [frozen plan](capability-slice-01-plan.md) |
| 02 | Read an exact retained source range from Git-backed capture | Language-agnostic tracked-clean commit-bound capture; no configuration subsystem; verified blob bytes and explicit extent without symbols, grouping or inventory | Accepted — offline qualified | `2f181a40a393c11c6da932bf270c99522c1f4f85`, pushed; receipt `20261229215157-1466`; [slice-02 plan](capability-slice-02-plan.md) |
| 03 | Stop reading and continue later | Exact selected source/projected-evidence replay, self-contained continuation, changed-selection rejection and fresh source validation; composes with later shared work | Accepted — offline qualified | `a98dcaf038736f508286f4de59f88915984aef60`, pushed; receipt `20261229233444-0154`; [slice-03 plan](capability-slice-03-plan.md) |
| 08 | Resume shared CLI-coordinated work | Durable worker claims, assignment-fenced submission, exact retry/recovery and domain-specific progress; inventory plus exact retained-report pair triage | Accepted — offline qualified | `e0db5cc` (`feat: share work coordination with retained pair triage`); acceptance receipt `20261230014005-1213`; [slice-08 plan](capability-slice-08-plan.md) |
| 04 | Find a symbol and inspect its supported extent | Source-bound correspondence; explicit unresolved, limited and conflicting evidence | Accepted offline under corrected local-Git contract; hosted/live qualification pending | Writer `7d8f8c33-ed06-4ad`; independent reviewer `ccddf1e5-7f85-4b8`; parent affected tests PASS (census 54.189s, CLI 23.726s) |
| 05 | Inspect relationships with their actual meaning | Distinct definition/reference/incoming/outgoing evidence and availability | Accepted offline; hosted/live qualification pending | Receipt `20261230043016-7705`; writer `df8136b6-95f7-4fd`, reviewer `1fcf988e-65fb-48e`; parent census73.135s / CLI25.592s PASS |
| 05a | Acquire a bounded relationship graph recursively from explicit seeds | Explicit channel/depth/exploration policy; source-bound endpoint admission; cycle/repeated-expansion handling; selected subjects remain separate from supporting nodes; retained stopping reasons and partial-coverage limits | Accepted repaired offline candidate; hosted/live and global resource quotas not qualified | Receipt `20261230110112-0864`; parent provider70.334s / census92.439s / CLI29.327s PASS; two independent review defects repaired |
| 10 | Request structural grouping suggestions, including Leiden | Depends on qualified slice 05a for the seed-based workflow; named graph/weight/direction policy; provisional results or precise insufficiency; missing/truncated observations never become zero edges or completeness | Accepted offline together with06; internal grouping, no new command | Receipt `20261230192527-0403`; exact-candidate CLI worker flow PASS107.314s |
| 06 | Submit a grounded inventory description | Exact evidence binding and inventory-specific validation/transition on shared coordination; durable submission is not approval | Accepted offline together with10; root-anchored packets and explicit subjects | Parent repair guards inventory62.439s / structure18.505s PASS; four review findings resolved |
| 07 | Independently review a description | Exact candidate, independent reviewer, stale/retry protection on shared coordination | Accepted offline — test-only qualification of existing production path | Receipt `20261230202505-6274`; [plan and oracle addendum](capability-slice-07-plan.md); parent four-case executable matrix and 22 oracle controls PASS |
| 09 | Correct a contribution without erasing history | Explicit revision/supersession, new review and dependency invalidation | Accepted offline — test-only qualification | Receipt `20261230215120-6126`; [plan](capability-slice-09-plan.md); four native process cases plus corrected historical-description oracle |
| 11 | Build and review a semantic inventory | Groups over exact reviewed contributions, independent review and preserved history | Accepted offline — existing workflow qualified; singleton group plus explicit unassigned contribution | Receipt `20261230223026-1730`; [plan](capability-slice-11-plan.md); parent approval218.309s / rejection-reproposal194.885s / oracle0.301s PASS |
| 12 | Inspect a refactoring candidate with evidence | Shared symbols/source reading; no inventory task or custom source joins | Accepted offline — capture-backed report and report-bound shared source reading | Receipt `20261230231938-8126`; [plan](capability-slice-12-plan.md); parent refactoring120.813s / CLI42.135s / census7.883s PASS |
| 13 | Record and resume refactoring review | Extend the shared coordination already exercised in 08 with refactoring-specific review/correction; no separate assignment store or code-change approval | Accepted offline — triagev3 independent record review/correction | Receipt `20261231000815-3174`; [plan](capability-slice-13-plan.md); parent refactoring128.599s / CLI78.584s / native2.482s PASS |
| 14 | Safely resume interrupted acquisition | Authorized restart admission, explicit uncertain attempts, immutable publication and cleanup | Planned | — |

## Recursive-acquisition ordering correction

The original ledger omitted an explicit recursive-acquisition checkpoint. The owner's follow-up about recursion and Leiden exposed that omission. The owner subsequently approved moving structural grouping immediately after recursive acquisition, ahead of description/review work. The table above is in delivery order, not numeric ID order; existing slice IDs remain stable.

Owner-approved delivery order after the bounded dependency review: **01 → 02 → 03 → 08 → 04 → 05 → 05a → 10 → 06 → 07 → 09 → 11 → 12 → 13 → 14**. Slice08 now follows03 directly and demonstrates inventory plus exact retained-report pair triage. New symbol discovery, relationships, recursive acquisition and grouping are not prerequisites for that fixed-report interaction. This supersedes the earlier sequencing of08 after10; IDs remain stable. New candidate discovery and richer refactoring review are not pre-delivered.

Delivering Leiden before descriptions is a sequencing choice, not a runtime prerequisite: descriptions of explicit subjects must remain possible without structural grouping.

Leiden consumes a graph, not a recursion mechanism. This delivery prerequisite establishes the planned seed-based workflow's bounded graph acquisition; it does not claim that every possible Leiden input must be acquired recursively. Slice 05a must expose its acquisition boundaries and stopping reasons without claiming graph completeness. Each relationship channel remains independent and optional.

Slice 01 remains nonrecursive. Slice 05a initially supports finite bounded acquisition with truthful interruption reporting, but no acquisition restart. Slice 14 remains later and adds safe resumption of interrupted authorized acquisition; it does not substitute for implementing or qualifying recursive expansion. Reading continuation (03) and shared work/review continuation (08) remain distinct, composable contracts. No recursive implementation or qualification is claimed by this ledger update.

## Original intent and retained conversation references

**Owner clarification:** generalize the existing CLI-owned coordination model so inventory, refactoring and other concrete workflows can share useful work mechanics. Preserve distinct reading, work/review and acquisition continuations; do not force them into one cursor or universal state machine. “No generic workflow engine” excludes unnecessary orchestration infrastructure, not shared identity, claim, assignment-bound submission, retry and recovery mechanics. The revised table and coordination checkpoint below reconcile the remaining slice boundaries/order with this intent; slices 01–02 remain accepted foundations.

Canonical conversation: `01a1070d-1392-7797-8214-2c7836f6d572`, agent `ROOT`. [Open retained conversation file](/Users/schwa/.pi/agent/sessions/--Users-schwa-dev-lsp-trace--/2026-10-04T13-14-19-922Z_01a1070d-1392-7797-8214-2c7836f6d572.jsonl). Prefer native `nn transcript` retrieval to reading the entire file. Resolve its current location with `nn transcript resolve 01a1070d-1392-7797-8214-2c7836f6d572 --json`.

| Original discussion | Exact evidence reference | Why it matters |
|---|---|---|
| Owner: “inventory and thus both might be instances of this workflow pattern. i wonder if we should generalize” | ROOT event `6a6955b64c3736411c41a8cc532c69e62c397a0e6e883e260ee22e29e2f37a5f`; following proposal `2f1f1a4a868d3fc06efbc1181c2c41e25da242e25fd6082ef45ed15689d5f31a` | Establishes the shared evidence-backed review/work goal; domain-specific judgments and completion meanings remain distinct. |
| Owner: “where's the continuation?” | ROOT event `49b8c5cc8af3dd8cdcbaec2e2533f598b5e294e1e409227d1a74a6ad7c593d0a`; following proposal `b270e668b567edf37da623e6a915275ea3c8c153ce833d5557161fa1f6281c53` | Explicitly distinguishes reading, work/review and acquisition; proposes shared restartable work before full inventory/refactoring rebuilds. Continuation is not merely pagination. |
| Owner explores a census job and agent coordination | ROOT event `aa81d30e4c16c229db1971fb9f41c26ee4ce496a7b1bcf1b691e6b23151c8ff4`; following proposal `0b20e69791c8a579e0df777325b735b1ec918f8ba9bff65f566ad9023091f94c` | A shared work-item model must not silently authorize acquisition, make retries recapture evidence, or confuse completed work with semantic approval. |
| Owner requires explicit worker identity | ROOT event `4c87336cf8f8f6ecdbad8c9289d68e8a7df61263670e4777ee1fe2b990b1e6c0`; following proposal `50720301c9b43635b658e14098e784f24772816b8237c8525488148dd144951b` | Distinguishes worker identity, retry request identity, assignment fence and saved bindings; concurrent reading need not imply mutation ownership. |

Example bounded retrieval, including the following response:

```sh
nn transcript events 01a1070d-1392-7797-8214-2c7836f6d572 ROOT \
  --event 6a6955b64c3736411c41a8cc532c69e62c397a0e6e883e260ee22e29e2f37a5f \
  -A 1 --format text --max-text-chars 10000

nn transcript events 01a1070d-1392-7797-8214-2c7836f6d572 ROOT \
  --event b270e668b567edf37da623e6a915275ea3c8c153ce833d5557161fa1f6281c53 \
  --payload --json
```

The December 27 savant pull-loop discussion is also in this conversation. Locate it using `nn transcript search 'savant' <resolved-conversation-path> --before 2026-12-28T00:00:00Z --limit 10 --json`. It includes the owner's instruction that savants pick up work without a parent/execution API, and the proposed passive-CLI claim → read → submit → claim loop. Historical trial summaries are reports, not fresh execution qualification.

These references preserve provenance, not blanket authority: distinguish owner requirements from assistant proposals, historical observations and later superseding decisions. Retrieve complete relevant events when an excerpt is clipped. Current source and tests must establish what actually exists. The later cumulative slice proposal is ROOT event `cc11cb20fc8f12c2ad336fa881614c771fa6c04e1216f266bef70a25aaf6df97`; compare it with these earlier distinctions rather than treating the shortened ledger as the entire design.

## Code reuse and adaptation references

These references are implementation starting points, not permission to copy current coupling or weaken validation. Unless marked **candidate**, citations refer to previously inspected baseline commit `06c22f4a1d9570f634e58773aef0a9a76154b795`; paths are relative to this checkout. Line numbers are baseline locators, not current-candidate guarantees. Resolve the named functions and recheck their contracts before each slice's frozen writer assignment. The first slice's fuller contract is [capability-slice-01-plan.md](capability-slice-01-plan.md).

| Slice | Existing code to reuse or reference | Adaptation / new-work boundary |
|---|---|---|
| 01 | `internal/acquisition/provider/adapter.go:45–56,274–294` — `Observation`, `owner.query`; `census/census.go:191–224` — `Lookup.Get`; `internal/acquisition/provider/retained_record.go:90–103` — strict reference decoding | Reuse exact observation/source-object custody mechanics. Add independent capture/replay; do not loosen `adapter.go:140–166` zero-target gate or `source_validation.go:37–70` old discovery/scheduler lifecycle. **Accepted slice 01:** `provider/capture*.go`, `census/capture*.go`, `cmd/lsp-trace/census_capture.go`; offline-only qualification and source-object storage, not the future Git backend. |
| 02 | `census/census.go:191–224` — `Lookup.Get`; `internal/sourceprojection/core.go:123–297` — `Project`; `inventory/reference.go:584–603` — `referenceReader.body` | Verify digest AND byte length before projection; remove inventory-task prerequisite. Integrate with the qualified independent capture carrier, not an implicit old-carrier fallback. |
| 03 | `internal/inventoryreading/assembly.go:54–124` — `Split`, `SplitRecords`; `inventory/read.go:145–176` — `pageWindow`; `inventory/packet.go:229–257` — `packetRevision`; `inventory/packet_local_test.go:14–43,99–135` | Reuse splitting and selected-dependency/cursor binding. Adapt away from task/partition identity; preserve exact order, presentation and fresh source validation. Cited test assertions were inspected historically, not newly executed by this map update. |
| 04 | `structure/structure.go:219–243` — `BindMembers`; `:251–280` — `derive` | Extract source-bound symbol correspondence from numerical grouping. Replace the first-match behavior at `:225–229` with explicit unresolved/conflicting correspondence; identity does not establish preferred extent. |
| 05 | `inventory/relationships.go:17–38` — `DiscoveryRequest`, `RelationsRequest`; `internal/acquisition/coordinator.go:914–1001` — `locationNeighbors` | Preserve reference occurrences even when endpoint resolution fails. Remove mandatory call-item starting point; keep definitions, references and each call direction distinct. |
| 05a | `internal/acquisition/provider/exploration.go` — `queryAdmission`; provider `Scope.ExplorationRoots`; `internal/acquisition/coordinator.go`, including `locationNeighbors:914–1001`; `cmd/lsp-trace/census_flags.go`; `internal/acquisition/provider/exploration_test.go`; `cmd/lsp-trace/census_exploration_test.go` | Reference existing selected-versus-exploration authority and depth/traversal behavior; adapt for independently optional methods, explicit channel policy, source-bound expansion identity and retained stopping reasons. Do not copy the old mandatory discovery/call-preparation chain. **Candidate:** independent `CaptureSession`/`ReplayCapture` in `provider/capture.go` may supply qualified observation mechanics only after slice 01 acceptance. See the [detailed recursion and Leiden seam map](capability-recursion-leiden-seams.md) for scheduler/BFS/cache/source-supply citations and remaining contract/test decisions before freezing 05a. |
| 10 | `structure/structure.go:88–108` — `Compute`; `:294–319` — `Open` and rederivation/correspondence | Reuse the numerical grouping owner as a named-policy consumer, not the owner of symbol identity/extents. Bind graph construction/weights/direction and acquisition limits explicitly; unavailable evidence is not an empty graph. The [detailed recursion and Leiden seam map](capability-recursion-leiden-seams.md) traces the actual directed Gonum Leiden backend, occurrence weights, graph construction and correspondence checks; freeze the new carrier admission policy before the slice assignment. |
| 06 | `inventory/api.go:243–254` — `apply`; `:269–304` — `Owner.submit` retry checks | Replace numerical-community-dependent subjects with explicit evidence-bound subjects; preserve exact author/candidate/payload bindings and conflicting-retry rejection. |
| 07 | `inventory/api.go:230–242` — candidate/self-review guards; `:312–320` — active actor/task/revision assignment checks | Preserve independent review and exact contribution binding under the redesigned subject model. Approval must not transfer to a different revision. |
| 08 | `inventory/assignments.go:87–111` — `pendingTasks`; `:166–220` — `acquireWork`; `:223–240` — `recordWork`; `inventory/api.go` — `submit`; CLI `inventory_writer.go`, `inventory_work.go`, `inventory_submission.go`; `refactoring/model.go` — `Report`, `Pair` | Extract only concrete shared claim/fence/retry/publication mechanics, exercised through inventory and an exact report-bound refactoring pair consumer in this checkpoint. Keep eligibility, judgments and completion domain-owned. Preserve save-before-return and host exclusive mutation admission; do not split coordination and domain commitment into separate transactions. |
| 09 | `inventory/assignments.go:93–96,114–164` — `AcquireTask`/targeted correction; `inventory/grouping.go:157–180`; `inventory/assignment_correction_test.go:65` | Preserve explicit reopening, revision history and supersession/invalidation. Adapt bindings to new subjects; do not inherit prior approval. |
| 11 | `inventory/grouping.go:95–110` — `parseGroups`; `:114–153` — `applyGroup` | Preserve reviewed-member eligibility, exact candidate, independent reviewer and correction history. Semantic acceptance remains separate from numerical suggestions. |
| 12 | `refactoring/comparisons.go:10–100` — `compare`; `refactoring/analyze.go:25–114` — `Analyze` | Reuse comparison policy: Jaccard >= 0.5 AND at least two shared neighbors; families are connected components, not accepted abstractions. Replace separate symbol/range construction with shared correspondence/reading; optional structure supplies communities, not authoritative ranges. |
| 13 | `inventory/api.go:269–320` — exact retry/review checks; `inventory/assignments.go:166–240` — durable acquisition/recording mechanics | Reference proven commit/retry mechanics but implement separate refactoring dispositions. Use the shared coordination exercised with a bounded refactoring consumer in slice 08; extend domain-specific dispositions and correction here rather than building a second assignment store. No universal acceptance state or code-change approval. |
| 14 | `census/census.go:241–303` — `Capture`, exclusive creation and terminal publication after callback cleanup | Reference lifecycle/ownership safeguards. The existing contract explicitly says “No retry exists.” Checkpointing, uncertain dispatch, new-attempt retry and safe resumption are NEW work, not existing functionality. Adapt to the then-qualified recursive capture owner. |

Additional inspected source map: [Recursive acquisition and Leiden — inspected reuse seams](capability-recursion-leiden-seams.md), pinned to setup HEAD `d05b477c1bba7fa7e3d1f15282dde75d0c4e1ceb` with unchanged cited baseline source. It distinguishes existing mechanics, adaptations, new contracts and unverified cycle-test coverage. No tests or providers were run for that investigation.

The map records known reuse candidates for every slice. It does not replace the mandatory per-slice source inspection, exact seam selection, dependency-impact review, or executed acceptance tests. In particular, recursive expansion and acquisition restart need new contracts; existing traversal code is evidence to inspect, not automatic authority to broaden queries.

## Shared coordination checkpoint and reading composition

Owner-approved correction after planner `b5187d43-ccd9-4fe` dependency review: deliver bounded08 next, not after symbol/graph/grouping work. Parent verified an available historical v1 report and two pair indices; the [slice08 contract](capability-slice-08-plan.md) binds inputs, non-approving triage semantics, shared mechanics and two-domain recovery tests. Receipt `20261229234623-6626` records partial adoption. Existing inventory and report-content triage remain distinct evidence domains; no implicit capture-v2 compatibility. The complete claim/read/submit/lost-acknowledgement/retry/claim-more interaction is required, not merely a shared assignment type. Exact retry recovers acceptance with a duplicate marker, not original acknowledgement bytes.

The owner clarified that generalizing the existing CLI coordination model is a delivery goal, not merely a possible later refactor. Read-only investigation `42d80a53-276b-427` identified existing claim/replay/release, assignment-fenced submission and mutation-admission mechanics; parent inspected attributable source reads and current `inventory/assignments.go`, `inventory/api.go` and `refactoring/model.go`. This is source-backed planning, not execution qualification of an extraction.

- **03 — reading foundation:** exact selected evidence, ordered sections/records, source ranges/encoding and presentation binding; stable replay and fresh source validation. Readers compose with work packets but do not acquire claims, submit judgments or award review credit. Existing inventory task/candidate fences must not be removed. Unrelated work changes must not invalidate immutable selected readings.
- **08 — shared work coordination:** passive CLI pull loop with explicit worker and request identities, durable claims, assignment fences, exact submission retry, explicit release, and recoverable dispositions. Exercise the common mechanics through existing inventory and one bounded exact-report/pair refactoring use case, not a generic mock alone. Specify that minimal refactoring judgment contract before implementation; this does not pre-deliver all of slices 12–13.
- **Domain boundaries:** subject selection, evidence sufficiency, eligibility, independent-review requirements, judgment meaning, correction/invalidation and completion remain domain-specific. Claim/transition persistence must remain atomic together. Receipt recovery after an accepted submission is acknowledgement of that prior result, not fresh approval of changed evidence.
- **Composition:** a savant can claim work, read/resume its evidence, submit, recover an ambiguous acknowledgement and claim more work without parent dispatch. Reading exhaustion does not complete work. A work claim never authorizes provider restart. Acquisition continuation remains slice 14.
- **Simplicity:** choose the smallest shared implementation supported by these concrete consumers. No daemon, automatic claim expiry, configurable universal lifecycle, new scheduling service or extra persistence framework is implied. Structural grouping is not a runtime prerequisite for shared coordination or explicit-subject descriptions.

## Accepted source storage design — clean commit, reference-first

Owner accepted the proposed lightweight model after explicitly allowing refusal of dirty repositories to reduce storage and complexity. For this workflow, the intended default is clean, commit-bound, reference-backed capture; dirty-worktree capture is initially unsupported. At the time of this design decision, slice 01 retained source objects. Slice 02 subsequently implemented and qualified the Git-backed design as recorded in its final acceptance below.

### Retained capture contents

- Repository locator/identity and exact commit ID.
- Selected file manifest: committed paths, Git blob IDs, expected content digests AND byte lengths.
- Original capture request and policy: scope, exclusions, explicit positions, requested methods and applicable traversal bounds.
- Provider identity/configuration metadata and observed capabilities/encoding, without unnecessarily retaining secrets.
- Original LSP request parameters/result payloads, outcomes and diagnostics.
- Integrity/correspondence references and lifecycle records.

Reuse locally retained Git blobs rather than copying committed source, the worktree or the Git object database per capture. Do not duplicate source snippets for every observation. Content-addressed evidence storage should share identical retained payloads; storage savings are not yet measured and LSP evidence itself can remain substantial.

### Existing cleanliness implementation to reference

Read-only source lookup found an existing clean-HEAD policy in the protected checkout's separate ADR0011 acquisition path: `internal/adr0011acquisition/host_git_probe.go:84–109` and `selected_git_observation.go:151–177` observe repository root, exact HEAD and `git status --porcelain=v1 --untracked-files=all`, rejecting nonempty status. `owner.go:247–274` observes before and after the method; `internal/adr0011methodresult/host_git_evidence.go:51–61` checks retained before/after correspondence. The inspected probes use the existing checkout; worktree listing is observation, not checkout creation. That existing policy rejects all status-reported untracked files, not just source files. The owner-approved reset below deliberately does not reuse that rejection rule: cleanliness applies to tracked files, not directory tidiness.

This is source evidence from `/Users/schwa/dev/lsp-trace`, not executed qualification or proof that the new census capture integrates those guards. At that inspection's baseline, the engineering candidate's `PrepareCapture` instead enumerated selected filesystem paths, called `readStableSource` and published the bytes; `readStableSource` checked file stability, not Git cleanliness. This is historical implementation context, superseded for the experimental capture path by accepted slice 02.

### Admission, availability and reading

- Use the existing checkout and bind to its exact HEAD commit. Do not create a checkout/worktree, switch revisions, stash, reset or clean on the user's behalf. Branch names and mutable paths are not source identities.
- Owner-approved reset: require tracked files to match the pinned HEAD. Reject staged or unstaged changes to tracked files; do not require a pristine directory. Capture source only from that commit's Git blobs, with committed path/blob identity and content digest AND byte length. Untracked and ignored files never become retained source implicitly.
- Allow untracked and ignored files to exist, including `go.work`, caches and build outputs. No untracked-file exception list is required. The owner-approved reset removes configuration handling from slice 02 entirely: no resolver, analysis-input flag, extra configuration storage or reproducibility subsystem. Keep existing provider identity/initialization evidence. Capture remains language-agnostic; untracked configuration need not be committed, interpreted or recorded merely to pass cleanliness.
- Pin HEAD and check tracked-file cleanliness at admission, then check both again before publication. Refuse publication if HEAD changed or tracked files became dirty. These observations do not prove that no temporary change occurred between checks.
- Every participating repository whose source is captured needs its own commit binding and tracked-clean checks. Do not silently broaden source scope to workspace dependencies.
- Untracked files, generated output, dependencies, workspace configuration and provider state may influence the language server. Retained source correspondence to a commit is not a claim that the server analyzed only that source.
- Resolve source offline from the referenced Git object and verify expected digest and byte length before projection. Missing or mismatched content is explicit; no silent workspace substitution, network fetch or recapture.
- Specify local object retention/GC ownership: a locator alone is not a guarantee of readable content. Lightweight captures depend on the referenced objects remaining available.
- Self-contained export is an explicit option that includes required source blobs once, not an automatic copy on every capture. Its implementation scope must be scheduled explicitly.

Retain `ANALYZED_VERSION_UNVERIFIED`: cleanliness and commit metadata do not establish which bytes/dependencies the language server analyzed.

Before freezing slice 02, scope the necessary capture-side storage/admission revision and source resolver together, including migration/rejection policy for experimental carriers. This owner-approved direction does not silently amend the active frozen slice-01 repair contract or claim delivery of a new backend. Parent must explicitly reconcile the slice boundary before assigning implementation.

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
- Setup ledger commit: `d05b477c1bba7fa7e3d1f15282dde75d0c4e1ceb` (`docs: track capability-independent delivery slices`).
- Slice 01 frozen plan: [capability-slice-01-plan.md](capability-slice-01-plan.md).
- Read-only planner `6c9f039d-db38-4b4` partially adopted after attributable transcript and direct source inspection; integration receipt `20261229142015-3892` preserves process/evidence limitations.
- Current position: slices 01–03 are accepted and pushed; bounded08 is technically accepted for integration below. Writer `039ce30a-0bb2-41f` has relinquished implementation custody. Parent retains plan/ledger and all Git commit custody. Slice04 follows final integration and qualification disposition.
- Slice 03 is accepted under its [selected evidence-reading contract](capability-slice-03-plan.md), based on existing source reading, splitting, projected records and cursor bindings; the writer has relinquished custody. Shared coordination is explicitly scheduled in 08 before rebuilt inventory submission/review. Read-only planning integration receipt: `20261229220845-7123`. The owner renewed autonomous continuation and commit/push after each accepted slice, asking that existing implementations clarify intended behavior. Choose the simplest adequate change and proportionate verification; reuse is a means, not an independent goal. Slice04 source findings from `b5187d43-ccd9-4fe` are retained, with implementation deferred behind the owner-approved bounded slice08. Slice08 has a frozen [contract](capability-slice-08-plan.md); planning adoption receipt `20261229234623-6626`. Later slices, including checkpoint05a, have not begun.
- Slice-02 hosted CI run `52621692938` completed successfully on Linux, macOS and Windows for commit `2f181a40a393c11c6da932bf270c99522c1f4f85`. This does not qualify slice-03 changes.
- Slice-03 hosted CI run `52638072698` passed Linux/macOS but failed Windows: inventory reached Go's 10-minute package timeout (600.048s), while preceding subtests continued passing and the interrupted subtest had run about one second. The subsequent live step was not reached. Parent inspected the investigator's transcript and raw job `162892651333` log; receipt `20261230004411-2165`. This is not a demonstrated assertion regression or a proved explanation of Windows slowdown. New-revision Windows qualification remains pending.

## Slice 08 — parent technical acceptance

Accepted bounded outcome: inventory and exact retained-report pair triage both consume `internal/workcoordination` replay, exclusion, fencing, release and accepted-response retry decisions inside domain-owned persistence. `refactor work start|claim|read|submit|release` supports independently reopened workers. Domain eligibility and judgments remain separate; triage completion is not refactoring approval, independent source validation or permission to change code. Reading gives no completion credit or acquisition restart authority.

Evidence:
- Initial implementation: `/private/tmp/lsp-capability-slice08.b7N5h1/HANDOFF.md` and unique `stable-*` receipts.
- Independent review: `/private/tmp/slice08-review.ZTbxDc/REPORT.md`; parent reproduced all defects before repair. Receipt `20261230003858-1413`.
- Repair: `/private/tmp/lsp-slice08-p2-repair.h4lHJG/HANDOFF.md`; rejects contradictory selected neighbor counts/states, invalid endpoint IDs before creation, and missing/null persisted bindings before normalization. Explicit pair zero, optional null histories, unknown states and exact accepted retry remain supported.
- Acceptance/integration disposition: `20261230014005-1213`.

Parent independently passed full `go test ./internal/workcoordination ./inventory ./refactoring ./cmd/lsp-trace -count=1 -timeout=5m` on repaired bytes. A final combined check also included `./internal/publication ./internal/sourceobject` after the separately authorized scratch change; all passed. Parent independently passed 57 Python native-contract tests and `git diff --check`. All Go checks used the offline environment below. Writer affected/race/vet/Python and native results are retained in the handoffs; representative counterexamples are not exhaustive proof.

The pinned historical report (488859920 bytes, SHA256 `eb1cf10b64454720ba720c1ca6c710e6264f4f40a628b47521c03335c8ba8bdb`) was exercised through ordinary CLI work for pairs 88297 and 97675. Final repaired binary read/replayed/resumed both existing tasks without copying the report or rewriting the historical job. This establishes bounded operational use, not producer authenticity or semantic approval.

Process disposition: the initial writer omitted required pre-edit route/closed derivation records. Parent does not accept a compliant-process claim or treat later records/tests as retroactive repair. Technical acceptance instead rests on inspected implementation, independent defect reproduction, corrections and executed checks; the historical omission remains disclosed. Later repair, sharding and scratch phases retain their own prospective records.

Limits: offline macOS/arm64 checks only; no new hosted/live qualification, power-loss durability, authentication, hostile-path security, total report memory/runtime bound or semantic acceptance. Keep `authority=0`, `accepted=false`, `completeness=UNKNOWN`, `absence=PROHIBITED` and source-analysis caveats. Later slices remain undelivered.

## Accepted qualification and allocation follow-ups

Owner authorized sharding and optimization investigation, with changes kept separate from the feature commit. Shared coordination/triage committed as `e0db5cc`; native process sharding committed as `5de52af`. The allocation follow-up uses commit subject `perf: bound object read scratch allocation`.

Sharding evidence: `/private/tmp/lsp-native-shards.Xjfhya/HANDOFF.md`. Four sequential test-process groups cover 147 noninventory roots, the one `TestSubmissionOperation` root, and two 26-root inventory groups. Selectors are escaped/anchored, package-qualified coverage is exact and disjoint, each process retains a 10-minute timeout, and the live workflow runs only after all selected groups pass. Parent inspected the runner and independently passed all 57 contract tests. Writer offline native run `evidence/native/run-e7anqc85` passed all 200 roots. Its 122.40s versus an earlier separate 84.34s run is not a controlled comparison or speedup. Windows requalification is pending; no fixture coverage was removed.

Allocation evidence: `/private/tmp/lsp-object-scratch.UtwUOn/HANDOFF.md`. Production changes only `readObjectFileAdmitted` scratch capacity to `min(32*1024, size+1)`; validation, lookahead, read-loop, cancellation, errors and checked-close remain unchanged. A capacity regression failed on baseline and passed on final bytes. Sequential baseline-overlay/final profiles both passed all 292 object fault cases: sampled cumulative allocation 20,305,929,336 → 18,130,969,603 bytes (10.71% lower); scratch-line allocation 2,281,274,145 → 166,904,202 bytes (92.68% lower). Test root elapsed time 20.65s → 20.62s does not demonstrate a speedup. These are allocation samples, not peak/live memory or Windows evidence. No caching, pooling, backing-store substitution or freshness-check removal.

Final writer offline native run: `evidence/native/run-3yfz_8nl`, 200 roots, **offline-only-passed-NOT-FULL-QUALIFICATION**. Parent independently passed the final full publication/sourceobject/workcoordination/inventory/refactoring/CLI package checks, 57 Python contracts and diff checks. Parent inspected attributable profile execution/results and source changes; integration disposition `20261230014005-1213`. Final hosted results must be checked on the pushed revision before proceeding past a failed gate.

## Slice 03 — parent acceptance

Accepted candidate: 12 writer-owned files, verified against `/private/tmp/lsp-capability-slice03.5x0EnY/final-source-hashes.json`; all 144 report fingerprints also matched. Parent directly inspected the reading/source/CLI implementation, focused tests, native selectors and documentation, plus attributable producer transcript evidence. Integration receipt: `20261229233444-0154`.

Writer handoff: `/private/tmp/lsp-capability-slice03.5x0EnY/HANDOFF.md`; exact ten gate commands/results in `DELIVERY-SUMMARY.json` and individual `final-*.json` receipts. All exited zero. Six representative behavioral counterexamples are retained; coverage is representative, not exhaustive or a per-field proof.

Parent independently executed, with the offline environment above:

- `go test ./census ./cmd/lsp-trace ./internal/readablejson ./internal/inventoryreading ./inventory -run '^(TestCaptureReading.*|TestCaptureSource.*|TestPacketContinuationTaskLocal|TestPacketContinuationFreshSourceValidation|TestPacketRevisionDependencies)$' -count=1 -timeout=5m` — PASS. The formatter/splitter packages had no tests matching this expression and are qualified separately below.
- `go test ./internal/readablejson ./internal/inventoryreading -count=1 -timeout=5m` — PASS.
- `go test -race ./census ./cmd/lsp-trace -run '^(TestCaptureReading.*|TestCaptureSource.*)$' -count=1 -timeout=5m` — PASS.
- `git diff --check` — PASS. Final candidate hashes still matched after these checks.

Native writer result: `evidence/native/run-kb_o6mch`, binary SHA256 `8afe7bbe663d62b4a0005423b584ea0c62a5d9c2a78043a15ab840a0bd2376cf`, **offline-only-passed-NOT-FULL-QUALIFICATION**. No slice-03 hosted/live qualification yet. Close-error handling was inspected, not fault-injected. Output/cancellation failures were tested. Part-content bounds do not bound total projection memory, headers or runtime.

Delivered: separate `census reading` command for exact source/projected evidence with self-contained replay/continuation and fresh validation. No claims, task distribution, submission, reading credit or acquisition restart is delivered here. Existing inventory claim-and-deliver calls (`AcquireTask`/`AcquireWork` followed by `renderInventoryWorkBundleSize`) remain unchanged. In this engineering checkout, `census read` reads `census.json` and emits retained evidence; it is distinct from task delivery. The protected checkout's current help directs post-census work through `inventory read`. These source observations are not a claim to have reconstructed every older census workflow.

Shared-coordination acceptance in slice 08 must preserve the complete interaction, not merely an assignment store: request eligible work → receive task plus evidence-reading handoff → read/resume → submit domain response → recover a lost acknowledgement by exact retry → request more work. This remains planned through both inventory and refactoring.

## Baseline qualification — before slice 01

Evidence: `/private/tmp/lsp-capability-baseline.crj0nplb/commands.json` and numbered stdout/stderr files.

| Command | Result |
|---|---|
| `python3 -m unittest discover -s scripts -p test_native_contracts.py -v` | PASS — 14 tests |
| `python3 -m unittest discover -s tests/e2e -p 'test_*.py' -v` | PASS — 27 tests |
| `go test ./census ./structure ./refactoring ./internal/acquisition/provider` | PASS — all four packages |

The offline Go environment above was applied. No live/hosted/native-full qualification is claimed. The setup commit contains only this ledger and is not a delivered product slice.

Subsequent native baseline at clean setup commit `d05b477c1bba7fa7e3d1f15282dde75d0c4e1ceb`:

- Command: `python3 scripts/check_native_contracts.py --offline-only --include-untracked-go`, with the offline environment above.
- Result: `offline-only-passed-NOT-FULL-QUALIFICATION` (exit 0).
- Evidence: `evidence/native/run-td2nmm1r`.
- Host: macOS arm64; Go `go1.27.4`.
- Candidate binary SHA256: `515ca133fbf7bcdd1c5de6d8fcaea56ccdd85b5c4a13183915d534e3a07d180e`.
- Explicit local modes retained: `offline-only`, `include_untracked_go=true`.
- Live result: `NOT RUN (explicit local mode)`; no hosted qualification.

## Slice 01 — first candidate review, not accepted

- Writer candidate report: `/private/tmp/lsp-capability-slice01.Xd7DyF/HANDOFF.md`; assertion map: `ASSERTION-EVIDENCE.md` alongside it.
- Writer reports passing affected/race/vet/Python/native-offline gates, but only fifteen named RED/GREEN outcomes; other assertions remain GREEN-only. Parent has not accepted this as full frozen-plan qualification.
- Read-only provider/LSP reviewer: `3a0f026b-87a2-439`. Seven source-derived cases were returned: roots/pruning replay, result/error exclusivity, early initialization correspondence, local cancellation, no-plan publication failure, required LSP field types and opaque extension collisions. These are not yet parent-executed reproductions.
- Parent directly inspected census capture/protocol/CLI/tests and provider replay/execution sections; candidate remains uncommitted and unstaged.
- Parent acceptance attempt evidence: `/private/tmp/lsp-capability-parent-review.uo8o75te`. First affected-package invocation hit the tool's 120-second timeout after lsp/provider/census pass output. A JSON rerun of the other packages also hit 120 seconds; retained events contain package passes for CLI/structure/refactoring and inventory PASS/ok output, but no clean aggregate exit. Neither invocation is accepted as a completed gate.
- Existing writer resumed for named regression reproduction, bounded invariant repairs and further counterfactual qualification. Added strict CLI check: separated `--queries` with an empty value must not silently become the no-plan default.
- Original ownership/protected-evidence constraints and P1–P6 remain unchanged. Slice 02 is blocked on slice 01 acceptance and commit.

## Slice 01 — repaired candidate, independent gates and residual findings

Repair handoff: `/private/tmp/lsp-capability-slice01-repair.9KxgC8/HANDOFF.md`; detailed assertion accounting: `ASSERTION-EVIDENCE.md` and `assertion-coverage.csv` alongside it. The writer reports all eight requested repair areas addressed, with 110 named repair outcomes having RED/GREEN evidence. Its broader index reports 135 of 216 capture leaf outcomes with current-phase RED/GREEN, 81 GREEN-only outcomes, and explicitly unwitnessed later/compound predicates. These counts are writer-reported accounting, not parent acceptance of assertion adequacy.

Parent-executed gates on the delivered repair bytes, before the next writer phase:

| Gate | Result |
|---|---|
| `go test ./internal/lsp ./internal/acquisition/provider ./census ./cmd/lsp-trace ./structure ./inventory ./refactoring -count=1 -timeout 5m` | PASS, exit 0 — 56.287 seconds |
| `go test -race ./census ./internal/acquisition/provider ./cmd/lsp-trace -run '^TestCapture' -count=1 -timeout 5m` | PASS, exit 0 |
| `go vet ./internal/lsp ./internal/acquisition/provider ./census ./cmd/lsp-trace` | PASS, exit 0 |
| `python3 -m unittest discover -s scripts -p test_native_contracts.py -v` | PASS, exit 0 |
| `python3 -m unittest discover -s tests/e2e -p 'test_*.py' -v` | PASS, exit 0 |
| `python3 scripts/check_native_contracts.py --offline-only --include-untracked-go` | PASS, exit 0; `offline-only-passed-NOT-FULL-QUALIFICATION` |
| `git diff --check` | PASS, exit 0 |

Every Go/native command used the offline environment above. Exact command/exit/duration records and numbered stdout/stderr: `/private/tmp/lsp-capability-parent-repair.26ha5vsi/commands.json`. Native evidence: `evidence/native/run-10ve2on2`; macOS arm64, Go `go1.27.4`, hosted=false, live NOT RUN. Binary SHA256: `293e34d2ae627e7facc3863b6169d5ecc02b28bac7576057e90b7f8303fa94d3`. Unlike the earlier parent timeout attempts, these calls returned clean aggregate exits. They do not qualify subsequent edits.

Read-only re-review by `3a0f026b-87a2-439` found residual counterexamples. Parent inspected attributable local derivation/source evidence and directly checked these production sites:

1. `provider/capture.go:427–450`: prepared-item authority extraction uses a case-insensitive struct projection, allowing a case-distinct `URI` extension to override the lowercase protocol `uri`. This can admit a directional query whose actual protocol endpoint is out of selected scope.
2. `provider/capture.go:243–248,276–284,666–670` and `capture_context.go:28–35`: typed wrapped cancellation diagnostics conflict with exact-message replay checks; a later joined cleanup deadline can overwrite the original canceled query's classification.
3. `internal/lsp/client.go:72–81` and `provider/capture_initialize.go:17–26`: full-result typed projection can reject a legal case-distinct `Capabilities` extension despite a valid lowercase capabilities object.

These are source-supported counterexamples, not parent-executed failing reproductions. The same writer was resumed to add persistent reproductions, repair exact-key authority/initialization and typed-stop preservation, then close outstanding assertion-specific evidence. Frozen P1–P6, old-path admission, source/version qualifications and one-writer constraints remain unchanged. No slice-01 acceptance or commit; slice 02 remains blocked.

## Slice 01 — exact-key/stop-custody candidate review

- New writer handoff: `/private/tmp/lsp-capability-slice01-exact.eig3af/HANDOFF.md`, with `ASSERTION-EVIDENCE.md`, `assertion-certificate.json`, `assertion-matrix.csv` and final 30-file snapshot `final2-candidate/`. The writer reports 987 Go assertion pairs and 12 independently named Python selector pairs. Independent certificate audit `faa7a62c-0d09-46c` completed; see the reconciliation below. The count is not specification exhaustiveness or proof by itself.
- Parent independently reran uncached affected-package tests, capture race, vet, Python contract/e2e suites, native offline and diff checks. All seven commands returned exit 0. Exact argv, output paths and durations: `/private/tmp/lsp-capability-parent-final.qqz34_y1/commands.json`. The affected run took 57.536 seconds; native offline took 58.882 seconds. The same frozen offline environment was applied. These results qualify only the candidate tested, not later edits or live/hosted execution.
- Bounded re-review by `3a0f026b-87a2-439` reports exact-key URI and initialization findings A/C addressed, and the original wrapped/joined-error producer cases in B addressed. It identifies one remaining B correspondence gap: `FinalContextStops` can omit the independently retained execution stop.
- Parent directly inspected `capture.go:277–286,489–496,674–678`, `capture_context.go` and exact-stop fixtures, then reproduced that gap without modifying the checkout using an external Go overlay. Both cancellation/deadline execution causes, with either only the opposite final cause retained or the entire final list removed, reached the intended rejection assertion and failed. Four behavioral RED cases are retained in `/private/tmp/lsp-capability-parent-final.qqz34_y1/stop-red.log`, exit 1; test source `stop_correspondence_test.go`, mapping `stop-overlay.json`. Genuine fixtures replayed before each corruption. This is an executed regression, not a compile failure or timeout.
- Candidate acceptance and commit remain blocked on that narrow correspondence repair and final evidence adjudication. After the independent evidence audit completed, the same sole writer was resumed for bounded closure below. Preserve existing valid RED records where assertions remain unchanged, and require final-byte GREEN after any repair; do not restart an unrelated broad mutation campaign.

### Independent witness audit and bounded closure assignment

Auditor `faa7a62c-0d09-46c` found no confirmed witness-integrity blocker within its exhaustive accounting and bounded semantic review. It independently checked 987/987 Go pairs, 999 unique matrix rows including 12 Python checks, all 154 literal mutation reconstructions, and 9,180 retained source-file instances across 306 selected receipt folders with zero mismatch. No credited Go mutation changed test/assertion files. The nine nil-panic records were excluded and replaced by direct predicate failures. Parent inspected the attributable local derivation, retained check outputs and mapping implementation before adopting this bounded result. This establishes retained-record consistency, not execution authenticity or exhaustive semantic/specification coverage.

The audit identified name-heuristic requirement mapping errors: A-598da5b410ea (original initialization result bytes) belongs under P2.4 rather than P4.3; A-b98a5f97b84b (no MixedExecutionResult construction) directly supports P2.1 rather than only old-consumer compatibility. Eleven requirement keys lack primary assignments; absence of a primary label does not itself prove missing behavior. Explicit cross-cutting/process dispositions are needed, especially for the complete P3.3 prohibition on returned-endpoint acquisition expansion and P3.4 selected-enumeration distinction. Broad inspection-error suppression witnesses observable rejection, not each internal validation branch; AST guards witness source construction prohibitions, not live execution.

The same writer is assigned only: (1) the parent-reproduced final aggregate cause membership repair and persistent regressions; (2) corrected clause-level mapping using existing evidence first, with targeted guards only for demonstrated gaps; and (3) fresh final-byte GREEN and delivery gates. Existing valid RED witnesses may be reused with explicit unchanged-assertion applicability. Earlier reports remain immutable; a new supplement must bind reused RED and new GREEN. No wholesale rerun of the 154-mutation campaign is requested. Acceptance/commit remained pending at that assignment.

## Slice 01 — final acceptance

Parent accepts the frozen nonrecursive `census capture` / offline `census inspect` slice. Integration receipt: `20261229193955-5078`. Commit subject: `feat: capture capability-independent LSP evidence`.

Closure handoff: `/private/tmp/lsp-capability-slice01-closure.kTNIog/HANDOFF.md`; source delta: `closure.patch`; clause dispositions: `CLAUSE-DISPOSITIONS.md`; assertion supplement: `supplemental-assertions.json`. The closure changes only provider capture implementation, its exact-test sibling registration and the new capture-owned closure tests. Replay now requires the independently retained execution stop to appear in final causes; Finish retains typed execution causes and preserves the execution diagnostic for nil final input.

Parent inspected the attributable child-local derivation, retained results/failures, source patch, current source and all clause dispositions. The original parent overlay now passes all four cancellation/deadline × cause-removal cases. The corrected mapping and source/process dispositions are accepted at their stated evidential level: no claim that caller-visible rejection proves each internal branch, or that AST source checks prove runtime construction. Returned-endpoint non-expansion is supported by the bounded capture/parser source path and existing runtime corroboration, not universal syscall-level proof.

The supplement binds 1,011 Go assertions and 12 Python selector assertions: 999 historical RED witnesses reused under the explicit owner-approved rule, plus 24 new narrow RED witnesses, with fresh current-byte GREEN references. Earlier reports remain historical and immutable. Parent verified unchanged old test files and the registration-only exact-test change; no wholesale mutation campaign was repeated. Counts are accounting, not proof of specification exhaustiveness.

### Independent final gates

Exact argv, exit codes, durations and output paths: `/private/tmp/lsp-capability-acceptance.ns4egmpu/commands.json`. All nine commands returned exit 0 under the frozen offline environment:

- Original parent stop-correspondence overlay: all four cases PASS.
- Seven affected/consumer Go packages, uncached: PASS (55.711 seconds).
- Capture race tests: PASS.
- Vet: PASS.
- Python native-contract tests: PASS.
- Python e2e tests: PASS.
- Native offline with untracked Go inclusion: PASS (60.195 seconds).
- `git diff --check`: PASS.
- `gofmt -l` over delivered Go files: empty output.

Native evidence: `evidence/native/run-pxhx7lfd`; status **`offline-only-passed-NOT-FULL-QUALIFICATION`**; binary SHA256 `fe8a5c4c1459d8a057297b7c04b66c60f1ca891099c0b2a51323b2e1df403fc8`. No live, hosted or full qualification. The earlier interrupted verification attempt is not counted as a completed gate.

### Integrity and ledger reconciliation

Parent integrity receipt: `/private/tmp/lsp-capability-acceptance.ns4egmpu/integrity.json`. All 31 delivered source fingerprints match the final tested snapshot; all 205 supplement files match the writer manifest; 9,875 protected files remain unchanged. The sole protected-file exception is this parent-owned ledger. Parent accepts its authorized storage-policy and subsequent tracked-clean reset edits separately; the writer's original protected-equality failure and drift report remain valid historical evidence, not rewritten as a global equality pass. No production source changed after the completed parent gates.

### Limits and next boundary

Slice 01 retains source objects and original protocol params/results; it does not implement Git-backed source retention, tracked-clean admission, exact source-range reading, recursion, grouping, inventory readiness or acquisition restart. Inspection explicitly defers selected-source body verification. Preserve `ANALYZED_VERSION_UNVERIFIED`, `authority=0`, `accepted=false`, `completeness=UNKNOWN`, `absence=PROHIBITED`; product-slice acceptance does not confer semantic acceptance on captured evidence.

Next boundary was explicitly scoped in [slice-02 plan](capability-slice-02-plan.md): the owner-approved tracked-clean / commit-backed capture revision and offline source resolver together, including local object availability/retention, experimental-carrier rejection and explicit future export scheduling. No automatic checkout, network fallback or persistent LSP daemon is introduced by slice-01 acceptance.

## Slice 02 — frozen successor contract

Read-only planner `c9284f87-79ef-490` supplied a source-backed proposal. Parent inspected attributable child-local investigation/specification builds and supporting source, including capture publication/inspection, `sourceposition.Offsets` and inherited launch environment. The plan was partially adopted: keep a failed diagnostic carrier when postchecks fail rather than discarding collected LSP evidence. The initially adopted configuration-provenance work was subsequently removed by the owner-approved reset below.

The frozen [slice-02 plan](capability-slice-02-plan.md) makes the capture/storage revision explicit: v2 experimental provider/census carriers, one existing repository per invocation, committed tree/blob selection, tracked-clean pre/post checks, all untracked/ignored files allowed, no configuration subsystem, local-only blob resolution, and independent exact source-range reading. This is the reusable source-reading foundation for later symbol-range correspondence, not a per-symbol snippet store. Old experimental v1 captures are explicitly rejected, not silently migrated. Legacy noncapture validators remain unchanged. Source admission and provider success remain separate.

Owner-approved reset: slice-02 plan revision 3 removes configuration handling entirely, superseding both the original Go-specific resolver and revision 2's explicit analysis-input replacement. Those additions were parent planning overreach. No resolver, analysis-input flag, extra configuration-file storage or environment/reproducibility subsystem is required. Keep existing provider identity and initialization evidence; retain `ANALYZED_VERSION_UNVERIFIED`. Go remains the implementation/test language, not a captured-project requirement; non-Go capture/read fixtures remain required. The writer was redirected to remove only slice02-added configuration work, preserve independent Git/range work and historical reports, and qualify the revised boundary with targeted witnesses and fresh final-byte GREEN. Earlier new-contract GREEN does not qualify revision 3.

### Slice 02 initial revision-3 handoff — acceptance blocked

Writer handoff: `/private/tmp/lsp-capability-slice02.4GcgBU/HANDOFF.md`. Parent independently passed nine gates on the matching 31-file candidate (`/private/tmp/lsp-slice02-parent.bsujiswe/commands.json`); native run `run-x11rfglr` remains `offline-only-passed-NOT-FULL-QUALIFICATION`, binary SHA-256 `51176363910fc995a1c39d4e1eed5b2e71fffb6134b0e25bf24910fab41e9ca6`. These passing suites do not establish acceptance.

Independent read-only review (`/private/tmp/lsp-slice02-independent.1W1Jkz/REVIEW.md`) found two blockers in Git status admission: recursive submodule status invokes an unchecked nested clean filter, and nested untracked-only files incorrectly cause tracked-clean refusal. Parent reproduced both behavioral failures against unchanged candidate bytes in `/private/tmp/lsp-slice02-parent.bsujiswe/nested-status-red.log`; the clean control passed. Case-sensitive removal of inherited Git environment keys also requires a portability correction for Windows, without claiming Windows execution of this candidate.

The sole writer is assigned a narrow closure: prevent nested worktree scanning while retaining outer tracked/gitlink identity checks; remove mixed-case inherited Git routing overrides; add targeted guards and fresh final-byte verification. Nested repository contents are outside one-repository capture, while the outer gitlink identity remains tracked. No recursive configuration subsystem or blanket refusal of unselected gitlinks is authorized. Preserve the initial handoff and all historical evidence unchanged. Acceptance, staging, commit and push remain pending closure.

Slice-01 CI run `52599097691` has now completed successfully on Linux, macOS and Windows. This hosted result qualifies the prior pushed commit, not the slice-02 candidate.

### Slice 02 closure — accepted for offline delivery

Accepted receipt: `20261229215157-1466`. Closure handoff: `/private/tmp/lsp-slice02-git-closure.LZXFM1/HANDOFF.md`. The four-file closure changes two production expressions: status uses `--ignore-submodules=dirty` to avoid nested-content scanning while retaining gitlink identity changes, and inherited Git environment names are sanitized case-insensitively. Persistent pre/post regression tests and documentation accompany those changes; no new subsystem was introduced.

Parent independently passed the previously failing unchanged probe plus admission tests (`/private/tmp/lsp-slice02-parent.bsujiswe/closure-green.log`) and capture race suites across Git/provider/census/CLI (`closure-race.log`). Parent verified all 32 candidate file hashes against all nine final writer gate receipts and verified the original and closure report inventories (`closure-integrity.json`). The earlier nine parent gates remain evidence for the pre-closure candidate, not mislabeled as final-byte runs. The final writer gates cover named/affected/race/vet/Python/format/diff/native checks. The closure adds 39 named cases and ten additional cardinality witnesses without rerunning or remapping the prior 1,129-row campaign.

Final native run: `run-q0d95_lk`; binary SHA-256 `31f706d090bd68f41a7619bec706e7de9506fabbe88e0b77f292e2e9b677f2d3`.
Qualification remains **offline-only-passed-NOT-FULL-QUALIFICATION**. No new live-provider, hosted-platform, linked-worktree execution, continuous-isolation, analyzed-version, configuration-completeness or semantic-readiness claim is made. Object retention remains the repository owner's responsibility. Commit subject: `feat: add Git-backed capture and exact source reading`; push targets only `origin/experiment/minimal-inventory` under standing authorization.

Parent retains the ledger and plan; the same sole implementation writer owns only the plan's stated code/test/user-documentation paths. The writer must derive its implementation locally, qualify changed predicates with targeted witnesses, preserve prior reports and provide final-byte evidence. Parent acceptance, commit and push follow independent verification. No delivery or hosted qualification is claimed by freezing this contract.

## Slice04 parent acceptance

Accepted offline under the corrected local-Git contract; integration receipt `20261230035724-4264`. Writer `7d8f8c33-ed06-4ad` and read-only reviewer `ccddf1e5-7f85-4b8` supplied retained evidence inspected by the parent. Independent parent affected tests passed: census 54.189s and CLI 23.726s; diff check clean.

The delivered path is occurrence → qualified capture-scoped subject → shared resumable source excerpt. Raw observations, availability, ambiguous correspondence and conflicting extents remain explicit. Source-bearing success requires local Git and retained objects; missing Git remains explicit unavailable, with no fallback. The original parent dispatch omission and contradictory empty-PATH-success requirement were corrected openly; earlier failed records remain preserved.

Evidence: `/private/tmp/lsp-capability-slice04.BMgCez/successor.b3t4t2/{HANDOFF.md,PROCESS.md}`. Controlled fixtures cover main/run cross-channel subject equality, deleted-workspace blob reading, fresh-process continuation, hostile shapes, source failures and legacy cursors. Digest/length and invalid-UTF8 controls are selected-source unit checks; close failure is injected at the shared CLI boundary. Static review found no concrete defect; this is not exhaustive correctness. No real-data semantic/cross-capture identity, analyzed-version verification, hosted/live qualification or slice06/12 migration is claimed.

## Slice05 parent acceptance

Accepted bounded offline relationship integration; receipt `20261230043016-7705`. Both services re-inspect capture evidence; four facets retain original query/result meaning, independent availability, directional caller-owned sites, exact occurrence/component tokens and existing slice04 subject links. Relationship source selection composes the shared resumable reader without changing existing source/evidence/symbol cursor bytes.

Evidence: `/private/tmp/lsp-capability-slice05.MQ7Gvx/{HANDOFF.md,PROCESS.md}`. Parent inspected attributable writer test/derivation records and independent reviewer source/replay evidence; reviewer found no concrete defect within static-review scope. Parent independently ran affected suites: census73.135s, CLI25.592s, diff clean. Writer owner regressions, vet, build and six restored representative counterexamples are separately recorded, not exhaustive proof.

Controlled committed fixtures exercise independent methods, direction and cross-file prepared endpoints, location variants, duplicate sites, exact subjects, actual endpoint/site excerpts, missing Git/blob, deleted workspace and fresh-process continuation. Private inspected-view fault controls and injected close errors remain explicitly distinguished. Initial sibling-agent handoff access failure was corrected before implementation. No new acquisition, semantic or graph completeness, analyzed-version, hosted/live, cross-platform or05a/06/12 claim is made.

## Slice05a repaired parent acceptance

Accepted successor `/private/tmp/lsp-capability-slice05a.Z7s4zD/repair.4sTkKE/`, receipt `20261230110112-0864`. Original final3 remains preserved and was not accepted: independent review identified slash-delimited pruning bypass and support-reading pages incorrectly claiming selected-source verification. Capture-local admission now applies existing relative-path pruning consistently in producer/replay/support validation without changing legacy policy owners. Support pages explicitly report `VERIFIED_SUPPORT_SOURCE_ONLY`; ordinary selectors remain selected-only.

User-approved mixed-hop policy: down combines definitions/outgoing calls; up combines references/incoming calls, independently from explicit seeds. Each relationship step counts one hop; preparation/source loading count zero. Exact reuse and finite BFS preserve cycle/convergence observations, opaque item identity, pinned source identity and explicit stopping reasons. No backwards compatibility layer: successor plans/carriers reject incompatible inputs; retained evidence is untouched.

Parent independently verified repaired provider70.334s, census92.439s and CLI29.327s affected suites plus clean diff. Original reviewer inspected the repair and resolved both findings with no new concrete issue in its narrow scope. Writer successor records pre-fix failures and affected/race/vet/build/fingerprint results separately. Source-derived review is not exhaustive correctness; test-process continuation is not deployment proof.

Qualification is controlled offline only. Existing optional request budgets/timeouts/cancellation apply; finite depth is not a global branching/memory/source-byte quota. CLI remains directory-selected; support-only selection is exercised through provider/census APIs. Support DidOpen failure was statically inspected, not separately fault-injected. No live/hosted/cross-platform or actual-language-provider qualification, source analyzed-version proof, graph completeness, grouping/Leiden/Jaccard change, inventory/refactoring migration or acquisition restart is claimed.

## Combined10+06 parent acceptance

Owner combined the internal grouping bridge and inventory migration into one user-facing checkpoint. No separate grouping command: ordinary inventory start admits capture-v3, computes qualified directed Leiden internally, and prepares root-anchored tasks. Every seed is accounted; support-only communities do not produce descriptions. Explicit --subject selects qualified occurrences without numerical partition. No backward-compatibility adapter or retained-evidence rewrite.

Accepted repaired candidate `/private/tmp/lsp-capture-inventory.Eq8M8e/repair.ABWd16`, receipt `20261230192527-0403`. Foundation/projection artifacts remain under `/private/tmp/lsp-combined10-06.kLLCfr` and `/private/tmp/lsp-combined-projection.NzpNmC`; migration coverage under `closure.Qkyoja` is cumulative bounded execution, not a fresh monolithic final suite. Independent reviewer35b73548-cbbf-4b1 identified four defects; all were repaired and rechecked: structure cursor binding, masked duplicate interpreted keys, complete capture-evidence body correspondence, and subject export wording. Earlier defective candidates remain historical evidence, not accepted bytes.

Parent independently ran the repaired executable through the ordinary CLI process worker loop:107.314s PASS. Focused current inventory repair guards62.439s and structure guards18.505s PASS; diff clean. Executable SHA256 ba4e5bf0b87abce071f3cc5f773e73496a6848a3aa2b4719f38198aa347f9a58. The flow covers start, actual rooted membership/source packets, paging, pending-review submission, exact acknowledgement retry, completed-claim recovery, next description, independent candidate read, insufficient grouping and explicit-subject exports. This is controlled process proof, not autonomous semantic authorship or stakeholder acceptance.

Writer records account74 inventory/78 CLI roots using bounded disjoint selections;73/76 ran non-skipped, with three existing opt-in scenarios unqualified: historical frozen capture, optional offline table output, live gopls. These legacy-specific qualifications require separate follow-up; no live/hosted/cross-platform or repository-wide execution claim. Final targeted tests qualify the repair delta, not an independently repeated complete cumulative campaign. Whole workspace/Git deletion is not supported; source files and mutable manifest may be deleted while required Git objects remain. Capture correspondence is not authentication or analyzed-version proof. Refactoring migration/restart and numerical policy changes remain out of scope.

## Slice07 independent-review acceptance

Accepted bounded offline test-only qualification; no production code changed. New native process matrix covers community and explicit-subject approval/rejection: author submits exact fragmented candidate, self-review is durably blocked, separate reviewer reads exact candidate and fixture-defined source extents, invalid candidate/revision/actor/fence and missing-source decisions refuse without snapshot mutation, accepted review retries reconcile, conflicting retries refuse, and fresh processes retrieve exact reviewed bytes or rejection feedback. Rejection stops at pending describe revision2; correction09 and semantic inventory11 are not claimed.

Parent final ordinary-executable runs: community approve142.619s, reject139.478s; subject approve70.731s, reject69.850s. Each ran separately with count1 and timeout5m. Parent 22 oracle controls passed0.295s. Independent reviewer15c7acb7-8d17-4f7 closed the initial source-completeness, persisted-blocking and refusal-classification gaps by source inspection; reviewer did not run tests. Receipt `20261230202505-6274`.

Evidence: original `/private/tmp/lsp-slice07.FNxe75`, accepted successor `/private/tmp/lsp-slice07-oracles.rvvT5H`. Executable SHA256 `e1d5f9d312335951e7d6172e5e62391a04e6d8b7fc0db50e03d0302f8437fe8d`. Earlier subject runs failed because the strengthened test expected the community diagnostic; corrected to the existing subject admission diagnostic with original failures retained. This was not a production defect. All final cases passed.

Qualification remains controlled fixture/procedural identity separation, not autonomous reviewer independence, actual semantic judgment, stakeholder acceptance, exhaustive mutation proof, full-suite execution or hosted/live/cross-platform qualification. Unselected global evidence remains unread. Source loss can refuse at fresh admission rather than a later submit guard.

## Slice09 correction acceptance

Accepted test-only capture-backed correction qualification; production behavior unchanged. Covers community/subject approved correction, rejected resubmission through ordinary work acquisition, and in-flight group-review supersession. Previous approval remains readable during correction but does not approve the new candidate. Replacement approval changes current Reviewed; immutable submissions and grouping history remain. Dependent groups cease to be current and obsolete group claims are superseded. Exact historical retries reconcile without a new decision; conflicting retries and stale targets refuse. No all-revision browsing feature is implied.

Parent initial executable matrix PASS: community248.602s, subject91.391s, rejected-resubmission63.900s, in-flight-group-review232.821s. Independent source reviewer631bfc61-d860-450 found the initial historical rendered-description assertion lacked independent expected identities. Successor binds complete top-level and rendered group descriptions to earlier exact approval tuples, with positive/negative oracle controls. Parent successor affected community PASS244.604s; correction oracles PASS0.219s. Other three process paths were unchanged by the community-only assertion repair. Reviewer resolved the source-level finding; no reviewer test execution claimed. Receipt `20261230215120-6126`.

Original evidence `/private/tmp/lsp-slice09.uV2aYC`; successor `/private/tmp/lsp-slice09-history.IKFrWN`. Binary SHA256 `76c9d341eb575fbd577a66da9a46f748852914783ea6b83ebe551a987c8d3c57`. Initial community and combined supplementary-shard timeouts remain retained; once-only retry checks moved into the shorter subject case without dropping coverage, and supplementary tests passed individually. No production RED or exhaustive mutation campaign claimed.

Limits: controlled offline fresh-process and actor-label separation, not autonomous semantic independence, full slice11, full-suite/hosted/live/cross-platform qualification, or global evidence completeness. Fixture source files are removed while Git remains; a required-blob fault refuses at fresh admission, which does not prove execution of a later submit guard.

## Slice11 semantic inventory acceptance

Accepted bounded offline qualification of the existing semantic grouping workflow, no production change. Capture-backed exact reviewed descriptions feed a nonempty singleton semantic group plus one explicitly unassigned contribution. Two native executable leaves cover approval and rejection/reproposal/approval, exact raw proposal and description bindings, independent reviewer eligibility, member-ID distinctions, wrong/stale/fenced decision refusal, acknowledgement retry/conflict and completed-claim recovery. Approved History and latest Rejection remain distinct per existing schema; no fabricated rejection-history API.

Parent executable approval218.309s and rejection/reproposal194.885s PASS; semantic outcome oracle0.301s PASS. Source-only independent reviewer b42f14c7-73c2-4f2 found no concrete issue in the new test/plan and reused helpers. Receipt `20261230223026-1730`. Shared correction helper changes only add command-log snapshot hashes/existence flags; existing assertions preserved. Slice09 accepted correction/invalidation evidence reused rather than repeating its matrix.

Evidence `/private/tmp/lsp-slice11.ZcyPy4`; binary SHA256 `5bc5d7b75aaa8055ccf94e24f93872b44ed9705256e76c619def60a95aa69779`. Initial wrapped-error, readable JSON indentation and default partial-structural-page test failures remain retained; all corrected on test side. Exact source/proposal bytes are not normalized; readable JSON projection comparison is formatting-tolerant only. Full semantic view is unpaginated; structural fixture read explicitly checks complete selected page.

Limits: one grouped contribution plus one unassigned contribution, not multi-member grouping quality or semantic correctness; controlled actor-label/process separation, not autonomous judgment or stakeholder acceptance. Global evidence unread; completeness UNKNOWN. No exhaustive mutation, full-suite, hosted/live or cross-platform qualification.

## Slice12 refactoring integration acceptance

Accepted shared capture-backed refactoring analysis and exact report-bound source reading without inventory tasks or legacy source joins. Attempt-level call projection preserves queried occurrence even for empty/unavailable results. Candidate policy selects qualified selected-source function/method subjects; support-only subjects remain neighbors. Distinct occurrences/extents and independent directional availability remain explicit. Jaccard threshold0.5/minimum2 shared neighbors and family mathematics unchanged.

New strict self-bound v2 reports undergo fresh complete reconstruction before source reading; self-rehashing alone is not validation. Shared pager consumer revision binds report identity without a second cursor/store. Optional --structure-capture requires exact matching, revalidated community context, never implicit Leiden. Legacy reports/jobs refuse; triage v2 marker blocks historical jobs before claim mutation, preserving existing coordination algorithms. Top-level help was separately authorized and corrected.

Parent full refactoring package PASS120.813s; corrected executable native refactor workflow plus triage/help/preflight PASS42.135s; focused shared capture guards PASS7.883s; diff clean. Independent source reviewer6585acd9-6fb2-44d found no concrete defect after complete production reads; no reviewer execution adopted. Receipt `20261230231938-8126`. Evidence `/private/tmp/lsp-slice12.Cfptci`, help successor `help-successor.jlqcYO`; final binary SHA256 `4efbea9d36df65d1fd3e26147a077052c4481365bc0225d3295c1b1a6c20d349`.

Original fixture, schema, report-cursor and historical-admission failures and RED/GREEN records remain retained. Parent full refactoring run covered final functional code; help-only successor changed no analysis/pager logic. Qualification is offline controlled retained capture/Git, not live/hosted/cross-platform, semantic acceptance, authenticated custody or global completeness. Native source fixtures are single-page; multipage proof comes from reused shared pager guards. Contradictory-set merge is a labeled projection-level counterfactual. Triage remains report-content-only; independent refactoring review remains13.

## Slice13 refactoring review acceptance

Accepted triagev3 contribution/review/correction lifecycle in the same domain store with unchanged shared coordination and guard algorithms. Exact payload bytes and candidate/content identities, stage/generation selectors, prefix-validated acquisition outcomes and release boundaries support independent-actor review, revise/approve, ordinary revision work and explicit correction of approved records. Latest approval remains visible without approving pending corrections; all contributions/decisions remain retained. Exact historical retry returns current state even if the report object is missing; new submissions require fresh report-content validation. Source reading remains independently validated by12 and is not implied by report-content review. Approval never authorizes a code change.

Parent full refactoring PASS128.599s and affected CLI/report/guidance/native checks PASS78.584s. Independent source reviewer d648215f-a339-426 found no concrete production defect but located an obsolete-index complete-outcome schema-test gap. Successor uses returned IDs, correct outcomes, zero tasks and valid unchanged typed digest for44 missing/null negative cases plus2 explicit-zero controls. Parent successor target PASS0.252s; exact ordinary-binary28-phase lifecycle PASS2.482s. Reviewer recheck resolved the gap. Receipt `20261231000815-3174`.

Evidence `/private/tmp/lsp-slice13.4EqLKP`; test-only successor `/private/tmp/lsp-slice13-reviewfix.rJb0py`; unchanged qualified binary SHA256 `08153bb44c6442977a7a35e6670bc892d4b3545d1ca6d8cc09133561bf39f46c`. Original lifecycle RED, path-alias/presentation corrections and timeouts retained. Broad unchanged inventory CLI qualification remains incomplete: producer accounting90 roots,46PASS/2SKIP/5started withoutcompletion/37unreached in sharded attempt; subsequent affected suites and explicit native lifecycle passed. No fullCLI/fullrepo claim.

Limits: offline controlled capture peer and separate actor labels/processes, not authenticated independence, source comprehension, semantic equivalence, stakeholder acceptance, code-change approval or live/hosted/cross-platform proof. Historical job versions reject without rewrite. Slice14 acquisition restart remains separate.

## CI preflight regression repair after slice13

User-reported red CI prompted inspection of18 failed platform jobs across runs52823176380 through52867890774. Combined10+06 commit5f6a81338 changed the detail contract, but two Python positive fixtures retained lsp-trace.structure.v1. All inspected platform failures were the same two e2e-support bridge errors; downstream native/live steps were skipped, not failed or qualified. Parent had not checked these automatic runs promptly after pushes. Earlier slice acceptances remain bounded offline only.

Repair aligns positive fixtures to lsp-trace.inventory-capture-detail.v1 and explicitly rejects both retired detail versions. CodecError preserves CalledProcessError compatibility and raw stdout/stderr while including captured native diagnostics in displayed errors. Parent local e2e-support27 tests and qualification-guard57 tests PASS; no workflow timeout/sharding/consumer admission relaxation. Slice14 writer checkpointed and paused; all11 unfinished slice14 files remain excluded from this repair commit. Automatic exact-revision CI after push remains pending and may expose downstream failures.

## CI inventory test compilation repair

Automatic run52879620943 at a7e5ca7ee passed qualification-guard and e2e-support preflight on Linux, macOS and Windows, then failed inventory test compilation: three legacy structure.Result arguments no longer match the capture-backed refactoring.Analyze API. This exposed an unconverted legacy test boundary after slice12; no native/live qualification resulted.

Updated inventory/retained_owners_test.go to require legacy refactoring admission rejection, while retaining legacy census diagnostic and structure/source-owner assertions. No compatibility adapter or production admission change. Parent affected three tests PASS (16.345s), full refactoring suite PASS (125.924s), repository-wide compile-only check PASS and diff check clean. Compile-only check used the working checkout including paused slice14 and local evidence packages; it is not clean-revision hosted qualification or full test execution. Slice14 remains unaccepted and excluded. Exact pushed-revision CI pending.

## CI exact-selector repair

Run52882625247 at9cf9b5cfb advanced past inventory compilation but failed named-root accounting before shard/live execution. Retired slice12 roots TestObservationStatesAndDirection, TestDuplicateEntriesAndContradictoryObservations and TestMissingReturnedSourceIsPartial remained selected. Replaced with TestCaptureObservationStatesAndDirection, TestCaptureAbsentAttempts, TestCaptureCandidatesAndDuplicateSets, TestCaptureContradictorySets and TestCaptureTerminalUnscored. Exact-match, no-skip and complete-root guards unchanged. Parent verified195 names across17 packages,57 Python runner-contract tests PASS and five replacement refactoring roots PASS (41.049s).

Coverage limits: unresolved returned endpoints are checked as PARTIAL; contradictory-set coverage is a projection-level counterfactual. Existing selected TestCaptureStrictReplay owns duplicate-attempt/extra-observation rejection. Retired legacy graph-edge injection has no identical current executable assertion; capture projection replaces that interface, not a claim of equivalent regression coverage. Newer capture-backed inventory/review/correction/semantic/refactoring process families and lower-level projection tests remain outside this explicit selector. Follow-up must reconcile those selections and bind CAPTURE_INVENTORY_BINARY, REFACTOR_CAPTURE_BINARY and TRIAGE_REVIEW_BINARY to the built executable, with bounded runtime qualification. This repair is not full redesign CI qualification. Slice14 remains paused and excluded; exact-revision hosted outcome pending.

## CI independent-lane and interruption-evidence repair

Run52883734890 reached actual selected execution: macOS/Windows exceeded the10m CLI package budget and Ubuntu exceeded the20m combined job budget. No assertion failure was recorded in inspected evidence; unreached live workflows remain unqualified. Separate six deterministic selected-test lanes and one live lane per OS now retain20m worker and10m selected-test limits. Full package-qualified discovery and disjoint coverage checks remain;195 names/17 packages unchanged. All21 workers must succeed for native-qualified; branch protection is not changed. Lane success is explicitly not full qualification.

Recorder now persists atomic start receipts and direct-file stdout/stderr during execution, with planned versus validated status. Independent review found a Windows newline assumption in a child fixture; parent changed that fixture to explicit binary output, preserving raw evidence unchanged. Parent final76 runner tests and27 e2e-support tests PASS, diff check clean. All11 paused slice14 hashes verified unchanged. Producer evidence /private/tmp/native-ci-repair-4llc5lgb; independent reviewer f5a0db44-8657-46e. Hosted Python3.12/platform behavior and lane timing remain pending; Windows slow single-root risk and newer unselected test families remain open. Product Git-read optimization is separate and not included.
