# Current CI fixtures versus historical review

Current functional tests must use the current producer without changing historical bytes or their pins.

## Candidate group

`internal/continuationhost/testdata/candidate-group-current-v2.json` is built by `TestCurrentCandidateFixtureProducer` using `fixtureCandidateInput`, the exact current `CandidateGroupPrivateV2Profile`, and `BuildCandidateGroup`. It has its own digest, length and artifact ID pins. Its three-node/two-call fixture is not the historical seven-node/eleven-call qualification graph. Publication, exact retrieval, immutable collisions, receipts, idempotence and retry tests use this current artifact.

Explicit regeneration (inspect and deliberately review any new pin changes):

```sh
go test ./internal/censuscontinuation -run '^TestCurrentCandidateFixtureProducer$' -update-current-candidate-fixture -count=1
```

`candidate-group-private-v2.json` remains unchanged. `TestCandidateFixtureHistoricalDifferenceDiagnostic` checks its original digest, length, artifact ID and outer canonical bytes. Recomputing its retained input establishes that its numerical algorithm identity differs from the current producer; current parsing is expected to reject it. That test is not historical semantic recertification.

## Placeholder configuration

The checked-in `private_variable_scope_v2.example.json` remains a non-executable placeholder. Its strict typed canonical encoding now includes `Discovery.MaxPrepareCandidates: 0` (no additional preparation quota). Normal admission remains strict. Explicit test-only regeneration accepts only the already-decoded canonical-encoding rejection, reserializes with `json.Marshal`, then requires strict admission and semantic non-executability before writing:

```sh
go test ./internal/censuslineagepilot -run '^TestVariableCallerV2CanonicalPlaceholder$' -update-variable-placeholder -count=1
```

## Historical source custody and write sets

The current stage6 implementation is not the historical pinned source. `TestProgramCStage6PinnedSourceCustody` retains its original SHA-256, Git-blob hash and byte-length pins behind `lsp_trace_historical_review`. It requires `-stage6-review-root` pointing to a supplied canonical absolute repository tree containing the exact historical files. Missing inputs and changed bytes fail; no default checkout or refreshed pin is substituted.

The historical integration write-set predicate remains unchanged in `TestHistoricalIntegratedWriteSet`, also behind that tag. It requires an explicit exact lowercase 40-hex `-integrated-review-baseline`. Missing/malformed input fails before Git is invoked. An authorized historical review compares the worktree against that baseline; it does not certify present behavior. The default `TestDisabledIntegratedConformance` continues to test current lifecycle, resource, and integration behavior without asserting that unrelated future work belongs to an old phase's write set.

No historical baseline review or historical semantic qualification is implied by default CI success.
