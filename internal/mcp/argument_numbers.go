package mcp

import (
	"encoding/json"
	"math"
)

// Only for schema-bounded coordinates, resource diagnostics and timeout
// comparisons. Transport values themselves remain json.Number; never use this
// helper for seeds, generations, retained evidence, or forwarded arguments.
func boundedArgumentNumber(value any) (float64, bool) {
	var f float64
	switch n := value.(type) {
	case json.Number:
		var err error
		f, err = n.Float64()
		if err != nil {
			return 0, false
		}
	case float64:
		f = n
	default:
		return 0, false
	}
	if math.IsNaN(f) || math.IsInf(f, 0) || math.Abs(f) > 9007199254740991 {
		return 0, false
	}
	return f, true
}
func zeroArgumentNumber(value any) bool { n, ok := boundedArgumentNumber(value); return ok && n == 0 }
