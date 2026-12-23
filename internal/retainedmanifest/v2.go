package retainedmanifest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"reflect"
	"strings"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceobject"
	"lsp-trace/internal/strictjson"
)

const (
	VersionV2             = "lsp-trace.native-retained-manifest.v1"
	SchemaIDV2            = "https://jaresty.github.io/lsp-trace/schemas/" + VersionV2 + ".schema.json"
	MixedParentPrefix     = "native-acquisition-v1-"
	MixedPolicyV2         = "EXACT_NATIVE_RECORD_DERIVED_SELECTORS"
	NativeRecordNamespace = "NATIVE_RECORD"
	MetadataOnlyV2        = "REFERENCE_METADATA_BOUND; SEMANTIC_AND_CONTENT_VALIDATION_DEFERRED"
)

// ParentReferenceV2 selects an immutable object only within the host-owned root
// and fixed MixedParentPrefix. It is not a path, root or import capability.
type ParentReferenceV2 struct {
	SchemaID string                   `json:"schema_id"`
	Object   publication.StoredObject `json:"object"`
}
type NamespaceV2 struct {
	Name       string `json:"name"`
	SchemaID   string `json:"schema_id"`
	Digest     string `json:"digest"`
	ByteLength uint64 `json:"byte_length"`
}
type PointerV2 struct {
	Namespace string `json:"namespace"`
	Pointer   string `json:"pointer"`
}

// ObservationV2 never embeds source, canonical receipt or notification bytes.
// Source is nil when identity is unknown, not the identity of an empty file.
type ObservationV2 struct {
	SupplyStatus    string                 `json:"supply_status"`
	StorageClass    string                 `json:"storage_class"`
	ID              string                 `json:"id"`
	Location        PointerV2              `json:"location"`
	RequestID       string                 `json:"request_id"`
	ReceiptID       string                 `json:"receipt_id"`
	URI             string                 `json:"uri"`
	Classification  string                 `json:"classification"`
	Status          string                 `json:"status"`
	AnalyzedVersion string                 `json:"analyzed_version"`
	Source          *sourceobject.Identity `json:"source,omitempty"`
	SessionID       string                 `json:"session_id"`
	Generation      uint64                 `json:"generation"`
	DocumentVersion *int64                 `json:"document_version,omitempty"`
	Method          string                 `json:"method"`
}

// BindingV2 is a typed occurrence/range, not a reinterpretation of D/R as CALLS.
// Candidates includes every observation for its URI, even unavailable ones.
type MixedBindingV2 struct {
	ID                string       `json:"id"`
	Location          PointerV2    `json:"location"`
	Kind              string       `json:"kind"`
	Role              string       `json:"role"`
	RangeRole         string       `json:"range_role"`
	RelationID        string       `json:"relation_id"`
	RequestID         string       `json:"request_id"`
	Ordinal           int          `json:"ordinal"`
	SourceNodeID      string       `json:"source_node_id"`
	TargetNodeID      string       `json:"target_node_id"`
	BoundSourceNodeID string       `json:"bound_source_node_id"`
	BindingRequests   []string     `json:"binding_requests"`
	URI               string       `json:"uri"`
	Range             *graph.Range `json:"range,omitempty"`
	Candidates        []string     `json:"candidates"`
	Availability      string       `json:"availability"`
	Gap               string       `json:"gap"`
}

// CensusBindingV2 retains the original URI-level attribution without pretending
// that it proves a request-to-analyzed-version association.
type CensusBindingV2 struct {
	Location     PointerV2 `json:"location"`
	URI          string    `json:"uri"`
	Attribution  string    `json:"attribution"`
	AnchorStatus string    `json:"anchor_status"`
	ReceiptIDs   []string  `json:"receipt_ids"`
}
type OutcomeV2 struct {
	TargetID              string    `json:"target_id"`
	Declaration           string    `json:"declaration"`
	Attempted             *bool     `json:"attempted,omitempty"`
	CaptureComplete       *bool     `json:"capture_complete,omitempty"`
	ReferencesObservation string    `json:"references_observation"`
	Location              PointerV2 `json:"location"`
	Kind                  string    `json:"kind"`
	RequestID             string    `json:"request_id"`
	NodeID                string    `json:"node_id"`
	Method                string    `json:"method"`
	Status                string    `json:"status"`
	Reason                string    `json:"reason"`
	Ordinal               int       `json:"ordinal"`
	BindingRequests       []string  `json:"binding_requests"`
}
type ManifestV2 struct {
	PrivacyPolicy          string            `json:"privacy_policy"`
	Qualification          string            `json:"qualification"`
	SchemaVersion          string            `json:"schema_version"`
	Policy                 string            `json:"policy"`
	SemanticOwner          string            `json:"semantic_owner"`
	Authority              int               `json:"authority"`
	Accepted               bool              `json:"accepted"`
	GraphFactsAdded        int               `json:"graph_facts_added"`
	SourceGraphComplete    string            `json:"source_graph_complete"`
	AnalyzedVersion        string            `json:"analyzed_version"`
	DependencyCompleteness string            `json:"dependency_completeness"`
	AcquisitionComplete    bool              `json:"acquisition_complete"`
	PositionEncoding       string            `json:"position_encoding"`
	SessionID              string            `json:"session_id"`
	Generation             uint64            `json:"generation"`
	Parent                 ParentReferenceV2 `json:"parent"`
	Namespaces             []NamespaceV2     `json:"namespaces"`
	Observations           []ObservationV2   `json:"observations"`
	Bindings               []MixedBindingV2  `json:"bindings"`
	Census                 []CensusBindingV2 `json:"census"`
	Outcomes               []OutcomeV2       `json:"outcomes"`
}

// BuildNativeReference freshly opens the exact native parent. It never reads
// source bodies or publishes duplicate objects.
func BuildNativeReference(ctx context.Context, root *publication.Root, ref publication.StoredObject, limits graphprovenance.NativeRetentionLimits, observe func(graphprovenance.NativeObjectRole, sourceobject.Identity)) ([]byte, error) {
	opened, err := graphprovenance.OpenNativeRecord(ctx, root, ref, limits, observe)
	if err != nil {
		return nil, err
	}
	m := deriveNativeReference(opened, ref)
	raw, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	if _, err = CheckMetadataV2(raw); err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	return raw, nil
}

// AdmitNativeReference derives correspondence only from a fresh native open;
// exported NativeOpened snapshots are never accepted as admission credentials.
func AdmitNativeReference(ctx context.Context, root *publication.Root, raw []byte, limits graphprovenance.NativeRetentionLimits, observe func(graphprovenance.NativeObjectRole, sourceobject.Identity)) (ManifestV2, graphprovenance.NativeOpened, error) {
	m, err := CheckMetadataV2(raw)
	if err != nil {
		return ManifestV2{}, graphprovenance.NativeOpened{}, err
	}
	opened, err := graphprovenance.OpenNativeRecord(ctx, root, m.Parent.Object, limits, observe)
	if err != nil {
		return ManifestV2{}, graphprovenance.NativeOpened{}, err
	}
	expected := deriveNativeReference(opened, m.Parent.Object)
	left, _ := json.Marshal(m)
	right, _ := json.Marshal(expected)
	if !bytes.Equal(left, right) {
		return ManifestV2{}, graphprovenance.NativeOpened{}, errors.New("native manifest differs from exact parent derivation")
	}
	if err := ctx.Err(); err != nil {
		return ManifestV2{}, graphprovenance.NativeOpened{}, err
	}
	return m, opened, nil
}

// CheckMetadataV2 checks strict shape, internal identities and foreign keys only.
// Callers MUST label this MetadataOnlyV2, not semantic or source validation.
func CheckMetadataV2(raw []byte) (ManifestV2, error) {
	var m ManifestV2
	if err := strictjson.RejectDuplicates(raw); err != nil {
		return m, err
	}
	var header struct {
		SchemaVersion string `json:"schema_version"`
	}
	if err := json.Unmarshal(raw, &header); err != nil {
		return m, err
	}
	if header.SchemaVersion != VersionV2 {
		return m, errors.New("unsupported retained manifest schema")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&m); err != nil {
		return ManifestV2{}, err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return ManifestV2{}, errors.New("manifest trailing JSON")
	}
	// Require all emitted members, including zero/false and empty arrays. This
	// rejects omitted required fields and null without imposing a byte quota.
	encoded, err := json.Marshal(m)
	if err != nil {
		return ManifestV2{}, err
	}
	decodeValue := func(raw []byte) any {
		var v any
		d := json.NewDecoder(bytes.NewReader(raw))
		d.UseNumber()
		_ = d.Decode(&v)
		return v
	}
	if !reflect.DeepEqual(decodeValue(raw), decodeValue(encoded)) {
		return ManifestV2{}, errors.New("noncanonical manifest shape")
	}
	if m.SchemaVersion != VersionV2 || m.Policy != MixedPolicyV2 || m.PrivacyPolicy != "EXPLICIT_SELECTED_SOURCE_DISCLOSURE" || m.Qualification != "NO_AUTHENTICATED_ANALYZED_SOURCE_IDENTITY" || m.SemanticOwner != SemanticOwner || m.Authority != 0 || m.Accepted || m.GraphFactsAdded != 0 || m.SourceGraphComplete != SourceGraphComplete || m.AnalyzedVersion != graphprovenance.Unverified || m.SessionID == "" || m.Generation == 0 || !oneOf(m.PositionEncoding, "utf-8", "utf-16", "utf-32") || !m.Parent.Object.Valid() || m.Parent.SchemaID != nativeRecordSchema() {
		return ManifestV2{}, errors.New("mixed manifest identity or ceiling")
	}
	if m.Observations == nil || m.Bindings == nil || m.Census == nil || m.Outcomes == nil || len(m.Namespaces) != 1 {
		return ManifestV2{}, errors.New("mixed manifest tables required")
	}
	ns := map[string]bool{}
	for i, name := range []string{NativeRecordNamespace} {
		n := m.Namespaces[i]
		if n.Name != name || !canonicalDigest(n.Digest) || n.SchemaID != nativeRecordSchema() || n.ByteLength == 0 || n.ByteLength > uint64(math.MaxInt) {
			return ManifestV2{}, errors.New("invalid namespace")
		}
		ns[name] = true
	}
	if m.Namespaces[0].Digest != "sha256:"+m.Parent.Object.ID || m.Namespaces[0].ByteLength != uint64(m.Parent.Object.Bytes) {
		return ManifestV2{}, errors.New("parent namespace mismatch")
	}
	validPointer := func(p PointerV2) bool { return ns[p.Namespace] && strings.HasPrefix(p.Pointer, "/") }
	obs := map[string]ObservationV2{}
	receipts := map[string]bool{}
	for _, o := range m.Observations {
		if !validPointer(o.Location) || o.Location.Namespace != NativeRecordNamespace || o.ID != observationIDV2(o) || obs[o.ID].ID != "" || o.URI == "" || o.AnalyzedVersion != graphprovenance.Unverified {
			return ManifestV2{}, errors.New("invalid observation identity")
		}
		if o.Source != nil && (!canonicalDigest(o.Source.Digest) || o.Source.ByteLength > uint64(math.MaxInt) || o.StorageClass != "CONTENT_ADDRESS" || o.Status != "READABLE" || o.ReceiptID == "") {
			return ManifestV2{}, errors.New("invalid observation source")
		}
		if (o.Status == "READABLE" || o.StorageClass != "UNAVAILABLE") && o.Source == nil {
			return ManifestV2{}, errors.New("readable observation lacks identity")
		}
		if o.ReceiptID != "" {
			if receipts[o.ReceiptID] {
				return ManifestV2{}, errors.New("duplicate receipt")
			}
			receipts[o.ReceiptID] = true
		}
		obs[o.ID] = o
	}
	ids := map[string]bool{}
	for _, b := range m.Bindings {
		if !validPointer(b.Location) || b.ID != bindingIDV2(b) || ids[b.ID] || b.Candidates == nil || b.BindingRequests == nil || !oneOf(b.Kind, "ENDPOINT", "CALLS", "D", "R", "SIBLING") || !oneOf(b.Availability, "CONTENT_DEFERRED", "UNAVAILABLE", "AMBIGUOUS", "SOURCE_LESS") {
			return ManifestV2{}, errors.New("invalid typed binding")
		}
		ids[b.ID] = true
		seen := map[string]bool{}
		for _, id := range b.Candidates {
			o, ok := obs[id]
			if !ok || seen[id] || o.URI != b.URI {
				return ManifestV2{}, errors.New("binding observation foreign key")
			}
			seen[id] = true
		}
		if b.Availability != bindingAvailabilityV2(b.URI, b.Candidates, obs) {
			return ManifestV2{}, errors.New("binding availability mismatch")
		}
	}
	for _, b := range m.Census {
		if !validPointer(b.Location) || b.ReceiptIDs == nil {
			return ManifestV2{}, errors.New("invalid census binding")
		}
		for _, id := range b.ReceiptIDs {
			if !receipts[id] {
				return ManifestV2{}, errors.New("census receipt foreign key")
			}
		}
	}
	for _, o := range m.Outcomes {
		if !validPointer(o.Location) || o.BindingRequests == nil {
			return ManifestV2{}, errors.New("invalid outcome")
		}
	}
	requests := map[string]bool{}
	for _, o := range m.Outcomes {
		if o.Kind != "REQUEST" {
			continue
		}
		if o.RequestID != fmt.Sprintf("request-%06d", len(requests)+1) || requests[o.RequestID] || o.Location.Pointer != fmt.Sprintf("/operations/%d/observation", len(requests)) {
			return ManifestV2{}, errors.New("native request occurrence identity")
		}
		requests[o.RequestID] = true
	}
	validRequest := func(id string) bool { return id == "" || requests[id] }
	for _, o := range m.Observations {
		if !validRequest(o.RequestID) {
			return ManifestV2{}, errors.New("source request foreign key")
		}
		if o.DocumentVersion != nil && (*o.DocumentVersion < 0 || o.SessionID != m.SessionID || o.Generation != m.Generation) {
			return ManifestV2{}, errors.New("source version/context mismatch")
		}
	}
	for _, b := range m.Bindings {
		if !validRequest(b.RequestID) {
			return ManifestV2{}, errors.New("binding request foreign key")
		}
		for _, id := range b.BindingRequests {
			if !requests[id] {
				return ManifestV2{}, errors.New("binding dependency foreign key")
			}
		}
	}
	for _, o := range m.Outcomes {
		if !validRequest(o.RequestID) {
			return ManifestV2{}, errors.New("outcome request foreign key")
		}
		for _, id := range o.BindingRequests {
			if !requests[id] {
				return ManifestV2{}, errors.New("outcome dependency foreign key")
			}
		}
	}
	return m, nil
}

func nativeRecordSchema() string {
	return "https://jaresty.github.io/lsp-trace/schemas/" + graphprovenance.NativeRecordFormat + ".schema.json"
}
func observationIDV2(o ObservationV2) string {
	o.ID = ""
	raw, _ := json.Marshal(o)
	return digest(raw)
}
func bindingIDV2(b MixedBindingV2) string { b.ID = ""; raw, _ := json.Marshal(b); return digest(raw) }
func bindingAvailabilityV2(uri string, candidates []string, observations map[string]ObservationV2) string {
	if uri == "" {
		return "SOURCE_LESS"
	}
	// Multiple observations remain ambiguous even when they contain equal bytes.
	if len(candidates) > 1 {
		return "AMBIGUOUS"
	}
	if len(candidates) == 1 && observations[candidates[0]].Source != nil {
		return "CONTENT_DEFERRED"
	}
	return "UNAVAILABLE"
}

// /derived selectors identify replay views, not separately stored authorities.
func deriveNativeReference(opened graphprovenance.NativeOpened, ref publication.StoredObject) ManifestV2 {
	record, ac := opened.Record, opened.Views
	g := ac.Graph
	c := record.Intent.Request.Context
	m := ManifestV2{PrivacyPolicy: "EXPLICIT_SELECTED_SOURCE_DISCLOSURE", Qualification: "NO_AUTHENTICATED_ANALYZED_SOURCE_IDENTITY", SchemaVersion: VersionV2, Policy: MixedPolicyV2, SemanticOwner: SemanticOwner, SourceGraphComplete: SourceGraphComplete, AnalyzedVersion: graphprovenance.Unverified, DependencyCompleteness: "UNKNOWN_INCOMPLETE", AcquisitionComplete: ac.AcquisitionComplete, PositionEncoding: c.PositionEncoding, SessionID: c.SessionID, Generation: c.Generation, Parent: ParentReferenceV2{nativeRecordSchema(), ref}, Observations: []ObservationV2{}, Bindings: []MixedBindingV2{}, Census: []CensusBindingV2{}, Outcomes: []OutcomeV2{}, Namespaces: []NamespaceV2{{NativeRecordNamespace, nativeRecordSchema(), "sha256:" + ref.ID, uint64(ref.Bytes)}}}
	observations := map[string]ObservationV2{}
	byURI := map[string][]string{}
	addObservation := func(o ObservationV2) {
		o.ID = observationIDV2(o)
		m.Observations = append(m.Observations, o)
		observations[o.ID] = o
		byURI[o.URI] = append(byURI[o.URI], o.ID)
	}
	for i, row := range record.Operations {
		r := row.Observation
		if r.Method != "source/prepareDocument" {
			continue
		}
		var locator acquisition.Locator
		_ = json.Unmarshal(r.Params, &locator)
		o := ObservationV2{Location: PointerV2{NativeRecordNamespace, fmt.Sprintf("/operations/%d/observation/source", i)}, RequestID: r.ID, URI: locator.URI, Status: r.Outcome, SupplyStatus: r.Outcome, StorageClass: "UNAVAILABLE", AnalyzedVersion: graphprovenance.Unverified, Classification: "NO_NOTIFICATION_OBSERVATION"}
		if s := r.Source; s != nil {
			o.URI, o.Classification, o.Source = s.URI, s.Status, s.Content
			o.SessionID, o.Generation, o.DocumentVersion, o.Method = s.SessionID, s.Generation, s.Version, s.NotificationMethod
			if s.Content != nil {
				o.Status, o.StorageClass, o.ReceiptID = "READABLE", "CONTENT_ADDRESS", r.ID
			}
		}
		addObservation(o)
	}
	for i, p := range record.PostTraversal {
		o := ObservationV2{Location: PointerV2{NativeRecordNamespace, fmt.Sprintf("/post_traversal/%d", i)}, URI: p.URI, Status: p.Status, Classification: p.Classification, AnalyzedVersion: p.AnalyzedVersion, StorageClass: "UNAVAILABLE", ReceiptID: fmt.Sprintf("post-%06d", i+1)}
		if p.Content != nil {
			id := p.Content.Identity
			o.Source = &id
			o.StorageClass = "CONTENT_ADDRESS"
		}
		addObservation(o)
	}
	add := func(b MixedBindingV2) {
		b.BindingRequests = append([]string{}, b.BindingRequests...)
		b.Candidates = append([]string{}, byURI[b.URI]...)
		b.Availability = bindingAvailabilityV2(b.URI, b.Candidates, observations)
		b.ID = bindingIDV2(b)
		m.Bindings = append(m.Bindings, b)
		receipts := []string{}
		for _, id := range b.Candidates {
			if r := observations[id].ReceiptID; r != "" {
				receipts = append(receipts, r)
			}
		}
		m.Census = append(m.Census, CensusBindingV2{Location: b.Location, URI: b.URI, Attribution: "URI_OBSERVATIONS_ONLY", AnchorStatus: "UNVERIFIED", ReceiptIDs: receipts})
	}
	nodeByID := map[string]graph.Node{}
	for i, n := range ac.Graph.Nodes {
		nodeByID[n.ID] = n
		for _, r := range []struct {
			role  string
			value graph.Range
		}{{"ITEM_RANGE", n.Range}, {"SELECTION_RANGE", n.SelectionRange}} {
			value := r.value
			add(MixedBindingV2{Location: PointerV2{NativeRecordNamespace, fmt.Sprintf("/derived/graph/nodes/%d/%s", i, rangeFieldV2(r.role))}, Kind: "ENDPOINT", Role: "NODE", RangeRole: r.role, SourceNodeID: n.ID, URI: n.URI, Range: &value})
		}
	}
	edges := map[string]graph.Edge{}
	for i, e := range ac.Graph.Edges {
		edges[e.RelationID] = e
		add(MixedBindingV2{Location: PointerV2{NativeRecordNamespace, fmt.Sprintf("/derived/graph/edges/%d", i)}, Kind: "CALLS", Role: "RELATION", RelationID: e.RelationID, SourceNodeID: e.CallerNodeID, TargetNodeID: e.CalleeNodeID, URI: nodeByID[e.CallerNodeID].URI})
	}
	for i, o := range ac.EdgeObservations {
		edge := edges[o.RelationID]
		for j, r := range o.CallSites {
			value := r
			add(MixedBindingV2{Location: PointerV2{NativeRecordNamespace, fmt.Sprintf("/derived/semantic/edge_observations/%d/call_sites/%d", i, j)}, Kind: "CALLS", Role: "CALLER", RangeRole: "CALL_SITE", RelationID: o.RelationID, RequestID: o.RequestID, Ordinal: j, SourceNodeID: edge.CallerNodeID, TargetNodeID: edge.CalleeNodeID, URI: nodeByID[edge.CallerNodeID].URI, Range: &value})
		}
	}
	for i, d := range ac.Definitions {
		value := d.SelectionRange
		add(MixedBindingV2{Location: PointerV2{NativeRecordNamespace, fmt.Sprintf("/derived/semantic/resolves_to_definition/%d/SelectionRange", i)}, Kind: "D", Role: "TARGET", RangeRole: "SELECTION_RANGE", RequestID: d.RequestID, Ordinal: d.Ordinal, SourceNodeID: d.SourceNodeID, TargetNodeID: d.TargetNodeID, BindingRequests: d.BindingRequests, URI: nodeByID[d.TargetNodeID].URI, Range: &value})
	}
	for i, r := range ac.References {
		value := r.SourceRange
		add(MixedBindingV2{Location: PointerV2{NativeRecordNamespace, fmt.Sprintf("/derived/semantic/references_symbol/%d/SourceRange", i)}, Kind: "R", Role: "OCCURRENCE_SOURCE", RangeRole: "OCCURRENCE_RANGE", RequestID: r.RequestID, Ordinal: r.Ordinal, TargetNodeID: r.TargetNodeID, BoundSourceNodeID: r.BoundSourceNodeID, BindingRequests: r.BindingRequests, URI: r.SourceURI, Range: &value, Gap: r.Gap})
	}
	for i, s := range g.SiblingCandidates {
		for _, endpoint := range []struct {
			role, field string
			node        *graph.Node
		}{{"ORIGIN", "origin", &s.Origin}, {"DECLARATION", "document_symbol", s.Declaration}, {"PREPARED", "candidate", &s.Candidate}} {
			if endpoint.node == nil {
				add(MixedBindingV2{Location: PointerV2{NativeRecordNamespace, fmt.Sprintf("/derived/graph/sibling_candidates/%d/%s", i, endpoint.field)}, Kind: "SIBLING", Role: endpoint.role, RelationID: s.RelationID, Gap: "DECLARATION_UNAVAILABLE"})
				continue
			}
			n := endpoint.node
			for _, r := range []struct {
				role  string
				value graph.Range
			}{{"ITEM_RANGE", n.Range}, {"SELECTION_RANGE", n.SelectionRange}} {
				value := r.value
				add(MixedBindingV2{Location: PointerV2{NativeRecordNamespace, fmt.Sprintf("/derived/graph/sibling_candidates/%d/%s/%s", i, endpoint.field, rangeFieldV2(r.role))}, Kind: "SIBLING", Role: endpoint.role, RangeRole: r.role, RelationID: s.RelationID, SourceNodeID: n.ID, URI: n.URI, Range: &value})
			}
		}
	}
	outcome := func(o OutcomeV2) {
		o.BindingRequests = append([]string{}, o.BindingRequests...)
		m.Outcomes = append(m.Outcomes, o)
	}
	for i, row := range record.Operations {
		r := row.Observation
		outcome(OutcomeV2{Location: PointerV2{NativeRecordNamespace, fmt.Sprintf("/operations/%d/observation", i)}, Kind: "REQUEST", TargetID: r.TargetID, Attempted: new(r.Attempted), CaptureComplete: new(r.CaptureComplete), ReferencesObservation: string(r.ReferencesObservation), RequestID: r.ID, NodeID: r.NodeID, Method: r.Method, Status: r.Outcome, Reason: r.Reason})
	}
	for i, g := range ac.DefinitionGaps {
		outcome(OutcomeV2{Location: PointerV2{NativeRecordNamespace, fmt.Sprintf("/derived/semantic/definition_gaps/%d", i)}, Kind: "D_GAP", RequestID: g.RequestID, Ordinal: g.Ordinal, Reason: g.Reason, BindingRequests: g.BindingRequests})
	}
	for i, o := range ac.Omissions {
		outcome(OutcomeV2{Location: PointerV2{NativeRecordNamespace, fmt.Sprintf("/derived/semantic/omissions/%d", i)}, Kind: "OMISSION", Declaration: o.Declaration, RequestID: o.RequestID, NodeID: o.NodeID, Reason: string(o.Reason)})
	}
	for i, t := range ac.Targets {
		outcome(OutcomeV2{Location: PointerV2{NativeRecordNamespace, fmt.Sprintf("/derived/semantic/targets/%d/resolution", i)}, Kind: "RESOLUTION", TargetID: t.Requested.ID, Status: string(t.Resolution.Status), Reason: t.Resolution.Reason, BindingRequests: t.Resolution.RequestIDs})
		outcome(OutcomeV2{Location: PointerV2{NativeRecordNamespace, fmt.Sprintf("/derived/semantic/targets/%d/admission", i)}, Kind: "ADMISSION", TargetID: t.Requested.ID, Status: string(t.Admission)})
		for _, direction := range []struct {
			name  string
			value acquisition.DirectionResult
		}{{"outgoing", t.Outgoing}, {"incoming", t.Incoming}} {
			prefix := fmt.Sprintf("/derived/semantic/targets/%d/%s", i, direction.name)
			outcome(OutcomeV2{Location: PointerV2{NativeRecordNamespace, prefix}, Kind: "DIRECTION", Status: string(direction.value.Status)})
			for j, expansion := range direction.value.Expansions {
				p := fmt.Sprintf("%s/expansions/%d", prefix, j)
				outcome(OutcomeV2{Location: PointerV2{NativeRecordNamespace, p}, Kind: "EXPANSION", NodeID: expansion.NodeID, RequestID: expansion.RequestID, Status: string(expansion.Status), Reason: expansion.Reason})
				for k, method := range expansion.Methods {
					outcome(OutcomeV2{Location: PointerV2{NativeRecordNamespace, fmt.Sprintf("%s/methods/%d", p, k)}, Kind: "METHOD", Method: method.Method, RequestID: method.RequestID, Status: string(method.Status), Reason: method.Reason})
				}
			}
		}
	}
	return m
}
func rangeFieldV2(role string) string {
	if role == "SELECTION_RANGE" {
		return "selection_range"
	}
	return "range"
}
