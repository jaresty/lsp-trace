# Recursive acquisition and Leiden — inspected reuse seams

Source baseline: `d05b477c1bba7fa7e3d1f15282dde75d0c4e1ceb` in `/private/tmp/lsp-minimal-inventory`. Investigator and parent targeted diffs against HEAD were empty for the production baseline paths cited below. This does not qualify the moving slice-01 candidate. Paths and line ranges below are relative to the checkout and pinned to this baseline.

Investigator: `f791e6f5-02ae-480`, parent session `01a1070d-1392-7797-8214-2c7836f6d572`. Parent inspected attributable build/source-read evidence and directly checked the traversal, structural-service and Leiden invocation bodies. This is static source evidence, not test execution or acceptance of a new acquisition contract.

## Slice 05a: recursive acquisition

| Responsibility | Citation | Reuse or adaptation |
|---|---|---|
| Acquisition entry | `internal/acquisition/provider/adapter.go:86–176` — `Acquire`; `internal/acquisition/execution_boundary.go:187–248` — `AcquireMixedScopeWithBoundary`, `acquireMixedBoundary`, `newRunner`, `runSchedule` | Existing chain enumerates, performs mandatory discovery, rejects zero targets, constructs requests and runs a shared scheduler. Reference ownership/cache lifetime, but do not inherit mandatory discovery into independent capture. |
| Root admission | `internal/acquisition/coordinator.go:235–282,318–329` — `acquireEvidence`, `admit` | Primary root first, then stable lexical identity order; node admission deduplicates identities while preserving requested target rows. Adapt identity/binding to the independent capture contract. |
| Recursive traversal | `internal/acquisition/coordinator.go:1215–1347` — `traverse` | Per-target BFS queues; targets rotate after each visit, including cache hits. Queue order is depth then identity. Outgoing uses DownDepth; incoming uses UpDepth. At depth >= limit, retain frontier without querying. Reuse bounded traversal mechanics, not the existing coupled channel policy. |
| Incoming starting points | `internal/acquisition/coordinator.go:1232–1247` | Under CensusFrontiersV1, incoming starts from outgoing frontiers, successful-empty nodes and identity-only terminals. It is not simply incoming recursion from each original root. RequestScopeV1 explicitly skips zero-depth directions; census policy instead records frontiers. Slice 05a must explicitly select its policy rather than silently inherit these semantics. |
| Cycles and reuse | `internal/acquisition/coordinator.go:1053–1078,1173–1196` — `query`; `:1304–1314` — visited/depth check; `internal/acquisition/provider/adapter.go:329–359` — `Reserve` | Per-target/direction visited maps prevent re-enqueue. Shared cache keys direction + native node ID; provider operation slots key method + serialized params. Source-boundary stops are not cached as completed executions. Adapt expansion/reuse identity to method, source revision and authorized request inputs; retain all observed relations even when expansion is reused. |
| Channel coupling to remove | `internal/acquisition/coordinator.go:495–661` — `resolve`; `:916–1029` — `locationNeighbors`; `:1081–1179` — `query` | Existing outgoing combines definitions/calls; incoming combines references/calls. Location resolution depends on call preparation, and reference selection uses document-symbol selection. Preserve unresolved reference occurrences, but replace these prerequisites with independent channel admission. |
| Exploration authority | `internal/acquisition/provider/exploration.go:13–100` — `withinExploration`, `ValidateExplorationPolicy`, `queryAdmission`; `cmd/lsp-trace/census_flags.go:10–60` | Selected sources are admitted directly; nonselected query admission requires execution phase plus explicit exploration roots, containment, exclusions, pruning and language policy. Exploration does not enumerate new discovery seeds. Existing CLI defaults are down/up 1/0; they are historical current-path behavior, not a chosen default for 05a. |
| Returned source and supply | `internal/acquisition/provider/adapter.go:199–271,274–294,362–435` — `Supply`, `query`, `execute`; `internal/acquisition/provider/result_sources.go:88–143,232–308` — `returnedAdmission`, `captureReturned` | Preserve causal AFTER_RESULT source receipts separately from query authority. Nonselected supply checks captured source, stable reread, aliases/revision and DidOpen. Returned-source read permission does not authorize recursive queries or promote context to selected subjects. |

### Tests inspected, not run for this map

- `internal/acquisition/provider/exploration_test.go:33–231`: internal-only exploration, admission guards, supply custody and retained policy integrity.
- `internal/acquisition/provider/result_sources_test.go:212–290`: returned-source capture without extra queries, grouping input and offline correspondence.
- `cmd/lsp-trace/census_depth_test.go:13–114`: depth parsing/configuration/routing.
- `cmd/lsp-trace/census_exploration_test.go:11–68`: seed/workspace separation and escape rejection.

A dedicated cycle/repeated-expansion regression body was NOT established in this investigation. Slice 05a must add or locate and verify exact guards for cycles, converging paths, source-revision changes, directional independence and bounded stopping before acceptance.

## Slice 10: graph policy and Leiden

The existing computation chain is:

```
structure.Compute
  -> structuralgrouping.Compute
     -> calculate -> units
        -> programc.ComputeStructuralCandidate
           -> partitionMathWitnessAtResolution -> projectionGraph
              -> community.NewDirectedLayers
              -> community.LeidenMultiplex
```

The input bridge precedes this chain and is a distinct adaptation boundary.

| Responsibility | Citation | Reuse or adaptation |
|---|---|---|
| Existing retained-input bridge | `internal/acquisition/provider/retained_record.go:480–495` — `ReferenceEvidence.GroupingInput`; `internal/acquisition/provider/grouping.go:43–107` — `groupingFacts`; `internal/structuralgrouping/policy.go:54–61,90–227,271–314` | Current bridge rejects failed records, binds source snapshots and derives endpoint identity from namespace/source/node. D/R correspondence also depends on prior preparation. Replace carrier/capability admission without weakening source or observation correspondence. |
| Occurrence weights | `internal/structuralgrouping/occurrences.go:12–79` — `Occurrences`; `internal/structuralgrouping/policy.go:321–418` — `ProjectFacts`; `internal/structuralgrouping/service.go:70–108` — `units`, `calculate` | CALL_ENTRY contributes no weight; each admitted CALL_SITE contributes 1. Exactly bound D/R occurrences contribute 1 except same-endpoint identity-only units, which contribute 0. Channels contribute to one numerical layer, not separately weighted layers. Preserve unavailable versus observed-empty facets. The new graph policy must name any intentional changes. |
| Directed graph construction | `internal/programc/retained_workspace_mixed.go:29–106` — `ComputeStructuralCandidate`; `internal/programc/core.go:233–250` — `projectionGraph`; `internal/graphkernel/kernel.go:58–105,138–175` | Canonical endpoint universe, unique occurrence identities and rational directed-pair mass accumulation precede float conversion. Incoming calls orient caller -> queried callee; references orient referencing endpoint -> queried symbol; definitions orient query -> definition. Directions and self-loops are preserved; no undirected conversion. |
| Service entry and backend | `structure/structure.go:88–108` — `Compute`; `internal/structuralgrouping/service.go:110–133` — `Compute`; `internal/programc/core.go:119–194` — `partitionMathWitnessAtResolution` | Reuse Gonum Leiden rather than write another clustering backend. Actual invocation at core.go:164 is LeidenMultiplex on NewDirectedLayers, layer weight [1], supplied resolution, all=false, deterministic PCG derived from supplied seed. The existing structure path selects seed 1/resolution 1; these values are policy inputs, not a general backend restriction. |
| Dependency pin | `go.mod:10`; `internal/programc/core.go:24–27` | Gonum `v0.17.1-0.20260426204603-69ca49f456a7`. Investigator also inspected the locally cached backend: `graph/community/leiden.go:199–218` dispatches to directed implementation; `leiden_directed_multiplex.go:20–92` contains the refinement/moving/reduction loop. No module-integrity or numerical-runtime qualification follows from these reads. |
| Partition correspondence | `internal/programc/core.go:169–212`; `structure/structure.go:110–216,219–243,251–280,294–320` — `Roots`, `Communities`, `BindMembers`, `derive`, `Open` | Backend IDs map through canonical endpoints; invalid/duplicate members reject; missing nodes receive singletons. Roots retain unresolved/excluded/ambiguous dispositions; Open rederives and compares result/detail. Preserve checks while removing old census readiness coupling and first-match extent adoption. |

## Remaining decisions before frozen slice assignments

1. **05a — new contract:** explicit channel/depth/exploration policies, source-bound expansion identity, finite stopping/partial-coverage records and selected-subject/support-node separation. Existing BFS is not this contract by itself.
2. **05a — adaptation:** independent seed and endpoint binding without mandatory document symbols or preparation for unrelated channels; preserve unresolved occurrences and actual directional observations.
3. **05a — qualification:** establish dedicated cycle, repeated-expansion and depth-policy guards. Do not infer coverage from the presence of a visited map.
4. **10 — adaptation:** replace the old capture-to-grouping bridge with qualified independent observations, preserving unavailable/unsupported/unqueried/refused/partial distinctions. Numerical singletons or empty output cannot certify absent relationships.
5. **10 — integration:** explicitly bind graph construction, occurrence weights, direction and insufficiency policy to retained evidence. Reuse existing Leiden mathematics; source inspection is not evidence that the redesigned bridge works.
6. **14 — new work remains separate:** safe acquisition restart is not supplied by BFS or an in-memory query cache.

Slice-01 APIs remain pending acceptance. These references deepen the implementation map without authorizing code changes outside the active writer's scope.
