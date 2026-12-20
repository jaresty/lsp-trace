# Common folder evidence handoff

**Status: implemented in the working tree; controlled qualification, not production acceptance.**

## Contract and consumption

The shared `projectController` verifies observations and projection, binds capture references, and retains its private completion record as the verification capability. The combined consumption/preparation chain verifies the remaining material: `sealRangeManifest` reopens capture receipts, and subsequent preparation verifies source/request/trace identities. A bounded private `folderDescribeEvidence` stores the original source plan, eligibility, ordered observation/completion/capture references, and projected completion/coverage identities. The existing handoff binds that evidence to the predecessor owner, run, workspace, plan, denominator and existing controller reservation. Evidence references alone grant no issuance authority.

Both inspected Darwin routes now use the application-owned `ConsumeDescribeHandoff`: exact-head spent claim, independent reopening and projection, existing controller admission, `StartFromDiscovery`/`PrepareInputs`, private acceptance readback and genuine-history verification, then exact-owner linking. Output remains buffered until linking. Cancellation after spending cannot revive the claim; stale, competing, replayed or rebound ownership is refused.

The indexed route retains its real complete captures (or existing `TwoRange` audit where applicable). It does not create NativePrep, prepared source pages or a prepared terminal receipt. The prepared route retains its genuine index, terminal receipt, audit and existing lifetime representation. The new evidence descriptor does not replace those checks. The legacy sealed-descriptor decoder path remains; historical-store interoperability was not exercised.

`FolderPartitionsV2.WithController` and its direct `TakeCompletion`/issuance branch were removed after the small witness passed. The CLI now commits the common binding and invokes the consumer instead of directly issuing and separately linking. Shared projection, issuance machinery, admission and `PrepareInputs` remain. Linux retains its previous prepared acceptance representation check; no common Linux producer is claimed.

## Evidence

The former named RED tests now pass using the same small captured originals, with identity mapping `owner run = child run`. They compare actual source bytes, selected ranges, request and trace identities, completion and coverage bindings, and exact Describe/readback. This establishes capture-to-common-Describe identity; the old untimed direct route had no successful linked baseline, so it is not a comparison against a successful old end-to-end execution.

Focused functional checks passed for the common route, two-/three-range indexed commands, custody guards, and controlled exact-candidate reviewer lifecycle. Eight selected prepared-terminal cases passed, retaining the four-range fixture. Focused small custody and three prepared-terminal cases also passed under `-race`, with `GORACE` unset. CLI and MCP compile checks passed offline. Controlled reviewer protocol execution is not independent human/model semantic acceptance.

## Limits and preservation

An overbroad race filter accidentally selected the prepared matrix and hit its 300-second harness alarm; corrected exact filters passed. An initial extra command fixture refused acquisition and was replaced with the existing controlled fixture. The optional Linux cross-compile stopped at unchanged `prepared_terminal_audit.go:72`: undefined `FolderRangePrefixMax`; Linux runtime qualification remains unavailable.

The implementation-start tracked snapshot comparison preserved 131 other tracked patches byte-for-byte, including unrelated repairs. No live providers, agents, network, installs, commits or protected-store changes were used. No measured performance benefit, new clock/grant policy, numeric-quota endorsement, broad compatibility guarantee, or independent semantic acceptance is claimed. Parent inspection of the actual delta and evidence remains required.
