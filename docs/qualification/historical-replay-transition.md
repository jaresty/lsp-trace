# Historical assertions: explicit retirement and current coverage

The owner explicitly authorized retiring `TestOfflineBlockedCommunity` and
`TestOfflineTableAssignmentWindows`, plus the former's exclusive
`offline_table_reading_test.go` helper. These two dataset-specific proofs are not
moved to an optional suite. Their old source and replay records remain historical
evidence; their exact frozen cardinalities/digests are not current product
requirements. No production code, skip, tag, package exclusion, binary-disable
flag, historical preparer or source fixture bundle is introduced by this change.
All remaining tests always run through the single unfiltered entrypoint.

`TestTableAssignmentRows` and `TestAssignmentEconomicalMetadata` are retained
byte-for-byte. Existing genuine capture-v3 coverage is strengthened in place:
`TestCurrentFormatOfflineConsumer` derives ordered units, roots and both availability
arrays from a separate `structure.DeriveCapture` result, not `groupContext`;
`TestPreciseSelectionEvidence/fragments-and-status` checks the reader against the
fixture-owned Unicode body literal before fragment reassembly; and
`TestInventoryPreciseSelection/terminal-render-and-bundle` checks actual terminal
text against the exact escaped captured native part. No new root or fixture
framework is needed. See `required-test-coverage.md` for the assertion ledger.

## Frozen input proof — previously rerun; preserved historical evidence

Pinned historical source: `d03fea398dec14bd3068ab306d8f4e1122422d1b`.
Its unmodified inventory test executable built with cached dependencies and
`GOENV=off GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOWORK=off
GOTELEMETRY=off GOPACKAGESDRIVER=off GOFLAGS=-mod=readonly`.
The test ran both against original authorized inputs and a new copied bundle.
Both executions passed; neither ran the fixed historical native binary pair.

- Snapshot: 134,509,768 bytes, SHA256
  `d4fc389c3e1590d55e4649d23814f7976c12ac1b253bfe7d50b3e55f589ee04b`.
- State digest: `7355ebce5407918f1e77de4f9bc88e54e802d68057bb3df9601498f7d6588d34`;
  format 3, run `db0fb5ed8708f7dc0865a20bb35c50df`.
- Manifest: 106,336 bytes,
  `c70e2a1c67e60d1bafc4ff8683ba5645358642d251f63eab27d59691872377f6`.
- Root: 23,289 bytes,
  `d4c0eea9138459ef96ef9daf843dd07c3983269e04dc475d7bf701db3b60ceef`.
- Instructions: 1,214 bytes,
  `ba3430b48303d8364e593ece5ad57b1337fb6e6440d6d9372df1b459ff529a57`.
- Regenerated dependency section: **7,192,154 bytes**,
  `790a37f0453841a55dc51fab4e150b67198caeebc82ebeea48d20c8f7e0a94e1`.
- Complete original splitter output: **657 parts**, 212 sections, 104 available
  bodies, 21,917 body bytes. Formatted output is separately **370 parts**.
  The 657 denominator is not a claim of 657 formatted files.
- 39 retained source envelopes are copied by exact envelope hashes. Original and
  bundle input hashes remained unchanged after replay.

The current renderer was actually run on the five regenerated historical Views:
root 22,556 bytes; dependencies 22,565; dependencies-middle 22,686; member 6,120;
member-multiline 6,633. Each contained one part. These measurements do not promise
all future/escape-expanded displays fit 50 KB. Existing overflow/file-first tests
remain unchanged; their current verification is recorded separately.

## Native comparison replacement and explicit assertion delta

| Historical assertion | Current mandatory guard | Strength/limit |
|---|---|---|
| Four native modes, raw output parity; only direct first-claim ID/Nonce normalization | `TestInventoryReadLifetimeNative`; `TestInventoryClaimRawNormalization` | Same freshly built current binary, equivalent fresh processes. Full raw stdout is compared, not decoded-and-reserialized parity. Not two source variants. |
| Strictly lower Git calls in EACH mode | `TestReadLifetimePairedMetrics` | Actual current ordinary/scoped paths; all four modes observed **28 > 9**, exact View/cursor bytes, positive misses and zero retained payload. This is **not** a fresh-process paired-native cost measurement. |
| Native operation uses fresh checks; no cross-operation retained scope | Native positive subprocess counts in each invocation; `TestReadLifetimeOwnership`, `TestReadLifetimeContextBoundary`, existing fresh-source/refusal tests | Native observed 9 per invocation, asserted only positive (not a fixed threshold). No claim about OS page-cache flushing. |
| Retry and explicit source fidelity | Native exact retry output including identity; fixture-owned descriptor/body oracle and claimed snapshot nonmutation | Explicit one-part fixture body matched exact independent source literal, selected member ID, offset and total. Does not replace all multipart tests. |
| Historical executable provenance/counts | Archived recovery report, verification, recipes and raw output hashes | Recipe is 1724c3a6 + 20 delivered files + overlays; original 1785→14/1785→14/1785→14/1596→14 are historical, not current regression guarantees. No rerun required. |

## Independent reviewer fixes, separate from historical changes

The event decoder rejects duplicate JSON object keys, including Action/Package/Test
and nested dependency records. Native run/pause/cont/bench require a nonempty Test;
start is package-only; output requires string Output. Documented Go 1.27 BuildEvents
use ImportPath and build-output/build-fail, not TestEvent.Package. Unknown actions
fail explicitly; installed `go help buildjson` does not define build-start. Package
skip is permitted only with zero discovered roots, during discovery and execution.
README no longer says this entrypoint does not add a full-suite run.
`DurableRecorderContracts` is not edited.

## Preserved provenance; no current distribution prerequisite

The previous producer's external evidence root is
`/Users/schwa/dev/lsp-trace-recovery-_prtiepf/externalhistorical3-s8V09aJV`.
Its `REPORT.md`, `archived-provenance/REPORT.md`, `DETAILS.md`, `verification.json`,
`reverified.json`, `object-locator.json`, recipes, raw native outputs and
`sha256-manifest.json` retain provenance for the facts above. The original frozen
capture was `/private/var/folders/bc/qbdy42vs4jn56zwrb2y09l9m0000gn/T/lsp-current-grouped-gupa5rd0`.
These are historical local locators, not runtime configuration or CI prerequisites.
The historical inventory source is preserved at Git commit
`d03fea398dec14bd3068ab306d8f4e1122422d1b`; the retired roots also remain in engineering
HEAD `f4a77f7ab6299c8d2e6e2d3d5c66608458842c53` and the preserved input patch.

The preserved local bundle contains 45 pinned inputs plus a manifest:
**136,916,723 payload bytes**, **4,175,507 gzip bytes**, SHA256
`1c0b33e20a8acdc64e0127713bcaf3e02770c296e7b2b33a478f6de6e14db0b7`.
Manifest SHA256: `47a9825a3a14c51928f8d793adf1c30d2bda7e1a37df32551cb12eb7e7e868ec`.
It contains original source/path metadata, is not sanitized or cleared for
publication, and is neither included nor required by this patch. No upload,
installation, historical adapter or archive distribution is performed. The
continuation containing historical wrappers/preparation was not used as input.

The prior full run remains **420 pass / 3 fail / 0 skip** over 423 roots; it is not
rewritten as green. The explicit retirement reduces the expected denominator by
two, but actual current discovery is authoritative. Current local verification
and three real production-path negative controls are recorded in the coverage
ledger and external delivery receipts. No local result claims hosted success or
parent acceptance, commit or push.
