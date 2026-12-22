# Retained inventory path portability

## Boundary

The common inventory already performs mixed CALLS/D/R structural nomination and independently reviewed semantic grouping. This repair addresses retained replay portability, not missing inventory grouping.

Hosted Windows run 50952959565 at be237d7f4 passed vet/build, but the canonical POSIX retained fixture failed with `discovery replay: canonical absolute workspace required`. Replay was applying the reader host's filepath grammar to recorded metadata. Seed planning and V4 source-policy checks had the same dependency.

Retained validation now has explicit lexical APIs for canonical POSIX roots and native backslash Windows local-drive roots. URI comparison is host independent and case exact. Comparison keys never replace recorded workspace/URI/seed/policy bytes or digests. Canonical spelling, URI escaping, segment containment and explicit policy membership remain checked. UNC, device and drive-relative forms are not added. Windows slash-form workspace roots and native absolute Windows seeds are not newly admitted.

Public discovery retains its host-local gate before supplier/provider access. Seed translation and local source-policy methods retain their prior local validation. Foreign metadata admission is not a local read permit, authentication, analyzed-version verification, or proof of filesystem relationships.

## Parent verification, 2026-12-22

The parent inspected production changes and all six new test files, plus retained worker counterfactual/restoration evidence. Independently rerun with GOPROXY=off, GOSUMDB=off, GOTOOLCHAIN=local, GOWORK=off, GOTELEMETRY=off and GORACE unset:

- Six lexical/seed/policy/discovery/batch/V4-boundary portability tests: passed.
- Full inventory package: passed.
- Complete CLI `^TestInventory` family: passed.
- Diff whitespace check: passed.

Worker additionally reports full affected lexical/seed/policy and captureset suites, focused census tests, CI contract checks, local vet and Windows cross-build/vet passing. The captureset suite required a longer timeout; the unchanged full suite subsequently passed. These worker checks are not independently repeated here.

## Hosted Windows qualification, 2026-12-22

GitHub run 50960131967 at `2ecc23bcff444da706a8e82728c477014c06e43a` passed the Windows job, including repository vet/build and every inventory runtime step. The parent downloaded and inspected all three uploaded JSONL streams:

- `windows-inventory.jsonl`: inventory and fileuri packages passed; 133 passing test/subtest events.
- `windows-inventory-cli.jsonl`: CLI package passed; 42 passing test/subtest events.
- `windows-inventory-portability.jsonl`: all five selected packages passed; six passing tests.
- All three streams contain zero failed and zero skipped test events.

Passing lifecycle milestones include `TestInventorySourceCLI`, `TestInventoryRetainedOnlyConsumerLifecycle`, `TestInventoryBrowseProductionBinary`, `TestInventoryCLIWriterCollision`, `TestInventoryCLIConflictingProcessesReload`, and `TestRetainedV4BoundaryPortability`.

The final follow-up separated retained method-address parsing from the existing local URI validator. The invalid-path diagnostic test now inspects its valid parent directory for cleanup rather than asking Windows to stat a prohibited filename; diagnostic escaping assertions remain intact.

## Qualification remaining

This establishes the bounded Windows tests above, not repository-wide CI success or all filesystem behaviors. Synthetic Windows metadata tests do not qualify a Windows-produced retained carrier. Exact case policy intentionally does not preserve acceptance that depended on reader-host case folding. No fixture bytes were rewritten, no new Windows skips were added, and no live provider acquisition was performed.

The separate public grouped-Slice presentation compatibility issue is not a dependency of common inventory grouping and is not resolved by this patch.
