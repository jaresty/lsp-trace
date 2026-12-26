# Native retained trace

`trace` uses the same native acquisition owner as managed `slice` v3. Configure
one absolute `artifact_store` in the normal user TOML. The directory must already
exist; ordinary directory permissions suffice. There is no hidden store, automatic
root creation, workspace store override, or normal `--artifact-store` argument.
See [global store and inventory configuration](inventory-directory-cli.md).

```sh
# With artifact_store and default_profile configured; cwd is the workspace.
lsp-trace trace --at main.go:12:8
lsp-trace trace --at main.go:12:8 --at other.go:20:3 --format tree
```

`--workspace PATH` is optional; omission means cwd, never inferred repository root.
`--profile` and `--server` remain explicit provider overrides. `--config FILE`
replaces provider configuration only, never the global artifact store.

JSON is the default. It emits the exact `lsp-trace.native-acquisition-record.v1`
parent bytes, whose protocol and source references belong to that host store.
`--pretty` is unavailable: formatting would change the exact retained parent bytes.
`--file PATH --symbol NAME` selects one exhaustive exact symbol instead of `--at`.
Repeated CLI `--at` targets are acquired in one managed multi-target invocation.
Explicit zero depths remain zero; no generated seed-spec custody is invented.

## Acquire once, open saved evidence later

After explicitly provisioning/configuring the global store and provider:

```sh
OUT="$(mktemp -d)"
lsp-trace trace --file cmd/lsp-trace/main.go --symbol main \
  --down-depth 1 --up-depth 0 --output "$OUT/saved.json"

# Offline: global evidence is required, but no selected provider or workspace source.
lsp-trace render "$OUT/saved.json" --format tree
lsp-trace inspect "$OUT/saved.json" --json
lsp-trace render "$OUT/saved.json" --format json
```

These are usage examples, not a claim that a live-provider demonstration was run.

A saved generation selector (with its verified sibling artifact/receipt) and the
exact `artifact.json` native parent are input forms of the same saved-result
workflow. Both commands use one loader and one admitted native interpretation.
The normal user TOML selects the artifact store; embedded paths, workspace names,
nearby directories, explicit provider-config files and server commands never select it.
Saved inspection/rendering does not select a provider or resolve its environment.
`render --help` and `inspect --help` describe the supported forms. Without an
explicit format, render selects a native tree or a legacy graph summary; inspect
uses a native tree unless `--json` is selected.

Native JSON inspection has `format: "lsp-trace.native-inspection.v1"` and
`authority: "NON_AUTHORITATIVE_DERIVED_VIEW"`. It contains the exact parent
identity and domain-qualified exact-byte digest separately, retained request scope,
the shared replay-derived `request_completion`, analyzed-version qualification,
CALLS/D/R/sibling relationships, method-evidence availability, and observation
coordinates with exact protocol references. It is **not** the original native
parent and cannot be re-admitted as one. Selector loading additionally verifies its
receipt; direct-parent loading does not invent a receipt or authentication claim.
Each `references` entry is a dedicated derived DTO: `request_id`, `ordinal`,
`source_uri`, `source_range`, `target_node_id`, `bound_source_node_id`, and
`binding_requests` preserve observed coordinates and identities. Optional
`binding_resolution` preserves the resolution owner's actual status (`RESOLVED`,
`MISSING`, `AMBIGUOUS`, `FAILED`, `UNSUPPORTED`, or `BUDGET_BLOCKED`); it is absent
when binding did not reach resolution. An observed gap has
`gap_class: "REFERENCES_UNAVAILABLE"`, matching the completion owner's bounded
reference category; successful bindings omit that field. This is not the internal
reference-binding report: free-form `Gap`/`Reason` causes are not copied into this
DTO. Binding request IDs join the report's `evidence` coordinates and their actual
protocol references. Original causes remain unchanged in retained observations.
This is a failure-cause projection boundary, not a general secret scrubber:
provider symbol names, details, opaque item data and source locations retain their
existing disclosure qualifications.

Original parent bytes are never rewritten
or pretty-printed to manufacture this view. Source bodies are not fetched; opaque
protocol evidence still has its original disclosure qualifications.

Missing/corrupt parents, receipts or required protocol/seed objects fail closed;
no partial report is fabricated. Workspace and SOURCE_BODY-only files may be
absent without preventing semantic replay. Cancellation observed before delivery
produces no view; cancellation during an in-flight stdout write cannot retract
already written bytes, but prevents a successful return. Output/short-write errors
also prevent success.

Legacy graph seed/ancillary inspection and explicit hydration retain their own
supported contracts. Do not add `--seed`, `--all-seeds`, `--ancillary` or
`--hydrated` to native saved inspection. Unsupported combinations explain the
native workflow instead of treating native `format` as a malformed selector.
Native manifests and derived reports are not silently converted to native parents.

### Reading callers and reference bindings without JSON joins

The default saved-native tree includes every retained direct caller/callee member,
including test-file and outside-workspace groups. Grouping is a presentation
classification, not omission: each member shows its symbol name, declaration
location and retained call-site ranges. Locations in tree output are one-based;
JSON coordinates remain zero-based. No expansion flag or `--detail` is required
(`--detail` remains legacy-only). For example:

```sh
lsp-trace render saved.json --format tree
lsp-trace inspect saved.json
```

`reference locations: OBSERVED_NONEMPTY` means locations were observed, not that
their source symbols were bound. The adjacent `source-symbol bindings` count
separates bound and unresolved occurrences. Each occurrence and each reference
blocker identifies its original observation request, ordinal, target/node,
location range, observed binding-resolution status and binding request IDs.
Request IDs address retained observation/evidence coordinates; repeated blocker
entries are not necessarily distinct failed provider requests. Names come from
the admitted graph, not failure reasons. Required binding failures still make
aggregate completion PARTIAL.

`OBSERVED_EMPTY` means the scoped query observed no locations. `UNAVAILABLE`,
`NOT_OBSERVED` and `NOT_REQUESTED` do not become empty merely because there are
zero retained locations. A missing binding-resolution observation is labeled
`NOT_OBSERVED`, not guessed from error text. None of these views establishes
current or global caller/reference completeness, and none reopens workspace
source or starts a provider.

### Starting at a declaration with no calls

An exact symbol can retain a one-node, zero-edge trace. This requires the provider
to expose the declaration through document symbols **and accept it as a call-hierarchy
root**. It is not a promise that arbitrary declarations support call hierarchy.
A supported CALLS query returning `[]` is `OBSERVED_EMPTY`; a failed/unsupported
query is `UNAVAILABLE`. An unobserved requested operation is `NOT_OBSERVED`;
a zero-depth direction is `NOT_REQUESTED` under the current completion policy. Tree counts
are explicitly **retained edges**, not proof of complete call absence. Definition
and reference observations are shown separately and never become CALLS evidence.

Current native **trace and slice share independent root directions**. Each requested
direction starts at every admitted declared root, regardless of the opposite
direction’s CALLS or definition/reference outcome. With `--down-depth 1 --up-depth 1`,
both root CALLS directions are attempted even when definitions or outgoing calls
are unavailable. `--down-depth 0 --up-depth 1` requests only incoming root work;
outgoing remains NOT_REQUESTED. Zero depth performs no query in that direction.
MCP `down_depth`/`up_depth` has the same meaning.

This is one acquisition, not two graphs merged afterward: initialization, root
preparation, source supply, identities and budgets remain shared. Whole-context
cancellation and exhausted shared budgets can prevent later root work; independence
does not force requests after cancellation. Existing beyond-root expansion rules
remain unchanged. Failed resolution/preparation never invents an admitted root.

Unavailable definition/reference evidence can coexist with successfully observed
empty CALLS in both directions while the aggregate remains PARTIAL. Native
acquisition-record trace and slice MCP envelopes derive completeness from admitted
native replay; successful CLI delivery can likewise contain a partial native result.

### Completion within the request

The owner selects `completion_policy: "REQUEST_SCOPE_V1"` **before context identity**,
independently of root traversal policy. One replay-derived `RequestCompletion` report
is finalized after retained-graph connection accounting. It is not serialized as a
second result authority in the native parent. CLI tree and MCP trace/slice outcomes
consume that admitted report, not historical graph-frontier heuristics.

- The headline **COMPLETE within requested scope** has adjacent outgoing/incoming
  depths; depth zero explicitly says **not requested**, not “no calls.”
- COMPLETE means all requested work completed within the declared scope, **not**
  discovery of every program call or proof of workspace/source completeness.
- Reaching a requested positive depth is a disclosed `DEPTH_BOUNDARY`, not failure.
  `Boundary: depthN node not expanded` is separate from `Incomplete work`.
  Traversal resource LIMITS and object/read SIZE LIMITS are not DEPTH scope.
  A successful root with both depths zero is COMPLETE, with both directions NOT_REQUESTED.
- Required resolution, source supply, D/R or CALLS failure remains PARTIAL. Successful
  empty CALLS never conceals unavailable required D/R evidence.
- Actual node-cap omission is PARTIAL; merely reaching the cap is not. Counts use
  distinct valid non-self endpoints from complete observed responses, not call sites.
  A response with 31 candidates and 15 admitted reports 16 MAX_NODES omissions.
  Cached uses identify reuse; do not sum their counts as independent observations.
- Requested connection search INCOMPLETE makes overall completion PARTIAL without
  changing completed directions. NOT_FOUND_IN_RETAINED_GRAPH is not a global no-path proof.
- UNKNOWN analyzed version and unavailable optional post-traversal source capture
  do not by themselves downgrade completion. Missing required retained protocol is
  an admission error. Source-free semantic replay preserves the derived report.
- Cancellation may refuse delivery entirely; no partial artifact is promised.

### Persisted compatibility

The native owner selects and retains
`intent.request.root_traversal_policy: "INDEPENDENT_ROOTS_V1"` before context identity
and acquisition. It is not a public caller switch or a trace-only backend. Schema,
strict admission and replay validate the version and its SLICE-mode applicability.
Unknown, empty, null and duplicate policy values are rejected.

Absent completion policy retains **HISTORICAL_ACQUISITION_V1** semantics, explicitly
labeled in tree output. It never silently acquires a new completion report. Known
policy stripping can yield a valid historical interpretation when observations fit;
this is not producer authentication. Unknown/null/empty/wrong-type/duplicate policy
fields reject, including stored parents. Frozen collection versions exclude the field.

Historical native records **without** the root-traversal field retain their original
slice derivation: incoming starts at outgoing frontiers, successful-empty expansions
and identity-only terminals. Absence is not relabeled as the new policy. Reopening
those records cannot invent incoming observations. Stripping the policy is rejected
when newly independent observations would not occur under the historical derivation;
this is replay consistency, not producer authentication. Current and historical semantic
replay continue without SOURCE_BODY-role Gets or workspace source access.

Tree output is a presentation-only view derived after native admission and replay.
It is not a V2/V5 re-embedding, source authority, completeness certification, or a
replacement for the retained record. Definition/reference observations do not become
CALLS. Native semantic replay does not fetch SOURCE_BODY-role objects; this does not
promise universal byte secrecy for opaque protocol evidence.

For MCP, configure the host's `--artifact-store` together with the existing bootstrap
configuration. `lsp_trace_v1_trace` arguments select the session/generation, URI and
exact symbol or zero-based position. They cannot select a host root. Direct dispatch
and `lsp_trace_v1_execute` share the native output and envelope contracts. Describe
advertises the native format, host-store prerequisite and request template.

The caller owns CLI roots; the MCP adapter borrows its configured root. Missing or
inadmissible host storage is rejected before document preparation/acquisition.
Cancellation is checked before final delivery, but cannot undo completed immutable
publication or retract a completed write.

Historical graph-only V5 readers and fixture encoders remain separate compatibility
surfaces. They do not restore retired public embedded-mixed production.

Current trees use stable typed blocker categories and evidence coordinates, not
free-form provider failure text. Original retained causes are unchanged. Historical
acquisition-partial diagnostics are not a second current completion verdict.

Numerical storage accounting is retired; see [immutable artifact storage](portable-immutable-storage.md).
Existing accounting-store markers are unsupported. Choose a fresh artifact directory,
never delete or bypass markers. Exact native JSON, source identities and elected
source/object/read/carrier limits are unchanged.
