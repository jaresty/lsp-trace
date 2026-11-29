# ADR0011 synthetic source pin candidate review — d44c707ec3d8c3c5

**CANDIDATE — independent byte-pin review pending; neither selector advanced.**
Authority 0, accepted=false and policy UNQUALIFIED remain unchanged. The previous
review's REPIN_VERIFY_GO concerned its historical byte scope; this candidate does
not confer that verdict on itself or raise platform/runtime authority.

## Working-byte identity

- Base HEAD: `122d0324def5648e8e0c5c3153ddfabb299aa109`; branch `wip/lsp-trace-variable-v2-TSZxdY`; index empty before/after.
- Manifest: `adr0011-synthetic-source-pin.d44c707ec3d8c3c5.manifest.json`.
- Manifest SHA-256: `d44c707ec3d8c3c5cac50ebe8c8c9e5753a1e81e0d6a1fc7c2740ef5b6bef290`; 40,459 bytes.
- Aggregate: `sha256:d05fb467c042ef670bf51c431ce68da182ff71fe17b1039f7a4483740a06f241`.
- Selected source: **253 entries; 2,417,460 bytes**.
- Order unchanged: **197 sorted direct-directory Go, 50 declaration-order Go,
  6 declaration-order schemas**; not globally sorted.
- Bounds unchanged: **256 entries, 2 MiB/file, 16 MiB aggregate**.
- Prior manifest `40e0d37350a825f0`: 253 entries, 2,412,166 bytes,
  aggregate `sha256:8be7189c46833e408c9ed70b4d6ec2b9904f5714b519d7dea1c02d08de611e29`; preserved, not renewed.
- **2 changed selected entries, 251 identical entries**.

These are current working bytes in the uncommitted accepted V5 worktree, not an
assertion that HEAD/index contains those bytes. V5 acceptance permits this next
checkpoint, not production activation. Review: `/tmp/lsp-accounting-v5.i4eqJb/REVIEW.md`,
SHA-256 `53eaedb7c4a92142f2b909769bd78b68b1fd56ef495605ebf0ebed3dbd0de44a`.

| Changed selected path | Historical bytes | Current bytes | Current SHA-256 |
|---|---:|---:|---|
| `sessionruntime/private_discovery_window.go` | 28803 | 33496 | `sha256:eee19bad226cd8eeccaa5e750f24c8a4525251226bcf200febd7b3f49fe80e77` |
| `internal/managedprocess/process.go` | 18986 | 19587 | `sha256:319c705e676f08488d6d1a202d9353f464c059c8fb0ab9a1436aad6fae81eea2` |

## Producer verification and custody

An independent Python translation derives membership from the collector's twelve
direct-directory declarations and explicit lists, cross-checks the independently
declared test lists, and requires exact ordered equality with all 253 historical
members before collection. It does not run Go or execute a prior generator.
Only the twelve declared directories are enumerated, nonrecursively. The known
40 excluded capsules remain unread/unhashed; no all-tracked/root scan occurs.

Reads enforce normalized confined paths, no-follow directory/leaf traversal,
regular-file and byte ceilings, descriptor/path identity and stable
inode/device/mode/size/mtime/ctime. Two collections bracket candidate creation.
The aggregate frames the NUL-terminated ADR0011_SYNTHETIC_SOURCE_SET_V1 header,
big-endian uint64 UTF-8 path length, path, uint64 byte length and raw SHA-256.
Publication uses compact recursively sorted-key JSON and one LF, matching the
existing format. These are observations, not a filesystem lock.

The independent accepted 54-file manifest is checked for exact bytes, filesystem
modes and Git executable modes before and after. Both selectors and the old
manifest/review remain byte-identical. Repository ownership here is exactly the
two new candidate artifacts, with absence baselines. No production source edit,
staging, commit, push, CI, installation, Go/native execution, LSP, agent or notebook
operation occurs. Actual artifact modes and all receipts are retained externally
in `/tmp/lsp-ordinary-linux-solewriter/v6-pinpacket` (0700).

## Explicit exclusions and pending checkpoint

The unchanged membership is NOT the accepted V5 dependency closure. 52 of
its 54 accepted named files are outside membership, including all 19 HEAD-absent
V5-owned source files. In particular, new ordinary Linux implementation/profile
files are not silently included. `internal/managedprocess/linux_export_reservation_v1.go`
and `internal/managedprocess/private_provider_window.go` remain outside membership.
See the packet's `ACCEPTED-OUTSIDE-MEMBERSHIP.json` for the exact names.

No dependency-closure, semantic, build/binary, native/runtime, ordinary Linux
qualification, release or production proof follows. Historical Linux `39c57a81`
evidence remains inactive/unrenewed and untouched. Independent candidate byte-pin
review comes next; only later explicit authorization may advance the two literal
selectors and run the focused checkpoint. No selector is advanced by this file.
