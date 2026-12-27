package inventory

import (
	context "context"
	json "encoding/json"
	fmt "fmt"
	ac "lsp-trace/internal/acquisition"
	fileuri "lsp-trace/internal/fileuri"
	graph "lsp-trace/internal/graph"
	sourceobject "lsp-trace/internal/sourceobject"
	url "net/url"
	filepath "path/filepath"
	sort "sort"
	strings "strings"
)

// DiscoveryRequest selects retained graph identities, not provider names or
// inferred features. Name is exact and case-sensitive. File is an exact URI or
// workspace-relative slash path. Position is zero-based in PositionEncoding,
// requires File, and must fall in the retained range (half-open except points).
// Empty Name enumerates all identities, optionally restricted by File/Position.
type DiscoveryRequest struct {
	Name     string
	File     string
	Position *graph.Position `json:",omitempty"`
	Page     PageRequest
}

// RelationsRequest selects one explicitly named evidence kind. Kind is graph or
// observations; Direction is incoming, outgoing or both. NodeIDs is a nonempty
// set of exact Discovery identities, never a list of names. Duplicate IDs are
// normalized away. Page.Size is navigation only; there is no truncation cap.
type RelationsRequest struct {
	NodeIDs   []string
	Direction string
	Kind      string
	Page      PageRequest
}

// RelationshipSymbol is a reader-owned, self-contained identity/location view.
// NodeID is empty for a provider-reported endpoint not bound by this projection.
// A retained source reference is metadata, NOT a source-content or analyzed-
// version verification. Raw opaque provider data stays in Observation.RawEntry.
type RelationshipSymbol struct {
	NodeID         string `json:",omitempty"`
	Name           string
	Kind           int
	Detail         string `json:",omitempty"`
	URI            string
	Range          graph.Range
	SelectionRange graph.Range
	SourceBinding  string
	Source         *sourceobject.Identity `json:",omitempty"`
}

type DiscoveryView struct {
	Availability     string
	Reason           string `json:",omitempty"`
	PositionEncoding string
	Matches          int
	Ambiguous        bool
	Candidates       []RelationshipSymbol
	Qualification    string
}

// RetainedCallRelation preserves one edge, including its occurrence ordinal in
// the retained graph. Similar displayed endpoints never coalesce distinct rows.
type RetainedCallRelation struct {
	RelationID        string
	OccurrenceOrdinal int
	ExecutionBundleID string `json:",omitempty"`
	Caller            RelationshipSymbol
	Callee            RelationshipSymbol
	CallSites         []graph.Range
	SiteURI           string
	Evidence          []RelationEvidence
	Qualification     string
}

type RelationEvidence struct {
	ExecutionID string
	CallSites   []graph.Range
}

type RelationshipRow struct {
	Kind        string
	Graph       *RetainedCallRelation    `json:",omitempty"`
	Observation *ProviderCallObservation `json:",omitempty"`
}

type RelationsView struct {
	Availability     string
	Reason           string `json:",omitempty"`
	Kind             string
	Direction        string
	PositionEncoding string
	Selected         []RelationshipSymbol
	Rows             []RelationshipRow
	Summary          RelationshipSummary
	Qualification    string
}

// Counts cover all matching rows/uses, not the current page or the repository.
// Existing View.Coverage remains the run-wide source accounting denominator.
type RelationshipSummary struct {
	Denominator   string
	SelectedNodes int
	MatchingRows  int
	Directions    []RelationshipDirectionSummary
}

type RelationshipDirectionSummary struct {
	Node                 RelationshipSymbol
	Direction            string
	State                string
	RetainedRelations    int
	OperationUses        int
	LocalUses            int
	UniqueExecutions     int
	ObservationEntries   int // Original entries counted once per execution in this node/direction.
	ObservedNonemptyUses int
	SuccessfulEmptyUses  int
	UnavailableUses      int
	PartialUses          int
	UnknownUses          int
	Uses                 []RelationshipUse
	Expansions           []RelationshipExpansion
}

type RelationshipUse struct {
	ExecutionID     string
	UseID           string
	TargetID        string
	Kind            string // OPERATION or LOCAL; no synthetic execution is created for a local use.
	Ordinal         int
	Disposition     string
	Method          string
	State           string
	Outcome         string
	Reason          string `json:",omitempty"`
	CaptureComplete bool
	EntryCount      *int `json:",omitempty"`
}

type RelationshipExpansion struct {
	TargetID    string
	Depth       int
	Status      string
	Reason      string `json:",omitempty"`
	ExecutionID string `json:",omitempty"`
	Cached      bool
	Methods     []RelationshipMethod
}

type RelationshipMethod struct {
	Method      string
	ExecutionID string
	Status      string
	Reason      string `json:",omitempty"`
}

const relationshipQualification = "Retained provider result-payload evidence only; not runtime execution, source verification, native wire custody, authenticated authority, feature identity or repository completeness. Absence of a retained edge is not absence of a call."

func relationshipSymbol(n graph.Node, members map[string]ReferenceMember) RelationshipSymbol {
	s := RelationshipSymbol{NodeID: n.ID, Name: n.Name, Kind: n.Kind, Detail: n.Detail, URI: n.URI, Range: n.Range, SelectionRange: n.SelectionRange, SourceBinding: "UNKNOWN"}
	if m, ok := members[n.ID]; ok && m.Source != nil {
		id := *m.Source
		s.Source = &id
		s.SourceBinding = "RETAINED_MEMBER_REFERENCE_CONTENT_UNVERIFIED"
	}
	return s
}

func relationshipMembers(ref *SourceReference) map[string]ReferenceMember {
	out := map[string]ReferenceMember{}
	if ref != nil {
		for _, m := range ref.Members {
			out[m.ID] = m
		}
	}
	return out
}

func validateDiscovery(q DiscoveryRequest) error {
	if q.Page.Size < 0 || q.Position != nil && q.File == "" {
		return ErrInvalid
	}
	return nil
}

func normalizeRelations(q RelationsRequest) (RelationsRequest, error) {
	if q.Page.Size < 0 || len(q.NodeIDs) == 0 {
		return q, ErrInvalid
	}
	switch q.Direction {
	case "incoming", "outgoing", "both":
	default:
		return q, ErrInvalid
	}
	switch q.Kind {
	case "graph", "observations":
	default:
		return q, ErrInvalid
	}
	seen := map[string]bool{}
	ids := make([]string, 0, len(q.NodeIDs))
	for _, id := range q.NodeIDs {
		if id == "" {
			return q, ErrInvalid
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	q.NodeIDs = ids
	return q, nil
}

func relationshipPage(p PageRequest, revision, mode string, selection any, total int) (int, int, *PageInfo, error) {
	raw, err := json.Marshal(struct {
		Revision, Mode string
		Selection      any
	}{revision, mode, selection})
	if err != nil {
		return 0, 0, nil, err
	}
	// A common kind yields ErrStale for cross-mode/selection tokens. The digest
	// binds the run-state revision and complete normalized selection, not page size.
	return pageWindow(p, "relationships", digest(raw), total)
}

func discoveryView(ctx context.Context, revision string, p ac.MixedExecutionResult, ref *SourceReference, workspace, encoding string, q DiscoveryRequest) (*DiscoveryView, *PageInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if err := validateDiscovery(q); err != nil {
		return nil, nil, err
	}
	v := &DiscoveryView{Availability: "AVAILABLE", PositionEncoding: encoding, Candidates: []RelationshipSymbol{}, Qualification: relationshipQualification}
	members := relationshipMembers(ref)
	for _, n := range p.Graph.Nodes {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		if q.Name != "" && n.Name != q.Name {
			continue
		}
		if q.File != "" && !relationshipFileMatches(n.URI, workspace, q.File) {
			continue
		}
		if q.Position != nil && !relationshipContains(n.Range, *q.Position) {
			continue
		}
		v.Candidates = append(v.Candidates, relationshipSymbol(n, members))
	}
	sort.Slice(v.Candidates, func(i, j int) bool { return v.Candidates[i].NodeID < v.Candidates[j].NodeID })
	v.Matches = len(v.Candidates)
	v.Ambiguous = v.Matches > 1
	key := q
	key.Page = PageRequest{}
	start, end, page, err := relationshipPage(q.Page, revision, "discovery", key, v.Matches)
	if err != nil {
		return nil, nil, err
	}
	v.Candidates = v.Candidates[start:end]
	return v, page, nil
}

func relationshipFileMatches(uri, workspace, file string) bool {
	if file == uri {
		return true
	}
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" || u.Host != "" {
		return false
	}
	// No workspace access: only compare retained URI and metadata path strings.
	if filepath.IsAbs(file) {
		return filepath.Clean(filepath.FromSlash(u.Path)) == filepath.Clean(file)
	}
	rel, err := fileuri.RetainedRelative(workspace, uri)
	return err == nil && rel == file
}

func relationshipContains(r graph.Range, p graph.Position) bool {
	less := func(a, b graph.Position) bool {
		return a.Line < b.Line || a.Line == b.Line && a.Character < b.Character
	}
	return !less(p, r.Start) && (less(p, r.End) || r.Start == r.End && p == r.Start)
}

func relationshipDirections(direction string) []string {
	if direction == "both" {
		return []string{"incoming", "outgoing"}
	}
	return []string{direction}
}

func relationshipIncident(e graph.Edge, id, direction string) bool {
	return direction == "incoming" && e.CalleeNodeID == id || direction == "outgoing" && e.CallerNodeID == id
}

func relationsView(ctx context.Context, revision string, p ac.MixedExecutionResult, ref *SourceReference, raw map[string]json.RawMessage, encoding string, q RelationsRequest) (*RelationsView, *PageInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	q, err := normalizeRelations(q)
	if err != nil {
		return nil, nil, err
	}
	members := relationshipMembers(ref)
	nodes := map[string]RelationshipSymbol{}
	for _, n := range p.Graph.Nodes {
		nodes[n.ID] = relationshipSymbol(n, members)
	}
	v := &RelationsView{Availability: "AVAILABLE", Kind: q.Kind, Direction: q.Direction, PositionEncoding: encoding, Selected: []RelationshipSymbol{}, Rows: []RelationshipRow{}, Qualification: relationshipQualification}
	selected := map[string]bool{}
	for _, id := range q.NodeIDs {
		s, ok := nodes[id]
		if !ok {
			return nil, nil, fmt.Errorf("%w: unknown relationship NodeID %q", ErrInvalid, id)
		}
		selected[id] = true
		v.Selected = append(v.Selected, s)
	}
	directions := relationshipDirections(q.Direction)
	v.Summary = RelationshipSummary{Denominator: "MatchingRows counts distinct retained rows across the full selection (observations: execution ID x original entry ordinal). Direction summaries attribute each execution once per node/direction; their counts are not additive across nodes. Operation uses and unique execution IDs are distinct. Counts are not page-local or repository-wide. Run-wide accounting is View.Coverage.", SelectedNodes: len(q.NodeIDs), Directions: []RelationshipDirectionSummary{}}
	for _, id := range q.NodeIDs {
		for _, direction := range directions {
			if err := ctx.Err(); err != nil {
				return nil, nil, err
			}
			s, err := relationshipDirection(ctx, p, nodes[id], direction)
			if err != nil {
				return nil, nil, err
			}
			v.Summary.Directions = append(v.Summary.Directions, s)
		}
	}
	if q.Kind == "graph" {
		evidence := map[string][]RelationEvidence{}
		for _, o := range p.EdgeObservations {
			evidence[o.RelationID] = append(evidence[o.RelationID], RelationEvidence{ExecutionID: o.RequestID, CallSites: o.CallSites})
		}
		for ordinal, e := range p.Graph.Edges {
			if err := ctx.Err(); err != nil {
				return nil, nil, err
			}
			match := false
			for _, direction := range directions {
				if direction == "incoming" && selected[e.CalleeNodeID] || direction == "outgoing" && selected[e.CallerNodeID] {
					match = true
				}
			}
			if !match {
				continue
			}
			caller, cok := nodes[e.CallerNodeID]
			callee, tok := nodes[e.CalleeNodeID]
			if !cok || !tok {
				return nil, nil, ErrInvalid
			}
			sites := append([]graph.Range{}, e.CallSites...)
			row := &RetainedCallRelation{RelationID: e.RelationID, OccurrenceOrdinal: ordinal, ExecutionBundleID: e.ExecutionBundleID, Caller: caller, Callee: callee, CallSites: sites, SiteURI: caller.URI, Evidence: append([]RelationEvidence{}, evidence[e.RelationID]...), Qualification: relationshipQualification}
			v.Rows = append(v.Rows, RelationshipRow{Kind: "retained_graph_relation", Graph: row})
		}
		sort.SliceStable(v.Rows, func(i, j int) bool { return v.Rows[i].Graph.RelationID < v.Rows[j].Graph.RelationID })
	} else {
		// Gather all selected consumers before projecting or paging. Never require
		// the ISSUED consumer to be selected; REUSED uses carry the same evidence.
		type executionGroup struct {
			event     ac.OperationEvent
			consumers []RelationshipConsumer
		}
		groups := map[string]*executionGroup{}
		var executionIDs []string
		for ordinal, e := range p.Operations {
			if err := ctx.Err(); err != nil {
				return nil, nil, err
			}
			direction := relationshipCallDirection(e.Scheduled.Method)
			if !selected[e.Scheduled.NodeID] || direction == "" || q.Direction != "both" && q.Direction != direction {
				continue
			}
			id := e.Result.Binding.ExecutionID
			if id == "" {
				continue
			} // Unbound/refused uses remain in summaries only.
			g := groups[id]
			if g == nil {
				g = &executionGroup{event: e}
				groups[id] = g
				executionIDs = append(executionIDs, id)
			}
			state, count := relationshipOperationState(e)
			// A failed/absent use must not mask a selected observation-bearing use.
			if count != nil && *count > 0 {
				g.event = e
			}
			g.consumers = append(g.consumers, RelationshipConsumer{UseID: e.Result.Binding.UseID, OperationOrdinal: ordinal, TargetID: e.Scheduled.TargetID, Method: e.Scheduled.Method, Disposition: string(e.Result.Binding.Disposition), State: state, Query: nodes[e.Scheduled.NodeID]})
		}
		sort.Strings(executionIDs)
		for _, id := range executionIDs {
			if err := ctx.Err(); err != nil {
				return nil, nil, err
			}
			g := groups[id]
			rows, err := relationshipObservations(g.event, g.consumers, raw[id])
			if err != nil {
				return nil, nil, err
			}
			v.Rows = append(v.Rows, rows...)
		}
	}
	v.Summary.MatchingRows = len(v.Rows)
	key := q
	key.Page = PageRequest{}
	start, end, page, err := relationshipPage(q.Page, revision, "relations", key, len(v.Rows))
	if err != nil {
		return nil, nil, err
	}
	v.Rows = v.Rows[start:end]
	return v, page, nil
}

// readRelationships is called only after fresh global reference replay. It performs
// no provider, grouping, source-range or source-body work.
func (r *referenceReader) readRelationships(state snapshot, selection Selection, v *View) error {
	revisionRaw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	revision := digest(revisionRaw)
	p := r.evidence.Projection()
	if selection.Discovery != nil {
		v.Discovery, v.Page, err = discoveryView(r.ctx, revision, p, state.Batch.Reference, r.ref.Workspace, r.encoding, *selection.Discovery)
	} else {
		var observations map[string]json.RawMessage
		// Only observation rows need original entry tokens. Graph rows and
		// direction summaries use the typed projection without another view.
		if selection.Relations.Kind == "observations" {
			native, e := r.evidence.View()
			if e != nil {
				return e
			}
			observations = map[string]json.RawMessage{}
			for _, o := range native.Observations {
				if strings.HasPrefix(o.Method, "callHierarchy/") {
					observations[o.ID] = json.RawMessage(o.Result)
				}
			}
		}
		v.Relations, v.Page, err = relationsView(r.ctx, revision, p, state.Batch.Reference, observations, r.encoding, *selection.Relations)
	}
	if err == nil && r.evidence.Failure() != "" {
		const reason = "Partial retained observations; global replay did not complete. No completeness or successful absence is established."
		if v.Discovery != nil {
			v.Discovery.Availability, v.Discovery.Reason = "PARTIAL", reason
		}
		if v.Relations != nil {
			v.Relations.Availability, v.Relations.Reason = "PARTIAL", reason
		}
	}
	return err
}

func unavailableRelationships(state snapshot, selection Selection, v *View) error {
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	reason := "This carrier has no supported provider-reference relationship projection; no fallback or reconstruction was attempted."
	if selection.Discovery != nil {
		q := *selection.Discovery
		if err := validateDiscovery(q); err != nil {
			return err
		}
		key := q
		key.Page = PageRequest{}
		_, _, v.Page, err = relationshipPage(q.Page, digest(raw), "discovery", key, 0)
		v.Discovery = &DiscoveryView{Availability: "UNAVAILABLE", Reason: reason, Candidates: []RelationshipSymbol{}, Qualification: relationshipQualification}
	} else {
		q, e := normalizeRelations(*selection.Relations)
		if e != nil {
			return e
		}
		key := q
		key.Page = PageRequest{}
		_, _, v.Page, err = relationshipPage(q.Page, digest(raw), "relations", key, 0)
		v.Relations = &RelationsView{Availability: "UNAVAILABLE", Reason: reason, Kind: q.Kind, Direction: q.Direction, Selected: []RelationshipSymbol{}, Rows: []RelationshipRow{}, Qualification: relationshipQualification}
	}
	return err
}
