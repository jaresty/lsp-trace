package programc

import (
	"errors"
	"fmt"
	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/graphkernel"
	rg "lsp-trace/internal/referencegrouping"
	"sort"
)

// FolderMixedWitness is a historical data-only numerical witness, not a V5 receipt or feature
// acceptance. The one-shot source remains intact: per-root expansions cite the
// same method request even when several predecessor occurrences reached it.
type FolderMixedWitness struct {
	Source        acquisition.Result
	Partition     PartitionMathPrivate
	Graph         []graphkernel.Arc
	Contributions []rg.PairContribution
	// Parallel to Contributions. Request IDs join directly to each root's recorded
	// method expansions; sharing this index avoids multiplying support by paths.
	Predecessors []FolderOccurrencePredecessor
}
type FolderOccurrencePredecessor struct {
	RequestIDs      []string
	BindingRequests []string
	Range           graph.Range
}

// RootPartition recomputes the numerical witness on one admitted root. Reused
// request IDs establish membership but never multiply an occurrence's weight.
func (w *FolderMixedWitness) RootPartition(index int) (PartitionMathPrivate, error) {
	var zero PartitionMathPrivate
	if index < 0 || index >= len(w.Source.Targets) || len(w.Contributions) != len(w.Predecessors) {
		return zero, errors.New("invalid mixed target")
	}
	t := w.Source.Targets[index]
	if t.Admission != acquisition.Admitted || t.Resolution.Identity == nil {
		return zero, errors.New("mixed target not admitted")
	}
	nodes := map[string]bool{t.Resolution.Identity.ID: true}
	requests := map[string]bool{}
	for _, d := range []acquisition.DirectionResult{t.Outgoing, t.Incoming} {
		for _, layer := range d.Layers {
			for _, id := range layer.NodeIDs {
				nodes[id] = true
			}
		}
		for _, e := range d.Expansions {
			nodes[e.NodeID] = true
			for _, m := range e.Methods {
				if m.RequestID != "" {
					requests[m.RequestID] = true
				}
			}
		}
	}
	var rows []rg.PairContribution
	for i, pred := range w.Predecessors {
		for _, id := range pred.RequestIDs {
			if requests[id] {
				row := w.Contributions[i]
				rows = append(rows, row)
				nodes[row.From], nodes[row.To] = true, true
				break
			}
		}
	}
	ids := make([]string, 0, len(nodes))
	for id := range nodes {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	p, _, err := groupingNumericalProjectionPrivate(ids, rows)
	if err != nil {
		return zero, err
	}
	partition, failure := partitionMathWitness(p, w.Partition.Seed, nil)
	if failure != nil {
		return zero, fmt.Errorf("mixed root partition: %s", failure.Message)
	}
	return partition, nil
}
