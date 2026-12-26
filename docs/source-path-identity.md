# Shared source path identity

`source.FileURI` still applies native `filepath.Abs`, propagates its error, and
applies `filepath.Clean`. Encoding then belongs to `fileuri.FromPath`, including
URL escaping and native local-drive URI spelling. Encoding is not admission:
it does not establish existence, containment, or permission to read a path.

`censussourceplan.Build` and `OrderedIdentity` require the same nonempty, native
absolute, already-clean workspace as before. They then use
`fileuri.RetainedRelative` for lexical, strict local-file URI admission and
relative identity. A retained foreign root does not bypass the native workspace
gate. URI paths are not converted back to host paths and no filesystem lookup,
symlink resolution, or case-alias inference is performed.

## Explicit compatibility retirement

Windows case-folding semantics are retired. Path keys, path/URI agreement,
duplicate detection, sorting, and ordered-builder identity preserve exact case
on every host. `A.go` and `a.go` are distinct identities, regardless of whether
the underlying filesystem could store both. A URI naming `A.go` cannot bind a
source path naming `a.go`; mismatched workspace or drive-letter case is likewise
not repaired. Exact duplicates still fail. Ordered input must use the same
bytewise path order as `Build`.

Canonical escaping, containment boundaries, no authorities/UNC, and nonempty
slash-relative paths remain required. The shared retained validator intentionally
rejects invalid UTF-8, NUL, and backslashes in POSIX retained roots that native
`filepath.Clean` alone could accept. Drive roots must use canonical native
backslashes at this retained boundary, not mixed or forward-slash aliases.
URI aliases such as escaped ordinary letters, escaped separators, queries,
fragments, redundant separators, dot components, or namespace escapes are not
normalized into valid identities.

Qualified preparation keeps its existing independent lexical root admission,
including its existing consistent forward-slash drive spelling, exact case,
original ordinals, and qualified digest. The shared `canonicalFileURIPath`
helper used by qualified preparation was not strengthened or replaced. The
historical platform-policy warning in qualified preparation remains a separation
warning, not a promise that `Build` still folds case. No schema, policy version,
partition quota, envelope, or hashing format is changed. Input and output slice
independence remains required.

## Verification boundary

Named offline tests cover native temporary roots versus retained POSIX/drive
roots, special-character encoding, strict namespaces, exact and case-distinct
paths, URI case mismatch, sorting, ordered identity, independent output copies,
and qualified identity/ordinal preservation. Foreign drive cases are lexical
fixtures, not Windows runtime verification. Actual execution platform and exact
commands are recorded in the accompanying task report; no cross-host runtime
claim or exhaustive suite/mutation claim follows from these tests.
