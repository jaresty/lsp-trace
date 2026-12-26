# Contributing

## Platform independence is an architectural invariant

Every supported capability must have one shared implementation and one behavioral
contract across Linux, macOS, and Windows. Platform independence takes precedence
over historical implementation constraints: revise or retire guarantees that
require platform-specific repository code rather than preserve an exception.

Do not introduce OS/architecture branches, platform build tags or file variants,
native-only implementations, platform-specific test machinery, or indirect
platform dispatch through wrappers, environment probes, or scripts. No baseline,
allowlist, grandfather clause, or directory/test exemption is permitted. Standard
library portability abstractions, literal cross-platform fixtures, and CI runner
matrices are appropriate; hiding native dispatch in a new dependency is not.

An actual operation's result may establish capability availability. A platform
name may not select a different implementation. Unsupported operations must return
an explicit, tested outcome; they must not silently succeed or switch to a weaker
fallback. Making all useful behavior unavailable does not satisfy portability.

### Required design and review evidence

For each capability change, state:

1. The minimum useful behavior required on every supported platform.
2. The shared implementation and host-independent identity, encoding, ordering,
   and persisted-format rules.
3. The actual-operation failure outcomes, including unavailable capabilities.
4. Ownership, cleanup, cancellation boundaries, and partial-success behavior.
5. Any retired guarantee and compatibility implications. Never relabel a weaker
   guarantee as the former one; revise claims or versioned contracts as needed.
6. The same named behavioral tests to execute natively on each supported OS.

Preserve exact bytes/digests, scope and generation identity, honest errors, and
owned cleanup. Changes to those contracts require explicit design decisions, not
mechanical removal of platform guards. Hostile-filesystem, persistent inode,
sandbox, process-tree, and crash-durability guarantees are not automatically
requirements: retain only guarantees compatible with the accepted shared contract.

### Definition of done

- `go run ./scripts/platformguard .` passes over **all tracked Go source**, with
  neither findings nor operational errors. Use default discovery, not file lists.
- Review covers the guard's non-Go, dependency, native-call, and dynamic-dispatch
  blind spots; syntactic cleanliness is not behavioral proof.
- Shared contract tests pass natively on Linux, macOS, and Windows for the exact
  candidate revision. Record unavailable required behavior as a failure, not a
  skip. Expected failure of an optional capability proves only honest failure.
- Documentation and receipts describe only the guarantees actually supported.
- Required CI includes the full guard and native behavioral evidence. Never mask
  failures with allowed-failure settings, conditional bypasses, or shell fallbacks.

During the existing migration, bounded implementation units may be integrated
with explicit remaining debt and host-coverage limitations. That is progress,
not repository-wide portability acceptance. The guard should fail visibly until
cleanup is complete; its enforcement must not wait for a clean tree.

See [the enforcement contract](docs/platform-specific-guard.md) and
[the capability evidence matrix](docs/platform-independence.md).
