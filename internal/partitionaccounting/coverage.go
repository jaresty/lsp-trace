// Package partitionaccounting defines the display-only portable coverage of a
// frozen acquisition. These values grant no execution or evidence authority.
package partitionaccounting

type Member struct {
	File            string
	EligibleSource  bool
	DocumentSymbols string
}
type Gap struct {
	Method, File    string
	Line, Character uint32
}
type Range struct {
	Ordinal     int
	Completion  string
	Members     []Member
	Unavailable []Gap
}
type Coverage struct {
	Run, Plan, Denominator       string
	PlanMembers, EligibleSources int
	Ranges                       []Range
}
