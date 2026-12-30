# Retained-report pair triage

`refactor work` is a passive CLI pull loop over explicitly selected zero-based
pairs from one supplied v1 refactoring report. It neither starts a provider nor
fetches referenced census, structure, or source objects. Existing `refactor`
analysis and inventory interfaces remain separate.

```text
lsp-trace refactor work start REPORT_JSON DIRECTORY --pair 88297 --pair 97675
lsp-trace refactor work claim DIRECTORY --worker worker-a --request request-1
lsp-trace refactor work read DIRECTORY --task TASK_ID --after TOKEN --size 1
lsp-trace refactor work submit DIRECTORY ANSWER_JSON
lsp-trace refactor work release DIRECTORY --assignment ASSIGNMENT_ID --worker worker-a
```

Start refuses an existing directory. It retains the original report once through
the immutable publisher, using digest and exact byte length. Failed publication
may leave an incomplete job directory or immutable orphan; it is not a successful
job and is not automatically overwritten. Original report paths are not future
read authority. Keep the retained object available; there is no fallback/recapture.

Claim returns exact assignment/task/revision/report/pair bindings, a response
example, and the first reading page (or a postassignment presentation error).
Replace the example rationale with your own nonblank UTF-8 rationale. The only
response dispositions are `investigate-further` and `insufficient-evidence`.
Neither approves code changes, equivalence, a semantic abstraction, source
validity, or the producer's Score/Admitted assertions. The qualification ceiling
is repeated in job, reading, work and submission receipt data.

Preserve the exact answer before submitting. If acknowledgement is lost, retry
that answer. `Accepted=true, Duplicate=true` recovers the accepted response, not
original acknowledgement bytes. Changing actor, assignment, task/revision,
report/pair, disposition or rationale is not an exact retry. Response and claim
completion replace one domain snapshot together. No separate coordination store
exists. Reading grants neither ownership nor completion credit.

Repeat the same worker/request to recover its disposition, including completed,
released, waiting or no-work outcomes; use a NEW request to obtain more work.
Presentation size is not request identity. Release is explicit and requires the
active assignment's worker. A repeated release is stale; replay the original
claim request to recover its released disposition. Inventory retains its own
richer review/correction semantics and current-state duplicate receipts.

Reading derives only the selected pair, endpoint candidates and qualified report
metadata. JSON locations identify selected records; omitted collections are
listed explicitly. Numerical structure contributes only its header/provenance,
not unrelated roots, communities or members. The reversible formatter preserves
selected null/missing values, and the splitter preserves exact UTF-8 text with
16,384-byte/1,000-LF content limits. Digests, lengths, offsets, producer spans,
replay and next tokens bind the presentation. Page headers, total decode memory,
and runtime are not bounded by content-part limits. Each read freshly checks the
original object; the entire report is decoded for strict admission, but unrelated
pairs are never formatted into pages. There is no persisted reader session.
Unsigned cursors are navigation data, not authorization.

Mutating CLI operations hold the existing exclusive snapshot guard BEFORE open
and through commit/delivery. The guard suffix remains `.inventory-writer` for the
shared admission implementation, including `triage.json.inventory-writer`.
There is no age/PID takeover or automatic expiry. After a crash, an operator must
establish quiescence before removing a guard. This is cooperating-CLI exclusion,
not authentication, hostile-path protection or a new power-loss guarantee.

The pure `internal/workcoordination` helpers are used by both inventory and
triage for request replay, active fences, release and accepted-response retry.
Domains still own identity, eligibility, evidence validation, presentation and
one-snapshot persistence. This is not a general workflow engine.
