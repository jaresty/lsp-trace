package retainedpath

// OwnedPaths reuses adjacency within one sequential, exclusively owned batch of
// queries (one acquisition connect invocation). It caches no search or proof
// conclusions. It is not safe for concurrent use, even for read-only queries.
// Use the ordinary Search and Prove functions for arbitrary mutable inputs.
type OwnedPaths struct {
	nodes   []string
	edges   []Edge
	out, in Adjacency
	built   bool
}

// NewOwnedPaths takes ownership of nodes, edges and their occurrence slices;
// callers must not mutate or reuse them for the lifetime of the handle. It does
// not build adjacency: endpoint admission and construction/cancellation ordering
// remain at the original Search and Prove construction sites.
func NewOwnedPaths(nodes []string, edges []Edge) *OwnedPaths {
	return &OwnedPaths{nodes: nodes, edges: edges}
}

func (g *OwnedPaths) indexes(_ []Edge) (Adjacency, Adjacency) {
	if !g.built {
		g.out, g.in = Indexes(g.edges)
		g.built = true
	}
	return g.out, g.in
}

// Search consumes the supplied budget and returns detached occurrence slices.
func (g *OwnedPaths) Search(start, end string, b *Budget) (Result, error) {
	r, err := searchUsing(g.nodes, g.edges, start, end, b, g.indexes)
	// Preserve nil versus empty while hiding private adjacency backing storage.
	for i, ids := range r.Path.OccurrenceIDs {
		if ids != nil {
			r.Path.OccurrenceIDs[i] = append([]string{}, ids...)
		}
	}
	return r, err
}

// Prove independently recomputes reverse distances and validates the witness.
// It may be called before Search; only adjacency is shared between calls.
func (g *OwnedPaths) Prove(start, end, status string, p Path) error {
	return proveUsing(g.edges, start, end, status, p, g.indexes)
}
