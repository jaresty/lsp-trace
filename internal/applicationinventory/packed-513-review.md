# Packed leaves and the first two prepared ordinals (offline Darwin)

Parent `1d82f1527`, measurement protocol `7f3baacc0`. `native-preparation-513.md` records the prior boundary. This change neither extends the lifetime nor promises the strict test will finish on every machine.

## Packing

The live leaf holds at most 128 paid regular rows, not all rows from the prefix. Directories do not start new leaves. Leaf and merge windows enforce the existing 256 KiB encoded object ceiling, including the current predecessor reference. A conservative JSON width proves fit cheaply; a window approaching the ceiling pays to size its retained array exactly, then sizes individual candidate rows before admitting them. Changing the sort order does not change aggregate JSON width. Clearing the backing slots releases strings at flush. The writer still charges the complete encoded write before storage. The tail is flushed in `seal` only after `verifyStream` has authenticated every segment and checked EOF, predecessor exhaustion, counts, content and grants. Full leaves/merges may leave scratch before then; no usable plan is exposed until the final namespace/revision audit. Context checks are not a hard deadline on underlying scratch I/O.

## Matched public comparison

The two independently recreated strict fixtures each planned 513 naturally priced ordinals / 8193 regular identities from 890 segments. Use the diagnostic pin's monotonic spans in isolated copies, additionally recording `len(b)` on successful `nativeSorter.write` and classifying by enclosing `merge` (not by `finish`, since that flushes the last leaf). Exclude a scratch arm in which application of the candidate patch failed; it was another parent, not a candidate. All byte totals below are encoded write extents, not RAM, filesystem blocks or logical ledger debit.

| Observation | Parent | Packed |
|---|---:|---:|
| Initial leaves / bytes | 266 / 365164 | 65 / 348481 |
| Merge pages / bytes | 266 / 1417452 | 130 / 708618 |
| Interleaved add/merge wall seconds | 8.202 | 2.526 |
| Terminal sort/staging seconds | 3.120 | 1.388 |
| Membership+staging verified at (seconds from 15 s anchor) | 11.407 | 3.996 |
| Begin-prep committed at | 11.455 | 4.043 |
| Enumeration (outside 15 s clock) | 80.748 s | 79.521 s |
| Preparation under original deadline | refused, 25 pages/3073 rows committed | all 65 pages/8193 rows; last prep call ended +12.597 s |

Diagnostic reference run previously measured 14 parent pages, and an early uninstrumented packed run expired at 64. No deterministic expiry ordinal, throughput guarantee or hard I/O bound. Retained pair: `/private/tmp/pack513.l6nzedSK/{events-original,events-final,original.log,finalobserved.log}`. Controlled fixture is the ordinary bare CLI with synthetic wire peer; no live providers.

## Range authority and accounting

Fresh jobs commit the bounded original CLI options with preparation; old heads without options do not gain authority. Only after complete source escrow, row/member counts and indexed roots are checked can status advertise `prepared-range`. Exact-head claim debits a bounded lookup (1 MiB), range control (4 MiB first, 1 MiB later) and conservative range verification (whole plan's source quote, 590484 on this fixture). Native discovery has its unchanged 14-dimensional cursor grant, and transfer uses its unchanged capture limits. All addressable head and prefix sizes retain their prior bounds. Lookup charges intersecting content-addressed page reads against the lookup grant; insufficient allowance refuses, never rebuilds the chain. The one-shot native operation independently consumes its exact SPENT proof and obtains member identities and frozen digests from that proof's index, not caller-supplied members. The existing range window reserves and records one ordinal, checks frozen bytes before opening the peer, verifies supply bytes, captures the receipt and binds the successor to its prior cursor and prefix. Head deadline never renews. Captured prefixes are not terminal audit or publication; the final ordinal is withheld pending a qualified terminal protocol.

In the final uninstrumented strict run the test independently checked **every** frozen page and member against original fixture bytes, canonical names/URIs, caps, eligibility and ordinal. No peer started before those checks. A late path sorting before the originals was added. Two fresh exact-head commands each started one peer and supplied only its expected range in canonical order with original byte hashes. Both stale commands refused. Completed freeze `Used=26199770010`; ordinal 0 charged `5833364`, reaching `26205603374`; ordinal 1 charged `2687636`, reaching `26208291010`, with 0.311 s left at test observation. Result `CAPTURED_PREFIX_NO_NEXT_AUTHORITY`, **not** inventory publication. With the 2009-byte config and 890 claims, acquisition used is 65669626 of 67108864; remainder 1439238 is below the next 2687636 quote, independently of deadline. Aggregate preparation debit, lookup grant, peer control and capture spend are distinct; do not count the whole cumulative owner `Used` as acquisition spend. Earlier smaller public chains still publish normally.

## Repeat

`GOPROXY=off GOTOOLCHAIN=local` for all commands:

```
LSP_TRACE_TEST_513=1 LSP_TRACE_FULL_PREP=1 go test -tags lsp_trace_controlled_describe_fixture ./cmd/lsp-trace -run '^TestPublic513Preparation$' -count=1 -v
```

Repeat with `LSP_TRACE_513_DRIFT=1` to alter the next source, or `LSP_TRACE_513_DRIFT=page` to corrupt its authenticated page before the advertised second peer. The SPENT head cannot be replayed after restoration; no second peer in those arms. Without FULL_PREP the smaller public prepare-page corruption/stale/spent control remains. `TestPackedFragmentBoundaries`, `TestPackedEncodedByteBoundary`, `TestNativeRunOrderOracle`, `TestFrozenOrdinalLookup`, `TestPreparedRangeAdmissionNeedsExactFreshGrant`, and `TestNativePrepPageShortfall` cover focused limits/custody. Dense `TestOrdinaryFolderStreamScale/intact` still stages 105001 members into 6563 ranges within its original grant (732123568 of 867172352 logical bytes), not a dense acquisition result.
