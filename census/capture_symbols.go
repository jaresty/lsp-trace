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
	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/sourceposition"
)

const CaptureSymbolsVersion = "lsp-trace.capture-symbols.v1"
const captureOccurrenceVersion = "lsp-trace.capture-occurrence.v1"
const captureSubjectVersion = "lsp-trace.capture-subject.v1"

// Symbols are observations, not an inventory or semantic identity adjudication.
type CaptureSymbolsRequest struct{ Path, Name string }

// Index is -1 for a field step or the result root, otherwise an array ordinal.
// Kind is result, children, from, or to. Paths are revalidated by matching a
// freshly decoded occurrence, never evaluated as caller-supplied filesystem paths.
type CaptureSymbolStep struct {
	Kind  string
	Index int
}
type CaptureSymbolLocator struct {
	Attempt          int
	ID, Method, Path string
	Query            int
	Preparation      string
	Component        string
	Item             int
	ResultPath       []CaptureSymbolStep
}
type captureOccurrence struct {
	Version           string
	Evidence          Reference
	AttemptID, Method string
	ResultPath        []CaptureSymbolStep
}
type CaptureSymbolAttempt struct {
	Locator                              CaptureSymbolLocator
	Attempted                            bool
	Outcome, Availability, Reason, Error string
}
type CaptureSymbolAvailability struct {
	Method, Support string
	Availability    []string // distinct observed statuses; unqueried when no attempt was retained
	Attempts        []CaptureSymbolAttempt
}
type CaptureSymbol struct {
	Occurrence              string
	Subject                 string `json:",omitempty"`
	Locator                 CaptureSymbolLocator
	Variant, Name           string
	Kind                    int32
	URI                     string
	Range                   *sourceposition.Range `json:",omitempty"`
	SelectionRange          *sourceposition.Range `json:",omitempty"`
	Encoding, EncodingBasis string
	SourceResolution        string
	Candidates              []string
	Path                    string                 `json:",omitempty"`
	Repository              *capturegit.Repository `json:",omitempty"`
	Source                  *capturegit.Source     `json:",omitempty"`
	Readable                bool
	ExtentBasis             string
	Correspondence          string
	Supporting              []CaptureSymbolLocator `json:",omitempty"`
	Conflicts               []string               `json:",omitempty"`
	Limitations             []string               `json:",omitempty"`
}
type CaptureSymbols struct {
	Version                                              string
	Capture                                              CaptureManifest
	Qualification, SourceVerification, ConsumerReadiness string
	Encoding, EncodingBasis                              string
	Availability                                         []CaptureSymbolAvailability
	Occurrences                                          []CaptureSymbol
}
type CaptureSymbolInspection struct {
	Version                                              string
	Capture                                              CaptureManifest
	Qualification, SourceVerification, ConsumerReadiness string
	Symbol                                               CaptureSymbol
}

func ListCaptureSymbols(ctx context.Context, manifest string, d Dependencies, request CaptureSymbolsRequest) (CaptureSymbols, error) {
	view, err := InspectCapture(ctx, manifest, d)
	if err != nil {
		return CaptureSymbols{}, err
	}
	return listCaptureSymbolsView(ctx, view, request)
}
func InspectCaptureSymbol(ctx context.Context, manifest string, d Dependencies, token string) (CaptureSymbolInspection, error) {
	view, err := InspectCapture(ctx, manifest, d)
	if err != nil {
		return CaptureSymbolInspection{}, err
	}
	symbol, err := inspectCaptureSymbolView(ctx, view, token)
	if err != nil {
		return CaptureSymbolInspection{}, err
	}
	return CaptureSymbolInspection{CaptureSymbolsVersion, view.Manifest, CaptureQualification, "VERIFIED_READABLE_OCCURRENCE_ONLY; OTHERWISE_UNAVAILABLE", view.ConsumerReadiness, symbol}, nil
}
func encodeCaptureOccurrence(c captureOccurrence) string {
	raw, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(raw)
}
func decodeCaptureOccurrence(token string) (captureOccurrence, error) {
	var c captureOccurrence
	raw, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil || json.Unmarshal(raw, &c) != nil || encodeCaptureOccurrence(c) != token || c.Version != captureOccurrenceVersion || c.AttemptID == "" || len(c.ResultPath) == 0 {
		return c, errors.New("capture symbol: invalid canonical occurrence token")
	}
	return c, nil
}
func inspectCaptureSymbolView(ctx context.Context, view CaptureInspection, token string, scopes ...*capturegit.ReadScope) (CaptureSymbol, error) {
	c, err := decodeCaptureOccurrence(token)
	if err != nil {
		return CaptureSymbol{}, err
	}
	if view.Manifest.Evidence == nil || c.Evidence != *view.Manifest.Evidence {
		return CaptureSymbol{}, errors.New("capture symbol: stale or foreign capture occurrence")
	}
	all, err := listCaptureSymbolsView(ctx, view, CaptureSymbolsRequest{}, scopes...)
	if err != nil {
		return CaptureSymbol{}, err
	}
	for _, row := range all.Occurrences {
		if row.Occurrence == token {
			return row, nil
		}
	}
	return CaptureSymbol{}, errors.New("capture symbol: occurrence not observed")
}

var captureSymbolMethods = []struct{ method, capability string }{
	{"textDocument/documentSymbol", "documentSymbolProvider"},
	{"textDocument/prepareCallHierarchy", "callHierarchyProvider"},
	{"callHierarchy/incomingCalls", "callHierarchyProvider"},
	{"callHierarchy/outgoingCalls", "callHierarchyProvider"},
}

func listCaptureSymbolsView(ctx context.Context, view CaptureInspection, request CaptureSymbolsRequest, scopes ...*capturegit.ReadScope) (CaptureSymbols, error) {
	if err := captureReadScope(scopes).Err(); err != nil {
		return CaptureSymbols{}, err
	}
	out := CaptureSymbols{Version: CaptureSymbolsVersion, Capture: view.Manifest, Qualification: CaptureQualification, SourceVerification: "VERIFIED_READABLE_OCCURRENCES_ONLY; OTHERWISE_UNAVAILABLE", ConsumerReadiness: view.ConsumerReadiness, Occurrences: []CaptureSymbol{}}
	if request.Path != "" {
		selected := false
		if view.Invocation != nil {
			for _, src := range view.Invocation.Sources {
				if src.File.Path == request.Path {
					selected = true
				}
			}
		}
		if !fileuri.RetainedRelativePath(request.Path) || !selected {
			return CaptureSymbols{}, errors.New("capture symbols: canonical selected relative path required")
		}
	}
	if view.State != nil {
		out.Encoding, out.EncodingBasis = view.State.Encoding, view.State.EncodingBasis
	}
	for _, m := range captureSymbolMethods {
		av := CaptureSymbolAvailability{Method: m.method, Support: "unavailable", Attempts: []CaptureSymbolAttempt{}}
		if view.State != nil {
			av.Support = provider.CaptureSupport(view.State.Initialization.Result, m.capability)
			for i, a := range view.State.Attempts {
				if err := ctx.Err(); err != nil {
					return CaptureSymbols{}, err
				}
				if a.Method != m.method {
					continue
				}
				loc := CaptureSymbolLocator{Attempt: i, ID: a.ID, Method: a.Method, Path: a.Path, Query: a.Query, Preparation: a.Preparation, Component: a.Component, Item: a.Item}
				status := "unqueried"
				switch {
				case a.Error != "":
					status = "error"
				case !a.Attempted && strings.HasPrefix(a.Reason, "capability-"):
					status = "unsupported"
				case !a.Attempted:
					status = "unqueried"
				case bytes.Equal(bytes.TrimSpace(a.Result), []byte("null")):
					status = "null"
				default:
					var rows []json.RawMessage
					if json.Unmarshal(a.Result, &rows) != nil || rows == nil {
						status = "invalid"
					} else if len(rows) == 0 {
						status = "empty"
					} else {
						status = "nonempty"
					}
				}
				av.Attempts = append(av.Attempts, CaptureSymbolAttempt{loc, a.Attempted, a.Outcome, status, a.Reason, a.Error})
				if a.Attempted && len(a.Result) > 0 {
					rows := decodeCaptureSymbols(a, loc)
					for j := range rows {
						row := &rows[j]
						row.Encoding, row.EncodingBasis = out.Encoding, out.EncodingBasis
						if view.Manifest.Evidence != nil {
							row.Occurrence = encodeCaptureOccurrence(captureOccurrence{captureOccurrenceVersion, *view.Manifest.Evidence, a.ID, a.Method, row.Locator.ResultPath})
						}
						qualifyCaptureSymbol(ctx, view, row, scopes...)
						if err := captureReadScope(scopes).Err(); err != nil {
							return CaptureSymbols{}, err
						}
						if err := ctx.Err(); err != nil {
							return CaptureSymbols{}, err
						}
					}
					out.Occurrences = append(out.Occurrences, rows...)
				}
			}
		}
		seen := map[string]bool{}
		for _, attempt := range av.Attempts {
			if !seen[attempt.Availability] {
				av.Availability = append(av.Availability, attempt.Availability)
				seen[attempt.Availability] = true
			}
		}
		if len(av.Availability) == 0 {
			av.Availability = []string{"unqueried"}
		}
		out.Availability = append(out.Availability, av)
	}
	// Correspondence is computed before user filters. No first-match extent wins.
	correlateCaptureSymbols(out.Occurrences)
	filtered := make([]CaptureSymbol, 0, len(out.Occurrences))
	for _, row := range out.Occurrences {
		if request.Path != "" && row.Path != request.Path {
			continue
		}
		if request.Name != "" && row.Name != request.Name {
			continue
		}
		filtered = append(filtered, row)
	}
	out.Occurrences = filtered
	if err := ctx.Err(); err != nil {
		return CaptureSymbols{}, err
	}
	return out, nil
}
func qualifyCaptureSymbol(ctx context.Context, view CaptureInspection, row *CaptureSymbol, scopes ...*capturegit.ReadScope) {
	row.SourceResolution = "unresolved"
	row.Candidates = []string{}
	if view.Invocation == nil || view.State == nil {
		row.Limitations = append(row.Limitations, "capture invocation/state unavailable")
		return
	}
	for _, src := range provider.CaptureSources(*view.Invocation, *view.State) {
		if src.File.URI == row.URI && row.URI != "" {
			row.Candidates = append(row.Candidates, src.File.Path)
		}
	}
	if len(row.Candidates) != 1 {
		if len(row.Candidates) > 1 {
			row.SourceResolution = "ambiguous"
		} else {
			row.SourceResolution = "foreign-or-unselected"
		}
		row.Limitations = append(row.Limitations, "explicit URI does not resolve to exactly one selected source")
		return
	}
	row.Path = row.Candidates[0]
	// Retained identity is evidence even when the local bytes are unavailable.
	// SourceResolution, not the presence of these fields, says whether it was verified.
	if repository := view.Invocation.GitBefore.Repository; repository != nil {
		copy := *repository
		row.Repository = &copy
	}
	for _, source := range provider.CaptureSources(*view.Invocation, *view.State) {
		if source.File.Path == row.Path && source.Git != nil {
			copy := *source.Git
			row.Source = &copy
		}
	}
	row.SourceResolution = "selected-unverified"
	if captureSupportPath(view, row.Path) {
		row.SourceResolution = "support-unverified"
	}
	if len(row.Limitations) > 0 {
		return
	} // ambiguous wire shape never acquires readable authority
	if !sourceposition.Supported(row.Encoding) {
		row.Limitations = append(row.Limitations, "unsupported replay-established position encoding")
		return
	}
	if row.Range == nil {
		row.Limitations = append(row.Limitations, "reported extent unavailable")
		return
	}
	extent, err := readCaptureAdmittedSourceView(ctx, view, CaptureSourceRequest{Path: row.Path, Encoding: row.Encoding, Range: *row.Range}, scopes...)
	if err != nil {
		row.SourceResolution = "unavailable"
		row.Limitations = append(row.Limitations, err.Error())
		return
	}
	row.Repository = &extent.Repository
	row.Source = &extent.Source
	if row.SelectionRange != nil {
		selection, e := readCaptureAdmittedSourceView(ctx, view, CaptureSourceRequest{Path: row.Path, Encoding: row.Encoding, Range: *row.SelectionRange}, scopes...)
		if e != nil {
			row.Limitations = append(row.Limitations, e.Error())
			return
		}
		if selection.StartByte < extent.StartByte || selection.EndByte > extent.EndByte {
			row.Limitations = append(row.Limitations, "selectionRange is outside reported extent")
			return
		}
		if view.Manifest.Evidence != nil {
			raw, _ := json.Marshal(struct {
				Version    string
				Evidence   Reference
				Repository capturegit.Repository
				Source     capturegit.Source
				Name       string
				Kind       int32
				Encoding   string
				Selection  sourceposition.Range
			}{captureSubjectVersion, *view.Manifest.Evidence, extent.Repository, extent.Source, row.Name, row.Kind, row.Encoding, *row.SelectionRange})
			row.Subject = captureSubjectVersion + ":" + identity(raw).ID
		}
	} else {
		row.Limitations = append(row.Limitations, "no selection evidence; location excerpt only")
	}
	row.SourceResolution = "verified-selected-source"
	if captureSupportPath(view, row.Path) {
		row.SourceResolution = "verified-support-source"
	}
	row.Readable = true
}
func correlateCaptureSymbols(rows []CaptureSymbol) {
	// Classification is subject-wide; cache false as well as true so repeated
	// equal/nested observations do not rerun the pairwise classifier per row.
	conflicts := map[string]bool{}
	for i := range rows {
		row := &rows[i]
		row.Correspondence = "unresolved"
		if row.Subject == "" {
			continue
		}
		row.Correspondence = "exact-source-selection"
		variants := map[string]int{}
		conflicting, classified := conflicts[row.Subject]
		var extents []sourceposition.Range
		for j := range rows {
			other := &rows[j]
			if other.Subject == row.Subject {
				row.Supporting = append(row.Supporting, other.Locator)
				variants[other.Locator.Method]++
				if !classified && other.Range != nil {
					extents = append(extents, *other.Range)
				}
			} else if other.Subject != "" && other.Path == row.Path && other.Name == row.Name && other.Kind == row.Kind {
				row.Correspondence = "ambiguous-name-correspondence; exact-selection-subject-retained"
			}
		}
		if !classified {
			_, conflicting = sourceposition.NestedExtent(extents)
			conflicts[row.Subject] = conflicting
		}
		if conflicting && len(row.Conflicts) == 0 {
			row.Conflicts = append(row.Conflicts, "same subject has non-nested reported outer extents; no canonical extent")
		}
		for _, n := range variants {
			if n > 1 {
				row.Correspondence = "multiple-observed-candidates; exact-selection-subject-retained"
				break
			}
		}
	}
}
func readCaptureSymbolView(ctx context.Context, view CaptureInspection, token string) (CaptureSymbol, CaptureSourceRange, error) {
	row, err := inspectCaptureSymbolView(ctx, view, token)
	if err != nil {
		return CaptureSymbol{}, CaptureSourceRange{}, err
	}
	if !row.Readable || row.Range == nil {
		return row, CaptureSourceRange{}, fmt.Errorf("capture symbol: occurrence extent unavailable: %s", strings.Join(row.Limitations, "; "))
	}
	src, err := readCaptureAdmittedSourceView(ctx, view, CaptureSourceRequest{Path: row.Path, Encoding: row.Encoding, Range: *row.Range})
	return row, src, err
}
