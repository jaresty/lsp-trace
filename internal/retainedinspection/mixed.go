package retainedinspection

import (
	"bytes"
	"encoding/json"
	"errors"
	jsonschema "github.com/santhosh-tekuri/jsonschema/v6"
	"io"
	"lsp-trace/internal/strictjson"
	"sync"
)

const (
	MixedMode                        = "MIXED_REFERENCE_PROJECTION"
	InputSchemaV4ID                  = "https://jaresty.github.io/lsp-trace/mcp/schemas/input-inspect-hydrated.v4.schema.json"
	MixedProjectionVersion           = "lsp-trace.mixed-source-projection.v1"
	MixedProjectionSchemaID          = "https://jaresty.github.io/lsp-trace/schemas/" + MixedProjectionVersion + ".schema.json"
	MixedDomainErrorEnvelopeSchemaID = "https://jaresty.github.io/lsp-trace/mcp/schemas/envelope-inspect-hydrated-mixed-domain-error.v1.schema.json"
	MixedArtifactEnvelopeSchemaID    = "https://jaresty.github.io/lsp-trace/mcp/schemas/envelope-inspect-hydrated-mixed-artifact.v1.schema.json"
)

type MixedSelection struct {
	BindingID     string `json:"binding_id"`
	ObservationID string `json:"observation_id,omitempty"`
}

// Limits are positive, caller supplied and optional. Absence imposes no quota.
type MixedLimits struct {
	MaxParentBytes *uint64 `json:"max_parent_bytes,omitempty"`
	MaxSourceBytes *uint64 `json:"max_source_bytes,omitempty"`
	MaxOutputBytes *uint64 `json:"max_output_bytes,omitempty"`
}
type MixedRequest struct {
	Mode       string           `json:"mode"`
	Manifest   string           `json:"manifest"`
	Validation string           `json:"validation"`
	Body       string           `json:"body"`
	Selections []MixedSelection `json:"selections"`
	Limits     *MixedLimits     `json:"limits,omitempty"`
}

var mixedInputOnce sync.Once
var mixedInputCompiled *jsonschema.Schema
var mixedInputErr error

func ValidateInputJSONV4(raw []byte) error {
	mixedInputOnce.Do(func() {
		c := jsonschema.NewCompiler()
		doc, e := jsonschema.UnmarshalJSON(bytes.NewReader(InputSchemaV4()))
		if e == nil {
			e = c.AddResource(InputSchemaV4ID, doc)
		}
		if e == nil {
			mixedInputCompiled, e = c.Compile(InputSchemaV4ID)
		}
		mixedInputErr = e
	})
	if mixedInputErr != nil {
		return mixedInputErr
	}
	doc, e := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if e != nil {
		return e
	}
	return mixedInputCompiled.Validate(doc)
}

func DecodeMixed(raw []byte) (MixedRequest, error) {
	var r MixedRequest
	if err := strictjson.RejectDuplicates(raw); err != nil {
		return r, err
	}
	if err := ValidateInputJSONV4(raw); err != nil {
		return r, err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&r); err != nil {
		return r, err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return r, errors.New("trailing request JSON")
	}
	if r.Mode != MixedMode || r.Manifest == "" || r.Selections == nil || (r.Validation != "METADATA" && r.Validation != "SEMANTIC") || (r.Body != "OMIT" && r.Body != "INCLUDE") || (r.Validation == "METADATA" && r.Body != "OMIT") {
		return r, errors.New("invalid mixed projection options")
	}
	seen := map[MixedSelection]bool{}
	for _, s := range r.Selections {
		if s.BindingID == "" || seen[s] {
			return r, errors.New("empty or duplicate mixed selection")
		}
		seen[s] = true
	}
	if r.Limits != nil {
		for _, v := range []*uint64{r.Limits.MaxParentBytes, r.Limits.MaxSourceBytes, r.Limits.MaxOutputBytes} {
			if v != nil && *v == 0 {
				return r, errors.New("optional limits must be positive")
			}
		}
	}
	return r, nil
}

// V4 is additive: the V3 branches are copied without changing their contracts.
func InputSchemaV4() []byte {
	var s map[string]any
	_ = json.Unmarshal(InputSchemaV3(), &s)
	s["$id"] = InputSchemaV4ID
	text := map[string]any{"type": "string", "minLength": 1}
	limit := map[string]any{"type": "integer", "minimum": 1}
	selection := obj(map[string]any{"binding_id": text, "observation_id": text}, "binding_id")
	mixed := obj(map[string]any{
		"mode": map[string]any{"const": MixedMode}, "manifest": text,
		"output_selector": text, "detail": map[string]any{"enum": []string{"compact", "full"}},
		"validation": map[string]any{"enum": []string{"METADATA", "SEMANTIC"}},
		"body":       map[string]any{"enum": []string{"OMIT", "INCLUDE"}},
		"selections": map[string]any{"type": "array", "uniqueItems": true, "items": selection},
		"limits":     obj(map[string]any{"max_parent_bytes": limit, "max_source_bytes": limit, "max_output_bytes": limit}),
	}, "mode", "manifest", "validation", "body", "selections")
	mixed["allOf"] = []any{map[string]any{"if": map[string]any{"properties": map[string]any{"validation": map[string]any{"const": "METADATA"}}}, "then": map[string]any{"properties": map[string]any{"body": map[string]any{"const": "OMIT"}}}}}
	s["oneOf"] = append(s["oneOf"].([]any), mixed)
	b, _ := json.Marshal(s)
	return b
}
func MixedDomainErrorEnvelopeSchema() []byte {
	var s map[string]any
	_ = json.Unmarshal(DomainErrorEnvelopeSchema(), &s)
	s["$id"] = MixedDomainErrorEnvelopeSchemaID
	p := s["properties"].(map[string]any)
	p["envelope_schema_id"] = map[string]any{"const": MixedDomainErrorEnvelopeSchemaID}
	p["state"] = map[string]any{"enum": []string{"INVALID_REQUEST", "PROJECTION_FAILED", "CANCELLED", "PARENT_MISSING", "PARENT_CORRUPT", "MANIFEST_MISMATCH", "ENTRY_MISSING", "UNAVAILABLE", "STORAGE_CLASS_MISMATCH", "CUSTODY_MISMATCH", "RESOLUTION_FAILED", "IDENTITY_MISMATCH", "MISSING", "CORRUPT", "WITHHELD", "COLLECTED", "LIMIT", "AMBIGUOUS_SOURCE_OBSERVATION"}}
	b, _ := json.Marshal(s)
	return b
}

func MixedArtifactEnvelopeSchema() []byte {
	var s map[string]any
	_ = json.Unmarshal(ArtifactEnvelopeSchema(), &s)
	s["$id"] = MixedArtifactEnvelopeSchemaID
	p := s["properties"].(map[string]any)
	p["envelope_schema_id"] = map[string]any{"const": MixedArtifactEnvelopeSchemaID}
	p["artifact_schema_id"] = map[string]any{"const": MixedProjectionSchemaID}
	b, _ := json.Marshal(s)
	return b
}
