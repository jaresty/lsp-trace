package acquisition

import (
	"encoding/json"
	"errors"
)

// CompletionPolicy versions completion independently of traversal roots.
// Absence preserves historical accounting and must never be silently upgraded.
type CompletionPolicy string

const RequestScopeV1 CompletionPolicy = "REQUEST_SCOPE_V1"

func (p *CompletionPolicy) UnmarshalJSON(raw []byte) error {
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return err
	}
	if CompletionPolicy(value) != RequestScopeV1 {
		return errors.New("unsupported completion policy")
	}
	*p = CompletionPolicy(value)
	return nil
}
