package mcpcontract_test

import (
	"encoding/json"
	"lsp-trace/internal/mcpcontract"
	"lsp-trace/internal/operation"
	"lsp-trace/internal/programc"
	"strings"
	"testing"
)

func TestProgramCInstabilityNumericalPolicyContract(t *testing.T) {
	v, err := mcpcontract.NewOperationInputValidator()
	if err != nil {
		t.Fatal(err)
	}
	for _, version := range []string{programc.AlgorithmVersion, "gonum-v0.17.1", "caller-selected-version"} {
		raw, _ := json.Marshal(map[string]any{"input": "schema-only", "seeds": []uint64{1, 2}, "algorithm_version": version, "parameters_sha256": "sha256:" + strings.Repeat("a", 64), "resource_policy_sha256": "sha256:" + strings.Repeat("b", 64)})
		err := v.ValidateOperationInput(operation.ProgramCInstability, raw)
		if (err == nil) != (version == programc.AlgorithmVersion) {
			t.Fatalf("ASSERT_NUMERICAL_POLICY_INPUT_CONTRACT: %q %v", version, err)
		}
	}
}
