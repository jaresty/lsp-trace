# Program C current tests and historical review

## Current default contract

Normal `go test ./internal/programc ./internal/programcrepresentative` runs current architecture and behavior checks. It does not infer eligibility from membership in an old phase's dirty-worktree list, nor treat the current checkout as an exact historical source snapshot.

- `TestStage7CExactOwnersAndArchitecture` retains the exact owner/type, forbidden import/API, and distinct-artifact assertions formerly behind `TestStage7COnlyAuthorizedTestFileAndExactOwners`'s status check.
- `TestStage7BWorkspaceFreeProductionSurfaceAndNoLaterCoupling` retains its owner, exports/methods, package and owner imports, forbidden APIs/callbacks, and immutable exported-surface assertions. Only its preceding historical status gate moved.
- `TestStage7ACurrentSourceContextTestOwner` retains the former scope test's current file assertion. All other Stage7A behavior/architecture tests remain normal tests.
- `TestStage7{A,B,C}HistoricalScopeControlled` checks each original, separately retained phase write set against controlled paths. Shared scope-parser/runner tests check explicit baseline handling, tracked/untracked changes, both rename endpoints, malformed input, and failures without relying on current Git status.
- Default implementation tests retain immutable declaration identity/shape, controlled verifier correctness and refusal, and explicit current-policy unavailability. Controlled verifier success is not production source qualification.

## Explicit historical phase scope review

The original three write sets are retained independently in `stage7{a,b,c}_phase_scope_test.go`, without adding current cutover files. This preserves the original scenarios; it does not retrospectively supply an approved baseline that the old tests did not record.

A reviewer must intentionally select an approved **full 40-hex commit baseline** for the phase being reviewed. No HEAD, abbreviated revision, implicit baseline, dirty-state exemption, or commit-to-hide-changes mechanism exists. The check includes tracked changes relative to that baseline and nonignored untracked paths. Rename detection is disabled so both old and new paths are checked. Passing is a write-set verdict only, not architecture or source qualification.

Use the usual offline environment and run exactly the intended test:

```sh
# A: representative; substitute B in the test name for Stage7B.
go test -mod=readonly -tags lsp_trace_historical_review \
  ./internal/programcrepresentative -run '^TestHistoricalStage7APhaseScope$' -count=1 \
  -args -stage7-review-baseline="$APPROVED_PHASE_BASELINE"

# C:
go test -mod=readonly -tags lsp_trace_historical_review \
  ./internal/programc -run '^TestHistoricalStage7CPhaseScope$' -count=1 \
  -args -stage7-review-baseline="$APPROVED_PHASE_BASELINE"
```

The build tag makes these separate manual review entrypoints, not conditionally skipped default tests. Missing/invalid baselines fail explicitly. The current broad approved cutover is not expected to fit these historical write sets. No historical baseline or artifact was accessed to produce this separation.

## Historical reviewed implementation remains unavailable

The fixed declaration still identifies commit `f06e6fb2d2c38aca375bf7d8e622e6cb326272d1`, tree `abc78c0003d197d5fdcb003d76754968d3511d10`, 30 selected files, 237568 bytes, and identity `sha256:19481e7d36682e3d4c95a52121235f1139164e84f3221a20b59e04f6499a5b41`.

It is not a current-source qualification. The reviewed current context lacked a declared retired inventorysuccessor owner; the approved numerical policy also changes the pinned `multiseed_result_v2.go`. Restoring one missing file would not establish all declared bytes. Default tests assert the current numerical owner does not match that historical pin, without inspecting dirty status or requiring a retired file to remain absent forever. Missing and changed-source refusal is separately controlled.

`NewProgramCRepresentativeQualificationSubjectV2` still calls the public exact-declaration/source verifier before issuing any trusted subject. Missing or changed selected source returns an error and zero/untrusted subject. This separation does not restore historical representative issuance against current source, bypass its production gate, replace its pins, or renew prior reviewer provenance. A current-source qualification would need a separately reviewed declaration with a new identity; it is outside this change.

If separately authorized and an exact selected-source snapshot is supplied, the original real-source check remains available:

```sh
go test -mod=readonly -tags lsp_trace_historical_review \
  ./internal/programcrepresentative -run '^TestHistoricalReviewedImplementationPinsV2$' -count=1 \
  -args -stage6-reviewed-source-root="$ABSOLUTE_EXACT_SELECTED_SOURCE_SNAPSHOT"
```

There is no current-checkout fallback. The test requires an explicit absolute root, reads only declaration-selected paths under exact limits, and preserves all original identity, exact-source, wrong-byte, per-read/aggregate-bound, before-trust, wrong-declaration and defensive-copy assertions. Missing/changed files fail; they are not skipped. Even a successful selected-source check would not authenticate an entire repository snapshot or confer qualification on the current kernel. This historical positive path was not executed during the separation; only controlled and missing-input refusal paths were executed.
