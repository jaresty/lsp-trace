package graphprovenance

import ()

// CaptureBudgetV2 is declared historical read accounting, not an authenticated
// filesystem event. Failed attempted reads conservatively charge their bound.
type CaptureBudgetV2 struct {
	RootStatus   string `json:"root_status"`
	Attempts     int    `json:"attempts"`
	ChargedBytes int    `json:"charged_bytes"`
}
