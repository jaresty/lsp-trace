# Admission ledger — working experimental slice

Baseline: `ed95a1381d017ef005874b6f23fd9628cae45fcb`.
Empty-tree parent: `d9800f8e443058474e0abb346ab84b1a0b55c72b`.
All extraction used exact baseline Git paths in this worktree, with no checkout
restoration, source link or module replacement. No excluded historical source
was read or copied.

## Exact footprint and correspondence

`ADMISSION.tsv` is the file/declaration ledger, including baseline origins and
digests. Current admitted source: **108 Go files: 97 production/checker and 11
tests; 34 local dependency packages**. The checker additionally scans five
ignored Go evidence/extraction-helper files: 113 paths total. These counts are
enumerated, not savings or proof of minimality.

Of the declaration-extracted core, 858 formatted declarations match the baseline;
four modified functions and two test-hook declarations are explicitly accounted
for. The proof is `evidence/declaration-correspondence.tsv`, produced by the
retained correspondence tool. Formatting comparison ignores imports, not
declaration bodies. Whole-file restorations and new/adapted boundary files are
separately recorded in the root ledger.

## Behavioral admission groups

| Packages/files | Required role |
|---|---|
| `cmd/lsp-trace` | Restricted census/read dispatch, shared TOML profiles/store selection, directory/writer guard, common-owner start/read, and owned transport. |
| `internal/server`, `jsonrpc`, `lsp`, `fileuri` | Existing foreground child and protocol lifecycle, exact result tokens, provider requests and URI representation. |
| `internal/publication`, `sourceobject` | Existing immutable staged/link object publication, source envelope, metadata identities and exact reads. Only ordinary root/object helpers and marker refusal; no native CAS/ledger/journal owner. |
| `internal/acquisition/provider`, `acquisition`, `censusacquisition` | Existing acquisition, invocation binding, payload decoding, discovery/scheduler correspondence, retained-record reconstruction and replay. |
| `graph`, `retainedpath`, `source`, `sourcepolicy`, `strictjson`, `objectadmission`, `adr0011methodsyntax`, `discoveryfilter`, `discoveryfailure`, `prepareselector` | Required graph/data models, traversal, payload syntax, path/source constraints, failure classification and replay helpers. |
| `inventory`, `partitionaccounting` | Common reference owner, canonical snapshots, persisted task/submission validation, metadata pagination and validated export. |
| `describerequest`, `targetpacket`, `inventoryreading`, `adr0011querytarget` | Exact persisted DTOs, prompt fingerprint constants, and semantic-history validation needed by common reopen. Not exposed as semantic commands or generation services. |
| `census`, `captureset`, `censusenumerationprojection`, `seedformat`, `acquisitionmanifest`, `operation` | Compiler-visible supporting contracts and validation reached by the existing scheduler/discovery declarations, not restoration of their dispatchers. |
| `scopejob` | Shared configuration selection validation: selection DTOs/constants, FreezeSelection, validation helpers, ErrInvalid only. |
| `scripts/platformguard` | Main and tests restored byte-for-byte; zero exceptions, explicit untracked inputs. |

The only external modules are baseline pins
`github.com/BurntSushi/toml v1.4.0` and `golang.org/x/text v0.23.0`;
go.sum contains only their four relevant baseline lines.

## Explicit semantic deltas

1. Publication's `canonicalFinalComponent` uses NFC/lowercase universally, only
   for reserved comparisons. Approved tightening on Linux-like hosts. Exact
   marker lookup remains filesystem-dependent; no filename/ID normalization.
2. Reference-only owner admission: `reopen` and
   `Owner.validateSnapshotBatch` refuse non-reference origins. The actual
   reference-admission/replay branches are unchanged, not bypassed.
3. `Owner.ReadContext` rejects non-index/export selectors before reading.
   Unsupported execution branches were removed; persisted DTOs and history
   validators remain. No submission API is exposed by the CLI.
4. `Owner.save` preserves canonical serialization/hash/rename but joins owned
   close and failed-stage removal errors. Two nil production hooks support
   focused cleanup tests.
5. `inventorySourceAcquire` retains original Initialize/Acquire/Record/
   ReferenceBatch/Shutdown behavior but requires reference dependencies and
   uses `withServerTransport`. Cleanup errors are no longer ignored.
   Success gets one-second cooperative exit grace; failure/cancellation is
   immediate. A nil production cleanup hook proves ordering/injects errors.
6. The read adapter checks root-close and guard-release errors in exit status.
   The CLI only exposes the requested two operations and literal JSON selectors;
   it does not restore the original broad dispatcher.

No source/reference object format, version, hash domain, snapshot shape, URI
identity, task hash, or prompt fingerprint is intentionally changed. The exact
fingerprint constants are retained without importing a semantic generation engine.

## Known excess and reduction boundary

The working closure retains DTOs for non-exposed read modes, validation of
preexisting authored histories, method dependencies, and general scheduler/parser
branches beyond the tiny fixture. Their file names do not establish runtime use.
This is known compile/compatibility support, not a claim of global minimality.

After the real workflow passed, unsupported read-mode checks/coverage-selection
branches were simplified and the same harness passed again. Further reduction
must preserve and rerun this workflow, rather than replacing validation or
changing identities. The earlier broad, noncompiling generated closure was
pruned before acceptance; no whole ancestor tree or unrelated dispatcher entered.

## Verification and support artifacts

Named tests cover shared configuration separation, process/transport lifecycle,
publication/source-object integrity and cleanup, snapshot cleanup, and the
unchanged guard. `TestLiveCensusRetainedWorkflow` uses real gopls and the actual
dispatcher/owner; `scripts/workflow_cli.py` uses the built binary externally.
See `evidence/workflow-live.txt` and `evidence/workflow-cli.txt`.

`scripts/check_checkpoint.py` keeps the offline environment, local-resolution
check, explicit-source guard, named tests and opt-in live gates repeatable.
`README.md` documents use and limits. `evidence/` contains ignored logs,
extraction/correspondence tools, snapshots of extraction inputs and the binary;
those are not production admissions. No commits or staging performed.
