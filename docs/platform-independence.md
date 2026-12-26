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

## Shared source-reader native evidence procedure

The `shared-contracts` CI job qualifies a **bounded source-reader and URI
capability**, not whole-repository portability. Its independent matrix runs on
`ubuntu-latest`, `macos-latest`, and `windows-latest` with `fail-fast: false`.
All three use checkout v4, setup-go v5 with `go-version-file: go.mod`, and exactly:

```sh
go test -json -count=1 ./internal/graphprovenance -run '^Test(SourceReaderPrivateV1|V2WorkspacePortableValidation|V2WorkspaceNativeCapture|SourceWithholdingPrivate|PrivateSourceCodec)'
```

The reviewed selection contains 35 top-level roots, listed in
`scripts/check-shared-contracts.py`. It covers ordinary bounded reads, contained
and escaping symlinks, opened-file identity, cancellation and cleanup faults,
lexical workspace URI validation, native temporary-workspace capture, private
V1/V2 source withholding, and codec/metadata bounds. Helpers use temporary local
files and synthetic in-process acquisition clients; they do not launch live
providers or download test fixtures. Ordinary hosted Go toolchain/module
resolution remains permitted. No OS-specific selector or enabling script is
used. Symlink creation must actually succeed: unavailable privilege or capability
is a test failure, not a skip or a qualified unavailable result.

Each matrix leg performs the following procedure:

1. `check-shared-contracts.py prepare` creates a fresh
   `$RUNNER_TEMP/shared-contracts` directory. Its `context.json` records the
   checked-out revision (required to equal `GITHUB_SHA`), matrix runner label,
   actual system/machine, runner/image/run identity, Go version, command, and
   reviewed expected roots. It refuses an existing evidence directory.
2. The exact command above writes raw stdout to `go-test.jsonl` through `tee`
   under Bash `pipefail`, and retains stderr as `go-test.stderr`. A test or output
   pipeline failure remains a failed step.
3. An `always()` step runs `check-shared-contracts.py validate` with the expected
   revision and runner. It requires matching context, raw JSON and stderr,
   one successful package termination, and one run/pass for every expected root.
   Any missing/extra root, fail, skip (including a subtest), malformed stream,
   duplicate lifecycle, or unfinished test fails validation. `summary.json`
   records success/failure and the validated root set; it never overrides a
   failed test-command step. The Python tests also compare the pinned root set
   with the current source declarations selected by the exact regular expression.
4. `actions/upload-artifact@v4` runs with `always()` and
   `if-no-files-found: error`, retaining the entire evidence directory as
   `shared-contracts-<matrix.os>-<github.sha>-<github.run_attempt>`. The validator
   separately rejects an artifact directory that lacks either raw output file.

For a downloaded artifact, use the checker from the recorded revision and run:

```sh
python3 scripts/check-shared-contracts.py validate /path/to/evidence \
  --revision <40-character-revision> --runner <matrix-runner-label>
```

A retained JSON summary alone is not sufficient: require successful test and
validation steps, successful artifact upload, and all three matrix legs for the
same workflow run/revision. `repository-qualified` requires `shared-contracts`
as well as the separate `platform-independence` guard and all existing jobs.
The native matrix does not wait for static debt cleanup or unrelated quality
jobs, and its success cannot excuse a failing guard.

This wiring supplies an evidence procedure, **not an observed hosted pass**.
Until a real run is reviewed, Linux/macOS/Windows hosted results remain
unverified. One local host's pass does not fill the other native evidence cells.
The historical capability matrix above remains tied to its stated checkpoint.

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
