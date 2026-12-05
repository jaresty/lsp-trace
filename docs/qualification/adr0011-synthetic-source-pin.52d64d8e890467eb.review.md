# Independent review: ADR0011 synthetic source pin `52d64d8e890467eb`

Reviewer: the independent Pi coding agent assigned to review this pilot candidate, not its producer. I performed the comparisons and control below in the protected offline environment. This record is my disposition of candidate `5dcc55be1e4bada6b95aad7e99c42edf3fed7c88`. Its direct parent is the frozen source target `54266be61e5a7c9335e7dddd766200b7735e69b0`, tree `c4e4c581e72b7d666d7dd8c819001cc31873628c`. The candidate adds only the `.52d64d8e890467eb.manifest.json` and `.52d64d8e890467eb.producer.md` files under `docs/qualification/`.

## What I compared

I independently enumerated Git blobs at the historical and target revisions. For each revision I read the three literal scope declarations in `internal/adr0011acquisition/synthetic_source_pin.go`, not the path list in either manifest or a producer script. From the twelve directories I took direct regular non-test `.go` blobs in slash-relative path byte order (200); I then appended the additional Go paths (50) and schemas (6) in their respective declaration orders. Both populations had the same 256 distinct paths in the same order. All selected items were regular blobs within the 2 MiB per-file and 16 MiB total limits.

For each path I computed the byte length and SHA-256 of the exact Git blob. For the aggregate I hashed `ADR0011_SYNTHETIC_SOURCE_SET_V1` followed by NUL, then, per entry, the big-endian uint64 path-byte length, UTF-8 path bytes, big-endian uint64 blob length and raw 32-byte blob digest. I serialized the V1 manifest as compact sorted-key JSON followed by one LF. **Both reconstructed manifests matched their respective stored files byte for byte**, not merely by a reported digest.

| Source | Selected bytes | Manifest bytes | Manifest SHA-256 | Aggregate SHA-256 |
| --- | ---: | ---: | --- | --- |
| `3bc47ab1c91f8df42e78f9ad4936e4f18107dcc5` | 2,442,727 | 40,951 | `62942f42afaeb42834d8e2d60ef603d6d10c10583fb5d3061c3945f33df8485b` | `bee4b814ee8bd2137d9bc9779dc74298f6ef68122860555dd332630a04b4520b` |
| `54266be61e5a7c9335e7dddd766200b7735e69b0` | 2,442,687 | 40,951 | `52d64d8e890467eb5204397375db5f8faee94ed656924a9b85563e49777e1d47` | `93f24f604c194961185d87069a60485fa53d9326d980a4c58a3e0ff3b3f67968` |

Between historical selector commit `ead6509edf0a81451379ed15c122ed2253b7520d` and the candidate there was no diff in the historical `.62942f42afaeb428` manifest or review, the verifier, or either pin-test file. The historical review SHA-256 is `e8d1fad906765370ae2d99d5652d239f6a831c1560b220064abcb581b29659a8`.

Of the 256 selected rows, 255 were unchanged. Only `cmd/lsp-trace/census_runner.go` changed: 36,490 to 36,450 bytes; SHA-256 `2b3dc31ee51f9935aefc122b24b2120f333811273b3b4b6fc136d526f5bb6344` to `1eedf82919ba751c6b8e3009df29da86a2f3ad6e8a0f6277195b31fe36cb04d1`. The source diff removes ` (bounded consolidated-owner operations)` from `censusInvocationUsage`. This is a change to usage text, not evidence of behavioral equivalence inside or outside this source set.

## Live verifier and control

In a disposable tree materialized from the selected target blobs, I ran an isolated Go 1.27.4 test with the unmodified `synthetic_source_pin.go`, local toolchain, modules and network dependency resolution disabled. It decoded the separately hash-checked manifest and called exported `VerifySyntheticSourcePin` with the fixed target aggregate. Original bytes passed. Flipping one bit in the final byte of `cmd/lsp-trace/census_runner.go`, without changing its length, returned `synthetic implementation source pin mismatch`. Restoring the byte passed again. The control did not modify a selector, the pilot checkout or the expected values. This was not a full package or product test.

## Disposition and next step

**ACCEPT for independent exact-pin review of these source bytes only. Candidate remains unselected.** This is not product acceptance: `accepted=false`, authority 0, completeness UNKNOWN. It establishes no binary identity, build or dependency closure, provider authentication, runtime qualification, inventory authority, production admission or issuance. No SELF, provider, CI, network, integration or push was used for this review.

Any later test-selector transition is a separate authorized change. Bind the exact final review-file hash, manifest hash, aggregate, count and byte total and run the focused selector checks at the applicable source. Preserve historical expectations and artifacts for replay at their historical source; do not rewrite them to pass against changed bytes. This review does not perform or approve that transition.
