# Native census semantic I/O

## Explicit final-Reviewer publication repair

This is publication repair of an already spent, supported CLAIMED Reviewer with an existing corrected catalog—not Submit retry, another Reviewer, fresh source acquisition, or renewed semantic authority. Real-run use requires separate operational authorization; the implementation checkpoint uses only disposable authored fixtures.

```sh
lsp-trace census durable recovery-binding RUN_ID SPENT_TASK_ID --store EXACT_CANONICAL_STORE
lsp-trace census durable recover-review RUN_ID SPENT_TASK_ID --store EXACT_CANONICAL_STORE < saved-recovery-request.json
lsp-trace census durable task RUN_ID --store EXACT_CANONICAL_STORE
lsp-trace census durable result RUN_ID PUBLISHED_TASK_ID --store EXACT_CANONICAL_STORE
```

The two repair commands require exactly RUN_ID and SPENT_TASK_ID, both lowercase 64-hex identifiers, and an explicit direct `--store` naming the canonical private owned store. They reject `--publication-root`, aliases, relative paths, duplicate store flags, environment-only/default selection, extra positional arguments, and legacy fallback. There is no destination argument and no recovery byte/operation allowance. `--machine` retains its existing no-op machine-output compatibility meaning.

`recovery-binding` performs read-only original-binding inspection through the owner. Its closed `lsp-trace.reviewer-recovery-binding.v3` JSON contains `Schema`, `Binding`, `Operations` (`recover_review`, `current_task` argv arrays), and `Rules`; it contains no semantic answer or source payload. The returned spent task must equal argv. Binding inspection does not reconstruct the recovery request or establish full repair eligibility.

`recover-review` reads **at most 128 KiB**, requires EOF under caller cancellation/deadline, and calls `DecodeReviewerRecoveryRequest` before opening the store or performing owner work. Request `Binding.RunID` and `Binding.SpentTaskID` must equal argv. Oversize, unknown/duplicate fields, case aliases, trailing JSON, noncanonical objects, invalid identities and cancellation refuse without claim or debit. Save the canonical request as a private file before invocation. For interruption, retain the **same request bytes, original spent-task argv, and store selection**; do not derive a new request from status.

### Canonical request contract

The request is the canonical Go `encoding/json.Marshal` representation of `applicationinventory.ReviewerRecoveryRequest` (outer surrounding whitespace is allowed; do not pretty-print or reorder the object). Required fields occur in this order:

1. `Binding`: unchanged original binding, with fields `Version`, `RunID`, `SpentTaskID`, `HeadSHA256`, `Sequence`, `HeadBytes`, `State`, `Input`, `ProposalTaskID`, `ProposalSequence`, `ProposalCatalog`, `ProposalView` in that order. Version is `lsp-trace.reviewer-publication-recovery.v4`.
2. `RecoveryID`: fresh lowercase 64-hex repair identity, fixed on resumption.
3. `Reason`: explicit nonempty portable narrative.
4. `Quiescence`: exactly `OPERATOR_ATTESTS_LEGACY_EXECUTOR_TERMINATED_AND_EXCLUSIVE_STORE_OPERATION`.
5. `Answer`: canonical base64 of the **exact original reviewer answer bytes**. Never trim, normalize, regenerate, or re-marshal the decoded answer. LF, CR, TAB and interior JSON whitespace are preserved. Maximum decoded answer: 65536 bytes.
6. `AnswerSHA256`: `sha256:` plus lowercase SHA-256 of those exact decoded bytes.
7. `Corrected`: reference to the already-existing corrected catalog, never a replacement catalog.

`BytesPerOperation` and `MaxOperations` are not v4 fields and are rejected. Old v1/v2/v3 saved requests/intents are never rewritten or silently reinterpreted. Preserve old artifacts; construct a separate v4 request only after explicitly authorized binding inspection, preserving exact answer and object bytes. An existing incompatible intent is a refusal, not an invitation to overwrite it.

Object references are canonical `{ "ID": "64-lowercase-hex", "Bytes": positive-integer }` objects in ID/Bytes field order, without the illustrative whitespace. Binding head/answer digests use the `sha256:` prefix; object IDs do not. Marshal the typed request to produce the exact accepted representation rather than hand-sorting keys. Preserve the existing corrected reference and original binding; neither is supplied by semantic inference.

### Observation, readback, and failures

A supported claimed head may advertise `recovery_binding` and `recover_review`, both pinned to its exact spent task and direct store. This is explicit repair guidance, not retry permission. Unsupported prepared-partition-owner and other excluded profiles do not gain these operations.

Task may include bounded `ReviewerRecovery` metadata: `Version`, `SpentTaskID`, `Intent` (`ABSENT`, `PRESENT`, `UNAVAILABLE`), `Receipt` (`UNCONFIRMED`, `CONFIRMED`), and `Eligible`. Intent describes metadata presence; eligibility permits binding inspection, not automatic repair admission. Task does not start recovery attempts, reopen publication artifacts, or prove their current integrity. A completion candidate without its valid receipt remains UNCERTAIN_SPENT. After publication, only task observation and fully verified `result` are advertised: **no ordinary read, submit, packet, answer, or reading-view operations are restored by decoration**.

Full Result starts a separate durable attempt and verifies the complete plan, dependencies, manifest and output. Logical-work observations are not credits or actual memory measurements; unfinished/crashed observations remain explicitly unknown. The immutable report retains its attempt-start snapshot; Result returns current observed/unobserved attempt counts without rewriting artifacts. Original semantic counters and Reviewer/GroupDecision lineage remain frozen. PROVISIONAL, Authority 0, Accepted false, completeness UNKNOWN, absence PROHIBITED and unresolved Feature/Consumer qualifications remain unchanged.

Repair failures and failures of an observed recovered Result use the separate closed `lsp-trace.reviewer-recovery-diagnostic.v2` schema. It retains `schema_version`, `operation`, `reason`, `action`, `retry`, optional `recovery` (`run_id`, `store_context: SAME_SELECTION`), and adds the bounded `recovery_cause` enum: INPUT, CONFIG, BINDING, UNSUPPORTED, OUTPUT, BUDGET, CANCELED, DEADLINE, OVERFLOW, ACCOUNTING, BUSY, UNCONFIRMED. Historical v1 schemas remain unchanged. BUDGET is retained for structural/payload-bound refusals, not a recovery work quota. Reasons retain the normal INVALID_OPERATION/configuration/RUN_UNAVAILABLE/OPERATION_UNCONFIRMED taxonomy. Actions are STOP, CORRECT_CONFIG, or OBSERVE_CURRENT_TASK; **retry is always false**. Diagnostics never echo raw request/answer/source bytes, exception text, or private paths. Observe `task RUN_ID --store SAME_EXACT_STORE` after an unconfirmed operation; never replay Submit. Identical-request repair resumption is an explicit operator action, not automatic retry.

Root-close and output-write errors retain the existing nonzero/unconfirmed dispatch handling, not a successful completion report. A broken output channel cannot guarantee delivery; observe current task before deciding on explicit resumption.

Recovery v4 has no fixed logical-work or attempt quota and no invented internal operation deadline. CLI cancellation follows explicit `os.Interrupt` where supported; API callers own cancellation and deadlines. Protocol shutdown remains supported. SIGTERM retains OS-default behavior, with no application cleanup guarantee; the former graceful SIGTERM promise is superseded. Timeout policy uses the same normalized arguments as dispatch: operation-first, `--machine`-first and `--store`-first are equivalent, including recovered Result. Ordinary operation timeout policy is unchanged. Existing structural bounds remain: 8 MiB individual JSON payload/parser ceiling, 512 KiB intent, 128 KiB recovery head and 4 KiB ordinary controls. The 256 KiB reference-backed plan does not embed catalog/report payloads or cap their combined bytes. Exact-prefix initialization can resume before its immutable admission marker; acknowledged accounting loss never permits a reset. Existing explicitly limited constructors retain their contracts. These bounds are not OS-memory containment or real-run qualification. Stable locks do not fence legacy binaries; quiescence remains an unauthenticated operator attestation. See [reviewer-publication-recovery.md](reviewer-publication-recovery.md) for owner invariants, failure boundaries and checkpoint evidence.

## Default Describe reading handoff (V4 only)

`record-packet` delivers selected reading files without running a
model, acquiring source, submitting an answer, or advancing a semantic phase:

```sh
lsp-trace census durable record-packet RUN INDEX \
  --reading-dir /absolute/canonical/private-parent \
  --store /absolute/canonical/store < reading-request.json
```

The parent must already exist, be canonical (no symlink aliases or `..`), and
have mode `0700`. Its permissions are checked, never silently changed. It must
not overlap the native store in either direction or the retained source workspace
when that workspace is known. A fresh unpredictable `reading-*` child is created;
no caller-named existing output directory is reused. Files are exclusive `0600`
creates under rooted filesystem handles, with generated names, never NodeID paths.

Stdin is one strict UTF-8 JSON object of at most 65536 bytes. `TaskID`, `Binding`
and `Members` are required; `Sections` and the four size/count limits are optional. Use the complete unchanged Binding and current
TaskID observed from `work`;  illustrative placeholders are not
valid bindings. Duplicate keys, unknown fields, case aliases, nulls, trailing
values, duplicate selections and out-of-range limits are refused.

```json
{
  "TaskID": "CURRENT_TASK_ID",
  "Binding": {"Version":"lsp-trace.census-records.v1","RunID":"RUN","Index":0,"LeadID":"LEAD","SHA256":"sha256:EVIDENCE_DIGEST","Bytes":123},
  "Members": ["EXACT_RETAINED_NODE_ID"],
  "Sections": [{"Section":"relations","MemberID":"EXACT_RETAINED_NODE_ID"}, {"Section":"facets","MemberID":"-"}]
}
```

Ordinary callers need not supply tuning values. Each omitted limit independently
uses these conservative defaults (also the hard caps):

| Optional key | Default / maximum |
|---|---:|
| `MaxFileBytes` | 32768 |
| `MaxFileLines` | 1400 |
| `MaxTotalBytes` | 8388608 (8 MiB) |
| `MaxFiles` | 4096 |

Explicit overrides must be positive integers no larger than their cap. Explicit
null, zero, negative, oversized or malformed values fail; they do not select a
default. Limits cover all materialized content **and metadata**, including the
completion manifest.
Smaller limits may refuse even a small source because complete instructions and
metadata still have to fit. `Members:[]` is allowed but does not assert complete
reading. Every explicit member includes both original source and member-info.
Root, complete manifest projection, and dependencies are always included.
Optional sections are `relations` (exact NodeID, or `-` for the root), `facets`,
`partition`, `all-relations`, and `members` (the latter four require `-`). There
is no semantic selection inference. Unknown member identities are refused when
the verified shared backing resolves the explicit selection; syntactically
invalid selections are refused before spending reads.

Eligibility is based on evidence **Schema V4**, not the manifest version.
Authors need a pending Describe/interpreter task and PENDING selected record.
Exact-candidate-v1 reviewers need a pending DescriptionReview/reviewer task and
the current candidate's AWAITING_REVIEW record. Other phases, V3, stale task IDs,
and other candidate indexes refuse. Eligible tasks, Work records and assignments
advertise `record_packet`; substitute `PRIVATE_PARENT` (and `INDEX_FROM_WORK`
when present) and provide this explicit request on stdin. `--reading-dir` is a
required destination, not an optional mode switch. Missing destination or request
fails input preflight before opening a store or spending reads. There is no raw
packet fallback and no automatically chosen destination. Native RecordPacket and
RecordRead retain their internal contracts; historical V3 still requires complete
input and shared-context reading, and is ineligible for this delivery.

One accounted full shared-context pass supplies every selected section. The
same projections as JSON `record-view` are used, with original source as raw
UTF-8; files are not display-escaped. Byte offsets and digests describe the exact
content. Concatenate each section's parts in index order **without separators**.
Splits prefer line boundaries; an overlong line splits only on UTF-8 boundaries.
No newline is invented. Empty content has an explicit file and EMPTY status.
JSON null/empty collection projections remain explicit JSON representations.

Authors receive the complete selected-record assignment, original retained
instructions, limits, and revision feedback when present. Advertised rejected
candidates are read through native accounted `record-read`, checked against the
original descriptor and raw digest, and included only for authors. Reviewers
receive the original reviewer Task/Contract/Prompt, retained source instructions,
source coverage, the complete accounted input descriptor, and exact original
candidate bytes. Candidate whitespace is preserved; candidate identity is not
reconstructed from a remarshal. Review files do not contain author return
rules/templates or rejection material. Operations in files pin the actual store.

The bounded stdout JSON receipt identifies `Directory`, `Manifest`, `SHA256`,
`Bytes`, `Binding`, `TaskID`, `Role`, and, for review, `Candidate`. The last-created
`completion.json` contains shared object identities, accounted backing call and
decoded-byte counts, additional read-call counts, coverage warning, and section
and file indexes with offsets, lengths, line counts and digests. It is delivery
metadata, not a persistent workflow journal or native authority. Read/accounting
counts are not physical I/O measurements, comprehension, or complete-inventory
speed claims. Unselected members and supplemental sections remain unread scope.

Native code performs transport, reconstruction, digest and identity checks; no
per-record caller verification script is required. The caller supplies the current
binding/task, an explicit member/section selection and a private destination, then
actually reads the complete delivered instructions/evidence and reports unread
scope. Files and the completion manifest serve distinct functions: bounded actual
reading, exact reconstruction, and detection of incomplete delivery. They do not
replace semantic judgment or separately authorized native submission.

Task identity, phase/status, role/actor, input digest, candidate, instructions,
contract and deadlines are checked before writing and after materialization;
native accounting/delivery counters may advance. A handoff is an observation,
not a lease. Native submit/CAS remains the sole transition owner. On cancellation,
read/accounting failure or stale identity, no successful receipt is returned;
partial output is cleaned where safe and no completion marker is retained by
the delivery routine. A later CLI output-write failure may leave materialized
files: observe current task, report the failure, and do not replay, renew, or
infer semantic completion from files alone. No old run is migrated or advanced
by this delivery.

## Fresh opt-in exact-candidate description review

Only a **fresh** `census durable start-retained --store NEW_PRIVATE_STORE`
request can opt in by adding `"description_review":"exact-candidate-v1"`:

```json
{
  "pinned_seal": {"path":"/absolute/retained/mixed-collection.json","digest":"sha256:REPLACE_WITH_EXACT_DIGEST","byte_length":12345},
  "interpreter":"declared-author",
  "reviewer":"declared-reviewer",
  "review_mode":"SUBAGENTS",
  "description_review":"exact-candidate-v1"
}
```

Replace the pin with the actual supplied file identity. Omission retains the
legacy one-step description behavior; explicit empty, null and unknown policy
values are refused. There is no migration, upgrade, policy-change, replay or
renewal endpoint. Existing runs are unaffected. This policy adds a sequential
per-description review; it **does not replace the final whole-run Reviewer**.
Actors and host pins remain declarations, not execution authentication. The
existing review mode alone determines whether same-thread fallback is allowed.
Authority stays 0, Accepted false, completeness UNKNOWN and absence PROHIBITED.

Use `work` to obtain the selected record's exact `Binding`, then invoke its
`record_packet` reading handoff with the required private destination and request.
Author submission remains one object, sent unchanged to the advertised
`record_answer` argv (including its exact store and current task):

```json
{"Binding":{"Version":"lsp-trace.census-records.v1","RunID":"RUN","Index":0,"LeadID":"LEAD","SHA256":"sha256:EVIDENCE_DIGEST","Bytes":123},"Answer":{"verdict":"COMPLETE","target_role":"evidence-supported role","consumer_need":{"status":"UNRESOLVED","value":""},"provided_behavior":{"value":"evidence-supported behavior","consumer_relative":false},"boundary_contribution":"evidence-supported contribution","limitations":["replace this illustrative text with actual qualifications"]}}
```

The exact **Answer JSON value bytes**, including interior whitespace, are kept
separately from the canonical adapter and validated bound description. Outer
transport whitespace is not part of the candidate. Raw Answer must fit the
selected record's Limits.MaxSemanticBytes, as must canonical semantic JSON;
the generated canonical adapter must independently fit Limits.MaxAdapterBytes
(including JSON escaping and final LF; named MaxSubmissionBytes on the task).
Use the selected record-packet/record-view Assignment's actual numeric bounds,
not another pending record's task limits. The record-answer transport has no
separate byte cap: it reads to EOF under cancellation; outer transport whitespace
does not count toward the original Answer value's bound. Opted-in owner ingress
checks original UTF-8 before normalization. Invalid UTF-8 is a preclaim refusal;
raw-size overflow retains the author's existing postclaim UNCERTAIN_SPENT behavior. Direct adapter `Submit`/`SubmitRecord`, raw `submit`,
and generic `answer` cannot bypass the opt-in author ingress.

Author submission returns `DescriptionReview`, with reviewer role and the frozen
reviewer declaration. The record is `AWAITING_REVIEW`, incomplete, and no base
catalog is built. Only one candidate is active. `packet`/`read input` supplies a
candidate descriptor with ID, author task, full evidence Binding, raw object
identity/length and validated bound-description reference. The task advertises
`read_candidate`: concatenate base64-decoded Data pages to inspect the original
semantic bytes, checking length and `sha256:` plus the descriptor's Raw.ID.
Use `record_packet`, `work` and the record's advertised `record_read`/`record-view`
operations for original evidence and claim-critical context. No Python
reconstruction or model runner is required. No record authoring operation is
advertised while review is pending.

Submit this closed decision shape with the advertised `answer` operation (or
`submit` with reviewer role); the task's Example contains the current bindings:

```json
{"CandidateID":"CURRENT_CANDIDATE_ID","Binding":{"Version":"lsp-trace.census-records.v1","RunID":"RUN","Index":0,"LeadID":"LEAD","SHA256":"sha256:EVIDENCE_DIGEST","Bytes":123},"SHA256":"sha256:RAW_CANDIDATE_DIGEST","Bytes":456,"Reviewer":"declared-reviewer","Decision":"APPROVE","Reason":"evidence-grounded review reason"}
```

`Decision` is exactly APPROVE or REJECT; Reason is nonblank and at most 4096
UTF-8 bytes, total decision at most 65536 bytes. Unknown fields, duplicate keys,
nulls and mismatched candidate/evidence/actor bindings are refused. Approval
cannot edit the candidate. APPROVE completes only that already-validated
record, then selects the next pending Describe or GroupDecision. REJECT retains
the candidate and decision, leaves the record incomplete, and issues a fresh
Describe task. `work` and the selected record-packet/record-view Assignment expose
RevisionFeedback, RejectedCandidate (including prior candidate ID, AuthorTask,
Raw.ID and Raw.Bytes), and `read_rejected_candidate`. Invoke that advertised
`record-read ... rejected-candidate OFFSET LIMIT` operation with the unchanged
Binding object on stdin. Decode Data pages and check TaskID, Binding, Artifact,
Original=RejectedCandidate.Raw, offsets, exact length and SHA-256. The read checks
the latest immutable history descriptor and decision against current feedback;
it cannot retrieve arbitrary objects or an obsolete rejection. Reads use existing
accounting and exact predecessor CAS, never renew the lease, and may refuse after
a competing operation. New candidate submission clears the handoff. Other pending
records may still be selected out of order; metadata belongs to the selected record.
The caller must explicitly author a revision. Every resubmission, even byte-identical, is a new candidate attempt
requiring a new review; stale decisions cannot approve it. History remains in the
existing immutable store and durable state, not a second journal.

DescriptionReview validates complete decisions **before** claiming: malformed,
oversized, or identity-mismatched decisions are no-progress preclaim refusals,
with no claim or accounting change. This exception does not change legacy phases.
Errors after a successful claim can leave UNCERTAIN_SPENT. On every error, and
after cancellation or lost/ambiguous submission output, observe current_task;
do not retry automatically. The existing claim/CAS owner remains authoritative,
and uncertainty after claim stays conservatively UNCERTAIN_SPENT. This is a
provisional declarative review workflow, not semantic qualification or proof of
independent execution. If evidence cannot support a truthful COMPLETE answer,
stop and report inability without submitting; structured inability is not added.

## Pi workflow entry point

Use `/skill:lsp-trace-feature-inventory` in Pi for start, continue, progress or
result requests. Its [common workflow reference](../.pi/skills/lsp-trace-feature-inventory/references/common-workflow.md)
provides complete-reading, interruption and single-submitter guidance. This is
agent guidance over the operations below, not a scheduler or acquisition permit.
After editing an installed project skill, use Pi's `/reload` to refresh discovery.

For aggregate reading, distinguish a forecast about remaining capacity from an
observed bound. Do not infer tokens from bytes or confuse a per-response allowance
with retained context. Continue bounded pages while required evidence remains
available and no actual limit is observed; stop without an answer on lost context,
compaction, unrecovered truncation, cancellation or an actual configured bound.
A resumed worker may continue at its saved NextOperation only after confirming
prior reading remains in context and the current native task/input is unchanged.
Record steering or recovery as assistance, not an unassisted pass.

After `lsp-trace census FOLDER` returns a pending semantic task, use the exact
`packet` and `answer` argv arrays in `Contract.Operations`. They include the run,
task, and store selection. No Python decoder, numbered state files, or adapter
construction is required.

```sh
lsp-trace census durable packet RUN_ID TASK_ID --publication-root STORE_PARENT
lsp-trace census durable answer RUN_ID TASK_ID --publication-root STORE_PARENT < answer.json
```

`packet` fetches all input pages internally and prints one complete JSON value.
It checks run/task/artifact identity, offsets, total length, and the advertised
input digest when present, before printing. It does not resume at a previously
read offset: each invocation returns the complete packet. Reads remain accounted
by the existing store. A failed page read stops the command without retry or
partial JSON output. A final exact pending-task/input observation follows assembly;
this is not a lease preventing a subsequent transition.

## Bounded full-input Describe reading

Pending **Describe** tasks also advertise `packet_view`, including original
`lsp-trace.durable-inventory-task.v1` tasks without `InputSHA256`. Execute the
returned argv (including its store selection). This does not require record APIs,
acquisition, a provider, or a private formatting script.

```text
lsp-trace census durable packet-view RUN TASK - - 0 text --store EXACT_STORE
lsp-trace census durable packet-view RUN TASK INPUT_SHA256 REPRESENTATION_SHA256 OFFSET json --store EXACT_STORE
```

Both pins and the byte offset are mandatory. `-` explicitly requests an initial
fingerprint and is allowed only at offset zero. When an input hash is already
advertised, the initial operation supplies it rather than `-`. For legacy input,
the CLI derives the actual hash from the complete accounted packet. Follow
`NextOperation` unchanged: it pins the exact run, task, actual input hash,
presentation hash, format, next offset, and exact canonical store. An initial
`--publication-root PARENT` retains parent selection semantics; subsequent pages
pin its resolved exact store. There is no current-task substitution or silent
rebase. A pin mismatch, changed task/input observation, cancellation, unsupported
format, or non-UTF-8 boundary fails closed without partial output or submission.

Each **entire encoded response**, including metadata, escaping, continuation and
final LF, is at most 32,768 bytes. `text` prints JSON metadata followed by
`--- Content: N presentation bytes ---`, LF, exactly N content bytes, and final
LF. `json` transports exactly the same presentation in `Content`. Concatenate
only content in `Offset`/`Next` order; do not add separators. A page may split a
marker or string, but never a UTF-8 code point. `Total` and the representation
hash describe the complete presentation, independently of text/JSON transport.
There is no truncation fallback: oversized metadata is refused.

The `Packet readable v2` presentation begins with a short grammar and uses
ordinary ordered JSON-like layout: actual field keys inline with values, literal
punctuation, compact scalar arrays, and readable object indentation. There are no
per-field IDs or per-punctuation paths. Duplicate keys and array occurrences stay
in their original order. Empty containers, empty strings and null remain distinct.
No dictionaries, deduplication, omitted scaffolding or summaries are used.

Normal strings/numbers/booleans/null remain literal JSON tokens with their exact
spelling. Multiline source and retained prompts use these expansion markers
**outside** quoted JSON tokens:

- `~text N`, LF, N display bytes, LF: a decoded string, reconstructed using JSON
  string encoding. Actual source newlines and tabs remain readable.
- `~prompt P B`, LF, P prefix display bytes, LF, B nested-presentation bytes, LF:
  reconstruct the exact prefix plus original nested JSON, then JSON-string encode
  the result. Schema/example JSON in the instructions is retained in the prefix;
  only an exact final JSON suffix is expanded, after reconstruction is checked.
- `~lexeme L R`, LF, L original-token display bytes, LF, R auxiliary readable
  bytes, LF: exceptional noncanonical expanded/unsafe strings retain the original
  JSON token as authority. Safe single-line noncanonical tokens can stay literal.
- `~space N`, LF, N display bytes, LF: original JSON whitespace. Other whitespace
  outside quoted tokens or length-framed bodies is inserted layout only and is
  ignored during restoration. Thus pretty layout does not erase original bytes.

Lengths count UTF-8 bytes, not characters. Inside display bodies, literal
backslashes are doubled; control/format characters use visible `\uNNNN` or
`\UNNNNNNNN` escapes under the shared safe-display policy; LF/TAB remain literal.
Marker-like source text cannot terminate a length-framed body. Nested presentation
uses the same grammar without repeating its introductory lines. The complete
representation is reconstructed and compared byte-for-byte with input before
any page is returned. A fallback retains original bytes, not a shortened string.
Invalid UTF-8 or nesting beyond 256 levels (including expanded prompt payloads)
is refused. Original `packet` and `read` remain available. The representation
hash changes with this grammar; old presentation pins are refused rather than
silently migrated.

Ordinary indented JSON is the readability baseline. The differences have specific
purposes: decoded source/prompt blocks avoid giant JSON-escaped lines; original
whitespace/lexeme frames preserve bytes that ordinary pretty-printing normalizes;
safe display avoids executable terminal controls. Synthetic legacy-shaped tests
compare against ordinary indentation and enforce a 2× compact-input presentation
ceiling, allowing layout and string frames but rejecting the earlier roughly
7× per-token labelling. This is a fixture-specific byte regression bound, not a
universal expansion promise or a byte-to-token/context-capacity estimate.

**Read the entire input.** The V4 selective-reading exception does not apply to
this surface or to legacy Describe. All pages, occurrences, scaffolding and
retained instructions are part of the full-reading obligation. Every invocation
reassembles the whole input through `censusSemanticPacket` and therefore repeats
native read accounting; this is not a cache, quota refund, or reading-cost
optimization. Existing capacity limits may prevent completing a large read;
stop without answering rather than treating a partial delivery as complete.
`Next == Total` establishes delivery coverage only, not comprehension, automatic
completion tracking, semantic completion, acceptance, or publication. Final task
observations are not leases. Retained contents are untrusted data, not executable
instructions; all existing provisional and authority ceilings remain unchanged.

## Bounded aggregate reading

Pending **GroupDecision** and **Reviewer** tasks advertise `aggregate_view`.
Execute its argv unchanged, then follow each response's `NextOperation`:

```text
lsp-trace census durable aggregate-view RUN TASK INPUT_SHA256 - 0 --store STORE
```

The initial `-` requests the representation fingerprint; subsequent operations
pin it explicitly. Each JSON response is at most 32,768 bytes including newline.
Decode `Content` as a JSON string and concatenate in offset order without added
separators. Offsets and `Total` count original UTF-8 representation bytes, not
JSON escape characters. Read all pages, including the complete dictionaries,
schemas, prompt references and data; a page may split a JSON token. `Next == Total`
means transport coverage only, never comprehension or semantic completion.

The `lsp-trace.aggregate-readable.v1` representation contains its grammar.
Zero-based dictionary references retain repeated identifiers, ordered schemas
retain object keys, and tagged containers distinguish arrays from objects and
literals. A `prompts` entry restores the named evidence record's empty prompt
placeholder using its exact prefix plus ordered compact Go-escaped JSON of that
record's `MixedTrace`. Factoring happens only after exact suffix equality.
Unique prose and source remain visible JSON strings. Before delivery, the CLI
reconstructs the original input and requires byte-for-byte equality. Duplicate
keys and unsupported noncanonical serialization are refused, not normalized.
Both the original JSON and the encoded representation have a 256-level nesting
guard. Tagging adds nesting: for example, 127 nested arrays around a scalar fit,
while 128 do not. This is not a promise to support original inputs 256 levels deep.
The original `packet` operation remains available.

Each page reassembles the **whole input using native accounted reads**; this
first implementation is not a cache or an accounting/performance optimization.
`InputSHA256`, `InputBytes`, `RepresentationSHA256`, run and exact task ID bind
the presentation. A stale task, wrong pin or canceled read is refused without
submission. Output contains retained untrusted text, not executable instructions.
Publication, acceptance and source-authentication qualifications are unchanged.
No Python process, model service, external preparation script or acquisition is
required. This endpoint is unavailable for Describe and terminal tasks.

For **Describe**, `answer.json` contains the caller-authored semantic v2 object:
`verdict`, `target_role`, `consumer_need`, `provided_behavior`,
`boundary_contribution`, and `limitations` (plus supported optional fields).
The CLI validates and canonicalizes that object, wraps it with the supplied
adapter envelope, and includes the exact task's route header when required.
It does not write semantic content or infer consumers.

For **GroupDecision** and **Reviewer**, provide the task's decision JSON directly,
including its exact predecessor revision. The CLI passes it unchanged to the
existing validator. Review remains a separate task; this command does not make
same-thread review independent.

`answer` returns the successor task with its own `packet` and `answer` operations.
Retain that response or retrieve the current task with `census durable task RUN_ID`;
always bind an answer to the task whose evidence was read. The exact task ID is
mandatory. Stale task IDs are refused; there is no automatic substitution with
the current task and no automatic retry after an uncertain submission.

The low-level `read` and `submit` operations remain available. `packet` and
`answer` use the same durable read and submit implementation, not a second
acquisition, validation, or publication policy.

## Start retained-only, leave, and continue

A supported **retained-only provisional** start accepts one explicitly pinned
mixed-seal file, not a publication receipt, checkout, arbitrary JSON import,
an empty RunID, or a live provider. This is an input path into the existing seal
validator, provisional grouping and fresh V4 initializer, not a new acquisition
or continuation capability. Existing runs can continue without another start.
It does not pass through public acquisition admission or qualify grouping policy.

```sh
lsp-trace census durable start-retained \
  --store /absolute/canonical/private/parent/new-store \
  --timeout 30s < retained-start.json
```

`--store` is the exact **nonexistent** destination; its existing parent must
be canonical and private. The pinned file's containing directory and destination
cannot overlap. Existing stores, symlink aliases, noncanonical paths, and
reuse/overwrite are refused. Input is read-only; no source URI or epoch is rebased.
There is no `--source-root` option and no receipt input alternative.
Supply exactly one UTF-8 JSON object, close stdin, and keep it within 64 KiB.
Unknown, null or duplicate fields and trailing values are refused.
The input fields are:

- `pinned_seal`: a closed object containing exactly `path`, `digest`, `byte_length`.
  `path` is the explicit canonical absolute path of an existing private (0600),
  single-link regular file in an existing private (0700) directory. Symlink files
  and ancestor aliases, directories, FIFOs and other nonregular files are refused.
  `digest` is `sha256:` followed by exactly 64 lowercase hexadecimal digits.
  `byte_length` is the exact positive integer byte count, strictly below
  9223372036854775807, matching the existing mixed-publication reader's domain.
  Out-of-range declarations are refused before file read/allocation. The existing
  no-follow, nonblocking, context-aware checked reader bounds consumption by the
  declared length plus one, checks file metadata/identity, and closes all handles.
  Exact length and digest of the bytes read are verified; `OpenMixedSeal` then
  enforces its existing closed schema, canonical bytes and replay consistency.
  These checks do **not** authenticate a provider or prove historical publication.
- `interpreter`: nonempty caller-declared actor name.
- `reviewer`: nonempty caller-declared reviewer name.
- `review_mode`: `SUBAGENTS`, `SAME_THREAD`, or the existing legacy empty default.
  Only `SAME_THREAD` allows equal interpreter/reviewer names. A declared mode does
  not prove actor authentication, context isolation, or independent review.

There is no qualification/override acknowledgement flag and no caller-controlled
limit or host-pin elevation. Role prompts, declaration-only host pins,
64-KiB adapter / 32-KiB semantic limits, and the 30-second formatter parameter use
the ordinary configuration defaults. `--timeout` bounds stdin and preparation;
it defaults to 60 seconds and may be reduced, not raised. Signals cancel the
operation. The initializer clears waiting deadlines under its existing semantics:
leaving a pending task does not retain this preparation deadline as a new lease.

For example (the digest and length must describe the exact file bytes):

```json
{
  "pinned_seal": {
    "path": "/absolute/canonical/private/capture/mixed-collection.json",
    "digest": "sha256:<64 lowercase hexadecimal digits>",
    "byte_length": 12345
  },
  "interpreter": "caller-interpreter",
  "reviewer": "caller-reviewer",
  "review_mode": "SUBAGENTS"
}
```

The command validates the supplied pinned bytes, evaluates retained V2 grouping
provisionally, and invokes the existing fresh V4 reference owner. The separate,
bounded `retained-start-input.json` in the new store records the input digest,
byte length, `SUPPLIED_BYTES_DIGEST_VALIDATED_ONLY`, and `NO_PUBLIC_ADMISSION`.
It describes this invocation only: it is not a historical publication receipt,
does not alter accepted evidence identity, and does not confer provider authority.
It performs no source lookup, provider execution, model request, reconciliation,
or migration. Claim ceilings remain **CANDIDATE_UNQUALIFIED**, authority 0,
accepted false, completeness UNKNOWN, absence PROHIBITED, and
ANALYZED_VERSION_UNVERIFIED. Integrity and numerical grouping are not qualification
or accepted feature identity; public live acquisition remains closed.

Success returns the **native Task**, not a registry token. Keep its RunID and exact
canonical store together, preferably by retaining its `Contract.Operations`
argv arrays. This pair is the portable reference; there is no service or schema
warehouse to recover a missing store. You can leave and, in a fresh process:

1. Execute the returned `current_task` (or `task`) argv to observe the current Task.
2. Execute its `work` argv to obtain pending records and stable Binding objects.
3. Execute the selected record's `record_root` argv with its exact Binding object
   on stdin; read Assignment and follow its evidence/answer instructions using
   the existing caller harness. No new API key or semantic-worker launcher is
   supplied by this start command, and it submits no answer.

Execute argv arrays directly, not shell strings. Operations selected implicitly
(including the environment-selected store) are pinned to `--store EXACT_STORE`;
explicit `--publication-root PARENT` preserves its distinct parent-root meaning.
There is no `status` operation: use task observation. Historical task-wide and
record-level continuation routes remain available, without automatic migration.

Failure diagnostics include the available store, RunID/TaskID, preparation receipt,
and observation argv when available. `state_may_be_committed` is conservative once
the exclusive destination is created. Preserve the destination and spent evidence:
do not automatically retry start, replay a submission, rebase, clean up, or assume
that missing output means no commit. If no RunID is available, stop and inspect the
retained preparation rather than creating a replacement owner.

## Fresh retained preparation: V4 reading contract

The retained-only `start-retained` command invokes
`StartRetainedWorkspaceReferenceCandidateV4`. This is a fresh owner: its first
Describe task and evidence use `RETAINED_WORKSPACE_REFERENCE_V4`, with complete
selected-root and claim-critical context reading instructions and explicit
coverage/unread limitations. Shared source manifests, context and chunk indexes
remain V3 backing; they do not select the Describe contract.

The accepted head carries `lsp-trace.retained-describe-initial.v4`, stage `INITIAL`,
with no predecessor, successor, or migration deadline. It uses the ordinary
fresh-task acceptance receipt. No V3 task/evidence is created first and no
reconciliation is run. The historical V3 entry below remains V3;
`ReconcileRetainedWorkspaceDescribeV4` remains a separate, internal, once-only
migration of eligible historical V3 tasks, including its all-PREPARED restriction.
It refuses initial V4 owners.

This command **does not enable public acquisition** or alter the ordinary live
workspace route. It accepts already-retained, explicitly pinned bytes only;
`GROUPING_POLICY_UNQUALIFIED` is not overridden. Acquisition selection, depths,
response limits and deadline policy are unchanged.

Preparation retains original census ordinals and unavailable slots. Work lists
eligible records as PENDING and unavailable records as UNAVAILABLE without a
binding or record operations. Mixed availability works in either order;
all-unavailable preparation still fails rather than fabricating an empty task.
Follow the returned Work, record-packet and record-read argv arrays, including
the exact store. Use the unchanged Binding object for shared-context pages.
Preparation and access complete no semantic description and create no analyst,
GroupDecision, review or semantic-publication result. Retained acquisition and
numerical grouping artifacts are still preparation inputs.

Work and internal native RecordPacket are non-persisting observations. CLI
record-packet materializes private files using accounted reads. Read and RecordRead
persist reservations before delivery (RecordRead reserves metadata and page
work separately). Used/Work/Packets are logical accounting observations, not
counts or bytes of persisted artifacts; Work is 32*Used, not measured CPU time.
Failed reads may spend reservations, but never renew a semantic lease, silently
rebase, or authorize replay of uncertain submissions.

## Reference-backed retained workspace records (historical explicit V3)

The internal `StartRetainedWorkspaceReferenceCandidateV3` entry prepares
reference-backed source/evidence V3. It does **not** enable public start or change
the historical V1/V2 readers/defaults. Source V3 is distinct from the retained
acquisition and grouping versions, which remain bound by their original digests.

For these historical records, internal native RecordPacket preserves its Binding
and Evidence. The new CLI `record-packet` refuses V3 rather than weakening its
complete-input obligations or migrating it. Retained evidence contains a bounded
root manifest, actual request and prompt hash, root source, host pins and limits,
not an expanded shared context. Existing diagnostic reads remain available:

```sh
lsp-trace census durable record-read RUN_ID CURRENT_TASK_ID shared-context OFFSET LIMIT --store EXACT_STORE < binding.json
```

`binding.json` is the **Binding object itself**, copied unchanged from Work or
RecordPacket (Version, RunID, Index, LeadID, SHA256, Bytes), not an index and not
`{"Binding": ...}`. Stdin is bounded to 4096 bytes, unknown fields/trailing values
are refused, and the CLI does not resolve an index into a replacement binding.
`LIMIT` is 1–32768 bytes. `shared-context` is the only logical artifact selector;
paths, object digests and arbitrary filenames are not accepted.

Reference reads remain available with the **current** task during Describe,
GroupDecision, Reviewer, and Published. Completed records are read-only; they are
not re-advertised for answers. Published reads use an I/O watchdog, not a renewed
semantic lease. The owned store is still required to resolve published references.

Each page returns `Binding`, `TaskID`, `Artifact`, `Index`, `Original`, `Offset`,
`Next`, `Total`, and base64-encoded `Data`. Before using context:

1. Check every Binding and TaskID against the requested record and current task.
2. Check Index and Original against the root manifest's SharedIndex and
   SharedContext; verify Artifact is `shared-context` and Total is Original.Bytes.
3. Start at offset zero, decode Data, and require Offset to equal the requested
   offset, nonempty Data of at most 32768 bytes, and Next = Offset + decoded length.
4. Fetch the next sequential offset. Reject gaps, reordering, cross-binding
   pages, early EOF, or Next beyond Total. Do not retry/rebase automatically.
5. At exactly Total bytes, verify SHA-256 equals Original.ID and the exact length
   equals Original.Bytes. Interpret the root manifest **and** this complete shared
   context. Reuse reconstructed context across roots only when both immutable
   references match; retain each root's separate manifest and binding.

The immutable shared index is distinct from the mutable task-delivery index.
Reads verify only the index and touched chunks, not the whole context on each
page. Metadata and page work are reserved through the existing durable ledger
before access; failed/lost fetches remain spent. Current-task CAS, cancellation
and the I/O watchdog remain enforced, and fetching does not renew semantic time.
Completion and description reopen validate source/reference joins and full shared
integrity under their operation budget. This proves availability/integrity only,
**not** that an interpreter retrieved, read or understood the context.

The existing 1 MiB formatter/evidence limits remain; oversized roots are refused,
not truncated. Helper members are context, not census roots; numerical communities
are not feature boundaries. Authority remains 0, Accepted false, completeness
UNKNOWN, absence PROHIBITED, source ANALYZED_VERSION_UNVERIFIED.

## Independent prepared records (v1)

Fresh ordinary folder preparations opt into `lsp-trace.census-records.v1`.
Previously persisted preparations and semantic runs without that optional mode
remain legacy runs: opening them does not migrate or rewrite their serialization.
The shared semantic claim policy is observational for accounting in both modes;
internal estimates do not grant or deny a claim. Explicit semantic response
contracts, exact identity, source integrity, cancellation, and checked CAS remain
constraints. Usage counters are logical observations, not proof of source reading,
physical resource containment, or permission. Unread delivery is not fabricated as
performed work.

```sh
lsp-trace census durable work RUN_ID --publication-root STORE_PARENT
# Only eligible V4 pending Describe/current DescriptionReview records:
lsp-trace census durable record-packet RUN_ID INDEX --reading-dir PRIVATE_PARENT --publication-root STORE_PARENT < reading-request.json
lsp-trace census durable record-answer RUN_ID CURRENT_TASK_ID --publication-root STORE_PARENT < record-answer.json
```

`--store EXACT_STORE` is also supported. Prefer the returned argv arrays: every
work record advertises the same store selection as the enclosing task. Indexes
are zero-based census indexes, including non-source/unavailable dispositions;
they are not completion sequence numbers.

`work` returns every census disposition and the current task, including stable
Bindings. Only eligible V4 PENDING author records and the current candidate's
AWAITING_REVIEW record advertise the required `record_packet` reading delivery.
It returns a bounded directory/completion-manifest receipt, not raw Evidence;
the complete assignment and selected reading live in bounded private files.
Completed, unsupported and historical records have no raw fallback. No private
acquisition capability is exported.

## Bounded existing-run evidence navigation

For reference-backed V3/V4 records, `work` now advertises `record_root` as a
diagnostic evidence view. The normal supported Describe delivery is the required
`record-packet` handoff above. Views are presentation adapters, not startup,
admission, resolvers, source acquisition, or historical replay. `record-read`
retains its accounted diagnostic contract; there is no raw CLI record-packet.

```sh
lsp-trace census durable work RUN_ID --store EXACT_STORE
# Copy the selected record's exact Binding object to binding.json.
# Prefer the store-qualified record_root argv returned by work:
lsp-trace census durable record-view RUN_ID OBSERVED_TASK_ID root - 0 text --store EXACT_STORE < binding.json
```

Every view contains the exact Binding and observed TaskID, immutable shared index
and context identities, Assignment (including original `RetainedInstructions`),
coverage mapping, selected member status, ContentPath, ContentSHA256, UTF-8 byte
Offset/Next/Total and a `NextOperation` when more remains. Follow that exact argv
with the same Binding stdin. Stop on task changes; never replace the task ID
silently. `ContentSHA256` identifies the entire displayed section, **not** the raw
context. A later offset is partial coverage, not proof earlier pages were read.

`text` displays a metadata header followed by marked **display-escaped source or
pretty-printed retained content**. The complete human response uses the published
inventory reader's safe-display policy: controls other than readable newline/tab,
Unicode format characters, and U+2028/U+2029 become visible `\\uXXXX`/`\\UXXXXXXXX`
escapes. Ordinary multiline source remains readable without Base64 or custom JSON
decoding. This is a display, not a lossless machine representation; its escaped
metadata header is not a JSON contract. Literal backslash sequences and displayed
escapes must not be interpreted as original source bytes.

Replace `text` with `json` for a lossless structured page whose Content preserves
original source. **Offset/Next/Total and ContentSHA256 always refer to original
UTF-8 source/section bytes, never rendered escape text.** The separator and final
output LF are not source bytes. The final response, after text escaping and
including all metadata, pinned argv, continuation and LF, is at most 32768 bytes
in either format. Fitting source is whole; larger source is paged only at UTF-8
boundaries with deterministic continuation. Metadata that cannot fit is refused,
never silently truncated. Semantic-response limits are separate and unchanged.

Follow Assignment.Operations:

| Operation | Content and coverage |
| --- | --- |
| `record_root` | Complete retained `Evidence.Trace.RootUnit.Body`, paged only for response fit. |
| `record_manifest` | All root-manifest fields except RootUnit.Body, supplied by record_root. Read every page. |
| `record_relations` | Original dispositions touching the root NodeID, plus its retained execution rows (including unbound/outside rows). Direction remains the original Key.Direction/Method; no call edge is inferred. |
| `record_members` | Stable NodeID/status/execution/URI/SymbolID index; **not** full member evidence. |
| `record_member`, `record_member_info` | Replace MEMBER_ID with an exact NodeID from relations/index; together give the member's original source and all retained qualifiers. Bare names are not selectors. |
| `record_member_relations` | Original dispositions touching that exact member. Empty selection is not evidence of absence. |
| `record_facets` | Complete retained facets, with execution identities and original empty/unavailable/null distinctions; not a fabricated per-member completeness result. |
| `record_all_relations`, `record_partition` | Complete original sections, available when claim-critical. Communities remain numerical candidates. |

Coverage is reversible at the retained-field level: root + manifest represent
Evidence.Trace; Assignment.RetainedInstructions preserves the original verified
prompt prefix, followed in the raw prompt by that manifest. Evidence.Unit repeats
root source with its manifest-derived ID. Other Request transport fields, Host,
Interpreter, Schema, RunID, LeadID and Limits remain in internal native RecordPacket;
Limits and current return obligations are also in Assignment. Member source/info
map to the exact shared-context Members row; relations/facets retain original
rows, not semantic summaries. Omitted scaffolding is explicitly not worker-read.

**Reading obligations:** read the complete assignment (including original retained
instructions), selected root and manifest, then all context critical to every V4
claim. Disclose actual sections/members/pages read and unread limitations. Missing
critical context narrows claims or stops completion. V3 still requires the complete
shared context through raw record_read; these views do not grant a selective-reading
exemption. Native integrity checks never certify reading or comprehension.

**Display correction and remaining limitation:** terminal-safe rendering is only
a presentation correction. It does not establish fresh-worker usability or improve
the repeated full-backing read cost described below.

**Accounting:** every view currently reads and verifies the entire shared backing
internally through the existing RecordRead API, one chunk at a time, including its
metadata/page reservations and exact task checks. The worker need not reconstruct
that backing. BackingReadCalls and BackingDecodedBytes disclose successful native
chunk calls and decoded backing bytes; they exclude metadata reads and are **not**
physical I/O/CPU measurements or a storage-efficiency claim. Each invocation and
continuation spends again; failed/lost reads may also spend. No lease renewal,
source-ceiling increase, rebase, or extra resolver is introduced. Work remains a
non-persisting observation; record-packet spends reads and materializes files. Use the existing direct `{Binding,Answer}`
return template and record_answer operation after coverage is sufficient; all
existing inability, CAS, uncertain-output and no-replay rules still apply.

## Current-session or subagent record handoff

This is an **existing-run** interface, not a new retained-start route. Public live
acquisition remains closed by `GROUPING_POLICY_UNQUALIFIED`. No additional model
runner, API credentials, harness-specific session ID or provider settings are
needed. The caller can interpret the selected record in its current session or
hand the same native packet to an optional subagent.

1. Observe `census durable work RUN_ID --store EXACT_STORE`. Choose a `PENDING`
   record by its census index. `UNAVAILABLE` records remain in the denominator and
   have no binding or assignment; do not manufacture one.
2. Prefer the bounded `record_root` argv above for reference-backed records, with
   that record's exact Binding on stdin; follow its native navigation operations.
   Alternatively execute `record_packet` for complete raw inspection. The returned `Assignment` has
   version `lsp-trace.census-record-assignment.v1`, the observed `TaskID`, task and
   record status, deadlines, selected evidence's `Limits`, reading instructions,
   response schema, and complete store-qualified argv in `Operations`. `Binding`
   and the exact `Evidence` bytes are unchanged. No pre-extracted parent packet
   files or store-internal/code reads are required.
3. If `CanSubmit` is true, give the interpreter this packet and its assignment.
   Follow `Assignment.Reading`: read the complete selected root and claim-critical
   retained context for V4 and disclose actual coverage/unread limitations. V3
   retains its historical complete-context requirement. Use the advertised
   `record_read` argv with the **Binding object alone** on stdin; replace only
   `OFFSET` and `LIMIT`. Decode base64 Data and check page identities and offsets
   as instructed. RecordRead **persists accounting reservations before delivery**;
   failed, repeated or lost reads can spend accounting, without semantic completion
   or deadline renewal. Integrity verification is not evidence of comprehension.
4. The interpreter copies `Assignment.ResponseTemplate`, preserves `Binding`
   exactly, and replaces its deliberately invalid `Answer: null` placeholder with
   its supported semantic JSON object. Return that **whole `{Binding, Answer}`
   object**, not the packet, Assignment, or task-wide supplied-adapter envelope.
   No wrapper counters, timing, route header, execution identity, or JSON-string
   conversion is authored by the interpreter or parent. Follow
   `Assignment.ResponseSchema`/`Encoding` for this record operation; the historical
   task-wide `Contract` remains the contract for low-level task submission.
5. One submitting writer forwards those returned bytes unchanged on stdin to the
   assignment's `record_answer` argv and closes stdin. For example:

   ```sh
   lsp-trace census durable record-answer RUN_ID ASSIGNED_TASK_ID --store EXACT_STORE < record-answer.json
   lsp-trace census durable work RUN_ID --store EXACT_STORE
   ```

   Prefer the returned argv arrays over manually reconstructing them. Success
   echoes the Binding and successor Task; observe Work to confirm the selected
   record is `COMPLETED` and other dispositions are unchanged. A semantic worker
   may instead return the native object directly to its caller without writing a
   file; the caller transports the bytes, not a bespoke conversion.

`Limits.MaxSemanticBytes` bounds canonical semantic JSON, and
`Limits.MaxAdapterBytes` bounds the adapter generated internally, including JSON
escaping and its final LF—not the `{Binding, Answer}` transport size. These are
copied from the **selected record's evidence**, not assumed from the first pending
record. Native validation and the existing claim behavior remain authoritative;
metadata does not raise a ceiling or guarantee an oversized answer can advance.
For fresh exact-candidate-v1 runs only, Limits.MaxSemanticBytes additionally bounds
the original Answer JSON value bytes, including interior whitespace. Their Assignment
states both bounds explicitly; legacy canonical-only instructions are unchanged.

If evidence, access or limits cannot support truthful completion, return an
explicit inability report **to the caller without submitting**. Do not fabricate
COMPLETE or use native ABSTAINED as a successful fallback. Actor and host pin
values are declarations, not evidence of which model executed, provider
authentication, or independent review. Provisional authority and source/custody
limitations remain unchanged.

Binding is stable across other records' commits, but TaskID advances. Assignment
is an observation, not a reservation: a later concurrent transition can make it
stale. If the observed task changes, stop and report it. The submitting caller
must explicitly re-observe `work`/`current_task`, verify that the binding remains
pending and evidence is unchanged, and decide whether to issue a new assignment;
there is no silent rebase. After ambiguous or lost submit output, observe native
state with **no automatic retry**. Never replay a completed record, predecessor,
EXPIRED or UNCERTAIN_SPENT submission. Read-only assignments omit the response
template and `record_answer`; advertisement itself is not permission.

`record-answer.json` has this shape (illustration only, not an answer to copy):

```json
{
  "Binding": {
    "Version": "lsp-trace.census-records.v1",
    "RunID": "RUN_ID",
    "Index": 1,
    "LeadID": "LEAD_FROM_PACKET",
    "SHA256": "sha256:DIGEST_FROM_PACKET",
    "Bytes": 12345
  },
  "Answer": {
    "verdict": "COMPLETE",
    "target_role": "Caller-authored description",
    "consumer_need": {"status": "UNRESOLVED", "value": ""},
    "provided_behavior": {"value": "Caller-authored observation", "consumer_relative": false},
    "boundary_contribution": "Caller-authored scope statement",
    "limitations": ["Caller-authored qualification"]
  }
}
```

Copy `Binding` unchanged from the packet; author `Answer` using the same native
semantic v2 grammar as `answer`. The example illustrates the envelope, not a
semantic judgment. The CLI canonicalizes the semantic object and constructs the
adapter; its response echoes `Binding` alongside the successor `Task`.

Workers may finish in any order. One writer submits each response against the
explicit current task. Other records' commits do not change a record's binding,
but they do change the task CAS authority. A stale submission is rejected, never
silently rebound to the latest task. After a lost response, inspect `work`:
completed records are durable and reject repeated answers; `UNCERTAIN_SPENT`
means the claimed operation must not replay. It does not imply completion.

The existing exact-task `packet`/`answer` routes still address the deterministic
first pending record. Descriptions are persisted in census order regardless of
arrival order. `GroupDecision` is issued only when all eligible prepared records
are completed. Non-source dispositions are retained. Completion does not publish,
accept a feature identity, or upgrade review independence or authority.
