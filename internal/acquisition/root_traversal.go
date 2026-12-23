package acquisition

import (
	"encoding/json"
	"errors"
)

// RootTraversalPolicy is an explicit semantic intent, not a graph projection.
// Absence preserves historical mode-dependent start sets and serialized bytes.
type RootTraversalPolicy string

// IndependentRootsV1 is the shared current-native trace/slice policy. Both
// requested directions start at each admitted declared target. Per-direction
// expansion, depth and shared budgets are unchanged.
const IndependentRootsV1 RootTraversalPolicy = "INDEPENDENT_ROOTS_V1"

func (p *RootTraversalPolicy) UnmarshalJSON(raw []byte) error {
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return err
	}
	if RootTraversalPolicy(value) != IndependentRootsV1 {
		return errors.New("unsupported root traversal policy")
	}
	*p = RootTraversalPolicy(value)
	return nil
}
