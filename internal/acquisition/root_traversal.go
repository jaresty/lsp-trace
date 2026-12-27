package acquisition

import (
	json "encoding/json"
	errors "errors"
)

// RootTraversalPolicy is an explicit semantic intent, not a graph projection.
// Absence is unsupported; producers must declare the requested traversal.
type RootTraversalPolicy string

// IndependentRootsV1 is the shared current-native trace/slice policy. Both
// requested directions start at each admitted declared target. Per-direction
// expansion, depth and shared budgets are unchanged.
const IndependentRootsV1 RootTraversalPolicy = "INDEPENDENT_ROOTS_V1"

// CensusFrontiersV1 preserves census discovery: Slice incoming traversal starts
// at outgoing frontiers, successful empty observations and identity-only terminals.
// Incoming-only acquisition starts at the declared targets.
const CensusFrontiersV1 RootTraversalPolicy = "CENSUS_FRONTIERS_V1"

func (p *RootTraversalPolicy) UnmarshalJSON(raw []byte) error {
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return err
	}
	if RootTraversalPolicy(value) != IndependentRootsV1 && RootTraversalPolicy(value) != CensusFrontiersV1 {
		return errors.New("unsupported root traversal policy")
	}
	*p = RootTraversalPolicy(value)
	return nil
}
