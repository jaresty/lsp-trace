package retainedprojection

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/publication"
	ri "lsp-trace/internal/retainedinspection"
	rm "lsp-trace/internal/retainedmanifest"
	rr "lsp-trace/internal/retainedresolver"
	"lsp-trace/internal/sourceobject"
	sp "lsp-trace/internal/sourceprojection"
)

// MixedProjection exposes the shared core result without coupling JSON member
// spelling to its internal Go field names. The typed binding remains on the row.
type MixedProjection struct {
	Status         string            `json:"status"`
	Units          []sp.Unit         `json:"units"`
	Citations      []sp.Citation     `json:"citations"`
	EmittedSpans   []sp.Span         `json:"emitted_spans"`
	Accounting     sp.Accounting     `json:"accounting"`
	Omissions      []sp.Omission     `json:"omissions"`
	PrivacySummary sp.PrivacySummary `json:"privacy_summary"`
}

type MixedRow struct {
	Binding       rm.MixedBindingV2 `json:"binding"`
	ObservationID string            `json:"observation_id,omitempty"`
	State         string            `json:"state"`
	Projection    *MixedProjection  `json:"projection,omitempty"`
}
type MixedResult struct {
	SchemaVersion     string               `json:"schema_version"`
	ManifestDigest    string               `json:"manifest_digest"`
	Validation        string               `json:"validation"`
	ContentValidation string               `json:"content_validation"`
	AnalyzedVersion   string               `json:"analyzed_version"`
	Qualification     string               `json:"qualification"`
	SessionID         string               `json:"session_id"`
	Generation        uint64               `json:"generation"`
	Parent            rm.ParentReferenceV2 `json:"parent"`
	Observations      []rm.ObservationV2   `json:"observations"`
	Outcomes          []rm.OutcomeV2       `json:"outcomes"`
	Rows              []MixedRow           `json:"rows"`
}

type mixedObjectResult struct {
	object sourceobject.Object
	err    error
}
type mixedLookup struct {
	ctx     context.Context
	lookup  Lookup
	max     *uint64
	bytes   uint64
	values  map[sourceobject.Identity]mixedObjectResult
	observe func(graphprovenance.NativeObjectRole, sourceobject.Identity)
}

func (c *mixedLookup) Get(id sourceobject.Identity) (sourceobject.Object, error) {
	if err := c.ctx.Err(); err != nil {
		return sourceobject.Object{}, err
	}
	if v, ok := c.values[id]; ok {
		return v.object, v.err
	}
	if id.ByteLength > ^uint64(0)-c.bytes {
		return sourceobject.Object{}, &sourceobject.Error{Code: sourceobject.CodeLimit}
	}
	if c.max != nil && (c.bytes > *c.max || id.ByteLength > *c.max-c.bytes) {
		return sourceobject.Object{}, &sourceobject.Error{Code: sourceobject.CodeLimit}
	}
	if c.lookup == nil {
		return sourceobject.Object{}, errors.New("host source lookup required")
	}
	c.bytes += id.ByteLength
	if c.observe != nil {
		c.observe(graphprovenance.NativeSourceBody, id)
	}
	if err := c.ctx.Err(); err != nil {
		return sourceobject.Object{}, err
	}
	o, err := c.lookup.Get(id)
	if cancelled := c.ctx.Err(); cancelled != nil {
		return sourceobject.Object{}, cancelled
	}
	c.values[id] = mixedObjectResult{o, err}
	return o, err
}

// ProjectMixed separates metadata-only, exact-parent semantic admission, and
// selected external-object verification. Native semantic admission fetches only
// protocol/seed roles. Metadata performs no Gets; OMIT never reads source bodies.
func ProjectMixed(ctx context.Context, request ri.MixedRequest, root *publication.Root, lookup Lookup) ([]byte, error) {
	return ProjectNativeObserved(ctx, request, root, lookup, nil)
}

// ProjectNativeObserved reports requested roles immediately before distinct Gets.
// A callback may cancel before the Get occurs. The callback
// belongs to the host and grants neither admission nor source-selection rights.
func ProjectNativeObserved(ctx context.Context, request ri.MixedRequest, root *publication.Root, lookup Lookup, observe func(graphprovenance.NativeObjectRole, sourceobject.Identity)) ([]byte, error) {
	if ctx == nil {
		return nil, errors.New("context required")
	}
	encoded, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	if _, err = ri.DecodeMixed(encoded); err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	raw := []byte(request.Manifest)
	m, err := rm.CheckMetadataV2(raw)
	if err != nil {
		return nil, err
	}
	limits := ri.MixedLimits{}
	if request.Limits != nil {
		limits = *request.Limits
	}
	result := MixedResult{SchemaVersion: ri.MixedProjectionVersion, ManifestDigest: fmt.Sprintf("sha256:%x", sha256.Sum256(raw)), Validation: rm.MetadataOnlyV2, ContentValidation: "DEFERRED", AnalyzedVersion: m.AnalyzedVersion, Qualification: m.Qualification, SessionID: m.SessionID, Generation: m.Generation, Parent: m.Parent, Observations: m.Observations, Outcomes: m.Outcomes, Rows: []MixedRow{}}
	bindings := map[string]rm.MixedBindingV2{}
	observations := map[string]rm.ObservationV2{}
	for _, b := range m.Bindings {
		bindings[b.ID] = b
	}
	for _, o := range m.Observations {
		observations[o.ID] = o
	}
	selections := request.Selections
	// An empty selection is a metadata listing, never implicit body disclosure.
	if len(selections) == 0 && request.Body == "OMIT" {
		for _, b := range m.Bindings {
			selections = append(selections, ri.MixedSelection{BindingID: b.ID})
		}
	}
	// Validate the complete selection before parent or selected object reads.
	for _, s := range selections {
		b, ok := bindings[s.BindingID]
		if !ok {
			return nil, &rr.Error{Code: rr.CodeEntryMissing}
		}
		if s.ObservationID != "" {
			found := false
			for _, id := range b.Candidates {
				if id == s.ObservationID {
					found = true
				}
			}
			if !found {
				return nil, &rr.Error{Code: rr.CodeCustodyMismatch}
			}
		}
	}
	var resolve func(string, string) (rr.Result, error)
	if request.Validation == "SEMANTIC" {
		if lookup == nil && request.Body == "INCLUDE" {
			lookup, err = sourceobject.NewUnbounded(root)
			if err != nil {
				return nil, err
			}
		}
		cache := &mixedLookup{ctx: ctx, lookup: lookup, max: limits.MaxSourceBytes, values: map[sourceobject.Identity]mixedObjectResult{}, observe: observe}
		resolve, err = rr.NewNativeResolution(ctx, root, raw, limits.MaxParentBytes, rr.Dependencies{Objects: cache}, observe)
		if err != nil {
			return nil, err
		}
		result.Validation = "EXACT_PARENT_SEMANTICS_VERIFIED; EXTERNAL_CONTENT_DEFERRED"
		if request.Body == "INCLUDE" {
			result.ContentValidation = "SELECTED_ONLY; SEE_ROW_STATES"
		}
	}
	for _, s := range selections {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		b := bindings[s.BindingID]
		row := MixedRow{Binding: b, ObservationID: s.ObservationID, State: b.Availability}
		if row.ObservationID == "" && len(b.Candidates) == 1 {
			row.ObservationID = b.Candidates[0]
		}
		if request.Body == "INCLUDE" {
			switch {
			case b.Availability == "SOURCE_LESS":
				row.State = "SOURCE_LESS"
			case b.Range == nil:
				row.State = "NO_RANGE"
			case row.ObservationID == "" && len(b.Candidates) > 1:
				row.State = "AMBIGUOUS"
			case row.ObservationID == "" || observations[row.ObservationID].Source == nil:
				row.State = "UNAVAILABLE"
			default:
				resolved, e := resolve(b.ID, row.ObservationID)
				if e != nil {
					if rr.IsCode(e, rr.CodeMissing) || rr.IsCode(e, rr.CodeUnavailable) {
						row.State = "UNAVAILABLE"
					} else {
						return nil, e
					}
				} else {
					r := b.Range
					span := sp.Range{Start: sp.Position{Line: r.Start.Line, Character: r.Start.Character}, End: sp.Position{Line: r.End.Line, Character: r.End.Character}}
					role := "RELATION"
					if b.Kind == "ENDPOINT" {
						role = "ENDPOINT"
					}
					candidate := sp.Candidate{UnitID: b.ID, CitationID: b.ID + ":" + row.ObservationID, Role: role, GraphSubjectID: b.ID, OccurrenceID: b.Location.Pointer, LogicalSourceID: b.URI, Range: span, EvidenceRange: span, ItemRange: span, SelectionRange: span, DisplayProvenance: b.RangeRole, PositionEncoding: m.PositionEncoding, RelationProvenance: "SERVER_REPORTED", PrivacyClassification: "EXPLICIT_SELECTED_SOURCE_DISCLOSURE"}
					source := sp.Source{LogicalSourceID: b.URI, Digest: resolved.Object.Identity.Digest, ByteLength: len(resolved.Object.Bytes), Bytes: resolved.Object.Bytes, Available: true}
					projected, e := sp.Project([]sp.Candidate{candidate}, map[string]sp.Source{b.URI: source}, sp.Policy{PolicyID: m.PrivacyPolicy, BodyRequested: true})
					if e != nil {
						return nil, e
					}
					row.Projection = &MixedProjection{Status: projected.Status, Units: projected.Units, Citations: projected.Citations, EmittedSpans: projected.EmittedSpans, Accounting: projected.Accounting, Omissions: projected.Omissions, PrivacySummary: projected.PrivacySummary}
					row.State = "SELECTED_OBJECT_VERIFIED; ANALYZED_VERSION_UNVERIFIED"
				}
			}
		}
		result.Rows = append(result.Rows, row)
	}
	output, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	if limits.MaxOutputBytes != nil && uint64(len(output)) > *limits.MaxOutputBytes {
		return nil, &rr.Error{Code: rr.CodeLimit}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return output, nil
}
