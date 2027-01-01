# Experimental capture v3 and exact source ranges

```sh
lsp-trace census capture /existing/repository-or-subdirectory /new/capture
lsp-trace census capture /existing/repository-or-subdirectory /new/capture --queries plan.json
lsp-trace census inspect /new/capture
lsp-trace census source /new/capture --path src/main.py --start 0:0 --end 2:0 --encoding utf-16
```

The normal user profile still chooses the provider and artifact store. Capture uses
one owned provider lifetime, with cleanup before final publication. Inspect and
source require only the existing artifact-store selector, not a provider profile.
`source` additionally requires the recorded local Git repository and Git executable.
The experimental provider/census capture schemas are v3. Older capture versions are
refused; there is no migration or legacy source-object fallback. Query plans retain
their existing v2 schema.

## Fresh successor and read-only recovery

```sh
lsp-trace census inspect PREVIOUS_DIRECTORY
lsp-trace census restart PREVIOUS_DIRECTORY NEW_DIRECTORY --request ID --previous SNAPSHOT_TOKEN --authorize-fresh
lsp-trace census restart PREVIOUS_DIRECTORY NEW_DIRECTORY --request ID --previous SNAPSHOT_TOKEN --authorize-fresh --fresh-scope SCOPE --queries PLAN
lsp-trace census restart PREVIOUS_DIRECTORY NEW_DIRECTORY --request ID --previous SNAPSHOT_TOKEN --authorize-fresh --fresh-scope SCOPE --symbols-only
lsp-trace census restart --recover NEW_DIRECTORY --request ID
```

Copy the exact `SnapshotToken` from predecessor inspection. It identifies manifest
bytes, not permission to acquire. `--authorize-fresh` explicitly starts a new
provider lifetime. Without `--fresh-scope`, the predecessor's selection and plan
are freshly prepared and must have identical Git/source pins. No observations or
old transport are reused. A new selection requires `--fresh-scope` and exactly one
of `--queries` or `--symbols-only`; depths and exploration remain in the query plan.
An acquiring predecessor has no usable invocation, so requires this explicit fresh
selection. Ordinary capture still creates a separate capture-v3 directory.

For a successor with a valid restart sidecar, `inspect` and `restart --recover`
read its recorded store without provider configuration, workspace or Git access.
Repeating execution with an existing request is refused, not redispatched. Recover
using the **same request ID and destination**; do not generate a new ID for each
retry. Deliberately starting another acquisition requires a new request, new
destination and fresh authorization.

Recovery returns a retained or reconstructed deterministic receipt without writing
one. Repeated recovery produces identical CLI receipt bytes while dependencies
validate. Stored receipt JSON has no trailing newline; CLI JSON adds one newline.
Failed and canceled outcomes remain failures and return nonzero. A valid incomplete
reservation with no capture reports `UNKNOWN` and possible prior consumption;
recovery returns nonzero, while inspection can return zero for that readable
unknown disposition. Absent capture inspection retains a zero-valued manifest,
no snapshot token, invocation, state or evidence, and the explicit qualifications
`SourceVerification=DEFERRED` and `ConsumerReadiness=NOT_EVALUATED / NOT_ADMITTED`.
`Successor.Status=UNKNOWN` is not a terminal acquisition claim. Corrupt or missing
required retained dependencies fail instead of becoming a successful unknown view.
Before the restart sidecar exists, recovery can be unavailable; absence alone does
not prove that an earlier provider consumed nothing.

Execution holds both the new destination writer guard and the store-wide request
guard. It never locks, takes over or removes the predecessor's guard. Recovery does
not remove stale guards or infer takeover permission from age or a PID. Cleanup
covers owned transport/readers, not arbitrary grandchildren. These are process-crash
recovery guarantees, not power-loss durability guarantees.

Recovery does not verify all old source bodies or make them available. Source
reading remains lazy and selected-only and still needs the recorded local Git
objects. All existing qualifications remain: `ANALYZED_VERSION_UNVERIFIED`,
`authority=0`, `accepted=false`, `completeness=UNKNOWN`, `absence=PROHIBITED`.
Acquisition recovery is separate from reading and inventory/refactoring continuation.

## Git admission and source custody

Capture observes the existing repository root, Git/common directories, object format,
workspace prefix and exact HEAD commit. Tracked staged/unstaged changes in that
repository (including staged gitlink entries and changed nested HEAD identities),
masking index flags, missing/unborn HEAD and unsupported repository layouts/configurations
are refused. All untracked and ignored files are allowed to exist. Nested worktree
contents are outside this repository's admission: pre/post status uses
`--ignore-submodules=dirty`, not `all`, to avoid scanning those contents or executing
their clean filters while still checking gitlink identities. Nothing checks
out, switches, stashes, cleans, refreshes the index, creates worktrees, pins objects
with refs, fetches, or performs automatic maintenance. Git invocation sanitizes
inherited Git routing variables case-insensitively and disables optional locks, replacements, lazy
fetching, hooks and network protocols. Acquisition-capable filters, partial/promisor
repositories and alternate object databases are refused rather than invoked.
These Git safety checks are not a language configuration or reproducibility subsystem.

An ordinary repository or an existing linked worktree may be used; the latter uses
its retained common object directory. Bare and separate-Git-directory layouts are
not supported. A workspace can be nested inside its repository. Selected cross-repo
paths and explicitly selected symlink/gitlink entries are refused; unsupported tree
modes never grant traversal. Existing root, pruning, include/exclude and language
selection rules apply to the pinned commit tree, not untracked workspace enumeration.

Each selected source records repository-relative path, regular-file mode, commit/blob
OID (SHA-1 or SHA-256 according to the repository), SHA-256 content digest and byte
length. Blobs are read transiently before initialization/DidOpen and positional query
validation; they are not copied into per-capture source storage. The existing object
store retains invocation/state and original protocol payloads. Returned endpoints
are never acquisition instructions or recursive work queues.

After cleanup, capture reobserves the same repository identity, HEAD and tracked
cleanliness. Failed or unavailable postchecks produce failed/canceled diagnostics,
not completed capture. Valid collected LSP evidence is retained when publication is
possible. The two checks do not prove continuous isolation or the version analyzed
by a provider, which may independently read files, caches or dependencies.

## Restartable selected reading (slice 03)

```sh
lsp-trace census reading /new/capture --source src/main.py --start 0:0 --end 2:0 --encoding utf-16
lsp-trace census reading /new/capture --evidence
lsp-trace census reading /new/capture --after "$TOKEN" --size 2
```

Use `reading`, not the unchanged legacy `census read`. Initial requests require
one complete source selection or `--evidence`. A continuation needs only directory
and token; optional explicit selectors must be complete and match exactly.
Unknown, duplicate, partial, conflicting, missing and empty options fail. Explicit
`--size` is positive (default one) and counts parts, not lines or work completed.

The JSON page contains `Selection`, `Capture`, `Presentation`, `Revision`,
`Position`, `Total`, `Replay`, optional `Next`, `End`, and `Parts`. Save `Replay`
even on the initial page to reopen that same position. `Next` advances; changing
size starts at the saved offset without gaps. `End` is navigation exhaustion, not
proof of reading or review completion. Reusing the same token and size reproduces
the same page while dependencies validate. The token is canonical JSON encoded as
unpadded URL-safe base64: retain it unchanged. Strict schema/version/shape checks
reject altered encodings, duplicate/unknown/missing fields and invalid offsets.
It is unsigned navigation data, not an authenticated capability.

Each part has a section name, exact `Text`, section-relative UTF-8 byte `Offset`,
and the complete section's `SHA256` (prefixed `sha256:`) and `ByteLength`. Fixed
16,384-byte/1,000-LF splitting preserves UTF-8 boundaries and exact concatenation;
no separators are inserted. Empty available source has one empty part. These are
part-content bounds, not a bound on JSON escaping, headers, or total runtime/memory.
Source path/range/encoding live in `Selection.Source`; `Source` supplies repository,
commit/blob/mode/content identity and range byte metadata without repeating the
whole unpaged text. Source mode uses the same authority as `census source` and
reports `VERIFIED_SELECTED_SOURCE_ONLY`; the inherited capture qualification still
describes inspect's deferred verification and unchanged consumer ceilings.

Evidence mode is a reversible readable projection of `CaptureInspection`, not
original wire bytes or semantic interpretation. It uses the existing
`readablejson.Build/Reading` pipeline and producer record spans. Intersecting
`Records` are presentation-local byte spans with schema indexes, not durable
citations. Read dictionary/schema context across the complete projection; an
oversized record can span parts and a fragment need not parse as JSON. This mode
needs no Git/provider/source access and retains `SourceVerification=DEFERRED`.
Unavailable retained evidence is an error, never fabricated as an empty section.

Every call freshly verifies global originals; source mode also resolves the
selected blob. The revision binds capture identity including digest and length,
full selection, ordered section content/metadata, source identity and presentation
versions. Page size and position are not revision inputs. Missing/corrupt originals
or selected source fail before a page is emitted; restoration permits retry.
Workspace edits/deletion do not substitute source, and unrelated blobs are not
reading dependencies. There is no mutable reader session, reading-state write,
provider launch, network acquisition, export store or automatic restart.

This is the reading foundation for later shared inventory/refactoring coordination,
not claims, submissions, reviews or read credit. Reading, work/review and acquisition
continuations remain distinct. `ANALYZED_VERSION_UNVERIFIED`, `authority=0`,
`accepted=false`, `completeness=UNKNOWN`, `absence=PROHIBITED` and consumer-readiness
ceilings remain unchanged. Existing inventory task/candidate fences are untouched.

## No added configuration handling

There is no `--analysis-input`, language configuration resolver, environment recorder,
extra configuration storage or adapter registry. Untracked `go.work`, `tsconfig.json`,
and arbitrary filenames are equally allowed and not interpreted or retained as
configuration evidence. A committed file selected as SOURCE follows ordinary source
policy regardless of its name. Existing initialization/provider evidence is preserved,
not expanded into an executable/environment snapshot. Analysis remains
`ANALYZED_VERSION_UNVERIFIED`; reproducibility and configuration completeness are not
promised.

## Reading one exact selected range

`--path`, `--start`, `--end` and `--encoding` are all mandatory. The directory comes
first; options may use `--key value` or `--key=value`. Duplicate/unknown options are
refused. The source path must be exactly a selected, canonical workspace-relative
path, with no absolute path or traversal. Start/end are unsigned zero-based
`line:character` coordinates, half-open. Encoding is explicitly `utf-8`, `utf-16` or
`utf-32`; there is no guessing, clipping, normalization or whole-file default.

The standalone reader first revalidates all global capture/original references,
then requires clean recorded Git admission/postcheck. Its unscoped Git resolution
freshly verifies the pinned commit type, selected path-to-blob/mode, blob type,
batch framing, content digest and length. Only that selected
path is resolved: unrelated tree/blob availability is not a dependency. Whole-body
UTF-8 must be valid even for an empty requested range. Coordinate conversion uses
`internal/sourceposition.Offsets`, including surrogate/code-unit boundaries, CRLF,
empty ranges, and out-of-document/inverted rejection.

Success returns JSON containing the exact text, requested range/encoding, start/end
byte offsets, returned byte length, full source identity, repository/commit locator,
capture status and existing qualification/readiness labels. The base capture label
still discloses deferred source-content verification by **inspect**; this separate
successful read verifies the named committed source only. It grants no semantic,
graph, grouping, inventory or refactoring readiness.

Provider/method/initialization failure alone does not prevent reading a valid selected
source if retained Git checks passed. Failed/unavailable Git checks do prevent it.
Later dirty, changed or deleted workspace source is not consulted. Missing local
repository/commit/tree/blob, corrupt identity, unavailable Git or cancellation fails
explicitly—there is no workspace, network, provider or recapture fallback.

### Operation-local historical commit type (2026-12-31)

An explicitly supplied internal `capturegit.ReadScope` has a narrower freshness
contract than standalone resolution. After a full fourteen-field repository/source
binding succeeds, passes checked accounting and cloning, and passes the final
cancellation check, it may retain the historical native commit-type observation
under the exact nine-field `Repository` key. A new binding under that same key may
omit only the repeated commit-type query: locator/linked-worktree routing, object
format, configuration, alternates, selected path/mode/blob mapping, actual blob
type/framing, digest and length checks still run freshly. An already successful
full binding returns cloned retained bytes for that operation's lifetime.

The fact is not current object immutability or a cached safety/authority verdict.
Unscoped `Resolve`, capture's `Entries` enumeration and independent operations
still establish commit type freshly. Failed/canceled attempts do not publish new
facts or byte entries; Close/origin cancellation dispose of retained state. No
persistent cache or fallback is introduced. See
[the inventory read-lifetime qualification](qualification/inventory-read-lifetime.md)
for ownership, exact accounting and bounded current test evidence; the original
qualification measurements there remain historical.

Repository owners control object retention and garbage collection. Keep the local
objects and locators available; captures do not guarantee their lifetime. Relocation
is not guessed. Self-contained export and multi-repository expansion remain
deferred; fresh acquisition does not restore missing old source objects. Local
controlled tests are not live-provider, hosted-platform or production acceptance
evidence.
