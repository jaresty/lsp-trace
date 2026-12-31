package census

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/capturegit"
	"lsp-trace/internal/sourceposition"
)

const CaptureRelationshipsVersion = "lsp-trace.capture-relationships.v2"
const captureRelationshipTokenVersion = "lsp-trace.capture-relationship-token.v1"

// Relationships retain observations, not inferred edges or semantic identity.
type CaptureRelationshipsRequest struct{ Method, Attempt string }
type CaptureRelationshipQuery struct {
	URI                string
	Position           *sourceposition.Position `json:",omitempty"`
	IncludeDeclaration *bool                    `json:",omitempty"`
	Item               *CaptureSymbol           `json:",omitempty"` // exact supplied item observation, from preparation or a prior call
}
type CaptureRelationshipComponent struct {
	Token, Role             string
	Ordinal                 int
	URI                     string
	Range                   *sourceposition.Range `json:",omitempty"`
	SelectionRange          *sourceposition.Range `json:",omitempty"`
	ContainerRange          *sourceposition.Range `json:",omitempty"`
	Symbol                  *CaptureSymbol        `json:",omitempty"`
	Encoding, EncodingBasis string
	SourceResolution        string
	Candidates              []string
	Path                    string                 `json:",omitempty"`
	Repository              *capturegit.Repository `json:",omitempty"`
	Source                  *capturegit.Source     `json:",omitempty"`
	Readable                bool
	Limitations             []string `json:",omitempty"`
}
type CaptureRelationship struct {
	Occurrence string
	Locator    CaptureSymbolLocator
	Variant    string
	Query      CaptureRelationshipQuery
	// Direction names component roles, never synthesized opposite observations.
	From, To             string
	OriginSelectionRange *sourceposition.Range `json:",omitempty"`
	Components           []CaptureRelationshipComponent
	Diagnostics          []string `json:",omitempty"`
}
type CaptureRelationshipAttempt struct {
	Locator                CaptureSymbolLocator
	Attempted              bool
	Outcome, Reason, Error string
	ErrorCode              *int `json:",omitempty"`
	Fatal                  bool
	ContextStop            provider.CaptureContextStop
	RawResult              string
	Diagnostics            []string `json:",omitempty"`
}
type CaptureRelationshipAvailability struct {
	Method, Support string
	Attempts        []CaptureRelationshipAttempt
	Observation     string // no-attempt-retained is not successful emptiness
}
type CaptureRelationships struct {
	Version                                              string
	Capture                                              CaptureManifest
	Qualification, SourceVerification, ConsumerReadiness string
	Phase                                                string
	ContextStop                                          provider.CaptureContextStop
	ContextBoundary                                      *provider.CaptureStopBoundary `json:",omitempty"`
	FinalContextStops                                    []provider.CaptureContextStop
	Availability                                         []CaptureRelationshipAvailability
	Occurrences                                          []CaptureRelationship
}
type CaptureRelationshipInspection struct {
	Version                                              string
	Capture                                              CaptureManifest
	Qualification, SourceVerification, ConsumerReadiness string
	Relationship                                         CaptureRelationship
}
type CaptureRelationshipReading struct {
	Occurrence           string
	Locator              CaptureSymbolLocator
	Variant              string
	Query                CaptureRelationshipQuery
	From, To             string
	OriginSelectionRange *sourceposition.Range `json:",omitempty"`
	Component            CaptureRelationshipComponent
	Diagnostics          []string `json:",omitempty"`
}
type captureRelationshipToken struct {
	Version           string
	Evidence          Reference
	AttemptID, Method string
	ResultPath        []CaptureSymbolStep
	Role              string
	Ordinal           int
}

var captureRelationshipMethods = []struct{ name, method, capability string }{
	{"definition", "textDocument/definition", "definitionProvider"},
	{"references", "textDocument/references", "referencesProvider"},
	{"incoming", "callHierarchy/incomingCalls", "callHierarchyProvider"},
	{"outgoing", "callHierarchy/outgoingCalls", "callHierarchyProvider"},
}

func encodeCaptureRelationshipToken(t captureRelationshipToken) string {
	raw, _ := json.Marshal(t)
	return base64.RawURLEncoding.EncodeToString(raw)
}
func decodeCaptureRelationshipToken(token string) (captureRelationshipToken, error) {
	var t captureRelationshipToken
	raw, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil || json.Unmarshal(raw, &t) != nil || encodeCaptureRelationshipToken(t) != token || t.Version != captureRelationshipTokenVersion || t.AttemptID == "" || len(t.ResultPath) == 0 || (t.Role == "" && t.Ordinal != -1) || (t.Role != "" && t.Ordinal < 0) {
		return t, errors.New("capture relationship: invalid canonical token")
	}
	return t, nil
}
func ListCaptureRelationships(ctx context.Context, manifest string, d Dependencies, request CaptureRelationshipsRequest) (CaptureRelationships, error) {
	view, err := InspectCapture(ctx, manifest, d)
	if err != nil {
		return CaptureRelationships{}, err
	}
	return listCaptureRelationshipsView(ctx, view, request)
}
func InspectCaptureRelationship(ctx context.Context, manifest string, d Dependencies, token string) (CaptureRelationshipInspection, error) {
	view, err := InspectCapture(ctx, manifest, d)
	if err != nil {
		return CaptureRelationshipInspection{}, err
	}
	row, _, err := inspectCaptureRelationshipView(ctx, view, token, false)
	if err != nil {
		return CaptureRelationshipInspection{}, err
	}
	return CaptureRelationshipInspection{CaptureRelationshipsVersion, view.Manifest, CaptureQualification, "VERIFIED_READABLE_COMPONENTS_ONLY; OTHERWISE_UNAVAILABLE", view.ConsumerReadiness, row}, nil
}
func inspectCaptureRelationshipView(ctx context.Context, view CaptureInspection, token string, component bool) (CaptureRelationship, *CaptureRelationshipComponent, error) {
	t, err := decodeCaptureRelationshipToken(token)
	if err != nil {
		return CaptureRelationship{}, nil, err
	}
	if (t.Role != "") != component {
		return CaptureRelationship{}, nil, errors.New("capture relationship: wrong token selection kind")
	}
	if view.Manifest.Evidence == nil || t.Evidence != *view.Manifest.Evidence {
		return CaptureRelationship{}, nil, errors.New("capture relationship: stale or foreign evidence")
	}
	all, err := listCaptureRelationshipsView(ctx, view, CaptureRelationshipsRequest{})
	if err != nil {
		return CaptureRelationship{}, nil, err
	}
	for _, row := range all.Occurrences {
		if !component && row.Occurrence == token {
			return row, nil, nil
		}
		if component {
			for _, c := range row.Components {
				if c.Token == token {
					return row, &c, nil
				}
			}
		}
	}
	return CaptureRelationship{}, nil, errors.New("capture relationship: selection not observed")
}
func listCaptureRelationshipsView(ctx context.Context, view CaptureInspection, request CaptureRelationshipsRequest, scopes ...*capturegit.ReadScope) (CaptureRelationships, error) {
	if err := captureReadScope(scopes).Err(); err != nil {
		return CaptureRelationships{}, err
	}
	if ctx == nil {
		return CaptureRelationships{}, ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return CaptureRelationships{}, err
	}
	method := ""
	for _, m := range captureRelationshipMethods {
		if request.Method == m.name {
			method = m.method
		}
	}
	if request.Method != "" && method == "" {
		return CaptureRelationships{}, errors.New("capture relationships: invalid method filter")
	}
	if request.Attempt != "" {
		found := false
		if view.State != nil {
			for _, a := range view.State.Attempts {
				for _, m := range captureRelationshipMethods {
					if a.ID == request.Attempt && a.Method == m.method {
						found = true
					}
				}
			}
		}
		if !found {
			return CaptureRelationships{}, errors.New("capture relationships: unknown relationship attempt")
		}
	}
	out := CaptureRelationships{Version: CaptureRelationshipsVersion, Capture: view.Manifest, Qualification: CaptureQualification, SourceVerification: "VERIFIED_READABLE_COMPONENTS_ONLY; OTHERWISE_UNAVAILABLE", ConsumerReadiness: view.ConsumerReadiness, Occurrences: []CaptureRelationship{}}
	if view.State != nil {
		out.Phase, out.ContextStop, out.ContextBoundary, out.FinalContextStops = view.State.Phase, view.State.ContextStop, view.State.ContextBoundary, view.State.FinalContextStops
	}
	// Exact locators, not names or containment, select existing symbol observations.
	symbols, err := listCaptureSymbolsView(ctx, view, CaptureSymbolsRequest{}, scopes...)
	if err != nil {
		return CaptureRelationships{}, err
	}
	for _, m := range captureRelationshipMethods {
		av := CaptureRelationshipAvailability{Method: m.method, Support: "unknown", Observation: "no-attempt-retained", Attempts: []CaptureRelationshipAttempt{}}
		if view.State != nil {
			av.Support = provider.CaptureSupport(view.State.Initialization.Result, m.capability)
			for i, a := range view.State.Attempts {
				if a.Method != m.method {
					continue
				}
				if err := ctx.Err(); err != nil {
					return CaptureRelationships{}, err
				}
				loc := CaptureSymbolLocator{Attempt: i, ID: a.ID, Method: a.Method, Path: a.Path, Query: a.Query, Preparation: a.Preparation, Component: a.Component, Item: a.Item}
				attempt := CaptureRelationshipAttempt{Locator: loc, Attempted: a.Attempted, Outcome: a.Outcome, Reason: a.Reason, Error: a.Error, ErrorCode: a.ErrorCode, Fatal: a.Fatal, ContextStop: a.ContextStop, RawResult: relationshipRawShape(a.Result)}
				rows := []CaptureRelationship{}
				if a.Attempted && len(a.Result) != 0 {
					rows = decodeCaptureRelationships(a, loc, symbols.Occurrences, view.State.Attempts)
					for j := range rows {
						row := &rows[j]
						if len(row.Diagnostics) > 0 {
							attempt.Diagnostics = append(attempt.Diagnostics, row.Diagnostics...)
							attempt.RawResult = "malformed"
						}
						if view.Manifest.Evidence != nil {
							row.Occurrence = encodeCaptureRelationshipToken(captureRelationshipToken{captureRelationshipTokenVersion, *view.Manifest.Evidence, a.ID, a.Method, row.Locator.ResultPath, "", -1})
						}
						for k := range row.Components {
							c := &row.Components[k]
							c.Encoding, c.EncodingBasis = symbols.Encoding, symbols.EncodingBasis
							c.Limitations = append(c.Limitations, row.Diagnostics...)
							qualifyCaptureRelationshipComponent(ctx, view, c, scopes...)
							if err := captureReadScope(scopes).Err(); err != nil {
								return CaptureRelationships{}, err
							}
							if view.Manifest.Evidence != nil {
								c.Token = encodeCaptureRelationshipToken(captureRelationshipToken{captureRelationshipTokenVersion, *view.Manifest.Evidence, a.ID, a.Method, row.Locator.ResultPath, c.Role, c.Ordinal})
							}
						}
					}
				}
				av.Attempts = append(av.Attempts, attempt)
				if (method == "" || method == a.Method) && (request.Attempt == "" || request.Attempt == a.ID) {
					out.Occurrences = append(out.Occurrences, rows...)
				}
			}
		}
		if len(av.Attempts) != 0 {
			av.Observation = "retained-attempts"
		}
		out.Availability = append(out.Availability, av)
	}
	if err := ctx.Err(); err != nil {
		return CaptureRelationships{}, err
	}
	return out, nil
}
func relationshipRawShape(raw []byte) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return "absent"
	}
	if bytes.Equal(raw, []byte("null")) {
		return "null"
	}
	if rows, ok := symbolArray(raw); ok {
		if len(rows) == 0 {
			return "empty-array"
		}
		return "nonempty"
	}
	if json.Valid(raw) && raw[0] == '{' {
		return "nonempty"
	}
	return "malformed"
}
func qualifyCaptureRelationshipComponent(ctx context.Context, view CaptureInspection, c *CaptureRelationshipComponent, scopes ...*capturegit.ReadScope) {
	c.SourceResolution = "unresolved"
	c.Candidates = []string{}
	if view.Invocation == nil || view.State == nil {
		c.Limitations = append(c.Limitations, "capture invocation/state unavailable")
		return
	}
	for _, s := range provider.CaptureSources(*view.Invocation, *view.State) {
		if c.URI != "" && s.File.URI == c.URI {
			c.Candidates = append(c.Candidates, s.File.Path)
		}
	}
	if len(c.Candidates) != 1 {
		c.SourceResolution = "foreign-or-unselected"
		if len(c.Candidates) > 1 {
			c.SourceResolution = "ambiguous"
		}
		c.Limitations = append(c.Limitations, "explicit URI does not resolve to exactly one selected source")
		return
	}
	c.Path = c.Candidates[0]
	c.SourceResolution = "selected-unverified"
	if captureSupportPath(view, c.Path) {
		c.SourceResolution = "support-unverified"
	}
	if r := view.Invocation.GitBefore.Repository; r != nil {
		copy := *r
		c.Repository = &copy
	}
	for _, s := range provider.CaptureSources(*view.Invocation, *view.State) {
		if s.File.Path == c.Path && s.Git != nil {
			copy := *s.Git
			c.Source = &copy
		}
	}
	if c.Symbol != nil {
		c.Limitations = append(c.Limitations, c.Symbol.Limitations...)
	}
	if len(c.Limitations) > 0 {
		return
	}
	if !sourceposition.Supported(c.Encoding) {
		c.Limitations = append(c.Limitations, "unsupported replay-established position encoding")
		return
	}
	if c.Range == nil {
		c.Limitations = append(c.Limitations, "reported range unavailable")
		return
	}
	extent, err := readCaptureAdmittedSourceView(ctx, view, CaptureSourceRequest{Path: c.Path, Encoding: c.Encoding, Range: *c.Range}, scopes...)
	if err != nil {
		c.SourceResolution = "unavailable"
		c.Limitations = append(c.Limitations, err.Error())
		return
	}
	c.Repository, c.Source = &extent.Repository, &extent.Source
	for _, constraint := range []struct {
		r         *sourceposition.Range
		container bool
	}{{c.SelectionRange, false}, {c.ContainerRange, true}} {
		if constraint.r == nil {
			continue
		}
		other, e := readCaptureAdmittedSourceView(ctx, view, CaptureSourceRequest{Path: c.Path, Encoding: c.Encoding, Range: *constraint.r}, scopes...)
		if e != nil {
			c.Limitations = append(c.Limitations, e.Error())
			return
		}
		start, end, innerStart, innerEnd := extent.StartByte, extent.EndByte, other.StartByte, other.EndByte
		if constraint.container {
			start, end, innerStart, innerEnd = other.StartByte, other.EndByte, extent.StartByte, extent.EndByte
		}
		if innerStart < start || innerEnd > end {
			c.Limitations = append(c.Limitations, "selectionRange is outside reported extent")
			return
		}
	}
	c.SourceResolution = "verified-selected-source"
	if captureSupportPath(view, c.Path) {
		c.SourceResolution = "verified-support-source"
	}
	c.Readable = true
}
func readCaptureRelationshipView(ctx context.Context, view CaptureInspection, token string) (CaptureRelationshipReading, CaptureSourceRange, error) {
	row, c, err := inspectCaptureRelationshipView(ctx, view, token, true)
	if err != nil {
		return CaptureRelationshipReading{}, CaptureSourceRange{}, err
	}
	metadata := CaptureRelationshipReading{row.Occurrence, row.Locator, row.Variant, row.Query, row.From, row.To, row.OriginSelectionRange, *c, row.Diagnostics}
	if !c.Readable || c.Range == nil {
		return metadata, CaptureSourceRange{}, fmt.Errorf("capture relationship: component unavailable: %s", strings.Join(c.Limitations, "; "))
	}
	src, err := readCaptureAdmittedSourceView(ctx, view, CaptureSourceRequest{Path: c.Path, Encoding: c.Encoding, Range: *c.Range})
	return metadata, src, err
}
