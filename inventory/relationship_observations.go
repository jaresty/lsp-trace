package inventory

import (
	bytes "bytes"
	context "context"
	json "encoding/json"
	ac "lsp-trace/internal/acquisition"
	graph "lsp-trace/internal/graph"
	lsp "lsp-trace/internal/lsp"
)

// ProviderCallObservation is one original entry of one retained execution.
// Consumers attributes every matching selected operation use, in operation order;
// reuse does not repeat entries. Execution IDs are unique within validated evidence.
// Query and Endpoint are provider-reported items, not inferred graph identities.
// Incoming reports Endpoint calling Query; outgoing reports Query calling Endpoint.
// RawEntry retains the original JSON entry, including opaque endpoint data.
type ProviderCallObservation struct {
	ExecutionID     string
	Consumers       []RelationshipConsumer
	Method          string
	Direction       string
	Query           RelationshipSymbol
	Endpoint        RelationshipSymbol
	EntryOrdinal    int
	Sites           []RelationshipSite
	RawEntry        json.RawMessage
	RelationBinding string
	Qualification   string
}

// RelationshipConsumer is selected use attribution, not another observation.
// Query is the exact selected graph node; it does not prove provider item binding.
type RelationshipConsumer struct {
	UseID            string
	OperationOrdinal int
	TargetID         string
	Method           string
	Disposition      string
	State            string
	Query            RelationshipSymbol
}

type RelationshipSite struct {
	Ordinal int
	URI     string
	Range   graph.Range
}

func relationshipCallDirection(method string) string {
	switch method {
	case "callHierarchy/incomingCalls":
		return "incoming"
	case "callHierarchy/outgoingCalls":
		return "outgoing"
	}
	return ""
}

func relationshipOperationState(e ac.OperationEvent) (string, *int) {
	var count *int
	switch e.Scheduled.Method {
	case "callHierarchy/incomingCalls":
		if e.Result.Value.Incoming != nil {
			n := len(*e.Result.Value.Incoming)
			count = &n
		}
	case "callHierarchy/outgoingCalls":
		if e.Result.Value.Outgoing != nil {
			n := len(*e.Result.Value.Outgoing)
			count = &n
		}
	}
	if e.Result.Binding.Disposition == ac.OperationRefused {
		return "UNAVAILABLE", nil
	}
	if e.Result.Outcome != "SUCCESS" {
		if count != nil && *count > 0 {
			return "PARTIAL", count
		}
		return "UNAVAILABLE", nil
	}
	if !e.Result.CaptureComplete {
		return "PARTIAL", count
	}
	if count == nil {
		return "UNKNOWN", nil
	}
	if *count == 0 {
		return "SUCCESSFUL_EMPTY", count
	}
	return "OBSERVED_NONEMPTY", count
}

func relationshipRange(r lsp.Range) graph.Range {
	return graph.Range{Start: graph.Position(r.Start), End: graph.Position(r.End)}
}

func reportedRelationshipSymbol(item lsp.CallHierarchyItem) RelationshipSymbol {
	return RelationshipSymbol{Name: item.Name, Kind: item.Kind, Detail: item.Detail, URI: item.URI, Range: relationshipRange(item.Range), SelectionRange: relationshipRange(item.SelectionRange), SourceBinding: "UNKNOWN"}
}

func relationshipObservations(e ac.OperationEvent, consumers []RelationshipConsumer, raw json.RawMessage) ([]RelationshipRow, error) {
	rows := []RelationshipRow{}
	_, count := relationshipOperationState(e)
	if count == nil || *count == 0 {
		return rows, nil
	}
	// Raw entry ordinals refer to the original result, never marshaled typed DTOs.
	// Global reference validation already checks this payload against execution.
	var entries []json.RawMessage
	if json.Unmarshal(raw, &entries) != nil || len(entries) != *count {
		return nil, ErrInvalid
	}
	if e.Result.Binding.ExecutionID == "" {
		return nil, ErrInvalid
	}
	var params struct {
		Item lsp.CallHierarchyItem `json:"item"`
	}
	if err := json.Unmarshal(e.Scheduled.Params, &params); err != nil {
		return nil, ErrInvalid
	}
	query := reportedRelationshipSymbol(params.Item)
	direction := relationshipCallDirection(e.Scheduled.Method)
	for i, entry := range entries {
		var endpoint RelationshipSymbol
		var ranges []lsp.Range
		if direction == "incoming" {
			call := (*e.Result.Value.Incoming)[i]
			endpoint = reportedRelationshipSymbol(call.From)
			ranges = call.FromRanges
		} else if direction == "outgoing" {
			call := (*e.Result.Value.Outgoing)[i]
			endpoint = reportedRelationshipSymbol(call.To)
			ranges = call.FromRanges
		} else {
			return nil, ErrInvalid
		}
		uri := query.URI
		if direction == "incoming" {
			uri = endpoint.URI
		}
		sites := make([]RelationshipSite, 0, len(ranges))
		for j, r := range ranges {
			sites = append(sites, RelationshipSite{Ordinal: j, URI: uri, Range: relationshipRange(r)})
		}
		o := &ProviderCallObservation{ExecutionID: e.Result.Binding.ExecutionID, Consumers: append([]RelationshipConsumer{}, consumers...), Method: e.Scheduled.Method, Direction: direction, Query: query, Endpoint: endpoint, EntryOrdinal: i, Sites: sites, RawEntry: bytes.Clone(entry), RelationBinding: "UNKNOWN", Qualification: relationshipQualification + " Reported endpoint and entry-to-graph binding are unknown; matching display fields do not establish binding. Entry/site ordinals are zero-based; repeated sites are retained."}
		rows = append(rows, RelationshipRow{Kind: "provider_observation", Observation: o})
	}
	return rows, nil
}

func relationshipDirection(ctx context.Context, p ac.MixedExecutionResult, node RelationshipSymbol, direction string) (RelationshipDirectionSummary, error) {
	s := RelationshipDirectionSummary{Node: node, Direction: direction, State: "UNKNOWN", Uses: []RelationshipUse{}, Expansions: []RelationshipExpansion{}}
	executions := map[string]bool{}
	countedEntries := map[string]bool{}
	operations := map[string]ac.OperationEvent{}
	for _, e := range p.Graph.Edges {
		if relationshipIncident(e, node.NodeID, direction) {
			s.RetainedRelations++
		}
	}
	for ordinal, e := range p.Operations {
		if err := ctx.Err(); err != nil {
			return s, err
		}
		operations[e.Result.Binding.ExecutionID] = e
		if e.Scheduled.NodeID != node.NodeID || relationshipCallDirection(e.Scheduled.Method) != direction {
			continue
		}
		state, count := relationshipOperationState(e)
		s.OperationUses++
		if e.Result.Binding.ExecutionID != "" {
			executions[e.Result.Binding.ExecutionID] = true
		}
		id := e.Result.Binding.ExecutionID
		if count != nil && *count > 0 && id != "" && !countedEntries[id] {
			s.ObservationEntries += *count
			countedEntries[id] = true
		}
		switch state {
		case "OBSERVED_NONEMPTY":
			s.ObservedNonemptyUses++
		case "SUCCESSFUL_EMPTY":
			s.SuccessfulEmptyUses++
		case "UNAVAILABLE":
			s.UnavailableUses++
		case "PARTIAL":
			s.PartialUses++
		default:
			s.UnknownUses++
		}
		s.Uses = append(s.Uses, RelationshipUse{ExecutionID: e.Result.Binding.ExecutionID, UseID: e.Result.Binding.UseID, TargetID: e.Scheduled.TargetID, Kind: "OPERATION", Ordinal: ordinal, Disposition: string(e.Result.Binding.Disposition), Method: e.Scheduled.Method, State: state, Outcome: e.Result.Outcome, Reason: e.Result.Reason, CaptureComplete: e.Result.CaptureComplete, EntryCount: count})
	}
	// Local cache consumers remain separately attributed uses. Do not synthesize
	// another operation or raw-entry occurrence for them. Unknown links stay unknown.
	for ordinal, l := range p.LocalUses {
		if l.Use.NodeID != node.NodeID {
			continue
		}
		e, ok := operations[l.Binding.ExecutionID]
		method := ""
		if ok {
			method = e.Scheduled.Method
		}
		if relationshipCallDirection(method) != direction {
			continue
		}
		s.LocalUses++
		if l.Binding.ExecutionID != "" {
			executions[l.Binding.ExecutionID] = true
		}
		s.Uses = append(s.Uses, RelationshipUse{ExecutionID: l.Binding.ExecutionID, UseID: l.Binding.UseID, TargetID: l.Use.TargetID, Kind: "LOCAL", Ordinal: ordinal, Disposition: string(l.Binding.Disposition), Method: method, State: "UNKNOWN", Reason: "Local consumer use; not another provider observation"})
	}
	s.UniqueExecutions = len(executions)
	partial, frontier, unavailable := false, false, false
	for _, t := range p.Targets {
		d := t.Incoming
		if direction == "outgoing" {
			d = t.Outgoing
		}
		for _, id := range d.FrontierIDs {
			if id == node.NodeID {
				frontier = true
			}
		}
		for _, e := range d.Expansions {
			if e.NodeID != node.NodeID {
				continue
			}
			x := RelationshipExpansion{TargetID: t.Requested.ID, Depth: e.Depth, Status: string(e.Status), Reason: e.Reason, ExecutionID: e.RequestID, Cached: e.Cached, Methods: []RelationshipMethod{}}
			for _, m := range e.Methods {
				x.Methods = append(x.Methods, RelationshipMethod{Method: m.Method, ExecutionID: m.RequestID, Status: string(m.Status), Reason: m.Reason})
			}
			s.Expansions = append(s.Expansions, x)
			if e.Status == ac.Partial {
				partial = true
			}
			if e.Status == ac.Frontier {
				frontier = true
			}
			switch e.Status {
			case ac.Unavailable, ac.Failed, ac.Canceled, ac.TimedOut, ac.Unsupported, ac.BudgetBlocked:
				unavailable = true
			}
		}
	}
	// State qualifies the selected direction; detailed method and expansion
	// outcomes remain visible instead of pretending that one scalar is completeness.
	switch {
	case partial || s.PartialUses > 0 || (unavailable || s.UnavailableUses > 0) && s.ObservedNonemptyUses+s.SuccessfulEmptyUses > 0:
		s.State = "PARTIAL"
	case frontier:
		s.State = "FRONTIER"
	case s.UnknownUses > 0:
		s.State = "UNKNOWN"
	case unavailable || s.UnavailableUses > 0:
		s.State = "UNAVAILABLE"
	case s.ObservedNonemptyUses > 0:
		s.State = "OBSERVED_NONEMPTY"
	case s.SuccessfulEmptyUses > 0:
		s.State = "SUCCESSFUL_EMPTY"
	}
	return s, nil
}
