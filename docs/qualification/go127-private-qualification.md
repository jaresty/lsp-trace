# Go1.27.4 private-path qualification candidate

Status: local source/shape and pure-control qualification candidate; independent
review and hosted qualification remain required. This is not a native-lifecycle
or whole-suite acceptance. Evidence packet: `/tmp/lsp-go127-qualification-04`.
The earlier JSONv2 checkpoint is unchanged (52 rows, 51 distinct paths, one
identical duplicate, seven changed paths).

## CI checkpoint 31df5b49: narrow repair, qualification still open

Run `51235683960` at `31df5b49cff8338c6df96c4f1925d34c47b71aae` failed Linux/quality before shard execution because the canonical manifest omitted `internal/phasereviewtest`. The manifest has now been regenerated with the existing `python3 scripts/generate-ci-shards.py` command and unchanged policy. The package has weight 100, on linux-1 and darwin-2; deterministic LPT also redistributes later equal-weight packages. Two generations are byte-identical, and local `scripts/check-ci.sh` passes. Exclusive/heavy/gopls rules, root batching, limits, and exhaustive accounting are unchanged. This is not a hosted shard/root execution receipt.

Both native fixture URI expressions now use `internal/fileuri.FromPath`; canonical admission remains unchanged. Host URI/retained/inventory tests and focused reference CLI tests pass. The cancellation harness preserves terminal code/stdout/stderr and reports early command exit instead of waiting for a peer marker; real cancellation/storage assertions and five-second limits remain intact.

Windows fileuri/inventory/CLI test binaries and the retained fixture package compile, but were **not executed**. The eleven predecessor-matching CLI `POLICY` failures are not repaired by these changes. The cancellation test's old marker timeout may now expose its actual early diagnostic; no Windows rerun has established that diagnostic here. The fixture URI correction may expose the later storage boundary. Windows private-root/source-object publication remains unsupported and requires a separately approved native implementation and qualification; no ACL, metadata, or publication fallback was added. Windows and overall hosted CI remain unqualified.

Local repair evidence and exact limits: `/tmp/lsp-ci-checkpoint-repair.md`. The source/shape qualification below describes its earlier bounded phase and is not renewed by this CI repair.

## Encoder contract

The historical Go1.26.5 qualification constant and stream-source hash remain.
The new, separate encoder predicate admits exactly `go1.27.4`. For the official,
default Go1.27.4 implementation, `encoding/json/v2_stream.go` buffers through
JSON v2 using legacy `DefaultOptionsV1`, appends one newline and calls the sink
once. Nine exact source hashes cover that path and its options, marshaler and
buffer machinery. Seventeen explicitly named installed sources/tools were also
compared byte-for-byte with the already verified official archive; there was no
new download or installation.

The existing sink still checks one Write, the newline and body limit before any
reservation/copy; reserves the canonical transport charge before owning body
bytes; and releases on error. Pure probes cover raw spelling/escaping, empty and
null values, malformed input before Write, the 16 MiB default boundary and
plus-one refusal before reserve/copy, invalid/second Write rejection, charge and
idempotent release. Existing exact-capacity and plus-one tests also pass.
Library buffering occurs before the owned-body copy: these are logical ownership
and accounting guarantees, **not** a bound on all standard-library temporary
allocation, RSS or native transport/process behavior. No reservation, copy site,
body limit, accounting profile or schema changed.

## Independent diagnostic contract

`manageddiagnostic` admits the reviewed representation only on Go1.27.4,
Darwin/arm64. Its version/platform predicate is explicitly testable. The separate
manager/history diagnostic version predicate no longer follows the encoder
version. All exact layout conjunctions, fixed charges and portable unsupported
behavior remain.

Measured on the actual local toolchain: event entry 40 bytes/alignment 8;
snapshot header 48/8; manager owner 24608/8; history 542744/8; combined fixed
manager backing 567352 bytes. Exact offsets are tested. Old/neighbor versions,
other platforms and architectures remain refused. Pure tests cover admission,
refusal before allocation, exact/plus-one capacity, slot reuse, generation
exhaustion, bounded immutable terminal state, first-terminal races, alias refusal
and atomic transfer. These do not establish native descendant cleanup or a
production lifecycle join. Linux binaries were compiled, never run.

## Existing hosted root-batching eligibility

Only the existing CLI and censuslineagepilot allowlist is involved. Package
ownership, root cap 4, count/timeout behavior and ordinary-package ownership are
unchanged. The policy and checker now name Go1.27.4 explicitly. Native job
platform, exact version, empty GOFLAGS and empty GOEXPERIMENT are required;
missing fields and disagreement between captured environment and plan context
fail closed. The new experiment rejection narrows admission.

Source inspection of Go1.27.4 `testing.M.Run` and `listTests` establishes that
listing returns before test/fuzz/example execution, but **after initialization**.
Actual compiler-selected closures and generated mains were inspected; no
TestMain was present. Actual listing-only records parsed with the existing
strict framing: CLI 847 listed/846 eligible (one benchmark excluded), pilot
391/391. No root body was executed. Local commands used mandated readonly and
VCS-disabled build flags; this is not evidence that the hosted empty-GOFLAGS
invocation has already run successfully.

The source audit also identified cmd/go's `*** Test I/O incomplete ... after
exiting.` marker for `exec.ErrWaitDelay`. A fake-stream RED reached a forbidden
evidence read; the narrow recognizer repair now quarantines that outcome and
prevents tail execution/hashing. Further source inspection showed tool markers
can follow unterminated output and span test2json records. Four fake framing REDs
now pass with unanchored tool-marker recognition and a fixed 64-character suffix
across consecutive output fragments, retaining the file-size snapshot/read
bounds. Marker absence still does not prove cleanup. No leaking child, native
process or SELF was started to test it.

Pure Python controls retain exhaustive, disjoint root accounting; reject
omissions, duplication, context/source tampering and oversize batches; and cover
blocked/malformed inventories, abnormal termination and quarantine. Synthetic
accounting is not a replacement for hosted complete-root receipts. Cap 4 remains
provisional rather than a per-invocation runtime guarantee.

## Verification and boundaries

Final pure Go normal/race: 37 roots and 83 subtests each, zero failures/skips.
Selected closures: 3539 normal / 3541 race sources, 871 conservative initializer
declarations, no new declarations against the two retained audited baselines,
zero TestMain, six ordinary generated mains and zero nonstandard CGO sources.
Twelve compile-only binaries cover six named packages on Linux/amd64 and
Darwin/arm64 with explicit inner-wrapper target environments, binary headers and
build settings retained. None was executed.

Early displayed Bar/initializer windows included truncation; this document does
not retrospectively certify complete reading of those displays. Final generated
main excerpts and zero-delta checks are retained separately.

## Source-pin authority boundary

No historical pin, review or selector was renewed. The exact selected253 overlap
is four files: the earlier representation-compatibility change in
`sessionruntime/b4_explicit_bytes_c15_private.go`, plus this phase's
`sessionruntime/private_encoded_request.go`,
`sessionruntime/diagnostic_backing_c15_private.go` and
`sessionruntime/diagnostic_history_storage_c15_private.go`.
The `manageddiagnostic` change is outside that historical membership and is
qualified separately in this packet, not silently added to it.

A private same-membership manifest proposal and selector template preserve all
253 members and historical files. They are **not acceptance**. The existing
verifier also rejects unlisted production Go files in its qualified directories;
the named-path join identifies both
`sessionruntime/private_directional_original_v3.go` and
`sessionruntime/private_discovery_retention_v2.go` as absent members. This is a
bounded finding, not an exhaustive directory inventory. Consequently a
253-member hash renewal alone cannot pass that guard. Membership expansion
requires an explicit disposition; the omission guard is not weakened and no
additional member is silently introduced. No capsule was inspected.

After independent source/pin review and this membership disposition, the existing
hosted jobs must supply complete root accounting and native/SELF/provider
qualification within current limits. Historical inactive Linux qualifications
and intentionally incompatible historical V2 tests remain unchanged. No CI was
launched, no Git mutation was performed, and no full-repository green is claimed.
