# Ordered folder membership, not source acquisition

A fresh ordinary v8 enumeration keeps the existing inline path while its index and old acquisition quote fit. When they do not, it discards the optional cache and witness slice. There is no overflow file of offsets or list of page hashes. Each already-published `segment-%08d.json` is the page. The live root is the same digest committed to the durable enumeration head; count, maximum extent and debit are scalars. A segment commits the preceding segment's exact digest, its run, index, step count, records, frontier and terminal bit. An unsuccessful publication cannot create a live closed index. Reopening the head does not reconstitute one.

The actual partition owner takes its normal single-use durable CAS proof before consuming the pages. Given the tail digest, it visits canonical names in descending ordinal order. It checks pinned private-file custody, content hash, header, EOF and predecessor at each step. For each regular record it prepends `SHA256(uint64be(length(recordJSON)) || recordJSON || suffixDigest)` to an ordered commitment (empty suffix is `SHA256("lsp-trace.ordered-regular-records.v1")`). The record includes relative path, language, role, size and observed metadata; directory membership and traversal frontiers remain in the enclosing authenticated chain. Nothing escapes while a suffix is only partially verified. It checks the complete byte/step/record totals, namespace cardinality and directory revision, and compares a rolling file-revision digest with a second metadata-only audit. This is change detection, not a filesystem snapshot. All checks share one deadline; no page is a restart token.

## Charging

- Same 28 MiB logical claim, unchanged limits, no extra publication, no new content read pass. Fresh claim admission splits the existing `4 MiB - 1` progress-head reservation **before** CAS: `2 MiB - 1` remains for progress control (above the existing `32 × 16 KiB` head allowance); `2 MiB` is reserved for ordered page control. The integrity content read retains its own 4 MiB allowance. No credit is recovered from a completed operation.
- Each page must fit on its own. Its control quote is `4 × segmentLength + 16 × sum(64 + len(relativePath) + len(role) + len(language))`, restricted to regular records. The owner binds the sum as `IndexWindows.OrderedReadback` and independently recomputes it while verifying. This is a logical control allowance, not resident memory. The preexisting per-extent revision/control debit is separate. Namespace scans retain at most 128 names; revision sweeps retain only hash state. Both do linear total work, and remain subject to the existing deadline and count/funding constraints.
- On the ordered path, the 2 MiB control check implies a raw page is at most 512 KiB before per-record costs; at most 128 records can be emitted by one cursor batch. The consumer retains one decoded page and one record's hash input, not all members. Go allocation overhead and physical I/O are not measured by logical pricing. The old small path can still use its existing 4 MiB content window.

## Handoff boundary

`VerifiedFolderDenominator` carries no file list or execution authority. The CLI reports `MEMBERSHIP_VERIFIED_NATIVE_PLAN_UNAVAILABLE` with retry disabled. The existing native planner retains URI maps, file and partition slices; this change deliberately does not run it on a large stream or claim acquisition, review, publication, or end-to-end inventory success. Progress, status inspection without the live index, and the final revision audit still depend on total extent count; this is bounded *working state*, not constant total work or a new deadline.

## Reproduce offline on Darwin

```
GOPROXY=off GOTOOLCHAIN=local go test ./internal/applicationinventory -run '^(TestOrdinaryFolderStreamScale|TestKilledFolderStreamClaim)$' -count=1 -v
GOPROXY=off GOTOOLCHAIN=local go test ./internal/scopejob -run 'Test(DisjointFolderBatchFunding|OrderedPageFunding)' -count=1
GOPROXY=off GOTOOLCHAIN=local go test -tags lsp_trace_controlled_describe_fixture ./cmd/lsp-trace -run '^TestFirstFolderPublicOwnerLink$' -count=1
```

The scale test creates 105,000 Go files plus `go.mod` and uses an independent native-directory-order walker. Absolute digest values depend on the fresh metadata. Test-only oracle memory is not a production bound. Negative arms create fresh owners, never replay or modify historical evidence. The kill test kills a disposable child after the durable owner claim and checks the reopened store cannot reissue it. No real provider is needed.
