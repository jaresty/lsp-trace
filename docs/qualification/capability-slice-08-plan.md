# Slice 08 — shared CLI task distribution, bounded two-domain checkpoint

Status: frozen scope and acceptance contract; implementation pending. Owner approved moving this bounded slice immediately after accepted slice03, before04/05/05a/10. Baseline `a98dcaf038736f508286f4de59f88915984aef60`, branch `experiment/minimal-inventory`, checkout `/private/tmp/lsp-minimal-inventory`.

## Product outcome

An independently started worker requests eligible work, receives a persisted assignment plus evidence-reading handoff, stops/resumes reading, submits a domain response, recovers an acknowledgement lost after commit, and requests more work. Exercise the SAME extracted coordination mechanics through existing inventory and a small refactoring-report triage consumer. A shared package unused by one production consumer, two copied coordination loops, or a generic mock alone is not delivery.

No parent dispatcher, daemon, lease scheduler, automatic expiry, universal lifecycle registry or execution API. The concrete loop, not package count, is the acceptance target.

## Existing evidence and scope

Read-only planner `b5187d43-ccd9-4fe` identified current implementation seams; parent inspected attributable source reads and directly reviewed `inventory/assignments.go:150–240`, `inventory/api.go:269–378,403–458`, `cmd/lsp-trace/inventory_writer.go:35–54`, `inventory_work.go:39–87` and `refactoring/model.go`. These are source-backed findings, not execution qualification of an extraction.

- `AcquireWork`/`AcquireTask`: stable worker/request/target retry, eligible task selection, active claim exclusion, persisted disposition before return.
- `Owner.submit`: exact previously accepted submission comparison before active-claim checks; changed answer is stale; new submission and completed assignment saved together.
- `inventoryAdmit`: host exclusive file guard before reopen, held through operation; an in-process mutex is not sufficient. Crash residue is not automatically expired or removed.
- `renderInventoryWorkBundleSize`: postcommit presentation failure retains assignment identity; same request recovers claim.
- `packetRevision`: task-local evidence and candidate binding, not global unrelated-work invalidation.
- `refactoring.Report`/`Pair`: report data only. Existing `runRefactor` emits a report, without durable report tasks. No capture-v2 compatibility is implied.

Inventory keeps its current evidence/reader and domain rules. Slice03 `census reading` remains a separate capture-v2 reader; do not force old carriers or arbitrary reports into it. Shared reading utilities may be reused without changing capture semantics. New symbols, relationships, recursion and grouping are not prerequisites for triage of an already fixed report. Slice04 findings remain retained in the planner transcript for later.

## P1 — shared mechanics, domain-owned transactions

Extract the smallest useful coordination mechanics from the existing inventory owner into a small internal owner/package used by BOTH inventory and refactoring triage. Share worker/request replay checks, assignment fencing/active-claim handling, explicit release and exact submission retry/completion mechanics. Keep domain eligibility, task/evidence identity construction, response validation, independent review and presentation in domain adapters. Preserve existing inventory public contracts and persisted identity behavior unless a concrete incompatibility is surfaced to parent before changing them.

Do not create a separately committed coordination database. Each domain job owns one authoritative snapshot containing its domain transitions and coordination history; completion and response persist together. Pure shared transition helpers or a narrow shared owner invoked inside the domain's existing save boundary are acceptable; a new pluggable storage/workflow framework is not. Share actual logic, not only structs or hashing.

Preserve save-before-return, exclusive host admission before reopen, cancellation, output errors and cleanup. An abandoned guard requires operator-established quiescence, not age/PID heuristics. Logical postcommit acknowledgement loss is in scope; no new power-loss durability guarantee. Preserve released/canceled/superseded/waiting/blocked distinctions where inventory already has them. A released or completed acquisition request replays its disposition, never silently reallocates.

## P2 — bounded refactoring domain

Task kind: `pair-triage`. User explicitly selects one or more zero-based pair indices from ONE supplied v1 report. No implicit all-pairs expansion, new discovery, provider acquisition, source inspection, re-analysis, threshold change or grouping. Duplicate/out-of-range selectors are errors. Preserve order deterministically. Scope/authority qualifiers remain visible.

Retain the exact input report bytes once with digest AND byte length using the existing immutable artifact publisher if adequate. Bind job/task identity to exact report identity, pair index, left/right IDs and domain version. Do not treat names as identity, recompute a smaller report and pretend it is the original, or make a mutable input pathname the durable authority. No copying source bodies or whole repositories. Verify the stored identity against original bytes and freshly verify retained report dependencies on use; missing/corrupt evidence fails explicitly, never becomes empty, substituted or recaptured. Capture/reference objects embedded in the report remain reported provenance, not read/fetch authority.

Strictly decode the report and response: reject malformed/duplicate/unknown authoritative keys, unsupported version/policy or false qualification fields, invalid pair selection, missing/ambiguous selected candidate identity and internally contradictory selected-pair data. Preserve null/unknown/missing states. Admission means structurally bound report content, NOT independent proof that its LSP observations, source mappings, similarities or `Admitted` flags are true. Do not invoke old census/graph admission just to authorize report-content triage. State this ceiling in every job, reading and receipt.

Each task presents the selected pair, both relevant candidate records including reported bindings/limitations, and report header/provenance/qualifiers. Do not require workers to consume hundreds of thousands of unrelated pairs. Presentation must be deterministically derived from the exact retained report, with source JSON locations/indices identifying the selection. Reuse the existing reversible formatter/splitter; bounded pages carry exact text, offsets and digest/length. Replay/continuation binds report/task/selection/presentation; fresh process resume works. Unrelated task activity does not invalidate selected reading; selected task changes preserve appropriate fences. Reading itself grants neither claim ownership nor completion credit.

Response: actor, assignment ID, exact task/revision and report/pair binding, `Disposition` equal to `investigate-further` or `insufficient-evidence`, and a nonblank UTF-8 rationale. This is a human/savant triage record about reported evidence. Neither value approves refactoring, proves equivalence, accepts a semantic abstraction or authorizes code changes. The response completes this triage task only; richer review/correction belongs to slice13. Current inventory description/review semantics remain unchanged.

## Concrete CLI contract

Presumed namespace: `refactor work`; revise only on an actual command collision.

```text
refactor work start REPORT_JSON DIRECTORY --pair N [--pair N ...]
refactor work claim DIRECTORY --worker ID --request ID [--size N]
refactor work read DIRECTORY --task ID [--after TOKEN] [--size N]
refactor work submit DIRECTORY ANSWER_JSON
refactor work release DIRECTORY --assignment ID --worker ID
```

Start creates a new job only and refuses overwrite. Claim returns assignment metadata plus first page or an explicit postclaim delivery failure and a replayable reading handoff. The envelope supplies run/task/revision/report/pair identities and the response schema/example needed to construct `ANSWER_JSON`; no guessed IDs or manual joins. Continuation token carries the selected reading position; task must match. Strictly reject empty, duplicate (except repeated --pair), conflicting and unknown flags. Size is presentation preference, not claim identity. Existing inventory claim/read/submit surfaces and existing `refactor` analysis remain supported.

Exact retry recovers the already accepted submission with an explicit duplicate marker, without another domain transition. It need NOT reproduce original acknowledgement bytes: inventory currently returns `Duplicate=true` and a current replayed-state projection. Distinguish immutable accepted response identity from current state in new receipts. Changed actor/assignment/task/revision/payload must not count as exact retry. No frozen-receipt store is required.

## Verified available historical report

Read-only parent intake found `/private/tmp/lsp-live-exploration.32rlQ6/refactor-outgoing.stdout.json`, 488859920 bytes, SHA256 `eb1cf10b64454720ba720c1ca6c710e6264f4f40a628b47521c03335c8ba8bdb`. Metadata projection reports v1, outgoing, policy `SOURCE_QUALIFIED_FUNCTION_METHOD_QUERY_AND_RETURN_WITNESSES_V1`, Authority0, Acceptedfalse, CompletenessUNKNOWN, AbsencePROHIBITED, PairCount241860, Truncatedfalse. Example admitted indices: 88297 (`TestAssignmentEconomicalMetadata` / `TestOfflineTableAssignmentWindows`) and 97675 (`main` / `run`). This is byte/input availability, not fresh semantic validation. Historical review `/private/tmp/lsp-refactor-review.tFWHCO/REPORT.md` is context, not current approval.

Parent DuckDB metadata projection initially exhausted a 2GB limit; succeeded with one thread and 4GB. The pair-index query needed quoted Left/Right struct fields. Do not turn these intake observations into a promised runtime/memory bound. Avoid materializing/projecting the whole report into every page or duplicating it per task. Use small controlled fixtures for inner-loop tests. One final disposable job using the pinned report and two indices should demonstrate ordinary CLI admission/reading/retry if the existing storage/decoder supports it; report a concrete blocker before broadening storage scope. Preserve the report and all historical evidence unchanged. Do not publish the large report in Git.

## P3 — proportionate acceptance

For each production domain, demonstrate with two eligible tasks and independently reopened worker processes:

1. A claims task1; B cannot claim that active task. Worker/request identity conflicts fail. Repeating A's request returns the same assignment.
2. Claim returns usable bound evidence; read a page, stop, reopen and resume/replay exactly. Selected evidence corruption/missing data fails; unrelated task activity does not invalidate the reading.
3. Valid domain response commits together with claim completion. Suppress/fail acknowledgement AFTER persistence, reopen, retry identical response: duplicate acceptance without another transition. Changed response or actor/fence fails.
4. A new request can claim task2; repeating the original request cannot allocate task2. Explicit release is recoverable and permits a new eligible claim without rewriting old history.
5. Presentation failure after claim commit returns/recoverably retains that claim, not an allocation rollback. Precommit admission/save failures leave no successful claim/response. Exclusive host guard spans reopen/commit, including contention from another process.
6. Existing inventory independent-review, correction/revision, exact retry, task-local reading and admission guards remain green. No generic domain completion or read-credit substitution.

Use representative compiling RED/GREEN cases for changed boundaries and fresh final-byte tests, not a per-assertion mutation census. Run affected packages and focused race/vet, relevant Python/native contracts, format/diff; update native selection to exercise real consumers. Retain exact commands/results and final hashes in one new external handoff. Offline Go environment from ledger, cached toolchain only, -count=1 and -timeout=5m. Synthetic fixtures/fake providers only; historical report use is offline consumption, not live acquisition. No full hosted/live claim from local checks.

## Ownership and stop boundaries

One writer in engineering checkout. Parent owns this plan, ledger, staging, acceptance, commits/push. Writer may change narrow inventory coordination/API adapters and their tests, add shared internal coordination owner/tests, add refactoring triage owner/tests and CLI adapter/dispatch, minimally share CLI admission without weakening inventory guard behavior, and update relevant public docs/native selectors. No broad rewrite of inventory replay/semantic/grouping/source owners, capture-v2 storage/reading, or unrelated publication libraries. If existing storage cannot admit the pinned report without such changes, return the exact limitation; do not invent another storage framework.

No worktrees, downloads, provider starts, managed MCP, nested agents, protected-checkout or historical-evidence mutation. No automatic Git changes except later parent commit/push. Child owns its local derivation; parent contract is not a mechanical-execution exemption. Stop at a stable reviewable candidate, with scope changes or genuine unresolved semantic choices reported before expansion.
