# Program C upstream numerical policy

Program C uses the unmodified upstream module `gonum.org/v1/gonum v0.17.1-0.20260426204603-69ca49f456a7`. There is no local replacement, vendored algorithm, retry kernel, or runtime patch.

The production call is `community.NewDirectedLayers(g)` followed by `community.LeidenMultiplex(layers, []float64{1}, []float64{resolution}, false, rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))`: one directed layer, unit layer weight, requested resolution, `all=false`, unchanged seed pair. The full graph includes isolates and disconnected components; components are not grouped independently. Exactly zero-weight input arcs do not enter the positive-weight projection. Original relationship evidence remains intact. Graphs with no contributing positive weight use the explicit canonical singleton result without calling the kernel. Negative and nonfinite weights remain invalid.

## Explicitly changed arithmetic policy

`NumericalPolicyID` is `UPSTREAM_DIRECTED_SINGLE_LAYER_UNIT_ALL_FALSE_RAW_GAIN_V1`. `AlgorithmVersion` is the exact module version followed by `;` and this policy. `AlgorithmID` is:

```
gonum.org/v1/gonum/graph/community.LeidenMultiplex@v0.17.1-0.20260426204603-69ca49f456a7;single-directed-unit-layer;all=false;raw-gain-tol-1e-14;policy-v1
```

Direct Leiden normalizes gain tolerance by graph mass; the selected multiplex kernel applies its raw-gain tolerance. This is an intentional numerical-policy change, not a universally partition-equivalent replacement. In particular, two reciprocal edges weighted `1e-16` now yield two singletons, whereas direct upstream Leiden joins that fixture. No epsilon edges are added. Algorithm identity, boundary bindings, retained-workspace numeric policy, representative/qualification grouping contracts, and live instability input version bind the selected policy. Generic retained comparison schemas still carry their recorded identity; old retained results are not silently relabeled or authenticated.

## Historical review remains separate

Default current architecture and behavior tests are separated from the old phase write-set and exact historical source gates. See [current tests and explicit historical review](program-c-historical-review.md). The immutable historical 30-file implementation declaration is unavailable for the current numerical policy; production subject issuance still refuses missing or changed source. Passing current tests does not renew that qualification.

## Bounded qualification

Small deterministic fixtures cover the internal zero-mass refinement regression, empty/zero-weight inputs, positive plus zero weights, isolates, disconnected positive components, fractional weights, self-loops, canonical exact-once node coverage, input preservation, original relationship evidence, repeat determinism, and insertion-order independence. Selected seeds/resolutions are also compared to an independently constructed call to the same upstream API. Cancellation remains cooperative at existing decision boundaries, not preemption of an in-progress Gonum call.

This does not establish universal floating-point equivalence, a resource bound, live-provider qualification, or historical qualification renewal. Existing historical candidate archives and receipts are not a qualification of this kernel. Upstream BSD-3-Clause attribution remains in `THIRD_PARTY_NOTICES`, which release archives continue to include. No local-patch attribution remains because the local patch and subset have been removed.
