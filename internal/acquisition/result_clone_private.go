package acquisition

import (
	"bytes"
	"maps"
	"slices"

	"lsp-trace/internal/graph"
)

// CloneMetadataPrivate returns a detached observation snapshot, including derived
// completion state. It performs no admission, serialization or authority upgrade.
// Request's existing immutable restrict-only declaration retains its owner-defined
// sharing contract; mutable selections, observations and derived reports detach.
func (r Result) CloneMetadataPrivate() Result {
	r.Request = r.Request.CloneMetadataPrivate()
	r.Graph = cloneResultGraph(r.Graph)
	r.Targets = cloneResultSlice(r.Targets, func(t TargetResult) TargetResult {
		t.Requested = t.Requested.CloneMetadataPrivate()
		t.Resolution.Identity = cloneMetadataPointer(t.Resolution.Identity)
		if t.Resolution.Identity != nil {
			*t.Resolution.Identity = cloneResultNode(*t.Resolution.Identity)
		}
		t.Resolution.Prepared = cloneMetadataPointer(t.Resolution.Prepared)
		if t.Resolution.Prepared != nil {
			t.Resolution.Prepared.Data = bytes.Clone(t.Resolution.Prepared.Data)
			t.Resolution.Prepared.Tags = slices.Clone(t.Resolution.Prepared.Tags)
		}
		t.Resolution.Position = cloneMetadataPointer(t.Resolution.Position)
		t.Resolution.RequestIDs = slices.Clone(t.Resolution.RequestIDs)
		t.Outgoing = cloneResultDirection(t.Outgoing)
		t.Incoming = cloneResultDirection(t.Incoming)
		t.Connection.Path.Nodes = slices.Clone(t.Connection.Path.Nodes)
		t.Connection.Path.GroupIDs = slices.Clone(t.Connection.Path.GroupIDs)
		t.Connection.Path.OccurrenceIDs = cloneResultSlice(t.Connection.Path.OccurrenceIDs, slices.Clone[[]string])
		return t
	})
	r.Requests = cloneResultSlice(r.Requests, func(x RequestRecord) RequestRecord {
		x.RetainedRefusal = cloneMetadataPointer(x.RetainedRefusal)
		x.Params = bytes.Clone(x.Params)
		x.Response = bytes.Clone(x.Response)
		return x
	})
	r.Supplies = cloneResultSlice(r.Supplies, Supply.CloneMetadataPrivate)
	r.References = cloneResultSlice(r.References, func(x ReferenceOccurrence) ReferenceOccurrence {
		x.BindingRequests = slices.Clone(x.BindingRequests)
		return x
	})
	r.DefinitionGaps = cloneResultSlice(r.DefinitionGaps, func(x DefinitionGap) DefinitionGap { x.BindingRequests = slices.Clone(x.BindingRequests); return x })
	r.Definitions = cloneResultSlice(r.Definitions, func(x graph.DefinitionOccurrence) graph.DefinitionOccurrence {
		x.BindingRequests = slices.Clone(x.BindingRequests)
		return x
	})
	r.EdgeObservations = cloneResultSlice(r.EdgeObservations, func(x EdgeObservation) EdgeObservation { x.CallSites = slices.Clone(x.CallSites); return x })
	r.Omissions = slices.Clone(r.Omissions)
	r.RequestCompletion = cloneMetadataPointer(r.RequestCompletion)
	if r.RequestCompletion != nil {
		c := r.RequestCompletion
		c.Targets = cloneResultSlice(c.Targets, func(t TargetCompletion) TargetCompletion {
			t.Outgoing = cloneResultCompletion(t.Outgoing)
			t.Incoming = cloneResultCompletion(t.Incoming)
			t.Blockers = slices.Clone(t.Blockers)
			return t
		})
		c.Blockers = slices.Clone(c.Blockers)
		c.DepthBoundaryIDs = slices.Clone(c.DepthBoundaryIDs)
	}
	return r
}

func cloneResultSlice[T any](in []T, clone func(T) T) []T {
	if in == nil {
		return nil
	}
	out := make([]T, len(in))
	for i, x := range in {
		out[i] = clone(x)
	}
	return out
}
func cloneResultDirection(d DirectionResult) DirectionResult {
	d.Expansions = cloneResultSlice(d.Expansions, func(e Expansion) Expansion {
		e.completionCandidates = cloneMetadataPointer(e.completionCandidates)
		e.completionCauses = slices.Clone(e.completionCauses)
		e.Methods = slices.Clone(e.Methods)
		return e
	})
	d.Layers = cloneResultLayers(d.Layers)
	d.FrontierIDs = slices.Clone(d.FrontierIDs)
	d.SuccessfulEmptyIDs = slices.Clone(d.SuccessfulEmptyIDs)
	d.IdentityOnlyTerminalIDs = slices.Clone(d.IdentityOnlyTerminalIDs)
	d.StartIDs = slices.Clone(d.StartIDs)
	return d
}
func cloneResultCompletion(d DirectionCompletion) DirectionCompletion {
	d.Blockers = slices.Clone(d.Blockers)
	d.Boundaries = slices.Clone(d.Boundaries)
	d.Observations = cloneResultSlice(d.Observations, func(o CompletionObservation) CompletionObservation {
		o.Candidates = cloneMetadataPointer(o.Candidates)
		return o
	})
	return d
}
func cloneResultNode(n graph.Node) graph.Node { n.Data = bytes.Clone(n.Data); return n }
func cloneResultEdges(in []graph.Edge) []graph.Edge {
	return cloneResultSlice(in, func(e graph.Edge) graph.Edge { e.CallSites = slices.Clone(e.CallSites); return e })
}
func cloneResultLayers(in []graph.SliceLayer) []graph.SliceLayer {
	return cloneResultSlice(in, func(l graph.SliceLayer) graph.SliceLayer { l.NodeIDs = slices.Clone(l.NodeIDs); return l })
}

// graph.Result contains public observation DTOs, including non-wire fields. Do
// not use its versioned JSON marshalers to copy them: those intentionally project.
func cloneResultGraph(g graph.Result) graph.Result {
	g.Invocation.EffectiveEnvironment = slices.Clone(g.Invocation.EffectiveEnvironment)
	g.Invocation.Server.Arguments = slices.Clone(g.Invocation.Server.Arguments)
	g.Invocation.Server.Environment = maps.Clone(g.Invocation.Server.Environment)
	g.Invocation.Seeds = slices.Clone(g.Invocation.Seeds)
	g.Targets = slices.Clone(g.Targets)
	g.Nodes = cloneResultSlice(g.Nodes, cloneResultNode)
	g.Edges = cloneResultEdges(g.Edges)
	g.Terminals = slices.Clone(g.Terminals)
	g.Frontier = slices.Clone(g.Frontier)
	g.Diagnostics = slices.Clone(g.Diagnostics)
	g.SiblingCandidates = cloneResultSlice(g.SiblingCandidates, func(s graph.SiblingCandidate) graph.SiblingCandidate {
		s.SeedLabels = slices.Clone(s.SeedLabels)
		s.Origin = cloneResultNode(s.Origin)
		s.Candidate = cloneResultNode(s.Candidate)
		s.Declaration = cloneMetadataPointer(s.Declaration)
		if s.Declaration != nil {
			*s.Declaration = cloneResultNode(*s.Declaration)
		}
		s.ProviderEvidence = slices.Clone(s.ProviderEvidence)
		s.LSPEvidence = slices.Clone(s.LSPEvidence)
		s.SourceDigests = slices.Clone(s.SourceDigests)
		return s
	})
	g.DispatchRelationships = cloneResultSlice(g.DispatchRelationships, func(d graph.DispatchRelationship) graph.DispatchRelationship {
		d.SeedLabels = slices.Clone(d.SeedLabels)
		d.Interface = cloneResultNode(d.Interface)
		d.Implementation = cloneResultNode(d.Implementation)
		return d
	})
	g.Seeds = cloneResultSlice(g.Seeds, func(s graph.SeedResult) graph.SeedResult {
		s.PreparedTargetIDs = slices.Clone(s.PreparedTargetIDs)
		s.ReachedNodeIDs = slices.Clone(s.ReachedNodeIDs)
		s.ReachedRelationIDs = slices.Clone(s.ReachedRelationIDs)
		s.ReachedEdges = cloneResultEdges(s.ReachedEdges)
		s.Failure = cloneMetadataPointer(s.Failure)
		return s
	})
	g.Slice = cloneMetadataPointer(g.Slice)
	if s := g.Slice; s != nil {
		s.StartingNodeIDs = slices.Clone(s.StartingNodeIDs)
		s.Layers = cloneResultLayers(s.Layers)
		s.FrontierNodeIDs = slices.Clone(s.FrontierNodeIDs)
		s.OutgoingTerminalNodeIDs = slices.Clone(s.OutgoingTerminalNodeIDs)
		s.UpwardStartNodeIDs = slices.Clone(s.UpwardStartNodeIDs)
		s.OutgoingRelationIDs = slices.Clone(s.OutgoingRelationIDs)
		s.Preparation = cloneMetadataPointer(s.Preparation)
		if s.Preparation != nil {
			s.Preparation.Dispositions = cloneResultSlice(s.Preparation.Dispositions, func(d graph.SlicePreparationDisposition) graph.SlicePreparationDisposition {
				d.PreparedItemIDs = slices.Clone(d.PreparedItemIDs)
				return d
			})
		}
	}
	return g
}
