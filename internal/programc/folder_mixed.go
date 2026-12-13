package programc

import (
	"errors"
	"fmt"
	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/graphkernel"
	rg "lsp-trace/internal/referencegrouping"
	"lsp-trace/sessionruntime"
	"sort"
)

// FolderMixedWitness is a local numerical witness, not a V5 receipt or feature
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

// PartitionFolderMixed accepts the released window, not caller-authored nodes
// or edges. Each bound D/R ordinal contributes once, irrespective of how many
// roots reused its query. Each native CALLS site contributes once per admitted
// relation, retaining all its independent observations in Source.
func PartitionFolderMixed(owner sessionruntime.PrivateDiscoveryOwnedMethods, seed uint64) (FolderMixedWitness, error) {
	var w FolderMixedWitness
	r, ok := owner.TakeFolderMixed()
	if !ok || r.Policy != acquisition.MixedRelationPolicy {
		return w, errors.New("completed mixed source required")
	}
	if e := acquisition.ValidateResultWithSymbolOwner(r, owner.SymbolOriginal); e != nil {
		return w, e
	}
	if len(r.Graph.Nodes) > rg.EvaluationMaxNodesPrivate {
		return w, errors.New("mixed node bound")
	}
	ids := make([]string, 0, len(r.Graph.Nodes))
	for _, n := range r.Graph.Nodes {
		ids = append(ids, n.ID)
	}
	sort.Strings(ids)
	var rows []rg.PairContribution
	add := func(kind, from, to, key string, ord int, pred FolderOccurrencePredecessor) error {
		if len(rows) >= rg.EvaluationMaxOccurrencesPrivate {
			return errors.New("mixed occurrence bound")
		}
		if len(pred.RequestIDs) == 0 {
			return errors.New("missing occurrence predecessor")
		}
		w.Predecessors = append(w.Predecessors, pred)
		rows = append(rows, rg.PairContribution{Kind: kind, From: from, To: to, OccurrenceIdentity: fmt.Sprintf("%s:%s:%d", kind, key, ord), Weight: rg.Rational{Numerator: 1, Denominator: 1}})
		return nil
	}
	type site struct {
		id string
		r  graph.Range
	}
	supported := map[site][]string{}
	for _, o := range r.EdgeObservations {
		for _, p := range o.CallSites {
			k := site{o.RelationID, p}
			supported[k] = append(supported[k], o.RequestID)
		}
	}
	for _, e := range r.Graph.Edges {
		for i, p := range e.CallSites {
			requests := supported[site{e.RelationID, p}]
			if len(requests) == 0 {
				return w, errors.New("missing CALLS predecessor")
			}
			if err := add("CALLS", e.CallerNodeID, e.CalleeNodeID, e.RelationID, i, FolderOccurrencePredecessor{RequestIDs: requests, Range: p}); err != nil {
				return w, err
			}
		}
	}
	for _, d := range r.Definitions {
		if err := add("RESOLVES_TO_DEFINITION", d.SourceNodeID, d.TargetNodeID, d.RequestID, d.Ordinal, FolderOccurrencePredecessor{RequestIDs: []string{d.RequestID}, BindingRequests: d.BindingRequests, Range: d.SelectionRange}); err != nil {
			return w, err
		}
	}
	for _, ref := range r.References {
		if ref.BoundSourceNodeID != "" {
			if err := add("REFERENCES_SYMBOL", ref.BoundSourceNodeID, ref.TargetNodeID, ref.RequestID, ref.Ordinal, FolderOccurrencePredecessor{RequestIDs: []string{ref.RequestID}, BindingRequests: ref.BindingRequests, Range: ref.SourceRange}); err != nil {
				return w, err
			}
		}
	}
	p, _, err := groupingNumericalProjectionPrivate(ids, rows)
	if err != nil {
		return w, err
	}
	partition, failure := partitionMathWitness(p, seed, &w.Graph)
	if failure != nil {
		return FolderMixedWitness{}, fmt.Errorf("folder partition: %s", failure.Message)
	}
	w.Source = r
	w.Partition = partition
	w.Contributions = rows
	return w, nil
}
