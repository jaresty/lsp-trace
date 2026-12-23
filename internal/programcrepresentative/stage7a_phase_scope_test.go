package programcrepresentative

import (
	"lsp-trace/internal/phasereviewtest"
	"testing"
)

// Historical Stage7A write set, moved unchanged from source_context_red_test.go.
// This is not an allow-list for ongoing repository development.
func historicalStage7AWriteSet() map[string]bool {
	return map[string]bool{
		"internal/censuscontinuation/programc_qualification_subject.go":               true,
		"internal/censuscontinuation/programc_qualification_subject_test.go":          true,
		"internal/censuscontinuation/programc_qualification_verifier_private.go":      true,
		"internal/censuscontinuation/programc_qualification_verifier_private_test.go": true,
		"internal/censuscontinuation/programc_stage6_adapter_v2_private.go":           true,
		"internal/censuscontinuation/programc_stage6_adapter_v2_private_test.go":      true,
		"internal/censuscontinuation/programc_v2_preflight_private.go":                true,
		"internal/censuscontinuation/programc_v2_preflight_private_test.go":           true,
		"internal/censuscontinuation/programc_transition.go":                          true,
		"internal/censuscontinuation/programc_transition_test.go":                     true,
		"internal/integratedconformance/harness_test.go":                              true,
		"internal/inventorysuccessor/coordinator.go":                                  true,
		"internal/inventorysuccessor/coordinator_test.go":                             true,
		"internal/inventoryworkflow/qualification_subject.go":                         true,
		"internal/inventoryworkflow/qualification_subject_surface_test.go":            true,
		"internal/inventoryworkflow/workflow_production_test.go":                      true,
		"internal/programcrepresentative/qualification_subject.go":                    true,
		"internal/programcrepresentative/qualification_subject_builders_test.go":      true,
		"internal/programcrepresentative/qualification_subject_test.go":               true,
		"internal/programcrepresentative/mechanics_v2.go":                             true,
		"internal/programcrepresentative/mechanics_v2_limits_internal_test.go":        true,
		"internal/programcrepresentative/mechanics_v2_prepared_benchmark_test.go":     true,
		"internal/programcrepresentative/mechanics_v2_prepared_external_test.go":      true,
		"internal/programcrepresentative/mechanics_v2_prepared_test.go":               true,
		"internal/programcrepresentative/mechanics_v2_test.go":                        true,
		"internal/programcrepresentative/source_context.go":                           true,
		"internal/programcrepresentative/source_context_red_test.go":                  true,
		"internal/programcrepresentative/stage7b_custody.go":                          true,
		"internal/programcrepresentative/stage7b_causal_red_test.go":                  true,
		"internal/programc/stage7c_artifacts_red_test.go":                             true,
		"internal/programc/stage7c_coupling.go":                                       true,
		"internal/programc/stage7c_instability.go":                                    true,
	}
}

func TestStage7AHistoricalScopeControlled(t *testing.T) {
	allowed := historicalStage7AWriteSet()
	for p := range allowed {
		if err := phasereviewtest.CheckPaths(allowed, []string{p}); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{"go.mod", "acquisitionops/executor_test.go", "unrelated.go"} {
		if err := phasereviewtest.CheckPaths(allowed, []string{p}); err == nil {
			t.Fatalf("ASSERT_STAGE7_DIFF_SCOPE_FORBIDS_STAGE7B_STAGE7C_PUBLIC_OR_DOC: accepted %s", p)
		}
	}
}
