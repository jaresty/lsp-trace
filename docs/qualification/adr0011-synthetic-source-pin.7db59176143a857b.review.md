# ADR0011 synthetic source pin review — 7db59176143a857b

**Verdict: `REPIN_VERIFY_GO` — independently reproduced within the bounded current selected-source-byte boundary; authority 0.**

- Source baseline commit: `1d17b06542d245acb805b15171debb256ff5c062`
- Source baseline tree: `f606d294a9104db531c562b0d80d8e26f561c4e2`
- Candidate manifest: `adr0011-synthetic-source-pin.7db59176143a857b.manifest.json`
- Manifest SHA-256: `7db59176143a857ba6c0604832bb8d80babedbd34320ef93579929a9fbaf53f7`
- Manifest size: 40,459 bytes
- Aggregate: `sha256:c9cc6835273b8d3e312b488d131089904d47df6ee22a6d0290d5a7f45be8260f`
- Selected source: 253 unique paths, 2,403,516 bytes
- Canonical segments: 197 sorted direct-directory Go paths + 50 declaration-ordered explicit Go paths + 6 declaration-ordered schemas. The complete manifest is not globally path-sorted.
- Unchanged ceilings: 256 entries, 2 MiB per file, 16 MiB aggregate.
- Predecessor: `adr0011-synthetic-source-pin.4aab4bb0c7b362c7.manifest.json`, unchanged at SHA-256 `4aab4bb0c7b362c779098f395be86d1027a36d74cfbc0cf52c4a0abc488d6a89`.
- Predecessor review remains SHA-256 `3432a269dc656860717cb74055967780d38b6735bca8f253d55b502471156019`.
- Byte-level delta: 31 changed, 70 added, 1 removed, 152 unchanged. These counts establish no semantic equivalence.

## Independent evidence and method

The reviewer read the production collector and policy in `internal/adr0011acquisition/synthetic_source_pin.go`, the explicit expected lists and candidate selector in `synthetic_source_pin_test.go`, and the exact manifest/review hash checks in `synthetic_source_pin_review_test.go`. This artifact follows the bounded verdict/coordinates/method/limitations format of the predecessor review, without inheriting its test results or semantic descriptions.

Attributable producer operations were inspected through parent session `01a1070d-1392-7797-8214-2c7836f6d572`, producer `99d42103-5220-44f`, with producer-owned custody. Retained events show policy reads, membership enumeration, candidate generation and verification commands, and their generation/replay results. Relevant snapshots: `dad5167aa3d621b966f73ec64dfe280fb7644a333e1045a4e37fb2da7f054c48` and `ce8e63f0e8770bad3a6e7fa1013d51a4d8e9aa27c63ff5f11b901b8f7d38a9b7`. Producer reports were not treated as independent verification; the producer script was not executed by this reviewer.

A separately authored Python verifier reconstructed membership from the existing twelve direct-directory declarations and the two named explicit lists. It independently compared the explicit lists with the test declarations. All 253 emitted pathnames were reviewed before selected-source body collection. Only the twelve declared directories were enumerated, nonrecursively; the 40 excluded capsules were not enumerated, opened, or hashed. Implementation filenames containing `private`, controlled fixtures, and `method_candidate_testhook.go` remain selected under the existing non-`_test.go` policy. This is not a dependency-closure determination.

Before collection, the verifier checked unique membership, confined normalized relative path components, no symlink ancestors or leaves, regular files, and per-file/aggregate metadata bounds. Bounded no-follow reads checked descriptor identity, exact lengths, and stable device/inode/mode/size/mtime/ctime. Two independent current-byte collection passes reproduced each SHA-256 and the aggregate framing: `ADR0011_SYNTHETIC_SOURCE_SET_V1` plus NUL, then each UTF-8 path's big-endian uint64 byte length, path bytes, big-endian uint64 source length, and raw 32-byte SHA-256. Compact recursively sorted-key JSON with one trailing LF reproduced the candidate byte-for-byte, including full digest and filename prefix.

All selected bytes matched their stage-0 Git blob identities and mode 100644. Selected paths had no staged differences from HEAD. Membership, source metadata, index identities, and HEAD were checked before/after collection. The accepted guard pair is outside membership; both supplied guard hashes and patch SHA-256 `0e35896d3583840a6ed433a736e006be292311b56bcb851fbba92e4a5201e3fe` matched. Candidate, predecessor artifacts, and selector files were unchanged during verification. External reviewer evidence is retained in `/tmp/adr0011-independent-6rMYPqiv/` (directory mode 0700), including the independent verifier, initial metadata, and verified per-path identities and delta lists. An initial external parser defect handling Go `:=` declarations was corrected before successful collection; no candidate mismatch was bypassed.

## Disposition and limits

This review accepts the manifest artifact only as a reproducible bounded current selected-source-byte expectation on the stated HEAD. It authorizes subsequent test-owned selector advancement for synthetic byte-identity qualification only. It does not mark the application accepted: **authority 0, accepted=false, policy UNQUALIFIED remain unchanged**.

No Go command, test, native provider, installation, or CI run was performed for this review. The 16 dependent tests are not passed by this artifact and remain unverified until actually run. Existing negative tests and production policy were not changed. This review is additive; historical manifests/reviews, guards, selectors, and the candidate manifest were not edited.

The observations are a checked source snapshot, not filesystem locks or a guarantee against subsequent mutation. Reproduce the pin after any selected-source change. This review establishes neither semantic correctness nor semantic equivalence, build/binary identity, runtime qualification, transitive dependency closure, source-graph completeness, producer authentication, feature identity, ownership, permission, production qualification, deployment suitability, publication, release acceptance, or release authority. No native-owner recovery conclusion is made.
