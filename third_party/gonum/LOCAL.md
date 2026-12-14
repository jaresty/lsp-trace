# Local Gonum dependency

Base: `gonum.org/v1/gonum v0.17.1-0.20260426204603-69ca49f456a7`. The license is in `LICENSE`. This is a source subset, not an upstream release or a full Gonum distribution.

The 412 upstream files were selected by Go 1.27.4 `go mod vendor` on an isolated module importing `graph`, `graph/community`, `graph/iterator`, `graph/network`, `graph/simple`, and `graph/topo` under the Gonum module path. Copy the pinned upstream `go.mod` alongside those files. Apply `zero-weight.patch` from this directory. No generated absolute paths or machine-local replacements are required.

The only upstream source change makes `newDirectedLocalMover` return nil when its total edge weight is zero, as its constructor documents. The existing callers handle that result. Without the check, a zero-mass induced subgraph can produce a NaN gain and destination -1 during directed Leiden refinement. The regression is `TestDirectedZeroMassRefinement` in the root module. Recheck this patch and the required package set whenever the upstream pin or imports change.
