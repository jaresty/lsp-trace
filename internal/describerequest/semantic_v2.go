package describerequest

import (
	bytes "bytes"
	json "encoding/json"
	errors "errors"
	io "io"
)

const (
	ConsumerResolvedV2   = "RESOLVED"
	ConsumerUnresolvedV2 = "UNRESOLVED"
)

type ConsumerNeedV2 struct {
	Status string `json:"status"`
	Value  string `json:"value"`
}

type ProvidedBehaviorV2 struct {
	Value            string `json:"value"`
	ConsumerRelative bool   `json:"consumer_relative"`
}

type CitationSuggestionsV2 struct {
	TargetRole           []string `json:"target_role"`
	ConsumerNeed         []string `json:"consumer_need"`
	ProvidedBehavior     []string `json:"provided_behavior"`
	BoundaryContribution []string `json:"boundary_contribution"`
	Limitations          []string `json:"limitations"`
}

// InvariantV2 records a source-qualified observation or documented intent, not proof.
type InvariantV2 struct {
	Statement string   `json:"statement"`
	Kind      string   `json:"kind"`
	Evidence  []string `json:"evidence"`
}

type SemanticResponseV2 struct {
	Invariants           []InvariantV2          `json:"invariants,omitempty"`
	Questions            []string               `json:"questions,omitempty"`
	Verdict              string                 `json:"verdict"`
	TargetRole           string                 `json:"target_role"`
	ConsumerNeed         ConsumerNeedV2         `json:"consumer_need"`
	ProvidedBehavior     ProvidedBehaviorV2     `json:"provided_behavior"`
	BoundaryContribution string                 `json:"boundary_contribution"`
	Limitations          []string               `json:"limitations"`
	CitationSuggestions  *CitationSuggestionsV2 `json:"citation_suggestions,omitempty"`
}

// Semantic parse categories are shared with worker failure classification.
var (
	ErrSemanticSyntaxV2   = errors.New("semantic response v2 syntax")
	ErrSemanticSchemaV2   = errors.New("semantic response v2 schema mismatch")
	ErrSemanticValueV2    = errors.New("semantic response v2 value invalid")
	errInternalValidateV2 = errors.New("semantic response v2 internal validation")
)

// ParseSemanticResponseV2Unbounded retains semantic validation without resource quotas.
func ParseSemanticResponseV2Unbounded(raw []byte) (SemanticResponseV2, []byte, error) {
	return parseSemanticResponseV2(raw, false)
}

func parseSemanticResponseV2(raw []byte, bounded bool) (SemanticResponseV2, []byte, error) {
	var semantic SemanticResponseV2
	if len(raw) == 0 || bounded && len(raw) > 64*1024 || bytes.HasPrefix(raw, []byte{0xef, 0xbb, 0xbf}) || !json.Valid(raw) || rejectDuplicates(raw) != nil {
		return semantic, nil, ErrSemanticSyntaxV2
	}
	var members map[string]json.RawMessage
	if err := json.Unmarshal(raw, &members); err != nil {
		return semantic, nil, ErrSemanticSyntaxV2
	}
	allowed := map[string]bool{"verdict": true, "target_role": true, "consumer_need": true, "provided_behavior": true, "boundary_contribution": true, "limitations": true, "citation_suggestions": true, "invariants": true, "questions": true}
	for key := range members {
		if !allowed[key] {
			return semantic, nil, ErrSemanticSchemaV2
		}
	}
	for _, key := range []string{"verdict", "target_role", "consumer_need", "provided_behavior", "boundary_contribution", "limitations"} {
		if _, ok := members[key]; !ok {
			return semantic, nil, ErrSemanticSchemaV2
		}
	}
	if suggestion, present := members["citation_suggestions"]; present && bytes.Equal(bytes.TrimSpace(suggestion), []byte("null")) {
		return semantic, nil, ErrSemanticValueV2
	}
	for _, key := range []string{"invariants", "questions"} {
		if value, present := members[key]; present && bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return semantic, nil, ErrSemanticValueV2
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&semantic); err != nil {
		var typeErr *json.UnmarshalTypeError
		if errors.As(err, &typeErr) {
			return semantic, nil, ErrSemanticValueV2
		}
		return semantic, nil, ErrSemanticSchemaV2
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return semantic, nil, ErrSemanticSyntaxV2
	}
	if err := validateSemanticV2Kind(semantic, bounded); err != nil {
		return semantic, nil, ErrSemanticValueV2
	}
	canonical, err := json.Marshal(semantic)
	if err != nil {
		return semantic, nil, errInternalValidateV2
	}
	return semantic.Clone(), canonical, nil
}

// Validate checks the bounded semantic value contract used by worker records.
func (s SemanticResponseV2) Validate() error { return validateSemanticV2Kind(s, true) }

func validateSemanticV2Kind(s SemanticResponseV2, bounded bool) error {
	textValid := func(s string) bool { return s != "" && (!bounded || len(s) <= 4096) }
	if s.Verdict != "COMPLETE" && s.Verdict != "ABSTAINED" {
		return errors.New("invalid semantic response v2 verdict")
	}
	if !textValid(s.TargetRole) || !textValid(s.ProvidedBehavior.Value) || !textValid(s.BoundaryContribution) || s.Limitations == nil || bounded && len(s.Limitations) > 8 {
		return errors.New("invalid semantic response v2 bounds")
	}
	if s.ConsumerNeed.Status != ConsumerResolvedV2 && s.ConsumerNeed.Status != ConsumerUnresolvedV2 {
		return errors.New("invalid semantic response v2 consumer status")
	}
	if s.ConsumerNeed.Status == ConsumerResolvedV2 && !textValid(s.ConsumerNeed.Value) || s.ConsumerNeed.Status == ConsumerUnresolvedV2 && s.ConsumerNeed.Value != "" {
		return errors.New("invalid semantic response v2 consumer need")
	}
	for _, limitation := range s.Limitations {
		if !textValid(limitation) {
			return errors.New("invalid semantic response v2 limitation")
		}
	}
	for _, invariant := range s.Invariants {
		if !textValid(invariant.Statement) || (invariant.Kind != "observed" && invariant.Kind != "intended") || len(invariant.Evidence) == 0 {
			return errors.New("invalid semantic response v2 invariant")
		}
		for _, locator := range invariant.Evidence {
			if !textValid(locator) {
				return errors.New("invalid semantic response v2 invariant evidence")
			}
		}
	}
	for _, question := range s.Questions {
		if !textValid(question) {
			return errors.New("invalid semantic response v2 question")
		}
	}
	if s.CitationSuggestions != nil {
		for _, ids := range [][]string{s.CitationSuggestions.TargetRole, s.CitationSuggestions.ConsumerNeed, s.CitationSuggestions.ProvidedBehavior, s.CitationSuggestions.BoundaryContribution, s.CitationSuggestions.Limitations} {
			if bounded && len(ids) > 8 {
				return errors.New("invalid semantic response v2 citation suggestions")
			}
			seen := map[string]bool{}
			for _, id := range ids {
				if !knownCitationSuggestionV2(id) || seen[id] {
					return errors.New("invalid semantic response v2 citation suggestions")
				}
				seen[id] = true
			}
		}
	}
	return nil
}

func knownCitationSuggestionV2(id string) bool {
	switch id {
	case "C1", "C2", "PACKET_SCOPE", "UNRESOLVED_CUSTODY":
		return true
	}
	return false
}

// Clone returns suggestions with independent slices.
func (s CitationSuggestionsV2) Clone() CitationSuggestionsV2 {
	s.TargetRole = append([]string(nil), s.TargetRole...)
	s.ConsumerNeed = append([]string(nil), s.ConsumerNeed...)
	s.ProvidedBehavior = append([]string(nil), s.ProvidedBehavior...)
	s.BoundaryContribution = append([]string(nil), s.BoundaryContribution...)
	s.Limitations = append([]string(nil), s.Limitations...)
	return s
}

// Clone returns a semantic value with independent limitations and suggestions.
func (s SemanticResponseV2) Clone() SemanticResponseV2 {
	if s.Invariants != nil {
		invariants := make([]InvariantV2, len(s.Invariants))
		copy(invariants, s.Invariants)
		for i := range invariants {
			invariants[i].Evidence = append([]string(nil), invariants[i].Evidence...)
		}
		s.Invariants = invariants
	}
	if s.Questions != nil {
		s.Questions = append([]string{}, s.Questions...)
	}
	if s.Limitations != nil {
		cloned := make([]string, len(s.Limitations))
		copy(cloned, s.Limitations)
		s.Limitations = cloned
	}
	if s.CitationSuggestions != nil {
		copy := s.CitationSuggestions.Clone()
		s.CitationSuggestions = &copy
	}
	return s
}
