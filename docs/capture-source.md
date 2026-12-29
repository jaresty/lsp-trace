# Experimental capture v2 and exact source ranges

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
The experimental provider/census schemas are v2. V1 is refused with an unsupported
version diagnostic; there is no migration or legacy source-object fallback.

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

The reader first revalidates all global capture/original references, then requires
clean recorded Git admission/postcheck. It freshly verifies the pinned commit type,
selected path-to-blob/mode, blob type, content digest and length. Only that selected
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

Repository owners control object retention and garbage collection. Keep the local
objects and locators available; captures do not guarantee their lifetime. Relocation
is not guessed. Self-contained export, multi-repository expansion, acquisition
restart and semantic consumers remain deferred. Local controlled tests are not live
provider, hosted-platform or production acceptance evidence.
