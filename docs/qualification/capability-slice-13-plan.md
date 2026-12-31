# Capability slice 13 — frozen contract

Baseline: `experiment/minimal-inventory`, `cc768d42c31e721c915d3a1a932c131212cb105e`, clean before work. Sole writer. Parent owns independent acceptance, ledger, commits and push. Slice 14 is not included in this implementation.

## Ownership and authority

Extend the existing refactoring triage owner and `triage.json`; immutable report object, report v2 and ReadOccurrence remain unchanged. No inventory runtime/import, second store, daemon, scheduler, controller, provider, census, structure, analyzer, kernel or shared coordination algorithm changes. Reuse the existing CLI exclusive guard across reopen/mutation/save. Do not expire or take over guards. Approval is approval of an investigation record against frozen report content, never code-change approval, semantic equivalence, source-reading proof, or authenticated independence. Actor labels provide procedural separation only.

## Persisted contract

Triage v3 strictly rejects old jobs before mutation, without migration or adapters. Persist immutable initial pair bindings, assignment history and submission history, not duplicate authoritative current state. Pure replay derives current task, pending candidate, latest-approved candidate, feedback and ordered history. Assignment identity binds submission-prefix At, full optional requested Target and original Outcome, separately from mutable Disposition. Reopening validates claim eligibility at its historical prefix, not just answer/assignment equality.

Comparable tasks bind stage, generation, candidate identity, complete report StoredObject ID and Bytes, pair index and ordered endpoint IDs. Kind is pair-triage or pair-review; Revision is deterministic and opaque. Answer is strict one-of contribution or decision. Capture exact nested JSON spans as byte slices for persistence, not RawMessage. Contribution has Disposition (investigate-further or insufficient-evidence) and Rationale; decision has Candidate, Disposition (approve or revise) and Rationale. Candidate identity binds domain version, run, full author task, actor, assignment, content digest and byte length. Content identity is separately exposed. Reject unknown/case-folded/duplicate/missing/null fields, invalid UTF-8, malformed digests and invalid lengths. Outer formatting does not affect identity; exact payload byte changes conflict.

## Lifecycle

Author contribution creates one pending candidate and exact review. Reviewer must differ from that candidate author. Approve/revise closes review and increments author generation. Revise makes ordinary authoring pending; approve updates latest-approved and permits new authoring only by explicit targeted correction. A correction claim is outstanding; release before contribution settles the prior approval without a new candidate. Prior approval remains visible during correction and revision requests; replacement approval supersedes current only, preserving history. Original or different author may correct; previous reviewer may review a new candidate unless its author. Never replace a pending candidate or allow parallel review.

Use shared Replay (including Target) before eligibility, Claimed for exclusion, Fence before new transitions, Retry before current-stage validation. Exact previously accepted retries survive later corrections and missing report objects and return current state now. Conflicting same-task payloads and never-accepted stale tasks fail. Persist blocked/waiting/complete outcomes and require a fresh request to reconsider; self-review is blocked rather than complete. Check cancellation before work and publication. Output failure after commit does not undo history.

Every new contribution/decision freshly validates immutable report object and selected pair. Exact retry may recover without report. Missing source blocks ReadOccurrence source reading, not report-content review. Expose frozen report locator and full reference for existing refactor read. New reports require new jobs.

## CLI and reading

Preserve start/claim/read/submit/release. Add all-or-none claim selectors --task ID --revision REV --kind pair-triage|pair-review; read requires all three. Resolve to complete current or retained task, never user-forged partial bindings. Store full Target for replay. Return current selectors in reads and receipts. Existing readablejson/inventoryreading pager transports exact payload JSON as a lossless string with digest and length and ordered decision history. Cursor binds run, exact task/stage/candidate and projected history revision; relevant changes make continuation stale. No second cursor store.

Stage-specific examples and executable argv actions include ReplayClaim, ReplayRead, ReadNext and Release; resolve absolute executable before mutation. Save exact submission before sending; independently driven next claims require new request identifiers, not parent dispatch. Source actions retain occurrence tokens and frozen report locator and qualifications. Reading a partial page is not evidence of whole-report insufficiency.

## Authorized files

`refactoring/triage.go`, minimal `refactoring/triage_*` splits/tests; `cmd/lsp-trace/refactoring_work.go` and colocated tests; `main.go` help only if syntax requires; README, docs/refactoring-work.md and embedded retained-work skill for necessary native guidance. Guard helper changes require reporting exact blocker first. Parent ledger is untouched.

## Qualification and evidence

Retain a meaningful RED for new behavior and GREEN after implementation. Keep every setup failure and successor log, no overwrite. Use unique `/private/tmp/lsp-slice13.XXXXXX` for HANDOFF, PROCESS and logs/hashes. Offline: unset GORACE GOOS GOARCH MINIMAL_LIVE_GOPLS; GOENV=off GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOWORK=off GOTELEMETRY=off GOPACKAGESDRIVER=off GOFLAGS=-mod=readonly.

Bound each meaningful phase to five minutes. Named lifecycle/identity/strictness/retry/history/self-review/stale-cursor/release/cancellation/source-vs-report/output-failure/guard tests; normal affected-package tests and focused race; full refactoring within five minutes or deterministic disjoint test-root coverage with exact accounting. Compile, vet and diff checks. No agents, network, live services, MCP, installs, worktrees, history rewriting, staging, commits or push; local fixture Git commits allowed.

Ordinary built-binary/native-action chain: capture → report12 → start → author → different reviewer revise → correction → approve → targeted correction → review, with old approval readable while pending. Verify exact payload bytes, candidate/content identities, lengths, decisions, historical retention, closed-claim replay, conflicting retry and exact recovery after save/output failure. Refuse wrong actor/task/candidate/revision/assignment, report/pair ID/length tampering, unknown/case/UTF-8 input. Missing report refuses new transition but permits accepted retry; missing source refuses source reading while report-content review remains available. Record exact binary/source hashes, phase coverage and all failures. Controlled semantic qualification only; never claim fully read source.

## Delivery

Deliver the connected working loop, not an isolated framework. Report any genuine scope blocker precisely. Parent independently reviews, reruns, accepts, commits and pushes each slice.
