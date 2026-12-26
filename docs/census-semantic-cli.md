# Census preparation and semantic continuation

The supported preparation command is:

```sh
lsp-trace census SCOPE DIRECTORY
lsp-trace inventory read DIRECTORY
```

`SCOPE` is the workspace directory. `DIRECTORY` must not exist and its parent must
exist. Configure the existing global artifact store and an explicitly selected
provider using the normal TOML configuration described in
[inventory-directory-cli.md](inventory-directory-cli.md). Preparation may contact
the selected provider; subsequent common-inventory continuation does not.

The directory contains `inventory.json`. Read the returned Run and task metadata,
follow `Page.Next`, and use the actual task identities, revisions, evidence and
kinds for assignment and response. A page-local end is not whole-run completion.
The [canonical directory workflow](inventory-directory-cli.md#census-and-continuation)
contains the current assignment, response and browse syntax.

## Semantic obligations

- Read the complete selected assignment, root source and context needed to support
  each claim. An index, digest check or successful command is not evidence that an
  interpreter read or understood that content.
- Preserve exact identities and distinguish observed-empty, unavailable and unread
  evidence. Disclose the actual reading coverage and remaining limitations.
- Structural relations and numerical groups are evidence, not accepted feature
  identities or proof of consumer purpose. Semantic descriptions remain provisional.
- Review requires a candidate and a reviewer distinct from its author. Actor labels
  or controlled goroutines alone do not establish independent semantic review.
- Refresh exact bindings after a transition. Busy or stale operations refuse;
  never silently rebase, repeat an uncertain response or recreate a failed run.

## Evidence and lifecycle boundaries

Census uses `CENSUS_FRONTIERS_V1` / `CENSUS_EVIDENCE_V1`; native Trace uses
`INDEPENDENT_ROOTS_V1` / `REQUEST_SCOPE_V1`. These policies are not interchangeable.
Provider-reference evidence and native Trace records retain distinct contracts.

Continuation resolves retained evidence through the configured global store. It
must not reacquire from a provider or fall back to the current source workspace.
Missing or corrupt required evidence is a failure, not permission to fabricate
completion. Moving the inventory file alone does not make its referenced evidence
portable. See [inventory-reading.md](inventory-reading.md) for reading boundaries.

Legacy durable startup and existing-store semantic operations are discontinued,
not migrated or equivalently replaced. Historical command recipes are intentionally
not advertised here. No compatibility path, automatic recovery, source-authenticity
upgrade, completeness inference or product-wide quota removal is promised.
