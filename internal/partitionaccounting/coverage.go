// Package partitionaccounting defines the display-only portable coverage of a
// frozen acquisition. These values grant no execution or evidence authority.
package partitionaccounting

import "lsp-trace/internal/lsp"

type Member struct {
	File            string
	EligibleSource  bool
	DocumentSymbols string
}
type Gap struct {
	Method, File    string
	Line, Character uint32
}

// Query is a range-scoped successful provider exchange, not a transferred
// target or semantic admission. File and position identify the request only.
type Query struct {
	File, Method, Disposition string
	Line, Character           uint32
}

// Call is one observed outgoing reply within this range, not graph admission.
// Files are relative plan paths. Ranges are half-open UTF-16 positions. Operation
// is the provider request ID scoped to the enclosing range/completion, not a
// globally unique relation ID. Omission is not evidence of absence.
type Call struct {
	Method, CallerFile, CalleeFile             string
	Operation                                  uint64
	CallerSelection, CalleeSelection, Callsite lsp.Range
}

// Selection identifies a checked UTF-16 documentSymbol selection within this completion.
type Selection struct {
	File, Name string
	Span       lsp.Range
	Operation  uint64
}

// Candidate identifies an enumerated callable, not a selected target or a group.
type Candidate struct {
	Evidence                   string `json:",omitempty"` // portable inventory only; no execution authority
	FileOrdinal, Ordinal, Kind int
	Path                       string
	URI                        string `json:",omitempty"` // private locator; omitted from portable rows
	Name, Outcome, Reason      string
	Declaration, Selection     lsp.Range
	SourceDigest               [32]byte
}

// A missing Candidates block is legacy/unknown. A present empty block is an observation.
type CandidateCoverage struct {
	Partial bool
	Rows    []Candidate
}

type Range struct {
	Candidates       *CandidateCoverage `json:",omitempty"`
	Observation      string             `json:",omitempty"`
	SelectionPartial bool               `json:",omitempty"`
	Selections       []Selection        `json:",omitempty"`
	Calls            []Call             `json:",omitempty"`
	ObservedQueries  []Query            `json:",omitempty"`
	Ordinal          int
	Completion       string
	Members          []Member
	Unavailable      []Gap
}
type Coverage struct {
	Run, Plan, Denominator       string
	PlanMembers, EligibleSources int
	Ranges                       []Range
}
