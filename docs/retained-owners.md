# Independent retained owners

## Commands and authority

| Command | Owner and effect |
| --- | --- |
| `census [--explore-root REPOSITORY] SCOPE CENSUS_DIRECTORY` | Acquire through the existing provider; publish `census.json` and native retained evidence only. |
| `census read CENSUS_DIRECTORY` | Strictly read the manifest and freshly validate retained diagnostic evidence. |
| `structure derive CENSUS_DIRECTORY STRUCTURE_DIRECTORY` | Require a ready bound census; retain provisional numerical structure and `structure.json`. |
| `structure read STRUCTURE_DIRECTORY` | Verify exact census correspondence, policies, roots, source/member bindings, and deterministic numerical detail. |
| `inventory start CENSUS_DIRECTORY INVENTORY_DIRECTORY [--structure STRUCTURE_DIRECTORY]` | Require ready retained inputs; create independent task/assignment/semantic state. Without a supplied structure, use the independent structure API. |
| `refactor CENSUS_DIRECTORY --direction outgoing\|incoming [--structure STRUCTURE_DIRECTORY]` | Read-only JSON comparison of observation-supported neighbor sets; no inventory required and no refactoring is performed. |

Explicit `census read` includes `Native`, the freshly validated provider reference
view (original diagnostic observations and source identities, not source bodies).
Explicit `structure read` includes `Numerical`, the validated canonical structural
document. Capture/derive outputs remain compact manifests/results. No pagination or
silent truncation is applied to these explicit diagnostic views.

Only normal user TOML selects `artifact_store`. No command has an alternate store
flag. Offline commands do not resolve provider profiles, launch processes, or use
workspace fallback. Paths in evidence are retained locators, not live-file access.
All destinations are exclusive creations; existing directories are never adopted,
overwritten, automatically retried, or migrated. Inventory mutations retain existing
host writer admission. Readers do not mutate their selected input.

The host injects store capabilities, never deserializes them. Every object is bound
by exact digest and byte length. Global native state/protocol dependencies are
verified afresh; source bodies remain selected-only dependencies. There is no mutable
validation verdict cache. Numerical/readable detail uses the existing artifact store,
not another storage framework.

## Shared acquisition envelope

Default capture uses `SCOPE` as workspace with roots `["."]` and selected-only queries.
Explicit `--explore-root REPOSITORY` instead uses the canonical repository workspace
and requires a contained scope. Its relative scope remains the entire initial discovery
selection and inventory target boundary; the repository is not enumerated as seeds.
Execution may explore reached dependencies inside the explicit envelope at the existing
requested depths (defaults down=1/up=0). Source exclusions, prunes, language denials,
canonical URI containment and live symlink checks remain enforced. Incoming evidence
requires actual incoming observations, not reversed outgoing edges.

The retained scope records `ExplorationRoots` separately from `Roots`. One deterministic
admission policy governs live execution and complete/partial semantic replay. Replay
uses recorded policy, metadata and causal receipts, not the current workspace. Explored
sources retain absolute returned-source descriptors and AFTER_RESULT receipts; successful
preparation is separately recorded BEFORE_QUERY and never creates discovery source rows.
A dependency without a prior captured returned source cannot be supplied under this
representation. Capturing returned bytes alone does not permit execution queries.

Inventory and refactoring consume the same census, with no consumer-specific acquisition
policy or independent recapture. Exploration does not strengthen qualifications:
`ANALYZED_VERSION_UNVERIFIED`, authority=0, accepted=false, completeness=UNKNOWN,
absence=PROHIBITED.

## Census terminal qualification

`census.Capture` persists `acquiring` before invoking its callback. That callback
returns `provider.Record` and an error only after provider/transport cleanup. Valid
returned evidence is retained with a non-cancelable cleanup context even if the work
context ended. The immutable evidence artifact includes `ready`, `failed`, or
`canceled` and its safe failure classification. Manifest fields must agree with that
bound outcome. `census.Open` supports diagnostics; `census.OpenReady` additionally
requires a ready outcome and no provider-record failure. Structure derivation and
inventory startup use this library boundary, not merely a CLI readiness check.
There is no public outcome-less record-import function.

A process interrupted while `acquiring` is read as `interrupted` without rewriting
or resuming it. Retention/publication failure is not success. Content-addressed
orphan objects may remain after failure; this is not a GC or crash-durability promise.
Provider error strings are not copied into terminal metadata; original observations
remain the diagnostic source. Zero discovered targets retain provider rejection
semantics. Zero eligible inventory tasks is distinct from census/structure validity.

## Structure and inventory

Structure uses the existing directed occurrence-weight policies and default seed=1,
resolution=1. Root joins require native identity plus the original execution witness;
qualified endpoint IDs never substitute for native node IDs. Numerical detail remains
canonical and reversibly readable. Reopen rederives its input from original global
census replay, defeating coherent input-plus-math substitutions as well as missing,
changed, or corrupt dependencies. Structure contains no Describe selectors, task IDs,
assignments, or semantic formatting fingerprint.

Inventory owns eligible Describe selectors, task/assignment fences, review,
correction, and later semantic grouping. It does not acquire. All existing mandatory
member and selected-source freshness checks still apply. Numerical communities are
not accepted feature identities. Independent semantic review is still required;
actor strings alone cannot establish real execution independence.

## Refactoring eligibility and state

Policy `SOURCE_QUALIFIED_FUNCTION_METHOD_QUERY_AND_RETURN_WITNESSES_V1` uses function
(kind 12) and method (kind 6) endpoints admitted by the existing exact
namespace/language/encoding/source-revision policy. Source identity must match a
retained source object's digest and length; no body is implicitly fetched. The policy
projection is not a numerical partition or hidden Leiden computation. Nonfunction or
source-unbound endpoints are not promoted into eligible candidates. Source exclusions
are disclosed; eligible counts are not repository-wide denominators. This policy is
explicitly not a claim of exact parity with any historical experiment.

For the selected direction, each native execution is independently checked against
its original params/results, typed operation outcomes, and exact QUERY/RETURNED
endpoint witnesses. Incoming reads incoming result `from`; outgoing reads outgoing
result `to`. Graph edges, D/R results, call sites, and opposite-direction observations
cannot substitute for a missing set. Duplicate entries are set-deduplicated while
entry ordinals remain in evidence bindings. Reused/local uses do not multiply native
observations. Duplicate observation identities are refused; contradictory complete
sets are `CONTRADICTORY` and unscored. Partial/excluded endpoints never become an
empty complete set. Self endpoints remain ordinary observed neighbors.

States distinguish `ABSENT`, `UNAVAILABLE`, `FAILED`, `PARTIAL`, `OBSERVED_EMPTY`,
`OBSERVED_NONEMPTY`, and `CONTRADICTORY`. Only `OBSERVED_EMPTY` and `OBSERVED_NONEMPTY` authorize set comparison. A partial provider record lacks global source-policy admission:
its report is explicitly partial with no established eligible comparisons, not an
empty observed result. Cleanup-failed/canceled complete evidence can be inspected,
but its report suppresses similarity scoring. Missing/corrupt dependencies fail.

## Pair and family contract

Without structure, scope is `ALL_ELIGIBLE_PAIRS`. With structure, exact census
binding is required and scope is `CROSS_COMMUNITY`. Duplicate or ambiguous native
membership is rejected, not resolved by choosing a first community. Same-community
pairs remain present as `NOT_COMPARED`, including when they lie inside a family.

Each pair carries endpoint IDs, native IDs, names, source locators, states, shared
neighbor IDs/names, intersection/union counts and score when known. The candidate
records supply exact execution and source-object evidence bindings. Unknown pairs
are `UNASSESSED` with null/omitted numeric values. Two observed-empty sets have
`OBSERVED_EMPTY_UNION` and no defined Jaccard score; they do not form an edge.

The edge rule is **Jaccard >= 0.5 AND shared neighbors >= 2**, independently per
direction. Installed Gonum `topo.ConnectedComponents` forms deterministic families.
All candidates, including isolates, remain represented. Families expose all internal
pair indices, qualifying pairs, and gaps (below-rule and unassessed pairs included).
A chain is not a clique, common abstraction, equivalent behavior, or permission to
change code. Similarity edges never enter Leiden's weights. There is no scoring
index, persistent cache, automatic refactor, weighting, multihop or RDF expansion.

JSON contains every pair and family; there is no silent cap. `EligibleCount`,
`PairCount`, and `Truncated:false` disclose the output denominator. Quadratic pair
cost is explicit; no runtime/memory bound is promised.

Across all views: **authority=0; accepted=false; completeness=UNKNOWN;
absence=PROHIBITED; ANALYZED_VERSION_UNVERIFIED**. Acquisition completion is only
scope-qualified. Integrity and structural overlap are not semantic comprehension.
