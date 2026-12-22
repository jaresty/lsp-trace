// Package structuralgrouping owns the source-neutral eligible-unit policy.
// Evidence adapters validate custody above this package; views never infer weights.
package structuralgrouping

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	ac "lsp-trace/internal/acquisition"
	"lsp-trace/internal/directionalraw"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/lsp"
	wa "lsp-trace/internal/workspaceacquisition"
	"math"
	"sort"
)

const MixedGroupingInputVersion = "lsp-trace.retained-workspace-grouping-input.v1"
const MixedGroupingInputVersionV2 = "lsp-trace.retained-workspace-grouping-input.v2"
const MixedWeightPolicyV2 = "CANDIDATE_RAW_CALL_SITE_DR_NONIDENTITY_UNIT_V2"
const MixedIdentityOnlyDisposition = "IDENTITY_ONLY_EVIDENCE_NOT_WEIGHT"
const MixedEndpointPolicy = "EXACT_NODE_FIELDS_NAMESPACE_LANGUAGE_ENCODING_SUPPLIED_VERSION_BYTES_V1"
const MixedWeightPolicy = "CANDIDATE_RAW_CALL_SITE_DR_UNIT_V1"

type MixedEndpointWitness struct {
	ExecutionID, Role string
	Ordinal           int
}
type MixedGroupingNode struct {
	ID        string
	Node      graph.Node
	Source    wa.SourceIdentity
	Witnesses []MixedEndpointWitness
}
type MixedGroupingDisposition struct {
	Key                                MixedOccurrenceKey
	Kind, From, To, Disposition        string
	BindingExecutions                  []string
	WeightNumerator, WeightDenominator uint64
}
type MixedGroupingRoot struct {
	Projection          MixedRootProjection
	NodeID, Disposition string
}
type MixedGroupingInput struct {
	Version, SealDigest, EndpointPolicy, WeightPolicy, PolicyStatus string
	Authority                                                       int
	Accepted                                                        bool
	Completeness, Absence, SourceCeiling                            string
	Namespace                                                       wa.Namespace
	Nodes                                                           []MixedGroupingNode
	Roots                                                           []MixedGroupingRoot
	Occurrences                                                     MixedOccurrenceInput
	Dispositions                                                    []MixedGroupingDisposition
	SourceObservations                                              []SourceObservation `json:",omitempty"`
	Executions                                                      []ExecutionWitness  `json:",omitempty"`
	SourceExclusions                                                []SourceExclusion   `json:",omitempty"`
}

func NativeNode(i lsp.CallHierarchyItem) graph.Node {
	return graph.NewNode(graph.Item{Name: i.Name, Kind: i.Kind, Detail: i.Detail, URI: i.URI, Range: graph.Range{Start: graph.Position(i.Range.Start), End: graph.Position(i.Range.End)}, SelectionRange: graph.Range{Start: graph.Position(i.SelectionRange.Start), End: graph.Position(i.SelectionRange.End)}})
}

// Native occurrence identity never contains a root, use ID, location/body hash,
// or review-group ID. SiteOrdinal=-1 denotes an entry (or a D/R occurrence).
type MixedOccurrenceKey struct {
	ExecutionID  string
	Method       string
	Direction    ac.Direction
	EntryOrdinal int
	SiteOrdinal  int
}
type MixedOccurrence struct {
	Key          MixedOccurrenceKey
	Unit         string // CALL_ENTRY | CALL_SITE | DEFINITION | REFERENCE
	Multiplicity uint64 // always one native occurrence, never number of root uses
	Raw          []byte
}

// CALL_ENTRY and CALL_SITE are separate dimensions. They must NOT be summed to
// derive a single graph weight. Empty-site entries have entry mass but no site.
// These are observed units, not completeness totals; consult Facets for unavailable data.
type MixedMass struct{ CallEntries, CallSites, Definitions, References uint64 }
type MixedFacet struct {
	ExecutionID, Method, State string // OBSERVED_EMPTY | OBSERVED_NONEMPTY | UNAVAILABLE
	EntryCount                 *int
	SiteCount                  *int // nil for unavailable/missing/null sites or not a CALLS facet
}
type MixedRootRef struct{ BatchID, TargetID string }
type MixedRootProjection struct {
	Root           MixedRootRef
	CensusOrdinal  int
	SymbolIdentity string
	ExecutionIDs   []string
	Occurrences    []MixedOccurrenceKey
}
type MixedOccurrenceInput struct {
	SealDigest  string
	Occurrences []MixedOccurrence
	Facets      []MixedFacet
	Roots       []MixedRootProjection
	Mass        MixedMass
}

func RelationMethod(m string) bool {
	switch m {
	case "callHierarchy/incomingCalls", "callHierarchy/outgoingCalls", "textDocument/definition", "textDocument/references":
		return true
	}
	return false
}
func CallDirection(m string) ac.Direction {
	if m == "callHierarchy/incomingCalls" {
		return ac.IncomingDirection
	}
	if m == "callHierarchy/outgoingCalls" {
		return ac.Outgoing
	}
	return ""
}
func OccurrenceUnit(k MixedOccurrenceKey) string {
	if k.Direction != "" {
		if k.SiteOrdinal >= 0 {
			return "CALL_SITE"
		}
		return "CALL_ENTRY"
	}
	if k.Method == "textDocument/definition" {
		return "DEFINITION"
	}
	return "REFERENCE"
}
func OccurrenceLess(a, b MixedOccurrenceKey) bool {
	if a.ExecutionID != b.ExecutionID {
		return a.ExecutionID < b.ExecutionID
	}
	if a.Method != b.Method {
		return a.Method < b.Method
	}
	if a.Direction != b.Direction {
		return a.Direction < b.Direction
	}
	if a.EntryOrdinal != b.EntryOrdinal {
		return a.EntryOrdinal < b.EntryOrdinal
	}
	return a.SiteOrdinal < b.SiteOrdinal
}
func OrderedKeys(set map[MixedOccurrenceKey]bool) []MixedOccurrenceKey {
	out := make([]MixedOccurrenceKey, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return OccurrenceLess(out[i], out[j]) })
	return out
}
func AddMass(m *MixedMass, k MixedOccurrenceKey) error {
	var n *uint64
	switch OccurrenceUnit(k) {
	case "CALL_ENTRY":
		n = &m.CallEntries
	case "CALL_SITE":
		n = &m.CallSites
	case "DEFINITION":
		n = &m.Definitions
	case "REFERENCE":
		n = &m.References
	default:
		return errors.New("unknown occurrence unit")
	}
	if *n == math.MaxUint64 {
		return errors.New("occurrence mass overflow")
	}
	*n++
	return nil
}
func NativeEntries(raw []byte) ([][]byte, error) {
	trimmed := bytes.TrimSpace(raw)
	if bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	if len(trimmed) == 0 {
		return nil, errors.New("absent native result")
	}
	if trimmed[0] != '[' {
		return [][]byte{bytes.Clone(trimmed)}, nil
	}
	spans, err := directionalraw.Elements(raw)
	if err != nil {
		return nil, err
	}
	out := make([][]byte, len(spans))
	for i, s := range spans {
		out[i] = bytes.Clone(raw[s[0]:s[1]])
	}
	return out, nil
}

func uniqueMixedStrings(in []string) []string {
	out := in[:0]
	for _, s := range in {
		if len(out) == 0 || out[len(out)-1] != s {
			out = append(out, s)
		}
	}
	return out
}

func mixedHash(domain string, v any) string {
	b, _ := json.Marshal(v)
	return fmt.Sprintf("sha256:%x", sha256.Sum256(append(append([]byte(domain), 0), b...)))
}

const InputVersion = "lsp-trace.structural-grouping-input.v1"

type SourceObservation struct {
	ID              string
	Namespace       wa.Namespace
	Identity        wa.SourceIdentity
	Encoding        string
	RevisionKind    string // DOCUMENT_VERSION or CONTENT_SHA256; never a fabricated document revision.
	VersionPresence string
	Missing         []string
}

func (s SourceObservation) Complete() bool {
	return s.ID != "" && s.Identity.URI != "" && s.Identity.LanguageID != "" && (s.Identity.Version > 0 || s.RevisionKind == "CONTENT_SHA256") && s.Identity.ContentSHA256 != "" && s.Encoding != "" && len(s.Missing) == 0
}

// SourceExclusion records a failed source join; it is not an absence claim.
type SourceExclusion struct {
	ExecutionID, URI, Reason string
	CandidateSourceIDs       []string
}

type ExecutionWitness struct {
	ID, SourceID string
	Order        int64
	Sources      map[string]string
}
