# Shared ordinary immutable publication

This contract applies to `publication.Publisher`, its context-aware verified-generation operations, and explicit `Root.SyncDirectory` requests. It does not replace the private/native bound-file, CAS, lifecycle, or persistent Device/Inode contracts.

## Environment and guarantees

Use trusted local filesystems and cooperative writers. Existing path and metadata checks are rejection checks, not a promise against hostile same-user namespace changes, atomic no-follow traversal, FIFO substitution, sandbox escape, or universal ACL behavior. Neither successful publication nor a successful directory-sync syscall promises crash durability.

The ordinary publisher stages a unique sibling with `O_CREATE|O_EXCL`, writes and syncs its file, closes it, then installs with `os.Root.Link`. Link is the no-replace operation. An existing target is refused even if its bytes are equal; this differs deliberately from ObjectFile's exact-content idempotent behavior. Unsupported Link is an error: there is no rename, copy-to-final, truncation, or overwrite fallback. A process-local mutex is only local serialization, not a cross-process lock.

The installed file is reread with the original payload length plus one lookahead byte. Exact bytes must match before the digest/length receipt succeeds. Length representability checks and existing product limits are unchanged. Generation names remain derived from artifact bytes; all existing wire fields, receipt versions, digest scopes, and schema identifiers are unchanged.

## Ownership, errors, and cancellation

Each invocation owns its stage file/name, reread descriptor, and opened parent handles. All owned close/removal results are checked and joined. Cleanup continues after cancellation. Cleanup errors prevent a successful receipt; primary failure stage/code and error causes survive additional cleanup errors or cancellation. A failed cleanup attempt does not authorize repeated removal of a possibly reused name.

The root is borrowed during publication and is not closed by it. `Root.Close`, when called by the root's owner, attempts both owned handle closes, joins their failures, and releases its references. Root opening also retains cleanup failures if admission fails. Root lifetime must be synchronized by its caller; concurrent root closure is not an added supported operation.

Cancellation is checked before work, at publication boundaries, between bounded IO chunks, during readback/reuse, and after owned cleanup. Nil contexts are refused. Cancellation does not interrupt blocked OS calls or the existing local mutex wait. Verification reuses the caller's context for all three generation-file publications.

After Link succeeds, late IO, cleanup, or cancellation errors leave the final entry installed. No rollback is attempted. The legacy JSON field `atomic_rename` reports known final installation in this path; it does **not** claim that Rename was used or establish durability. Verified-generation partial flags retain known per-file installation even when a publication subsequently fails. Ordinary failures retain their primary stage/code instead of being replaced by a generic cancellation result.

## Directory sync and generations

`Root.SyncDirectory` validates the held directory and actually calls `Sync` on every platform. It returns `true,nil` only on successful completion and `false,error` for closed/non-directory handles, unsupported operations, or other IO failures. It never reopens the root pathname or silently skips the operation based on an OS name.

Verified-generation publication still orders artifact, required syncs, receipt, required sync, selector, and final root sync. Unsupported required sync therefore makes the operation unavailable and returns truthful partial state; ordinary standalone file publication has no directory-sync requirement. A successful generation emits `CHECKED`, which records completed sync operations, not a crash guarantee. Existing `UNAVAILABLE_ON_PLATFORM` receipts remain readable under the existing verifier; they are neither rewritten nor upgraded.

Only an exact complete existing generation can be reused. Checked read/close errors, cancellation, corruption, and incomplete generations refuse reuse. Reuse does not retry or manufacture missing generation members and does not turn a failed cleanup of the current invocation into success.

## Crash residue and recovery

A crash before Link can leave a staging name. A crash after Link can leave both complete final bytes and a staging hard link. Reported cleanup failure can also leave residue. Never delete the installed final merely because the operation returned an error. There is no automatic age/PID cleanup, recursive generation sweep, stale-lock stealing, or opportunistic recovery. Manual residue removal requires stopped writers and confirmation of the selected directory and owned residue. Incomplete generations remain incomplete until a separately authorized recovery procedure handles them.

Native exact-FD publication receipts, private single-link ownership, persistent directory identity, kernel-lock crash release, and directory no-replace installation are not supplied by this ordinary API. Do not relabel an ordinary receipt as a stronger one. Directory Rename is not an alternative no-replace primitive.

## Focused verification

`shared_immutable_publication_test.go` covers injected owned close/remove errors, unsupported Link, primary-error retention with cancellation, bounded read cancellation, every generation publication boundary, post-install partial flags, failed required sync, reuse refusal, concurrent fault isolation, and separate-process same/different-content collisions. Fault injection is private and invocation-local. Existing bounded-reader, exact receipt, collision, ordinary ObjectFile, and terminal-operation tests remain regression guards. Target-host filesystem support still requires target-host testing; compilation or one host's results do not prove support everywhere.
