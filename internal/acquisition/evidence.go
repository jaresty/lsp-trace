package acquisition

import (
	graph "lsp-trace/internal/graph"
)

func (c *runner) observe(requestID string, e graph.Edge) {
	for i := range c.result.EdgeObservations {
		o := &c.result.EdgeObservations[i]
		if o.RequestID == requestID && o.RelationID == e.RelationID {
			old := e
			old.CallSites = o.CallSites
			o.CallSites = graph.MergeEdge([]graph.Edge{old}, e)[0].CallSites
			return
		}
	}
	c.result.EdgeObservations = append(c.result.EdgeObservations, EdgeObservation{RequestID: requestID, RelationID: e.RelationID, CallSites: e.CallSites})
}
