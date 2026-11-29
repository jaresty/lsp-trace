# ADR0011 synthetic source pin review — 40e0d37350a825f0

**Verdict: `REPIN_VERIFY_GO` for bounded selected-source BYTE identity only. Authority 0, accepted=false, policy UNQUALIFIED remain unchanged.**

## Coordinates and working-byte binding

- Actual base HEAD: `aef16bf067f7ea00b526a8193b3ad7179574ee9a`.
- Manifest: `adr0011-synthetic-source-pin.40e0d37350a825f0.manifest.json`.
- Manifest SHA-256: `40e0d37350a825f0521e820ffe58d8a003bfa588717df449e5631c43d3ce80a1`; 40,459 bytes.
- Aggregate: `sha256:8be7189c46833e408c9ed70b4d6ec2b9904f5714b519d7dea1c02d08de611e29`.
- Selected source: 253 paths; 2,412,166 bytes.
- Segments: 197 sorted direct-directory Go paths, 50 declaration-ordered explicit Go paths, then 6 declaration-ordered schemas; not globally sorted.
- Unchanged ceilings: 256 paths, 2 MiB/file, 16 MiB total.
- Prior `7db59176143a857b` manifest membership is identical: 250 entries byte-identical, three changed.

The three changed entries bind CURRENT UNCOMMITTED working bytes, not HEAD/index identity:

| Path | Current SHA-256 |
|---|---|
| `internal/managedprocess/process.go` | `11aa7988fdec4c3d1b2ef76f76cf6e5beeaa8088243fa4baf5cddec5248239cd` |
| `sessionruntime/private_discovery_window.go` | `d585a66eec1a658e1820edb4a7d636cf15d9cfe348a54eb62327f1d25bd0ac4d` |
| `sessionruntime/sessionruntime.go` | `624f06b0d7cb6e9ece706ddcbf503b8495e7e5f033de2e9c7312f3372e089db3` |

All selected paths have HEAD and stage-0 baselines; none is newly untracked. These three differ from both baselines. A future commit must be checked against actual selected bytes; this review does not assert present index identity.

## Independent verification

The reviewer inspected production `synthetic_source_pin.go`, both selector/test files, and the prior sibling review. A separately authored Python verifier derived membership from the collector declarations, independently cross-checked explicit test lists, and emitted all pathnames before source collection. Only twelve declared directories were enumerated nonrecursively. Known 40 excluded capsules remained unread/unhashed and were not content-enumerated; no all-tracked-file hash was taken.

Metadata-first checks enforced normalized confined paths, unique membership, no symlink ancestors/leaves, regular files and unchanged bounds. Two bounded no-follow collections checked descriptor identity and stable device/inode/mode/size/mtime/ctime. They independently reproduced each hash and framing: header `ADR0011_SYNTHETIC_SOURCE_SET_V1` plus NUL, then big-endian uint64 UTF-8 path length, path, big-endian uint64 source length, raw SHA-256. Compact recursively sorted-key JSON plus one LF reproduced the manifest exactly. Source membership and metadata were stable before/after; these observations are not a filesystem lock.

Producer `c4e53a70-72b8-4a2` operations were inspected under parent `01a1070d-1392-7797-8214-2c7836f6d572`, with producer-owned custody: names/generation calls, successful result, failed patch-domain assertion, and exact corrective edit. Evidence snapshots include `0cec813b09edead276ba5be78bbb70415c8a3fdf5d99bee1bd25cf0ab5d74884` and `1c0cc102c3c1fc9df0b6213236625c528b6fb0309a642d915a8d40d5da852ed4`. The producer generator was not executed by this reviewer.

The complete reviewed patch independently matched `6c82dcb256c9b0b47ba44af8b3487780e7fef681224669e30a5ee96e5160bcf9`, including seven new-file sections, and passed reverse-apply CHECK only. Ordinary tracked HEAD diff is separately `c62fc8d1fc6b44710f501c2271def3d2191f99e164b866f575d4d4b19dcd7f6c`. All 18 accepted named paths plus `owned_transport.go` matched the existing preservation manifest. Policy, selectors, candidate and prior artifacts remained unchanged. Index bytes were unchanged. Independent verifier and detailed evidence: `/tmp/adr0011-byte-review-gBby2YMG/` (0700).

## Coverage and admission limits

`internal/managedprocess/linux_export_reservation_v1.go` and `internal/managedprocess/private_provider_window.go` are OUTSIDE membership. Separately reviewed closed code is not thereby attested by this manifest. No dependency closure, complete Linux-source identity, semantic equivalence, build/binary, native/runtime, general Linux admission, release or production claim is made.

All historical reviews remain preserved; Linux `39c57a81` five-source evidence is UNRENEWED, not an ordinary-CI qualification claim. No selector, Go/test/native/CI execution, installation, source edit, staging, commit, push or notebook write was performed.

This additive review permits subsequent separately authorized test-owned selector advancement only for this byte scope. Package untracked-input restrictions may block qualification until an explicitly committed candidate is available; never weaken verifiers or silently stage. Pure tests require a separately authorized operator checkpoint or private verified reconstruction. The historical Linux runner additionally requires its old fixed base and source/module identities; tracking files alone cannot renew it. Recheck actual bytes after any selected-source change and at the eventual commit.
