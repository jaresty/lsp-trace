// Package refactoring reports read-only, evidence-qualified neighbor overlap.
// Similarity is neither a refactor instruction nor semantic equivalence.
package refactoring

import (
	"errors"
	"lsp-trace/census"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/sourceobject"
	"lsp-trace/structure"
)

const Version = "lsp-trace.refactoring.v1"
const Policy = "SOURCE_QUALIFIED_FUNCTION_METHOD_QUERY_AND_RETURN_WITNESSES_V1"
const Qualification = "authority=0; accepted=false; completeness=UNKNOWN; absence=PROHIBITED; ANALYZED_VERSION_UNVERIFIED. Provider result-payload observations, not authenticated custody. Eligible functions (kind 12) and methods (kind 6) use the existing exact namespace/language/encoding/source-revision endpoint policy; retained source identity is required, bodies are not read. Neighbor sets include distinct observation-supported qualified returned endpoints, including self endpoints, without call-site weighting. Missing/excluded endpoints or incomplete/conflicting observations are not empty sets. All pairs are reported without caps. Components are connected candidate families, not cliques, abstractions, or equivalent behavior. No historical experiment parity is claimed; no similarity is added to Leiden weights."

var ErrInvalid = errors.New("refactoring: invalid or ambiguous evidence binding")

type Symbol struct {
	ID                    string
	NativeID              string
	Name                  string
	Kind                  int
	URI                   string
	Range, SelectionRange graph.Range
	Source                *sourceobject.Identity `json:",omitempty"`
}
type Binding struct {
	ExecutionID, Method, State string
	Params                     sourceobject.Identity
	Result                     *sourceobject.Identity `json:",omitempty"`
	EntryOrdinals              []int
	Uses                       []string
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
	Structure                                        *structure.Result `json:",omitempty"`
	GlobalDependencies                               []sourceobject.Identity
	Candidates                                       []Candidate
	Pairs                                            []Pair
	Families                                         []Family
	EligibleCount, PairCount                         int
	Truncated                                        bool
	Excluded                                         []Symbol
	Limitations                                      []string
}
