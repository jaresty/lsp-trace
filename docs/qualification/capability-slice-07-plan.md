# Slice07 — frozen test-only qualification plan

Baseline: `5f6a813385d25e810f619852c2d0ebb25249dc22`, branch `experiment/minimal-inventory`; clean before writing. Frozen before test changes. Parent owns acceptance, ledger, staging, commit and push.

## Outcome and unchanged contract

Qualify the existing capture-v3 → ordinary inventory start → author A exact description → different actor B exact review → durable decision → fresh-process recovery loop. Use existing `Decision{Candidate, Approve, Reason}` and `inventory respond`; add no command, framework, taxonomy or production behavior. Pending is not approval. Rejection retains feedback and advances describe revision2; correction09 and semantic grouping11 are excluded.

Different actor labels establish only procedural exclusion. This controlled fixture is not autonomous independent execution, actual semantic judgment, exhaustive source reading, analyzed-version verification or stakeholder acceptance.

## Source basis

Inspected current `inventory/api.go` apply/submit, `assignments.go` pending/acquire/release, `submission_operation.go`, `packet.go`, `reviewed.go`, `reference.go` validateSubmission, `group_packet.go` validateGroupSources, and `capture_preparation.go` captureBody. Existing process test stops after candidate reading. Attributable source map: ROOT `01a1070d-1392-7797-8214-2c7836f6d572`, child `1bc4c9cb-93f7-493`, final event `0ff0047e8d8b5b7dbb8070d30986378868b9d129b1481cbed4cbe995235b1070`; inspected via native events with complete payload. This map is not execution proof.

## Required guards P1–P7

1. Four disjoint fresh fixtures: community/approve, community/reject, subject/approve, subject/reject. Build unchanged production and execute the ordinary binary through `CAPTURE_INVENTORY_BINARY`. Reuse `projectionFixture` and its controlled retained capture; no live provider.
2. Save and submit exact candidate bytes. Check pending candidate identity and no reviewed revision. Target author self-review and replay durable blocked/no-assignment. B targets that exact review. Use a candidate larger than a native part; reconstruct contiguous candidate fragments and verify metadata digest, byte length, revision and complete saved bytes. Follow native pages, record delivered member bodies and explicitly unread global evidence.
3. Refuse wrong candidate/revision/actor and a released assignment both before and after replacement, preserving exact snapshot bytes. No refused decision may produce reviewed state. B's replacement targets the same task/candidate.
4. After native reading, hide only one fixture-owned required loose Git blob. Approval must fail without snapshot mutation. Restore original bytes before a fresh process. Existing focused owner tests supplement mandatory non-root and source digest/length checks; distinguish them from process evidence. No engineering repository source fault.
5. Submit approve/revise with a saved reason file. Discard first acknowledgement as a consumer, retry identical payload and require Accepted+Duplicate. Changed reason and changed decision conflict without snapshot mutation. This models withheld consumption, not forced pipe failure.
6. Fresh process replays completed review claim and reads index. Approval's exact Reviewed selector returns original bytes/ref/revision/digest/length. Rejection's Rejection selector returns exact candidate and reason, revision2 is pending and no approved description exists. No correction submission.
7. Keep changes test-only plus this frozen plan. Preserve command argv/stdout/stderr and candidate binary pre/post SHA256, original failures and complete case matrix in a unique `/private/tmp/lsp-slice07.*` directory. No invented baseline RED or blanket mutants. If a genuine production defect appears, retain its failing assertion and report exact minimal production scope to parent before editing it.

## Write boundary

Preferred new file: `cmd/lsp-trace/inventory_capture_review_process_test.go`. A narrow extension of the existing process helper or focused owner-test sibling is permitted only if needed. No production/kernel/provider/Gitreader/graph/compatibility/refactor/workcoordination changes. Parent ledger is untouched. Existing worker guidance changes only on demonstrated need.

## Verification

Offline environment: unset GORACE, GOOS, GOARCH, MINIMAL_LIVE_GOPLS; GOENV=off GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOWORK=off GOTELEMETRY=off GOPACKAGESDRIVER=off GOFLAGS=-mod=readonly.

Execute each four-way process subtest separately with `-count=1 -timeout=5m`; never infer omitted cases passed. Run selective existing submission-authority, mandatory-source, digest/length, fence/retry checks, plus focused race where relevant. Compile affected packages, vet, gofmt and diff check. Avoid full multi-hour inventory suite, live/network/install/MCP/agents/worktrees/history/config/job mutations. Report bounded qualification only; parent performs independent review/rerun and acceptance.

Evidence directory for this execution: `/private/tmp/lsp-slice07.FNxe75`.

## 2026-12-30 — test-oracle correction addendum (original plan retained)

Parent reran the original four cases successfully but identified three oracle gaps; this does not establish a production defect. Successor evidence is `/private/tmp/lsp-slice07-oracles.rvvT5H`; original records remain immutable.

- Strengthen source assembly: retain each member's first total/digest, reject inconsistent later metadata and offsets, always verify final completeness and digest, and compare every selected member to the fixture-defined exact function extent. Bind opaque subject IDs through setup-time capture occurrences with independently known file/name/line/character extents, not through delivered source bytes. Preserve all candidate checks. Add small error-return oracle controls for truncation, corruption, metadata drift, missing members and self-consistent but wrong body bytes.
- Inspect the persisted snapshot immediately after the first self-review attempt: exactly one author-a/self-review coordination record, blocked outcome/disposition, exact review Target, zero assigned Task, nonempty identity/reason and submission position1. Replay equality alone is insufficient. Snapshot access remains a test-control oracle, never worker evidence.
- Each negative native command must exit1 with its expected existing inventory domain classification: invalid candidate, stale revision/actor/fence/retry, invalid Reviewed selection, or the mode-specific fresh capture admission refusal for missing source (community: exact-reference projection mismatch; explicit subject: readable selected-source shared subject required). Launch/runtime failures and wrong classifications must not satisfy a refusal assertion. Preserve unchanged-snapshot and no-Accepted assertions. Add small classification and blocked-record oracle controls.
- Rerun all four disjoint process cases with explicit ordinary executable SHA, `-count=1 -timeout=5m`, plus focused oracle/compile/vet/format checks. No production changes, broad campaign, parent ledger changes or publication. Parent retains acceptance.
