# Common source-start: bounded real-provider trial

## Question and result

Can the common source entry produce a completely readable description assignment
from a small source fixture without the legacy private-host orchestration?

Yes, for this single trial at commit
`63dda70efb66b0cfa6d155e50ebca5fdeac13a94`. An offline CLI build from an immutable
export was used, not the changing working checkout or the installed PATH binary.
The committed `qualification/representative-preflight/fixtures/go/calls.go` fixture
was copied into a separate temporary module. It contains four functions and no
imports. Module/workspace scaffolding was trial-specific.

## Execution and observed return

- Go: `go1.27.4 darwin/arm64`; gopls: `v0.23.0`.
- CLI SHA-256: `9bb1679a93a921b75b2652eb11c0fec1159948fa146148b99db8c71d8dc112ea`.
- Offline build: succeeded, reported elapsed 7.48 seconds.
- One `inventory source-start` attempt: exit 0, status ready, empty stderr,
  2403-byte response, reported elapsed 1.270 seconds.
- Scope: one selected file, DownDepth=0, UpDepth=0.
- Observed accounting: four provider-reported symbols, four evidence records,
  four pending description tasks.
- Explicit Index selection found the first describe task, authored revision 1,
  root body `leaf`; no ordering guarantee is inferred.
- Three Size-4 packet pages delivered 12 parts/sections and 7052 decoded bytes.
  Continuations and task bindings were stable; contiguous offsets, totals and
  section digests were verified. The worker read instructions, root, complete
  manifest, dependencies, and all four source-member bodies and metadata.
  Every member's gap was empty.
- Incoming/outgoing depth-zero FRONTIER dispositions were retained. They do not
  establish absence of calls.

The CLI exited normally and was reaped. The two-minute observation deadline did
not fire; caller cancellation and forced-stop behavior were not exercised.
Provider environment/cache directories were separated and ordinary Go network
resolution disabled. These controls were not an OS sandbox or proof that network
access was impossible.

## Exact incomplete step

After complete packet reading, an optional DuckDB projection of provider outcomes
failed with `Catalog Error: Cannot launch in-memory database in read-only mode!`.
No retry or workaround followed. Earlier Structure inspection showed recorded
methods with empty errors, but the optional projection was not completed. The
trial therefore establishes the first readable task boundary, not completion of
every planned diagnostic operation.

## Retirement relevance and limits

This supports the basic common source-start -> provider acquisition -> SourceBatch
-> describe task -> readable packet replacement seam. It does not establish
semantic correctness or acceptance, broader scope/scale performance, Linux/Windows
runtime behavior, cancellation, selective SOURCE member delivery, or equivalence
to legacy permits, handshakes, prepared-completion and recovery contracts.
No semantic answer, review or grouping was submitted; no acquisition retry occurred.
Legacy retirement decisions must distinguish replaced operations from intentionally
discontinued contracts rather than treating this trial as blanket removal proof.

## Provenance and artifact lifetime

Worker: `ffa78885-fcaf-434`; session:
`01a1070d-1392-7797-8214-2c7836f6d572`.
Parent inspected attributable packet-verification and stop-boundary transcript
results. Timings and environment identities above are bounded trial observations,
not benchmarks or independent whole-trace revalidation.

Trial-owned temporary root: `/private/tmp/lsp-source-probe-Ng4FCp6t`.
At handoff it accounted for 3639048 KiB, mostly exported source and build cache;
native evidence was 204 KiB, decoded display 60 KiB and snapshot 100 KiB.
These are disposable trial artifacts, not a permanent evidence-store dependency.
This note records the result without promising indefinite retention of those files.
No installed binary was replaced and the deleted historical evidence directory
was not recreated.
