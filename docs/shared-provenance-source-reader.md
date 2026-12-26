# Shared private graph-provenance source reader

## Contract and scope

`internal/graphprovenance/source_reader_private.go` replaces the former Unix
reader and unsupported-platform stub with one standard-library `os.Root` reader.
It assumes a **trusted local workspace of ordinary files**. No host-OS branch,
native helper, or fallback implementation is supplied. Consumer signatures remain
unchanged. Private per-instance hooks are fault-test instrumentation, not public
read authority. The owner serializes reads, hook changes, and close operations.

The workspace is a native, lexically canonical absolute `filepath` path, bounded
to 8192 bytes and the existing depth limit. Native volume syntax is accepted by
`filepath`, rather than rejecting drive separators. Member names remain canonical
slash-relative paths: empty, dot, parent escape, absolute, noncanonical, backslash,
colon, NUL, overlength, and overdepth names are refused. Existing positive read
limits up to `MaxFileBytes` remain required.

The root owns one `os.Root`. For each admitted member the reader performs:

1. Context check and root-relative `Stat`; require a regular file within the limit.
2. `Root.Open`, handle `Stat`, regular-file and `os.SameFile` checks against the
   pre-open observation, plus a second size-bound check.
3. Context-aware reading from that handle only, through a `limit+1` byte bound.
   An over-limit result is refused; otherwise the exact observed bytes are returned.
4. Owned file close before returning bytes, joining close, read, and cancellation
   errors. Any error withholds all bytes. Root-opening failure closes any acquired
   root. Root close is idempotent and its errors propagate to the existing capture
   cleanup, which withholds encoded output.

Context is checked before, between, and after reads, including after file close.
Simultaneous I/O and cancellation errors are preserved. Cancellation does not
interrupt a blocked operating-system call; this is not an atomic cancellation
promise. Plain EOF ends a successful read; an error joined with EOF remains an
error, not successful termination.

Relative symlinks contained within the root are allowed; escaping and absolute
symlink targets are refused under `os.Root`'s contract. Standard-library platform
limitations still apply (notably documented JS containment limitations); this is
not an additional hostile-filesystem guarantee or qualification of every Go target.

## Explicitly retired guarantees

This migration intentionally removes hostile replacement resistance, FIFO/device
nonblocking opens, atomic no-follow traversal, descriptor chains with repeated
ancestor-name revalidation, and ctime/link-count/owner/group metadata stability
checks. Pre-open regularity and opened-handle identity checks do **not** reinstate
those guarantees: replacement by a special file can block during open, and an
in-place concurrent write is not an atomic snapshot. `os.Root` does not prohibit
mount crossings, hard links, or all special filesystem behavior. No claim is made
about metadata stability during reading. Workspace-root symlinks are not rejected.

The original reader statement in
`internal/graphprovenance/source_withholding_private_v2.md` is corrected in place;
no active no-follow claim is retained there.

## URI identity and native capture admission

Private V1/V2 binding encodes workspaces with `fileuri.FromPath`; policy validation
uses `fileuri.RetainedURIPath` for host-independent, strict canonical local URI
admission. Authority/UNC, query, fragment, relative, and noncanonical forms are
rejected. Validation does not rewrite policy bytes or confer live authority.

Before capture opens a root, `sourceWorkspacePathPrivateV1` derives a native path
using `filepath`. A retained drive URI's extra leading slash is removed only when
its remainder has a native volume. The path must be natively absolute, exactly
clean, and reproduce the admitted URI exactly through `fileuri.FromPath`.
A foreign drive spelling cannot silently become a POSIX `/C:/...` path, and a
POSIX retained path cannot become a current-drive Windows path. Fixed POSIX/drive
lexical controls and native roundtrip/read tests distinguish these two admissions.

Ordinary `CaptureV2` also uses `fileuri.FromPath`, after its unchanged context and
native absolute/canonical path gate. Its shared ordinary/private offline validator
uses `RetainedURIPath`, not host-native filepath rules. The later graph digest,
acquisition, supply, capture, census, and binding checks remain unchanged. This URI
alignment does not replace ordinary V2's reader or grant private source authority.

## Preserved semantic boundary

Source policy membership is checked on the requested URI before this reader runs.
Contained aliases may resolve to another in-root path; this intentionally does not
mean the target pathname has independently been nominated. The bytes must still
match the requested member's bound expectations and policy hash. Directly requested
nonmembers remain metadata-only withheld receipts with no source reads. A readable
source is an observation, not proof of the language server's analyzed bytes.

No production source quota, schema, version, digest namespace, generation,
authority, or withholding policy is changed. V1 cancellation-gap behavior and V2
entry/late-cancellation withholding remain caller responsibilities.

## Test dispositions and qualification

- The Unix-only reader tests and unsupported-platform test are replaced by shared
  `source_reader_private_test.go`: native roots, canonical paths, bounds, exact
  bytes, contained/escaping file and directory links, opened identity mismatch,
  read faults, EOF-joined faults, cancellation, file/root close faults and cleanup.
- Alias-denial tests become contained-link acceptance and escape refusal. Hostile
  ancestor replacement and metadata-stability tests are retired, not renamed as
  equivalent protection.
- V1 capture tests cover contained equal bytes, contained drift rejection, escaping
  equal bytes, requested membership, and unchanged historical V2 alias behavior.
- V2 fault tests use a root-specific close hook and escaping links; excluded-source
  spies compare actual file identity rather than unreliable `File.Name` basenames.
- The V2 synthetic fixture explicitly selects `CensusFrontiersV1` and
  `CensusEvidenceV1`, matching its retained evidence model. At the assigned base,
  missing policies caused `unsupported completion policy` before reader assertions.
- Existing preallocation tests are already untagged and remain unchanged.

All five capture/codec test constraints are removed. Shared fixtures retain native
paths separately, encode source identities with `fileuri.FromPath`, and no longer
change `TMPDIR` or recover paths from URL fields. No new skips or platform branches
are introduced. Private callers, ordinary `CaptureV2` encoding, and shared offline
V2 validation now use the same URI identity boundary.

`v2_workspace_portability_test.go` builds independently validated synthetic
acquisition results for fixed POSIX and drive URI forms. Complete public/private
wire validators admit the resulting evidence; malformed URI and graph/supply/
census/binding/accounting controls are rejected without bypassing the underlying
checks. Native capture tests verify exact encoding, actual readable bytes, and the
unchanged live gate. A passing Darwin run or cross-compilation is not Windows
runtime qualification.

Focused normal/race commands use the user's offline environment and select
`^(TestSourceReaderPrivateV1|TestSourceWithholdingPrivate|TestPrivateSourceCodec|TestV2Workspace|TestV2CaptureVertical$)`
in `./internal/graphprovenance`; no repository-wide suite or live providers are
required for this bounded reader qualification.
