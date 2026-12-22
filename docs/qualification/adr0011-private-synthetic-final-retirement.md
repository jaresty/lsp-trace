# ADR0011 private-final synthetic experiment — discontinued

## Decision and boundary

The owner explicitly authorized retirement during STEP2 cleanup at baseline
`a9c3052ea`, rather than repinning or expanding the source-pin ceiling. The
**default-off private-final synthetic experiment is discontinued**, not replaced,
requalified, or established equivalent to any common inventory route.

The removed facet consists of `Owner.acquirePrivateFinal`, `PrivateFinalReceipt`,
the private finish branch and pin/trace fields, `final_record.go` and its exclusive
tests, the frozen current-checkout selector in `synthetic_source_pin_review_test.go`,
and `TestSyntheticSourcePinProducerCandidate`. Coupled final-success, final replay,
and final-specific publication/overflow assertions no longer describe a supported
experiment. No test skip, constant accepted pin, repin, ceiling increase, or facade
restoration substitutes for this removal.

## What remains

`Owner.Acquire` retains its public signature. `NewDisabled` remains the only
production constructor and cannot enable acquisition. The package-private ordinary
acquisition fixture still exercises preinvoke, framing, source/revision, parsing,
publication and method checkpoints, but public issuance remains fail-closed.
C18 terminal custody and scanner accounting remain covered, including identity
refusal, exact ordinary scan charges, overflow, terminal sealing and panic sealing.
The controlled 2 MiB frame boundary remains tested without issuing a final receipt.

Inert proposal/candidate codecs and shared parsing/closure tests remain. Their test
implementation-digest input is derived from a labeled codec fixture, not selected
as a reviewed source pin; it authorizes nothing and has no final issuance path.
`synthetic_source_pin.go` and its independent temporary-tree correctness controls
remain unchanged. Its source selection, historical profiles and 256-file ceiling
are not relaxed. It no longer has an active frozen-checkout fixture selector.

## Historical evidence is not current approval

The historical manifests, producer records, reviews and implementation decisions
remain unchanged, including the `.52d64d8e890467eb` manifest/producer/review family.
Those records retain their exact-source and historical-context qualifications;
this notice does not retract or extend their historical observations. They are
not current approval of the post-cleanup source, not production enablement, and
not a command to restore or replay an unavailable historical source store.

The inspected pre-retirement source population was 283 candidates against the
unchanged 256-file bound, with accumulated changes beyond the deleted 2,954-byte
managed-grouping facade. Retirement resolves the stale selector dependency by
removing its experiment, not by declaring those bytes equivalent or reviewed.
No replacement source identity or source-pin byte approval is claimed.

## Local verification and limits

On the retirement working tree, with `GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local`:

- Full `go test ./internal/adr0011acquisition -count=1`: 405 passing tests, no skips.
- Full methodresult and closure tests pass; methodresult retains its existing
  `TestRestrictedDefinitionB4C17PartialRefusalInvisibilityContract` skip.
- Scoped `go vet` for acquisition, methodresult and closure passes.
- `TestPrivateFinalExperimentRetired` fails on the original surviving declarations
  and passes after removal. `TestDisabledOwnerCannotDispatchAfterPrivateFinalRetirement`
  fails when the production constructor is temporarily enabled and passes after
  restoration. These are persistent regression guards, not semantic qualification.
- `TestADR0011OwnerManagedTwoEqualLocations` retains ordinary fail-closed checkpoint
  assertions. `TestADR0011OwnerAtLimitFrameFailsClosed` checks retained exact frame
  size and absence of a final record. `TestOwnerBytesScannedCausalBoundary` now
  verifies five ordinary traversals (995 scan units), not the removed 67-traversal
  final-success path.

All acquisition processes in these runs are controlled test peers, not real
language-server/provider qualification. No historical-store replay, source-pin
approval, product equivalence, hosted CI pass or production acceptance follows.
See [STEP2 reconciliation](../inventory-skill-reconciliation.md) for the broader
cleanup's bounded compilation and CI-contract verification.
