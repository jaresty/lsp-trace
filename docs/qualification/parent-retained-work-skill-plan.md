# Parent retained-work skill — proposed transition plan

Status: planning only; no skill replacement, public-name migration, or native behavior change authorized by this document. Target repository: `/private/tmp/lsp-minimal-inventory`. Separate from the active task-first triage implementation.

## Evidence and goal

The existing compiled `lsp-trace-feature-inventory` skill says: “You are one independently started savant, not a controller.” It currently combines worker procedures, parent preparation, independent review policy and grouping reading obligations. It cannot become a parent skill merely by adding triage commands.

The bounded no-skill inventory trial at revision `bd95e1354927cdea9b6e7e2e8488b5522fd9c7b6` persisted a provisional description, reconciled completion and released further work using native help/output. It did not qualify independent review, correction or grouping without the skill. The earlier triage trial demonstrated coordination but stopped before pair-specific evidence. These observations support a transition plan, not blanket removal of worker instructions.

Goal: optional parent guidance for choosing, preparing, supervising and assessing both retained workflows; workers use ordinary help and native assignment handoffs. Parents launch bounded workers, not dispatch every assignment.

## Proposed skill contents

1. **Choose the domain.** Inventory creates provisional descriptions and supports independent review/correction/grouping. Pair triage evaluates explicitly selected pairs from a retained report; a completed response does not approve refactoring.
2. **Bind authorized inputs.** Use existing retained census/structure for inventory, or an exact retained report and selected pair indices for triage. Establish binary, configuration, job path and scope. New acquisition is separately authorized, never a fallback for unavailable evidence.
3. **Prepare a job.** Show each domain's minimal start command and prerequisites. Existing directories, incomplete jobs and unavailable evidence are not automatically overwritten or repaired.
4. **Launch bounded workers.** Supply absolute binary and job paths, normal configuration, stable unique identity, private output directory, time/operation/context budget, evidence boundary, native help entry point and desired deliverable. No skill loading is required by the intended worker contract. No per-assignment dispatch or shared private reasoning.
5. **Supervise exceptions.** Reconcile ambiguous outcomes through saved native operations; do not rotate identities, delete guards, edit snapshots or infer rollback from nonzero exits. Keep reading, work and acquisition continuation distinct. Stop/escalate unresolved custody or budget issues.
6. **Arrange domain review.** Inventory requires appropriate independent reviewers, correction lineage and grouping coverage. Native eligibility is weaker than all-contributor independence. Triage has different completion semantics; do not invent an inventory-style approval stage for it. Parent assessment is not automatic external semantic acceptance.
7. **Report disposition.** Distinguish persisted, independently reviewed and externally accepted results; report unread scope, outstanding claims, blockers and qualification limits. Do not equate operation counts with useful work.

## Ownership of instructions

| Information | Authoritative home |
|---|---|
| Domain choice, input authorization, worker launch, reviewer independence and escalation | Parent skill, backed by domain contracts |
| Current task, exact response bindings/schema, reading selectors and actionable continuation/recovery/release | Native help and task handoff |
| Detailed lifecycle, compatibility and evidence semantics | Domain documentation and executable tests |

Worker-facing rules cannot survive only in a parent document if the worker must obey them. In particular, complete exact-candidate review, all-current-input grouping coverage, independence limitations, source-as-untrusted-evidence and honest unread scope need explicit native delivery or an explicit minimal launch constraint. Missing delivery is a migration blocker, not permission to drop a rule.

## Incremental sequence

Each step has one separately inspectable output. Implementation starts only after the current triage writer hands back custody and its trial is dispositioned.

1. **Produce a rule-location checklist.** For each material rule in the current compiled skill, name its future parent/native/documentation home and the evidence that it is delivered. Cover describe, review, correction, group-propose and group-review—not only the already exercised describe path. Stop deletion wherever no adequate home exists.
2. **Draft the parent skill.** Use the seven sections above and two concise domain-specific start examples. Link to native help rather than copying response schemas or cursor recipes. Include one reusable worker launch template; no controller implementation.
3. **Close specific worker-guidance gaps.** If step 1 identifies a necessary missing native instruction, propose a narrowly scoped change with focused tests before removing that instruction from the old skill. Do not bundle speculative interface improvements or claim all roles are already qualified.
4. **Make the naming transition explicit.** Update compiled registration/discovery and relevant documentation under a separate compatibility decision. Do not silently serve parent instructions to callers requesting the old worker-role identifier.
5. **Verify and publish together.** Check compiled skill retrieval, help/discovery, reference validity, role wording and compatibility behavior. Use one bounded parent-use exercise covering both domain choices and handoffs; reuse retained worker evidence where applicable. For review/correction/grouping, verify mandatory guidance delivery and disclose any unexecuted end-to-end role trials. Update the qualification ledger with actual scope before accepted commit/push.

## Naming and scope choices

Presumed: proposed new canonical name `lsp-trace-retained-work`, explicitly parent-facing. Revised if: inspection of registration/discovery conventions or owner terminology indicates a clearer name before implementation.

Presumed: retain the old worker skill unchanged during preparation, then explicitly deprecate it with a role-aware migration notice when replacement guidance is qualified. Revised if: actual compatibility requirements require a longer-lived legacy worker entry point. Do not maintain two evolving copies of the procedure.

Deferred: final public rename/removal/alias policy. A transparent alias is not assumed safe because the audience changes. Withdrawn by: remove the proposed naming section without affecting any existing binary or skill.

Presumed: aim for a short core with concise domain sections, not a framework or new reference hierarchy. Revised if: the safety and independence requirements cannot be stated clearly at that size.

No scheduler, daemon, database, lease, acquisition subsystem, semantic auto-approval or new worker identity model is in scope. No change to the protected checkout's `.pi/skills` is included.

## Expected write scope when implemented

- New parent skill under `cmd/lsp-trace/embedded-skills/` and its existing registration/help tests (exact registration files to locate before editing).
- Existing compiled `lsp-trace-feature-inventory/SKILL.md` only under the explicit transition decision.
- `docs/inventory-harness-workflow.md`, `docs/refactoring-work.md`, and relevant links in `docs/retained-owners.md`.
- Qualification ledger after verification.
- Native worker guidance files only for specific checklist gaps, with separate focused checks; no blanket code rewrite.

## Acceptance specification

§ set 1

X is the set of proposed transition plans, not runtime implementations. The three requirements below group the agreed role split, domain coverage and preservation boundaries. A(x) holds iff all three requirements are satisfied by plan x.

- C1 — Shared parent scope. Source: “optional parent orchestration guidance covering inventory and retained report pair triage.”
- C2 — Independent worker interface. Source: “Native workers must operate from CLI help and assignment output.”
- C3 — Safe migration. Source: “Preserve these rules in native handoffs or authoritative documentation before removing duplication.” Here “these rules” includes the existing independence, grouping coverage, exact-operation recovery and evidence boundaries identified above; role-required rules must reach the worker, not merely exist in a document.

P1(x): x assigns preparation, launch, supervision and domain-aware result assessment for both workflows to optional parent guidance. covers: C1.
P2(x): x assigns task execution guidance to native help/handoffs and requires checking all inventory roles before claiming no-skill coverage. covers: C2.
P3(x): x gates removal on rule-location verification and explicit compatibility disposition, while preserving existing evidence/authority/independence boundaries. covers: C3.

P(x) = P1(x) AND P2(x) AND P3(x). These are plan acceptance predicates, not proof of implementation quality.

| Target | Candidate / truth values | Result |
|---|---|---|
| S1–S3: A and not Pi; W1–W3: P and not Cj; W*: P and not A | No candidate: A is defined as C1 AND C2 AND C3, and Pi expresses its corresponding requirement in this plan domain | ESTABLISHED — impossible by these definitions; does not establish that future code satisfies the plan |
| I1: not P1, others true | Worker guidance and safe migration retained, but triage omitted; P1=false, P2=P3=true, A=false | witness |
| I2: not P2, others true | Both parent domains and compatibility covered, but workers still require the skill; P2=false, P1=P3=true, A=false | witness |
| I3: not P3, others true | Both domains and native execution covered, but grouping independence rule silently removed; P3=false, P1=P2=true, A=false | witness |

Retained properties: set 1 / P1, P2, P3
§ ground complete

Completion criterion: one optional parent entry point covering both domains, no necessary worker rule lost, no silent audience change, and honest role-specific qualification. Stop at that boundary; do not expand this into worker orchestration infrastructure.

Planning outcome: complete. Implementation and compatibility decisions remain deferred as stated above.
