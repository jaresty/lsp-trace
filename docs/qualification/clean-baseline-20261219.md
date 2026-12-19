# Clean committed baseline — 2026-12-19

## Meaning and scope

This checkpoint separates verified, integrated work from preserved unfinished work. A clean Git checkout does **not** mean the entire pending implementation has been accepted, the repository-wide suite is green, or the census-to-harness product connection is complete.

The tested source revision is `d4ddf848434ca484bc5ebe467e06308a11648e1d`. This record is a documentation-only addition to that revision.

Integrated checkpoints:

- `9bee80c23`: retained inventory presentation and evidence navigation.
- `37dd77037`: observational publication-storage accounting.
- `bae92dc3d`: public mixed-acquisition wrappers and detached native target metadata, **without** the pending request-limit or wire-headroom policy changes.
- `29f963287`: capture-set V2 streaming bundles, public batch validation, and matching diagnostic schema fields.
- `8f2b4e3ba`: pure public workspace planning and projection core.
- `d4ddf8484`: transport-neutral workspace census publication.

## Reproducible verification profile

Verification used an isolated `git archive` of the tested revision, Go `go1.27.4 darwin/arm64`, `umask 022`, and:

```sh
export GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOWORK=off GOTELEMETRY=off
```

The following commands passed:

```sh
go test ./internal/acquisition ./internal/acquisition/sessionclient \
  ./internal/captureset ./internal/censusacquisition ./internal/workspacecensus \
  ./internal/inventoryview ./internal/publication ./internal/censusresult \
  -count=1 -p=1 -timeout=240s

go test -tags=lsp_trace_controlled_describe_fixture ./cmd/lsp-trace \
  -run 'Test(Record|InventoryContext|InventoryConsumer|Consumer|Packet|CensusOfflineInventory|Attachment)' \
  -count=1 -p=1 -timeout=180s

go test ./internal/graphprovenance ./internal/schema \
  -run 'Test.*(Batch|Artifact|Adapter|GraphProvenance|CaptureSet)' \
  -count=1 -p=1 -timeout=180s

go build ./cmd/lsp-trace ./cmd/lsp-trace-mcp
```

The workspace-publication checkpoint also passed its isolated targeted concurrency check:

```sh
go test -race ./internal/workspacecensus \
  -run '^TestAssemblyConcurrentOneShot$' -count=1 -p=1 -timeout=120s
```

## Explicit exceptions

- `go test ./internal/schema -run '^TestFoundationDependencyAndNoticeContracts$' -count=1 -timeout=60s` still fails with `ASSERT_FOUNDATION_GONUM_NO_REPLACE`. It was run separately and is **not** counted as a passing baseline gate.
- A broader workspace race selection timed out at 180 seconds after partial progress. Complete race coverage is not claimed.
- No repository-wide, Linux, live-provider, real-inventory, or end-to-end semantic-automation qualification is implied.
- Some `consumer-view` failures can lose operation-specific diagnostic detail.
- Workspace assembly nil-context rejection occurs before consumption; the broad failed-attempt comment does not describe that invalid-input case precisely.

## Unfinished-work preservation

The frozen remainder contains 225 regular files totaling 2,554,980 bytes. Its private per-file manifest has SHA-256:

`90f944009b4c2d88789d1ac0bf1a2a06ece96f2a03d6ae260c102155c6020b83`

Preservation branch: `wip/folder-census-inventory-20261219-baseline-mbh-ph-l`.

The branch is a **WIP preservation snapshot, not an accepted implementation or a verified build**. It is intended to retain 217 of the frozen files. The following eight files are preserved unchanged in private quarantine, by explicit owner choice, rather than committed with their personal-machine execution-provenance references:

- `docs/public-mixed-engine-qualification.md`
- `docs/workspace-acquisition-execution-owner.md`
- `docs/workspace-census-mcp-contract.md`
- `docs/workspace-census-shared-api.md`
- `docs/workspace-connected-observation-qualification.md`
- `docs/workspace-native-adapter-qualification.md`
- `internal/censusacquisition/retained_cross_folder_test.go`
- `internal/workspacemixed/file_census_private_test.go`

Restoring the complete frozen remainder requires **both** the WIP branch and these eight private files. A private archive independently preserves all 225 originals. The private preservation receipt records final branch/commit identities, locations, and byte-for-byte recovery verification; this document does not expose those machine-local locations.

Disposition of unresolved work:

- **Behavioral decision required:** request-limit removal and changed wire-budget accounting conflict with existing contract tests; neither change was included merely to make dependent APIs available.
- **Dependency reconciliation and verification required:** remaining native retained-command, workspace acquisition, runtime, CLI, and MCP integration.
- **Evidence required:** historical qualification and mutation-result claims not re-established in this reconciliation.
- **Privacy disposition required before Git integration:** the eight quarantined files above.

No WIP behavior is accepted by preservation, and no push is authorized by this checkpoint.

## Next product task

Resume the smallest reusable connection from the existing ordinary `census` CLI to the calling harness's semantic work. Prefer harness subagents when available; otherwise use the main thread with a separate review step and no claim of independent review. Do not introduce another inference runtime, API-key requirement, or mandatory Pi extension.

CLI-owned evidence, work identity, validation, progression, and persistence remain distinct from harness-supplied judgments. Do not import the WIP branch wholesale. Reuse only the dependencies needed for that bounded increment, with their behavioral decisions and verification made explicit.

Live stores, published runs, excluded evidence intervals, and existing no-acquisition/no-retry boundaries remain unchanged. Publication and structural evidence remain provisional; this checkpoint grants no feature identity, source authenticity, completeness, or consumer acceptance.
