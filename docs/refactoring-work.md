# Retained-report pair triage

`refactor work` is a passive CLI pull loop over explicitly selected zero-based
pairs from one supplied self-bound v2 refactoring report from a completed capture. It neither starts a provider nor
fetches referenced census, structure, or source objects. Existing `refactor`
analysis and inventory interfaces remain separate. Incompatible old reports/jobs are
refused, not migrated or rewritten. For fresh source verification, use the separate
`refactor read REPORT_JSON --occurrence TOKEN [--after TOKEN] [--size N]` surface;
report-content triage does not claim that verification.

Optional parent preparation/supervision: `lsp-trace skills show lsp-trace-retained-work`
([parent core](../cmd/lsp-trace/embedded-skills/lsp-trace-retained-work/SKILL.md)).
Workers use `refactor work --help` and returned native Guidance/Actions, with explicit
bounded launch constraints.
This entry point preserves accepted08 coordination; slice12 changes report admission
and supplies separate fresh source reading, not independent semantic review or
qualification of unexecuted inventory review/correction/grouping roles.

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
Ordinary `lsp-trace --help` lists `refactor work --help`, which explains the loop
without requiring a skill. CLI claim/release and read output add `Guidance` and
`Actions`: argument arrays, not shell commands. Pass each element as one argv
value, including directory/worker/request values containing spaces. Replace
`<ANSWER_JSON_PATH>` with your saved answer path and `<NEW_REQUEST_ID>` with a
new request identifier; never execute placeholders literally.

Read the plain `Reading.Parts[].Text` (or `Parts[].Text` for read). Read enough
selected pair and endpoint evidence before choosing a supported disposition.
Unread pages are not missing or insufficient evidence in the full report.
Use `ReadNext` to continue; consult later Header/provenance as needed. If you
cannot finish, explicitly release rather than guess a disposition. These are
guidance, not new admission or reading-credit rules.

Replace both example disposition and rationale; the disposition is deliberately
an invalid placeholder, not a recommendation. Preserve the exact bindings and
write your own nonblank UTF-8 evidence-grounded rationale. The only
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
`ReplayClaim` supplies the original worker/request. Active handoffs offer
`Release` and reading actions; `Submit` is offered only when the claim's reading
presentation succeeded, and remains conditional on sufficient reading and a
completed answer. A postassignment error still means the assignment committed:
use `ReplayClaim` or `ReadStart` to retry presentation, or `Release`; do not make
another claim to recover it. Nonactive handoffs offer `MoreWork` with the explicit
new-request placeholder, not submit/release. Read output has only navigation
actions because reading itself grants no assignment ownership. `ReplayRead`
repeats the page; `ReadNext` is absent at the end.

Presentation size is not request identity. Release is explicit and requires the
active assignment's worker. A repeated release is stale; replay the original
claim request to recover its released disposition. Inventory retains its own
richer review/correction semantics and current-state duplicate receipts.

Reading derives only the selected pair, endpoint candidates and qualified report
metadata. Qualification and report identity come first, then the selected pair
and endpoint candidates, followed by Header and omissions. A large pair or
candidate can still span pages; this ordering does not promise a one-page task.
JSON locations identify selected records; omitted collections are
listed explicitly. Numerical structure contributes only its header/provenance,
not unrelated roots, communities or members. The reversible formatter preserves
selected null/missing values, and the splitter preserves exact UTF-8 text with
16,384-byte/1,000-LF content limits. Digests, lengths, offsets, producer spans,
replay and next tokens bind the presentation. Page headers, total decode memory,
and runtime are not bounded by content-part limits. Each read freshly checks the
original object; the entire report is decoded for strict admission, but unrelated
pairs are never formatted into pages. There is no persisted reader session.
Unsigned cursors are navigation data, not authorization. Presentation revisions
remain bound to exact content. Old Header-first cursors are rejected, never
silently rebound; restart with `read DIRECTORY --task TASK_ID` to obtain the new
presentation and its cursors. Task/assignment identity is unchanged.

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
