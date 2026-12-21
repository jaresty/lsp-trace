# Small complete common-workflow ergonomics trial

## Result and scope

At pinned commit `63dda70efb66b0cfa6d155e50ebca5fdeac13a94`, separate operator,
description author, description reviewer, grouping author, grouping reviewer and
fresh consumer completed a four-function Go fixture through the supported CLI.
Four descriptions and a three-group proposal received independent approvals;
reopen preserved the grouping, and a fresh consumer exhausted seven group/member
rows and read all four exact-bound descriptions. No correction was requested.
This is one assisted small-fixture trial, not unattended, installation, scale,
semantic acceptance, or comparative-speed qualification.

## Measured time

These are worker-reported wall intervals including reasoning between recorded
boundaries, not CPU time. Do not interpret the sum as an exact end-to-end timer.

| Stage | Reported active seconds | Qualification |
|---|---:|---|
| Operator/setup/first-task handoff | 258.523 | Includes failed experimental offline build and harness work; separately recorded pauses 193.390s |
| Four description authorships/submissions | 236.9 | Lower bound: initial reasoning/first command not timed |
| Four independent description reviews | 227 | Excludes final response rendering |
| Group proposal | about 170 | Approximate report checkpoint; excludes final response |
| Independent group review/reopen | 207 | Includes final verification/report preparation |
| Fresh consumption | 62 | Excludes final response delivery |

Sum of reported active intervals: approximately **1161 seconds (19m21s)**.
This combines a lower bound and an approximation, omits inter-worker handoffs and
some final response time, and must not be presented as precise elapsed completion
time. Pauses were not consistently metered across all stages.

Within those intervals, actual provider startup took **1.454 seconds**. Fresh
consumer navigation/reading took **24 seconds**. Neither number describes the
complete workflow. No comparable legacy run was performed; no speedup is claimed.

## Effort and friction

- Operator: 28 cumulative tool calls; three command errors (invalid Bar command,
  offline build with an empty isolated module cache, and subcommand help returning
  an invalid-state error). Two parent interventions resolved harness/setup issues.
  The parent supplied a verified prebuilt executable after the build failure.
  One acquisition succeeded without timeout or retry. Committed documentation
  reading was reported as 117911 unique bytes; harness output was not byte-metered.
- Description author: 12 packet reads, three Index reads and four submissions;
  48 parts/40020 decoded bytes. One saved decoder and four inline Python calls.
  No native errors/retries. A documentation recovery gap was read after submission;
  this is a process limitation, not complete-before-action documentation compliance.
- Description reviewer: 23 native calls; 52 parts in 16 pages, 46196 decoded bytes.
  No native errors/retries. Two display truncations were recovered; packet recovery
  preceded decisions. Reporting/status verification consumed 90 of 227 seconds.
- Group author: complete grouping response (18552 bytes), all four descriptions
  (6020 bytes), and full Structure response (217360 bytes). Eight inline Python
  invocations; no command errors/truncations. Reading the full Structure is observed
  effort, not proof that every grouping task requires that volume.
- Group reviewer: five native calls, 434909 response bytes; eight Python calls and
  a renderer revised once. Two truncations recovered, no submission retry.
- Consumer: seven inventory invocations (help, two list pages, four shows), no
  scripts, JSON selection files, base64 decoding, errors, truncation or undocumented
  browse step. Four descriptions totalled 6020 original bytes. Rendered byte totals
  were not measured. Long binding IDs, absent friendly symbol names, dense single-line
  JSON descriptions and repeated qualifications remained presentation friction.

Product-specific observations: `inventory source-start --help` returned an invalid
state diagnostic; top-level help plus docs were sufficient. Startup defaulted to
`group-propose` while four descriptions were pending; documented explicit Index
navigation supplied a usable describe task. Native semantic submissions succeeded,
but evidence delivery required local reconstruction/scripting. Browse avoided that
machinery and preserved exact authored-revision selection despite later task revisions.

Harness/setup overhead must not be attributed wholesale to the product. Conversely,
its cost is real for this agent-mediated operating procedure. Repeated role setup,
reporting and parent orchestration prevent describing this as friction-free autonomy.

## Interpretation

Acquisition is fast on this fixture. The complete production/review process is much
slower than acquisition and contains substantial reading, transport manipulation,
harness and reporting work. Browsing the completed inventory is substantially simpler
in this observation. This supports improving those specific author/reviewer and help/
navigation seams, not adding more consumer features without measuring their need.

Three groups cover local increment, forwarding boundaries, and composition of
forwarded results. They are reversible source-qualified arrangements, not established
product features. Consumer/domain purpose and runtime use remain unresolved.
PROVISIONAL; authority=0; accepted=false; completeness=UNKNOWN;
absence=PROHIBITED; analyzed version unverified. Frontier or unavailable observations
are not absent calls. Exhausted inventory pages do not prove source completeness.
No semantic correction cycle was exercised in this trial; successful reviews do not
establish how ergonomic correction is. List/show is not atomic; reads retain writer
admission and are not a strict no-write interface.

## Provenance and disposable artifacts

Session `01a1070d-1392-7797-8214-2c7836f6d572`.
Agents: operator `a80c1c5f-9126-4b5`; author `920d8f26-f544-455`;
description reviewer `088fe950-545e-4a6`; grouping author `0795460f-8a2d-475`;
group reviewer `32b34d9f-4e22-4c1`; consumer `8b4b7c1d-07ab-4d9`.
This note consolidates their reported measurements and dispositions; it is not an
independent rerun of their complete semantic reading or a timing audit.

Trial root `/private/tmp/lsp-fresh-phase1.aeU2hK`, run
`e4e00879aba39e2df42b9498c3935301`. Executable reused from
`/private/tmp/lsp-source-probe-Ng4FCp6t/bin/lsp-trace`, SHA256
`9bb1679a93a921b75b2652eb11c0fec1159948fa146148b99db8c71d8dc112ea`.
The hash was verified by the operator; build metadata lacked VCS revision, so commit
provenance depended on the earlier immutable-export trial. Consumers trusted this pin.

The experimental whole-commit export consumed about 3.16 GiB before semantic work;
it was not a lightweight setup. Both temporary roots are disposable and not required
permanent evidence stores. No installed binary or shared-checkout implementation was
changed for this trial. Cleanup is separate and was not completed when this note was
written. See `inventory-source-start-trial.md` for the earlier startup-only probe.
