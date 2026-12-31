# Nested symbol extents: bounded qualification

## Approved policy, not provider-derived identity

The approved rule applies only after observations independently qualify as the
same subject with a pinned repository/source binding and position encoding.
The complete selection range, name and kind remain identity inputs. Containment
is never an identity rule. Malformed, out-of-source, encoding-boundary and
selection-outside observations do not acquire subjects through this projection.

For an admitted subject, every pair of observed extents must be equal or nested.
Then the selectable reading extent is the largest **actually observed** range.
The default token is the lexically first original occurrence in that maximum
extent bucket. No union, endpoint joining, source-size ranking or invented
occurrence is used. All extent buckets, occurrences and provenance remain.

`UNIQUE` means one selectable reading extent; it does **not** mean that only one
distinct extent was observed. Any incomparable pair is `CONFLICTING_EXTENT`, even
when a third extent contains both. No extents remains `UNAVAILABLE`. Conflicts
remain symbol-local under existing root eligibility rules. Explicit occurrence
selection retains the requested occurrence and exact original range, including
when automatic default selection is conflicting.

## Source implementation

- `internal/sourceposition/extents.go` implements a pure pairwise classifier. Its
  precondition is independent source/encoding/range qualification. It cannot
  mint or merge subjects and returns an input index, not a synthesized range.
- `census/capture_symbols.go` uses that classifier for subject-wide diagnostics.
  Source admission and subject construction are unchanged.
- `structure/capture_projection.go` uses the same classifier after retaining and
  sorting original buckets, then chooses within the maximum bucket.
- `structure/capture.go` advances the projection and policy to v2 and documents
  the revised meaning of `UNIQUE`. Raw carrier, occurrence-token and subject
  identity versions remain unchanged. No compatibility adapter is introduced.
- Inventory production code is unchanged: `capturePreparation` chooses the
  original default occurrence; `captureBody` revalidates and reads it exactly.

## Controlled evidence

Tests use isolated committed Git fixtures and an in-memory fake provider. No
network, provider installation, live gopls or managed session is involved. The
new fixture shape models a document-symbol declaration range plus an
identifier-only call-hierarchy range with the same complete selection; this is
not a claim of live-provider qualification.

Coverage includes:

- Equal, nested, disjoint, crossing, empty, multiline and duplicate maximum
  ranges; exhaustive permutations of the small pure-classifier cases.
- Outer-containing ranges with incompatible crossing or disjoint inner pairs.
- Source-backed nested projection, rotations putting maxima in different
  positions, duplicate maximum-bucket tie-breaking, preserved original rows,
  eligible roots, and genuine crossing conflicts with explicit selection.
- Source-backed source/name/kind/selection-start/selection-end/encoding identity
  separation. Existing decoder and encoding tests cover malformed ranges and
  encoded-unit boundaries; unavailable observations must retain no subject.
- Inventory full-body reading and exact original maximum-occurrence provenance,
  retained smaller observations, identifier-only explicit reading, and unchanged
  retained capture inspection before/after use.
- Rejection of resealed v1 version/policy results and deterministic cursor
  rejection through existing revision binding. The cursor test deliberately
  constructs old version metadata at the lower-level reader; it is not an
  archived v1 release cursor or a compatibility claim.

Prior conflict fixtures using same-start shorter ranges were nested under the
approved rule. The structure/inventory fixtures now use valid `[0,10]` versus
`[4,11]` crossing ranges with the same selection. The census correspondence
fixture includes a crossing pair plus a containing third range. Protected CLI
workflow fixtures were deliberately not corrected in this change.

## Verification and limits

External records: `/private/tmp/lsp-nested-extents-20261230/`.

- `baseline-red.log`: pre-implementation nested diagnostic/default/root failures
  and v1 policy failure, using declaration plus identifier observations.
- `pairwise-mutant-red.log`: temporarily removing pairwise checks incorrectly
  admitted incompatible inner ranges. The production code was restored.
- `lexical-mutant-red.log`: temporarily selecting the global lexical token chose
  the smaller occurrence for `c`. The production code was restored.
- `regression-green.log`: focused sourceposition, census, structure and inventory
  regressions, including exact revalidation and explicit conflict reads.
- `final-green.log`: focused rerun after strengthening preservation and
  invalid-encoding assertions.
- `final-reviewed-green.log`: final focused rerun after explicit presence,
  unaffected-neighbor and contained-but-distinct symbol checks.
- `before.json` / `after.json`: hashes of all 11 manifest-protected paths plus
  four blocked workflow files (15 distinct paths; 14 Go overlay mappings).
- `*-overlay.json`: tracked replacement bytes equal HEAD; untracked excluded Go
  files use exact package-only placeholders. The supplied overlay is unchanged.
- `platform-*.log`, `diff-check.log`, `gofmt-check.log`, `owned.diff` and
  `owned-files.json`: final static checks and scoped patch.

Tests use the user-specified offline environment, read-only module mode, the
unchanged standalone overlay, `-count=1`, and `-timeout=5m`. This is bounded
qualification, not an exhaustive suite, real-provider run, or independent
acceptance. Not every regression assertion has an individually isolated
counterfactual mutation record; only the named baseline and mutants provide
RED/GREEN witnesses. Parent independent review and any subsequent protected
workflow correction remain separate. No source-consumption changes, new quota,
Git-backend change, CI weakening or publication action are included.
