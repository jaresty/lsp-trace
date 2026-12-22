package mcpcontract

import (
	"fmt"
	"lsp-trace/internal/operation"
	"testing"
)

func TestPresentationSchemaExactNumberValidation(t *testing.T) {
	validator, err := NewOperationInputValidator()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		number string
		valid  bool
	}{{"9007199254740993", true}, {"18446744073709551615", true}, {"9007199254740993.5", false}, {"18446744073709551615.5", false}, {"-1", false}} {
		t.Run(tc.number, func(t *testing.T) {
			raw := []byte(fmt.Sprintf(`{"input":"{}","seed":%s,"pagerank_top_k":2,"hub_top_k":2}`, tc.number))
			for name, check := range map[string]func([]byte) error{"schema": func(b []byte) error { return ValidateJSON(ProgramCLeidenInputID, b) }, "operation": func(b []byte) error { return validator.ValidateOperationInput(operation.ProgramCLeiden, b) }} {
				if err := check(raw); (err == nil) != tc.valid {
					t.Fatalf("%s exact integer validation changed: %v", name, err)
				}
			}
		})
	}
	// These schemas intentionally say nonnegative integer, not uint64. Native
	// range/lexical admission is separately checked before executor invocation;
	// the transport must not rely on floating-point conversion to enforce it.
}
