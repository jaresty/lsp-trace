# Ordinary/folder census inventory — retired

The displaced ordinary/folder inventory owner is removed. `lsp-trace census`,
`lsp-trace census FOLDER`, and `--durable-describe` creation reject at syntax,
before store preparation or provider effects. They are not aliases for another
workflow.

The owner's `census durable` operations are also retired: `status`, `acquire`,
`seal`, `inspect-retained`, `next-range`, `prepared-range`, `verify-prepared`,
`terminal-prepared`, `prepare-describe`, `prepare-source-page`, and `verify-ranges`.
The interpreter/reviewer, semantic-window, storage-bytes, acquisition-bytes,
acquisition-batches, acquisition-queries, completion-byte-limit and
completion-packet-limit flags are no longer registered.

## Retained commands

Plain source acquisition remains explicit:

```sh
lsp-trace census --workspace /absolute/workspace --server PROVIDER \
  --publication-root /absolute/private-output --source . --machine
```

Enumeration without a provider remains independent:

```sh
lsp-trace census --workspace /absolute/workspace --source . \
  --enumeration-preflight --machine
```

The explicitly gated `census FOLDER --scope-job-candidate` is still a metadata-only
scope job, not the removed inventory owner. See `repository-scope-job-v1.md`.

Snapshot-native inventory uses `inventory source-start` and its separate
read/submit/cancel contracts. It does not reopen or migrate old census owner
stores. Consult `lsp-trace inventory --help` for its syntax.

Separately dispatched durable task/read/submit/result, `prepare`, and
`start-retained` remain pending cleanup batch 3. The operation `prepare` is not
`prepare-describe` or `prepare-source-page`. Existing task bytes and stored
contracts are not rewritten by this retirement. The private source/host family
and internal displaced lifecycle packages remain later cleanup debt.

See `qualification/inventory-cleanup-checkpoint.md` for snapshot-bound removal
and verification evidence. No live-provider or foreign-platform runtime
qualification follows from these offline checks.
