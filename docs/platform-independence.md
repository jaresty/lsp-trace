# Platform independence: acceptance and evidence

The governing requirements are in [CONTRIBUTING.md](../CONTRIBUTING.md).
Platform independence is a primary architectural requirement, not a preference
that historical native implementations may override.

## Evidence has distinct strengths

- **Lexical portability:** fixtures exercise path spelling, URI encoding, case,
  and ordering. This does not establish filesystem behavior.
- **Build portability:** a target compiles. This does not establish execution.
- **Behavioral portability:** the same contract tests pass on native supported
  runners for the exact revision under review.
- **Static enforcement:** the full tracked-source guard is clean. This prevents
  defined mechanisms; it cannot prove the preceding behavioral claim.

Neither one host's success nor a clean guard substitutes for native execution.
Third-party or standard-library internals are not repository implementations to
rewrite, but dependencies must still support the shared capability contract.

## Capability acceptance matrix

This initial matrix records the evidence available at the publication checkpoint
`b49bb95740f0aa8f371d206e1413949cc01dab04`. It is not an automatically updated
current-checkout certification. Native results for subsequent revisions must be
linked to their own CI run, revision, test selection, and terminal results.

| Capability | Shared implementation disposition | Linux native evidence | macOS native evidence | Windows native evidence | Guarantee boundary |
| --- | --- | --- | --- | --- | --- |
| Source URI and planning identity | Shared encoding and exact-case identity shipped | Not established here | Focused local checks at path-identity checkpoint | Not established here | No OS-selected case folding |
| Immutable publication | Shared Link no-replace and actual directory sync shipped | Not established here | Named local normal/race checks; parent integration checks | Not established here | Trusted cooperative filesystem; no universal crash durability |
| Provenance source reader | Migration in progress, not accepted | Not established here | Not established here | Not established here | Proposed shared ordinary-file access; no hostile replacement guarantee |
| Mutable locking and publication | Migration not accepted | Not established here | Not established here | Not established here | Recovery and persisted-identity semantics require explicit migration |
| Provider lifecycle | Shared contract migration incomplete | Earlier bounded lifecycle witnesses, not this revision's qualification | No complete current-revision qualification | Not established here | Process-tree and sandbox guarantees must not be assumed |
| Retained offline replay | Shared lexical replay shipped | No current-revision qualification here | Focused earlier CLI/reader checks | Not established here | Data-only replay; never provider launch or live filesystem authority |

The shipped static inventory at this checkpoint contains **425 findings**:
123 mechanically classified production and 302 test-review. These are mechanism
records, not independent defects or a percentage-complete metric. The behavioral
matrix—not just the declining count—determines acceptance.

## Minimum useful behavior

Each subsystem must define and test useful behavior on every supported platform:

- Source reading: ordinary regular files in a trusted workspace, exact bytes,
  scope containment, cancellation at supported boundaries, and checked cleanup.
- Immutable publication: exact final bytes, no replacement of existing targets,
  honest installed/partial state, and explicit failure of unavailable operations.
- Mutable operations: cooperative cross-process exclusion, coherent publication
  and recovery rules, no silent lock-protocol mixing or fabricated inode identity.
- Provider lifecycle: start, request, caller cancellation, owned direct-child
  cleanup, and explicit limits on descendants or sandboxing.
- Offline replay: read retained evidence without providers, downloads, body
  hydration, or treating recorded paths as live authority.

If a platform cannot provide required minimum behavior through the shared
implementation, that capability is **not qualified**. Correctly returning
unavailable is safer than lying, but is not a substitute for delivering it.

## Enforcement and release records

The full guard belongs in an unconditional standalone CI job and in local CI
checks, with its success required by the aggregate qualification job. Native OS
runners remain necessary and must converge on the same behavioral selections.
Existing historical runner differences are migration debt, not exemptions.

Record each capability's exact revision, shared contract/test names, native run
links and terminal outcomes, retired guarantees, and remaining limitations.
Never overwrite missing evidence with inferred success. Repository workflow
wiring and server-side branch-protection requirements are separate: changes to
one do not prove that the other is configured.
