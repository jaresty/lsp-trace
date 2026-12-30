// Package refactoring reports read-only, evidence-qualified neighbor overlap.
// Similarity is neither a refactor instruction nor semantic equivalence.
package refactoring

import (
	"errors"
	"lsp-trace/census"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/sourceobject"
	"lsp-trace/internal/sourceposition"
	"lsp-trace/structure"
)

const Version = "lsp-trace.refactoring.v2"
const Policy = "CAPTURE_EXACT_SELECTED_SUBJECT_DIRECTION_NEIGHBORS_V2"
const CandidateSelection = "QUALIFIED_SELECTED_FILE_FUNCTION_METHOD_SUBJECTS; NOT_INVENTORY_SEED_ROOT_ELIGIBILITY"
const Qualification = "authority=0; accepted=false; completeness=UNKNOWN; absence=PROHIBITED; ANALYZED_VERSION_UNVERIFIED. Provider result-payload observations, not authenticated custody. Candidates are qualified selected-file function/method subjects, not inventory seed-root eligibility. Every occurrence and distinct extent is retained; reading requires an explicit occurrence. Support-only subjects may be neighbors, never candidates. Neighbor sets contain distinct exact qualified returned subjects, including self, without call-site weighting. Source readability is not provider availability. Incomplete/conflicting observations are not complete empty sets. All pairs are reported without caps. Families are connected components, not cliques, abstractions or equivalent behavior. No similarity is added to Leiden weights."

var ErrInvalid = errors.New("refactoring: invalid or ambiguous evidence binding")

type Symbol struct {
	ID                            string
	NativeID                      string
	Name                          string
	Kind                          int
	URI                           string
	Range, SelectionRange         graph.Range
	Source                        *sourceobject.Identity `json:",omitempty"`
	Occurrences                   []census.CaptureSymbol
	Extents                       []CaptureExtent
	SelectedSource, SupportSource bool
	ExclusionReason               string `json:",omitempty"`
}

type CaptureExtent struct {
	Range       sourceposition.Range
	Occurrences []string
}
type Binding struct {
	ExecutionID, Method, State string
	Params                     sourceobject.Identity
	Result                     *sourceobject.Identity `json:",omitempty"`
	EntryOrdinals              []int
	Uses                       []string
	Observation                census.CaptureCallObservation
}
type Candidate struct {
	Symbol                Symbol
	State                 string
	Neighbors             []Symbol
	ObservedNeighborCount int
	Evidence              []Binding
	Limitations           []string
	Community             string `json:",omitempty"`
}
type Pair struct {
	Left, Right             Symbol
	LeftState, RightState   string
	State                   string
	Shared                  []Symbol
	SharedCount, UnionCount *int     `json:",omitempty"`
	Score                   *float64 `json:",omitempty"`
	Admitted                bool
}
type Family struct {
	Members                                []string
	PairIndices, QualifyingPairs, GapPairs []int
	Qualification                          string
}
type Report struct {
	PositionEncoding                                 string
	Authority                                        int
	Accepted                                         bool
	Completeness, Absence, SourceCeiling             string
	Version, Direction, Scope, Policy, Qualification string
	Census                                           census.Reference
	CensusStatus, Availability                       string
	Structure                                        *structure.CaptureResult `json:",omitempty"`
	CandidateSelection                               string
	Calls                                            []census.CaptureCallObservation
	Revision                                         sourceobject.Identity
	GlobalDependencies                               []sourceobject.Identity
	Candidates                                       []Candidate
	Pairs                                            []Pair
	Families                                         []Family
	EligibleCount, PairCount                         int
	Truncated                                        bool
	Excluded                                         []Symbol
	Limitations                                      []string
}
