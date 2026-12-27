package acquisition

import (
	json "encoding/json"
	errors "errors"
)

// CompletionPolicy versions completion independently of traversal roots.
// Absence is unsupported and must never be silently upgraded.
type CompletionPolicy string

const RequestScopeV1 CompletionPolicy = "REQUEST_SCOPE_V1"

// CensusEvidenceV1 preserves conservative evidence completeness: unresolved roots,
// failed or bounded expansions, binding gaps and omissions remain incomplete.
// A depth frontier is retained evidence, not proof of full acquisition. This
// policy does not manufacture a trace RequestCompletion report. Scope discovery
// completeness remains separately accounted by the census owner.
const CensusEvidenceV1 CompletionPolicy = "CENSUS_EVIDENCE_V1"

// ValidateIntentPolicies is the shared fail-closed intent boundary for live and
// retained requests. It supplies no policy when a field is absent.
func ValidateIntentPolicies(r Request) error {
	if r.CompletionPolicy != CensusEvidenceV1 && (r.CompletionPolicy != RequestScopeV1 || r.Mode != Slice || r.RootTraversalPolicy != IndependentRootsV1 || r.frozenQueryPrivate()) {
		return errors.New("unsupported completion policy")
	}
	if r.RootTraversalPolicy != CensusFrontiersV1 && r.RootTraversalPolicy != IndependentRootsV1 {
		return errors.New("unsupported root traversal policy")
	}
	return nil
}

func (p *CompletionPolicy) UnmarshalJSON(raw []byte) error {
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return err
	}
	if CompletionPolicy(value) != RequestScopeV1 && CompletionPolicy(value) != CensusEvidenceV1 {
		return errors.New("unsupported completion policy")
	}
	*p = CompletionPolicy(value)
	return nil
}
