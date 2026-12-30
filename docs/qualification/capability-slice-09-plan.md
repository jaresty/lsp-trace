# Capability slice 09 — correction process qualification

Frozen before test implementation. Baseline: `bd715b99de9ff3c3d0daf5093d1aecb0274c2136`, branch `experiment/minimal-inventory`.

## Scope and semantics

Test-only writer: `cmd/lsp-trace/inventory_capture_correction_process_test.go`; reuse slice07 oracles without weakening them. No production, ledger, commit, push, live provider, installation or configuration changes. Current Reviewed means last approval, not all revisions. Pending correction preserves prior approval; replacing approval stales its selector. Submission history is immutable. Actor labels/processes are procedural controls, not autonomous semantic independence.

## Cases

- A: community describe1/approve1, approve dependent grouping through native commands, explicitly target exact current describe2 from index, changed candidate2, pending review2 with Reviewed1 intact, approve2, describe3/Reviewed2. Group becomes stale at description transition, not claim acquisition; preserve exact historical group membership/description bytes.
- B: explicit subject equivalent approved correction without fabricated numerical partition or grouping dependency.
- C: one rejected revision1 followed by ordinary describe2 acquisition, materially changed candidate and fresh approval. No mode/decision crossproduct.
- D: community in-flight group-review assignment, member correction, preserved superseded proposal and assignment identity, refusal of old response. This is not slice11 semantic qualification.

Each executable invocation reopens independently. Native reads discover tasks and packet content. Snapshot reads are test controls only. Preserve exact nonempty immutable submission prefixes with expected counts and exact Answer bytes; verify group history and superseded assignment fields, not whole-state equality across valid transitions.

Exercise once: correction acknowledgement deliberately not decoded then exact retry; changed description conflict; old accepted review duplicate returns current state; changed old reason conflicts; old candidate on new review refused; completed correction request has no packet; new request on old target refused.

## Evidence and failure boundary

Use native captured fixture and explicit subject selector where appropriate. Independently bind fixture symbol names/ranges to known source bodies before reading packets. Check candidate fragment offsets, digests, total lengths, stable metadata and final native page completeness; reuse slice07 source/refusal oracles. Delete fixture workspace source files while preserving fixture Git. At exactly one correction-specific post-read boundary hide a required fixture blob, require the mode-appropriate domain failure and unchanged snapshot, restore exact bytes and proceed with a fresh operation. Admission may fail before the submit guard; do not claim otherwise. No global evidence completeness claim.

## Execution and custody

Build an ordinary binary at unique `/private/tmp/lsp-slice09.XXXXXX/lsp-trace`; select it explicitly with `CAPTURE_INVENTORY_BINARY`. Preserve argv/stdout/stderr/exit results, input bytes and binary pre/post SHA256. Offline environment: unset GORACE/GOOS/GOARCH/MINIMAL_LIVE_GOPLS; GOENV=off GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOWORK=off GOTELEMETRY=off GOPACKAGESDRIVER=off GOFLAGS=-mod=readonly.

Run disjoint named process leaves with `-count=1 -timeout=5m`. If a fixture exceeds this bound, retain timeout evidence and split meaningful phases rather than dropping coverage. Run focused existing correction/group-invalidation guards, relevant race checks, compile, vet, formatting and diff checks. Existing-green guards are legitimate qualification, not invented RED. Small negative-control tests qualify new snapshot oracles. Retain initial failures and corrected reruns distinctly.

Stop and return exact RED plus minimal needed fix scope if a production failure is established; parent authorization is required before any production edit. Parent retains acceptance and ledger/commit/push authority.

## Successor addendum — historical description identity/rendering oracle

Independent source review `631bfc61-d860-450` identified an initial-oracle gap: self-preservation of History did not establish correct initial top-level identity mapping or rendered group descriptions. Retain independent evidence/candidate/revision/exact-description tuples from initial approvals in the community-approved case. Require a complete bijection for historical top-level descriptions and exact correspondence of each rendered description to its member candidate ID. Preserve existing candidate/decision/membership and across-transition DeepEqual checks.

Use a pure oracle with positive and negative controls for missing rendered descriptions, wrong bindings, duplicated/missing/substituted top-level identities, and consistently wrong mappings in both projections. No production edits, extra native reads/processes, or changes to the other three cases' semantics. Rerun the affected community-approved leaf and pure oracles under the original offline environment and five-minute bound; retain original evidence unchanged and place successor logs under a fresh `/private/tmp/lsp-slice09-history.XXXXXX` directory. Reuse and verify the original ordinary binary hash. Parent retains acceptance authority.
