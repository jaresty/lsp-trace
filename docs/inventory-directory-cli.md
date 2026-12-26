# Global evidence store and directory inventory

Normal workflows share one existing, ordinary artifact directory:

```toml
# $XDG_CONFIG_HOME/lsp-trace/config.toml, or
# $HOME/.config/lsp-trace/config.toml when XDG_CONFIG_HOME is unset.
artifact_store = "/absolute/existing/lsp-trace-objects"
default_profile = "go"

[profiles.go]
command = "/absolute/path/to/already-installed/gopls"
language_ids = ["go"]
# Optional environment references, not committed secrets:
# env = ["TOKEN=${LSP_TOKEN}"]
```

The operator explicitly creates the store before using these commands. The CLI
never creates the global root, applies permission changes to it, or chooses a
hidden default. Its existing ordinary-object admission remains authoritative.
`artifact_store` must be absolute and belongs only in the normal user TOML.
Workspace `artifact_store` is rejected, not silently ignored. `--config FILE`
replaces provider configuration only; a separate replacement file cannot declare
a store. Provider profiles merge user → workspace by field, then explicit runtime
flags win. `file_associations` does not choose a provider.

## Trace and saved results

```sh
# cwd is the workspace; no repository-root inference.
lsp-trace trace --at path/to/file.go:12:8
lsp-trace trace --file path/to/file.go --symbol Function --down-depth 1 --up-depth 1
lsp-trace trace --workspace /explicit/workspace --at main.go:12:8 --output saved.json
lsp-trace inspect saved.json --json
lsp-trace render saved.json --format tree
```

Targets remain the parser's real syntax: `--at PATH:LINE:COLUMN`, repeatable, or
`--file PATH --symbol NAME`. Saved commands are offline and do not need a selected
provider, provider environment or source workspace. Exact retained identity and
replay are unchanged. Missing/corrupt required evidence fails without reacquisition
or workspace fallback. Legacy graph/hydrated tools retain their distinct contracts;
they are not alternative native startup workflows.

## Census and continuation

```sh
lsp-trace census /explicit/workspace /new/inventory
lsp-trace inventory read /new/inventory
```

The destination must not exist, and its parent must exist. Census admission occurs
before directory/provider effects. The directory contains only:

```text
inventory.json
```

The existing exclusive sidecar writer guard appears during an operation and is
removed by its owner. The directory mapping does not create another storage or
persistence owner. The existing source acquisition owner uses provider.Acquire and
AcquireMixedScopeWithBoundary: all selected targets share the same coordinator,
with internal resolution groups rather than separate native captures. Provider
result-payload/reference evidence goes into the same global store used by trace;
it is not a NativeRecord or authenticated wire evidence. CENSUS_FRONTIERS_V1 /
CENSUS_EVIDENCE_V1 remain distinct from TRACE independent-root/request-scope policy.
Canonical census accepts no timeout, request-timeout, max-nodes or batch-targets
knobs. Selected roots, filters, pruning and down/up depths remain scope controls.
This checkpoint does not claim product-wide trace/runtime quota removal.
Read returns the saved Run and one metadata entry. Follow `Page.Next`; page-local
`Next == null` is not whole-run completion. Grouping appears after run-wide pending
descriptions reach zero. Use actual returned task IDs, revisions and candidates:

```sh
lsp-trace inventory assignment /new/inventory RUN TASK REV EVIDENCE KIND
lsp-trace inventory respond /new/inventory RUN TASK REVISION AUTHOR describe description.json
lsp-trace inventory respond /new/inventory RUN REVIEW_TASK REVIEW_REVISION REVIEWER approve CANDIDATE reason.txt
lsp-trace inventory browse /new/inventory RUN list
```

For assignment, copy RUN from the returned Run and TASK, REV, EVIDENCE, KIND
from the selected Task.ID, Task.Revision, Task.Evidence and Task.Kind. KIND is
`describe` or `review`; these placeholders are not invented IDs or permission to
infer a kind from a prior task. Refresh the exact bindings after each transition.

A reviewer acts after a candidate exists and must differ from its author. Actor
labels and controlled goroutines do not prove independent semantic review.

CLI guards serialize reads as well as writes. Independent workers can read stable
assignments and work concurrently, then a coordinator submits exact task revisions
one at a time. A busy operation refuses rather than waiting, merging or retrying.
Stale/conflicting submissions refuse without changing state. Controlled tests also
exercise independent common-library owners reading stable assignments concurrently;
this does not introduce a new shared-read CLI lock policy.

## Failure, recovery and relocation

The existing common owner saves inventory.json before acquisition. It records
ready, failed or canceled state after provider cleanup. Read an existing directory
rather than overwrite it. Reopen can record an interrupted acquisition, but never
reacquires. New runs have no preparation.json and no preparation-start/import step.
Postcreation failures retain their directory and report NOT_READY or uncertain
output. No arbitrary crash/new-generation resume or automatic retry is promised.

Moving the inventory preserves its snapshot and saved identity, but moving that
file alone does not make evidence portable. The configured global store must still
contain the original provider-reference objects. Serialized paths cannot choose a store; a
missing object never falls back to the original workspace.

## Qualification

Controlled fixtures cover transport, exact bindings/revisions, busy/stale handling,
offline reference validation, cancellation/cleanup, and provider occurrence-weight policies. They are not
real independent semantic actors. Real-repository demonstration, live-provider
behavior and unknown-platform execution remain separate qualifications. No public
source-start, retained-start, snapshot-file operand or per-inventory store fallback
is retained for old tests.
