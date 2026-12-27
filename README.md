# Experimental census → offline inventory workflow

This additive experiment supports the reference-origin common inventory workflow.
It is **provisional, not a replacement product or an accepted semantic inventory**.
No MCP, native Trace, legacy durable startup, hidden baseline dependency, or
provider fallback is exposed.

## Prepare once, then continue offline

```sh
lsp-trace census SCOPE DIRECTORY
lsp-trace inventory read DIRECTORY
lsp-trace inventory --help
lsp-trace inspect --help
```

`SCOPE` is the workspace; `DIRECTORY` must be new and its parent must exist.
Census uses the existing provider owner, roots `["."]`, down=1 and up=0. It saves
`inventory.json` and retained reference objects, and records ready only after
owned provider/transport cleanup. No overwrite or automatic retry is provided.

Read returns the saved Run and one metadata/index entry. Copy actual task IDs,
revisions, evidence IDs and kinds; follow `Page.Next`. `Next` is page-local, not a
whole-run completion signal. After all descriptions are approved, the default
read exposes the grouping task.

```sh
# The experiment's inline JSON convenience remains supported.
lsp-trace inventory read DIRECTORY '{"Index":{"Size":8}}'
lsp-trace inventory read DIRECTORY '{"Export":{}}'

# Baseline lossless selection-file/stdin contract:
lsp-trace inventory read DIRECTORY RUN selection.json
lsp-trace inventory read DIRECTORY RUN - < selection.json

lsp-trace inventory assignment DIRECTORY RUN TASK REV EVIDENCE KIND --size 8
lsp-trace inventory respond DIRECTORY RUN TASK REV AUTHOR describe description.json
lsp-trace inventory respond DIRECTORY RUN REVIEW_TASK REV REVIEWER revise CANDIDATE reason.txt
lsp-trace inventory respond DIRECTORY RUN REVIEW_TASK REV REVIEWER approve CANDIDATE reason.txt
```

Assignment KIND is exactly `describe` or `review`. Follow every selected packet
page using the same arguments and `--after TOKEN`. `--member ID` and
`--section SECTION MEMBER` explicitly select context. The root is always checked;
reference assignments default to no context bodies. The original author JSON
schema/instructions are delivered in the packet. `respond describe` is root-only.

A correction author reads the explicit `RejectionReading` selector for the latest
rejected candidate and feedback. Review packets contain the exact current
candidate and independent review instructions, never automatic rejection history.
Refresh task bindings after every transition. Conflicting retries/stale cursors
fail; an exact previously accepted submission is an idempotent duplicate.

## Selected evidence and relationships

Lossless read modes include `Packet`, `Evidence`, `Coverage`, `Structure`,
`Discovery`, `Relations`, `Rejection`, `Reviewed`, `Grouping`, `GroupIndex`,
`Index`, and `Export`; select only one mode per request. Metadata does not claim
source validation. Export validates global provider correspondence but reports
`ContentValidation: DEFERRED_NOT_READ`. Packet/source reading verifies the exact
selected object digest, UTF/range projection and selected content. Missing or
corrupt required evidence fails without workspace access or reacquisition.

```sh
lsp-trace inspect DIRECTORY callees Caller --size 1 --json
lsp-trace inspect DIRECTORY callers Callee --file tiny.go --json
lsp-trace inventory read DIRECTORY '{"Discovery":{"Name":"Caller","Page":{"Size":8}}}'
```

Names are exact and case-sensitive. Ambiguity is returned, never silently chosen;
refine with `--file` and, if needed, one-based `--at LINE:COLUMN`. Graph relations
and original provider observations are separate sections. Copy the complete
returned Next command to continue both independently. Low-level `Relations`
selects exact `NodeIDs`, `Direction` (`incoming`, `outgoing`, `both`) and `Kind`
(`graph`, `observations`) with a bound `Page` cursor.

A retained incoming graph edge does not prove an incoming provider query. Default
census up=0 can yield incoming FRONTIER/UNKNOWN; successful empty outgoing uses
remain separately counted even where another traversal marks the node frontier.
Unavailable, partial, unknown, successful-empty and observed-nonempty are distinct.
None establishes repository completeness, runtime behavior, or absence of a call.

## Review and grouping

The host supplies execution-derived actor identity. Reviewer and author must be
distinct executions, not merely different strings. The CLI enforces distinct actor
labels and exact bindings; it cannot establish that a human/model actually read
and understood the evidence. No automatic semantic approval exists.

```sh
lsp-trace inventory read DIRECTORY '{"Grouping":true}'
lsp-trace inventory submit DIRECTORY RUN TASK REV ACTOR answer.json
lsp-trace inventory browse DIRECTORY RUN list --size 20
lsp-trace inventory browse DIRECTORY RUN show EVIDENCE CANDIDATE AUTHORED_REV
lsp-trace inventory export-references DIRECTORY RUN
lsp-trace inventory cancel DIRECTORY RUN
```

`submit` accepts the existing `Answer` JSON: `Description` and `Grouping` are exact
bytes encoded as base64 in JSON; alternatively `Review` is an object containing
`Candidate`, `Approve`, and nonempty `Reason`. `Actor` must match the host argument
if included. `ReferenceMembers` declares claim-critical context on descriptions;
review rechecks that context as well as the root.

Group-propose and group-review use `read Grouping` and `submit`, not `assignment`.
Proposal fields are `Groups`, `RejectionConditions`, and `Uncertainty`. Each group
has `id`, `label`, `reason`, and `members` containing exact eligible **reviewed
candidate IDs**, not source/node IDs. Rejection enables correction. Approval
preserves immutable history. Later description transitions invalidate current
grouping without erasing history; regroup against current reviewed candidates.
Numerical structural nominations are not semantic approval or feature identity.

## Configuration and ownership

Use an isolated `XDG_CONFIG_HOME`. The ordinary user TOML is
`$XDG_CONFIG_HOME/lsp-trace/config.toml`, for example:

```toml
artifact_store = "/absolute/existing/ordinary/store"
default_profile = "go"
[profiles.go]
command = "/absolute/path/to/already-installed/gopls"
```

The store must already exist. Only normal user TOML selects it; workspace and
explicit provider-file store settings are rejected. No artifact-store flag exists.
Continuation needs store configuration, not a provider profile or source workspace.
Moving the inventory alone does not move its referenced objects. The cooperating
exclusive writer guard covers reads and writes; busy operations fail, never wait,
merge or automatically retry. Root-close/guard-release errors affect exit status.

Reserved admission-name comparisons use NFC/lowercase universally. Allowed names,
IDs, digests, URIs and fingerprints are not rewritten. Exact marker lookups remain
filesystem-dependent. Standard Go filesystem APIs do not promise private UID
ownership, native exact-FD installation, hostile-namespace containment, quotas,
CAS/journal semantics or crash durability. Checked staged cleanup and canonical
snapshot hashing/rename remain unchanged. The provider owner manages one foreground
child, not a process tree; successful shutdown gets one second of cooperative grace.

## Repeat acceptance

```sh
# From the candidate checkout; Python 3.12+, Go 1.27.4, cached modules,
# and installed gopls v0.23.0 are prerequisites.
python -m unittest discover -s scripts -p test_native_contracts.py -v
python -m unittest discover -s tests/e2e -p "test_*.py" -v
# Set MINIMAL_LIVE_GOPLS to the absolute installed gopls path, then:
python scripts/check_native_contracts.py
```

The shared executable path is **`evidence/('lsp-trace' + GOEXE)`**, using the
standard toolchain's `go env GOEXE` convention, not an OS-specific implementation.
The runner checks target/host toolchain agreement (cross-compilation is not native),
removes stale output before building, then injects absolute `MINIMAL_CLI_BINARY`.
The direct harness queries the toolchain before clearing PATH; actor processes use
only the supplied absolute path. `tests/e2e/test_workflow_binary.py` checks suffix
alignment, offline injection, cross-target refusal and stale-binary removal.
Local and three-OS CI use the same commands above. The single execution owner is
`scripts/check_native_contracts.py`; `scripts/check_checkpoint.py` only forwards
arguments to it. Default qualification requires the pinned provider, named Go
root run/pass events, and both live Go and external CLI workflows. Missing roots,
skips, failures, malformed events, or missing providers fail rather than downgrade.
Runtime checks use strict offline module resolution, local dependency custody and
the unchanged zero-exemption platform guard. The default rejects all untracked Go,
including ignored Go; stage admitted source and move generated Go outside the
checkout first. Local checks never install or download.

For deliberate partial local checks:

```sh
python scripts/check_native_contracts.py --offline-only
```

This reports **NOT-FULL-QUALIFICATION** and does not run either live gate. During development only, `--include-untracked-go` guards
all on-disk Go files rather than requiring index equality. Both flags are rejected
in GitHub Actions; neither substitutes for the final default tracked/live gate.

Each invocation creates a unique `evidence/native/run-*` directory; no manual
cleanup is required. The binary remains outside that run directory. The real
`tests/e2e/workflow_cli.py` process and its separate actors retain raw child
stdout/stderr, inputs and exit statuses at their own process boundaries. The outer
runner captures the harness process, not unobserved grandchildren. CI uploads
run evidence even on failure. See `NATIVE-QUALIFICATION.md` for provenance and limits.

The external harness uses two disposable two-function modules outside the candidate
(one exercises calls and one same-name ambiguity). It removes provider config,
makes source paths unavailable, empties PATH, reads/digests complete selected
packets, exercises relation continuation and rejection/correction/grouping through
fresh CLI processes, and removes/corrupts actual retained objects. Separate
`tests/e2e/workflow_actor.py` processes read their own exact assignments and emit evidence
receipts. Their authored text and approvals are **controlled acceptance examples,
not genuine semantic acceptance of arbitrary repositories**. Pure named classifier
controls cover unavailable/empty/partial distinctions; the live gopls fixture does
not force provider UNSUPPORTED. Named race gates cover acquisition/cleanup/owner
and classifier paths in historical expansion evidence; the consolidated default
does not add a race, full-suite, fuzz or stress run.

`ADMISSION.tsv` records source/declaration correspondence; `ADMISSION.md` explains
admitted support and deltas. Ignored `evidence/` contains logs and extraction aids,
not runtime dependencies. Native Windows hosted results remain pending. Separately
reported tiny clangd/C success is partial, not “any LSP” support: profile
`language_ids = ["c"]` is not propagated by the existing census configuration
adapter. This expansion does not repair that gap or stamp guessed language IDs.
