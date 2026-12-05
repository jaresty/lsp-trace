# ADR0011 synthetic source pin — producer candidate

**Pending independent review; unselected.** Target `54266be61e5a7c9335e7dddd766200b7735e69b0`, tree `c4e4c581e72b7d666d7dd8c819001cc31873628c`. This is a finite source-byte identity, not a production pin, binary identity, provider check, or qualification; authority 0, accepted=false, completeness UNKNOWN.

Manifest SHA-256: `52d64d8e890467eb5204397375db5f8faee94ed656924a9b85563e49777e1d47` (40,951 bytes). Aggregate: `sha256:93f24f604c194961185d87069a60485fa53d9326d980a4c58a3e0ff3b3f67968`. Selected bytes: 2,442,687.

## Reproduction

Read the three literal scope declarations from `internal/adr0011acquisition/synthetic_source_pin.go` in the target tree. Enumerate direct regular non-test `.go` blobs from the twelve declared directories and sort their slash-relative paths by byte order (200). Append the declared Go suffix (50) then schema suffix (6), in declaration order. No previous manifest supplies paths. Reject duplicates, nonregular entries, more than 256 files, files over 2 MiB, or total over 16 MiB. Read exact Git blob bytes. Hash `ADR0011_SYNTHETIC_SOURCE_SET_V1` plus one NUL followed, for each row, by uint64-be path-byte count, UTF-8 path, uint64-be blob length, raw 32-byte blob SHA-256. Encode the V1 manifest as compact sorted-key JSON plus one LF. Hash its complete bytes separately.

Reconstruction at historical source `3bc47ab1c91f8df42e78f9ad4936e4f18107dcc5` reproduced the exact prior manifest `62942f42afaeb42834d8e2d60ef603d6d10c10583fb5d3061c3945f33df8485b`, aggregate `sha256:bee4b814ee8bd2137d9bc9779dc74298f6ef68122860555dd332630a04b4520b`, 2,442,727 bytes. Path order is unchanged. Only `cmd/lsp-trace/census_runner.go` changes inside this population: its usage literal loses 40 bytes. No equivalence claim for changes outside this population.

In a protected local clone, an isolated bounded Go 1.27.4 test decoded the separately hash-pinned manifest and called unmodified `VerifySyntheticSourcePin` with the fixed expected aggregate. Original bytes passed; flipping one bit in the final byte of `cmd/lsp-trace/census_runner.go` returned `synthetic implementation source pin mismatch`; restoring the original bytes passed. No selector was changed to run the test.

## Transition

A separate reviewer must reconstruct both identities from the frozen scope, compare the selected-byte delta, and record a disposition before any selector transition. Keep all old expected values and records. Reproduce the old manifest on its historical source above; the test selector and matching artifacts can also be exercised at historical selector commit `ead6509edf0a81451379ed15c122ed2253b7520d`. Do not expect the old selector to validate changed target bytes. No independent acceptance or production selection is recorded here.
