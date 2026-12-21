# Compact last-approved consumer checkpoint

The additive `Reviewed` selection returns one exact last-approved description,
body-free source identity/provenance, current task/pending state and explicit
qualifications. Evidence, candidate identity and authored revision are required;
a replacement approval makes the predecessor binding stale. Existing deep evidence
reads and CLI writer admission remain unchanged.

## Verification

Parent inspected all five implementation/documentation/test changes and reran
focused API/CLI tests with the offline environment. A separate CLI build succeeded.
The implementer additionally reported the full inventory suite and selected retained
CLI regressions passing; existing unkeyed-literal vet warnings remain disclosed.

A fresh consumer used only supported sequential CLI reads against the retained
eight-description/five-group inventory. It selected the artifact-input-loading
pair from grouping, read both complete compact descriptions and their source
locators, and distinguished the forwarding adapter from the richer loader.
Subsequent deep reads were saved for mechanical comparison, not source re-review.
Exact description bytes, candidate/evidence/authored-revision bindings, body-free
source fields, task and run status agreed.

| Selected record | Compact encoded bytes | Deep encoded bytes | Description bytes |
|---|---:|---:|---:|
| Adapter | 7,705 | 2,829,267 | 2,909 |
| Richer loader | 8,089 | 3,053,648 | 3,196 |

Grouping discovery itself returned 356,264 encoded bytes and remains aggregate.
These are two measured response sizes, not timing, memory, whole-inventory or
large-scale performance claims. Compact excludes original bodies, request/trace,
retained manifest/shared context/index, feedback and author metadata.

## Limits

An initial consumer display assumed an incorrect grouping shape, raised KeyError,
and exposed historical feedback with incomplete output. The consumer recovered
and subsequently read the complete selected descriptions. Do not describe this
exercise as entirely free of historical-feedback exposure or local display repair.

Whole compact descriptions and metadata have no pagination or hard byte limit.
Snapshot loading and replay are not bounded by response size. Source locators are
retained observations, not verification that present filesystem bytes match.
Review remains provisional: authority=0, accepted=false, completeness=UNKNOWN,
absence=PROHIBITED, analyzed version unverified. No semantic re-review, feature
acceptance, new acquisition, or grouping change occurred.

The focused tests and supported consumer exercise succeeded while the historical
evidence directory was renamed away from its original location. This establishes
independence for those executed paths only, not every historical workflow or
permission to delete the quarantined directory.

Evidence: fresh consumer 5273f0f6-0c76-431 in session
01a1070d-1392-7797-8214-2c7836f6d572; native responses and measurement.json retained
at /private/tmp/lsp-fresh-compact-consumer-ok3r8ot_/.
