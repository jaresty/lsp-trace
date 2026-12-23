# Native retained trace

`trace` uses the same native acquisition owner as managed `slice` v3. It requires
an **explicit, existing, owner-only artifact-store directory** selected by the host.
There is no temporary-store default and no workspace fallback.

```sh
lsp-trace trace --workspace . --server gopls \
  --artifact-store /absolute/existing-private-store --at main.go:12:8

lsp-trace trace --workspace . --server gopls \
  --artifact-store /absolute/existing-private-store \
  --at main.go:12:8 --at other.go:20:3 --format tree
```

JSON is the default. It emits the exact `lsp-trace.native-acquisition-record.v1`
parent bytes, whose protocol and source references belong to that host store.
`--pretty` is unavailable: formatting would change the exact retained parent bytes.
`--file PATH --symbol NAME` selects one exhaustive exact symbol instead of `--at`.
Repeated CLI `--at` targets are acquired in one managed multi-target invocation.
Explicit zero depths remain zero; no generated seed-spec custody is invented.

### Starting at a declaration with no calls

An exact symbol can retain a one-node, zero-edge trace. This requires the provider
to expose the declaration through document symbols **and accept it as a call-hierarchy
root**. It is not a promise that arbitrary declarations support call hierarchy.
A supported CALLS query returning `[]` is `OBSERVED_EMPTY`; a failed/unsupported
query is `UNAVAILABLE`, and a direction not queried is `NOT_OBSERVED`. Tree counts
are explicitly **retained edges**, not proof of complete call absence. Definition
and reference observations are shown separately and never become CALLS evidence.

Current native **trace and slice share independent root directions**. Each requested
direction starts at every admitted declared root, regardless of the opposite
direction’s CALLS or definition/reference outcome. With `--down-depth 1 --up-depth 1`,
both root CALLS directions are attempted even when definitions or outgoing calls
are unavailable. `--down-depth 0 --up-depth 1` requests only incoming root work;
outgoing remains NOT_OBSERVED. Zero depth performs no query in that direction.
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

### Persisted compatibility

The native owner selects and retains
`intent.request.root_traversal_policy: "INDEPENDENT_ROOTS_V1"` before context identity
and acquisition. It is not a public caller switch or a trace-only backend. Schema,
strict admission and replay validate the version and its SLICE-mode applicability.
Unknown, empty, null and duplicate policy values are rejected.

Historical native records **without** this optional field retain their original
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
surfaces. They do not restore retired public embedded-mixed production. Configured
storage policy, quotas, identity and receipt/CAS rules are unchanged.
