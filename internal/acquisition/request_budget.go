package acquisition

import (
	math "math"
)

// requestCountStop is shared by execution and deterministic record replay.
// Overflow is not a budget: incrementing would destroy truthful accounting.
func requestCountStop(attempts int, budget *int) string {
	if attempts < 0 || attempts == math.MaxInt {
		return "REQUEST_COUNT_OVERFLOW"
	}
	if budget != nil && attempts >= *budget {
		return "MAX_REQUESTS"
	}
	return ""
}
