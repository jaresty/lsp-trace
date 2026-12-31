# Retained-report investigation, review and correction

`refactor work` is a passive worker-driven CLI loop over selected zero-based pairs
from one immutable **report v2**. **Triage v3** owns `triage.json`; older jobs are
refused before mutation, not migrated or rewritten. There is no second task store,
inventory dependency, daemon, provider fallback or parent-per-assignment dispatcher.

Approval means approval of an exact investigation record against retained report
content. It is **not** code-change permission, semantic equivalence, authenticated
independence, source correspondence, source-reading credit, or an upgrade to the
report's authority. The qualification ceiling remains present throughout.

## Native loop

```text
lsp-trace refactor work start REPORT_JSON DIRECTORY --pair 0
lsp-trace refactor work claim DIRECTORY --worker author --request author-1
lsp-trace refactor work read DIRECTORY --task ID --revision REV --kind pair-triage --after TOKEN --size 1
lsp-trace refactor work submit DIRECTORY SAVED_ANSWER_JSON
lsp-trace refactor work claim DIRECTORY --worker reviewer --request review-1
lsp-trace refactor work release DIRECTORY --assignment ID --worker reviewer
```

Use returned `SubmissionExample` for an editable JSON answer. Author examples have
exactly one `Contribution` object with `Disposition` (`investigate-further` or
`insufficient-evidence`) and nonblank `Rationale`. Review examples instead have one
`Decision` object with exact `Candidate`, `Disposition` (`approve` or `revise`) and
nonblank `Rationale`. Preserve Actor, Assignment and the complete Task. The separate
machine `Example` field retains base64 payload bytes; it is not the editable wire
submission. Placeholders intentionally are not valid answers.

Save the complete answer before sending. Unknown, duplicate, case-folded, missing
and null binding/payload fields and invalid UTF-8 reject. The exact nested payload
JSON span is identity-bearing: whitespace and escaping changes conflict on retry.
Outer envelope formatting does not change identity. Snapshots retain payloads as
byte arrays (base64 JSON strings), never compacting embedded JSON. Candidate ID
binds run, full author task, actor, assignment, content digest and length; it is
not the content digest. Tasks bind stage, generation, candidate, report ID **and
byte length**, pair index and ordered endpoints. Revision is opaque.

A contribution creates one pending exact review. The review actor must differ
from that candidate's author. Actor strings enforce procedural separation only;
they do not authenticate people or establish independent reasoning. `revise`
returns the pair to ordinary authoring with a new generation and retained feedback.
`approve` advances generation and updates latest-approved, but ordinary claims do
not reopen it. The original author or another actor can correct; the previous
reviewer may review a new candidate unless that reviewer authored it. Pending
candidates cannot be replaced or reviewed in parallel.

## Deliberate corrections

Use `Current.Task` from a receipt/read and a NEW request:

```text
lsp-trace refactor work claim DIRECTORY --worker corrector --request correction-1 --task ID --revision REV --kind pair-triage
```

All three target flags are required together; read always requires all three.
The CLI resolves selectors to a complete current or retained task, not a fabricated
partial binding. An active correction claim is outstanding work. Releasing it
before contribution returns the approved pair to settled status. Latest-approved
remains visible during pending or rejected correction. Only replacement approval
supersedes it; ordered contribution/decision history is preserved. A new report
requires a new job, never changing an existing pair's frozen evidence.

## Reading and evidence

Read `Reading.Parts[].Text` (or `Parts[].Text` on read), following `ReadNext` for
necessary evidence. Unread pages are not insufficient evidence in the full report.
Review the exact candidate independently; disclose unread scope and limitations.
If unable to finish, explicitly release rather than guess a disposition.

The existing reversible readable-JSON pager delivers selected pair/endpoints,
qualified report metadata, current candidate, latest approval, feedback and history.
Each payload is a lossless JSON **string** with digest and byte length. Presentation
bytes are not the original payload bytes. Page metadata returns current selectors;
full history/content travels through the pager. Content parts retain the existing
16,384-byte/1,000-LF limits; those limits do not bound total decode memory or all
page metadata. Omitted report collections remain explicit. No reader session is
persisted. Cursors bind run, exact task/stage/candidate and projected history;
relevant submissions stale prior cursors, while unrelated claims do not. Restart
using current selectors when stale; retained tasks remain readable with fresh cursors.

`ReportLocator`, full `Task.Report`, occurrence tokens and `ReadSource:*` argv
provide the existing slice12 source-reading route:

```text
lsp-trace refactor read FROZEN_REPORT_LOCATOR --occurrence TOKEN --size 1
```

Every new contribution or decision freshly verifies the frozen report object and
selected pair. Source unavailability can prevent source reading without preventing
report-content review. Do not interpret review as successful source verification.

## Recovery and ownership

Returned `Actions` are argv arrays with the actual absolute executable resolved
before mutation, not shell strings. Preserve each argument including spaces. Replace
`<ANSWER_JSON_PATH>` and `<NEW_REQUEST_ID>`; never execute placeholders literally.
`ReplayClaim` includes the original worker/request and full target selectors when
applicable. `ReplayRead`, `ReadNext`, `ReadStart` and `Release` retain their native
bindings. Workers independently request further work with new request identifiers.

Waiting, blocked and complete requests are persisted outcomes, not polls. A new
request is required to reconsider them; self-review is blocked, not complete.
Release requires the active assignment's actor and is not repeatable; recover its
outcome with ReplayClaim. Replaying a closed claim never allocates new work.

An exact accepted answer retry precedes stage/fence/report checks, so recovery works
after later corrections and even if the report disappears. `Receipt.Current` is the
current state **now**, not the original transition; `Duplicate=true` does not imply
that answer remains approved. A conflicting retry fails; a never-accepted stale
answer fails. Cancellation is checked before work/publication. Output failure after
commit does not undo history: retry the exact saved answer. PostAssignmentError
also means the claim committed; recover its presentation or release, not a new claim.

The existing exclusive `.inventory-writer` guard spans reopen, mutation, save and
output. There is no age/PID takeover, automatic expiry or second guard implementation.
After a crash, establish quiescence before manual guard removal. Cooperating CLI
exclusion is not hostile-path protection, authentication or a power-loss guarantee.

The single owner replays immutable initial pair bindings and submissions. Historical
assignment eligibility is rechecked at its submission prefix, with original outcome,
full target and explicit release boundary retained separately from current disposition.
Snapshot digests detect inconsistencies, not wholesale authenticated history replacement.

Optional parent guidance: `lsp-trace skills show lsp-trace-retained-work`. Controlled
native tests qualify mechanics only; they do not prove comprehension, fully read source,
model restart, semantic equivalence or external acceptance.
