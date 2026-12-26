package mcpcontract

import (
	"encoding/json"
	hi "lsp-trace/internal/hydratedinspection"
	ri "lsp-trace/internal/retainedinspection"
	"strings"
)

const HydratedTool = "lsp_trace_v1_inspect_hydrated"

func MixedHydratedEnvelopeID(id string) string {
	return strings.Replace(id, "/envelope-", "/envelope-inspect-hydrated-mixed-", 1)
}

func HydratedEnvelopeID(id string) string {
	return strings.Replace(id, "/envelope-", "/envelope-inspect-hydrated-", 1)
}

// WithHydratedInspection composes a separate operation-specific contract without
// changing the frozen thirteen-tool manifest or retained-calls registrations.
func WithHydratedInspection(m *Manifest) *Manifest {
	c := *m
	c.Tools = append([]ToolContract{}, m.Tools...)
	c.Schemas = append([]SchemaRegistration{}, m.Schemas...)
	c.Schemas = append(c.Schemas,
		SchemaRegistration{ID: hi.InputSchemaID, Family: "input-inspect-hydrated.v1", Layer: "input", Path: "schemas/input-inspect-hydrated.v1.schema.json"},
		SchemaRegistration{ID: hi.SchemaID, Family: "output-inspect-hydrated.v1", Layer: "artifact", Path: "schemas/output-inspect-hydrated.v1.schema.json"},
	)
	c.Schemas = append(c.Schemas,
		SchemaRegistration{ID: ri.InputSchemaV4ID, Family: "input-inspect-hydrated.v4", Layer: "input", Path: "schemas/input-inspect-hydrated.v4.schema.json"},
		SchemaRegistration{ID: ri.MixedArtifactEnvelopeSchemaID, Family: "envelope-inspect-hydrated-mixed-artifact.v1", Layer: "envelope", Path: "schemas/envelope-inspect-hydrated-mixed-artifact.v1.schema.json"},
		SchemaRegistration{ID: ri.MixedProjectionSchemaID, Family: ri.MixedProjectionVersion, Layer: "artifact", Path: "../../schema/schemas/lsp-trace.mixed-source-projection.v1.schema.json"},
	)
	c.Schemas = append(c.Schemas, SchemaRegistration{ID: ri.MixedDomainErrorEnvelopeSchemaID, Family: "envelope-inspect-hydrated-mixed-domain-error.v1", Layer: "envelope", Path: "schemas/envelope-inspect-hydrated-mixed-domain-error.v1.schema.json"})
	envelopes := []string{ri.MixedArtifactEnvelopeSchemaID, ri.MixedDomainErrorEnvelopeSchemaID}
	for _, kind := range []string{"publication", "compact-publication", "publication-error"} {
		id := MixedHydratedEnvelopeID("https://jaresty.github.io/lsp-trace/mcp/schemas/envelope-" + kind + ".v1.schema.json")
		name := strings.TrimPrefix(id, "https://jaresty.github.io/lsp-trace/mcp/")
		c.Schemas = append(c.Schemas, SchemaRegistration{ID: id, Family: strings.TrimSuffix(strings.TrimPrefix(name, "schemas/"), ".schema.json"), Layer: "envelope", Path: name})
		envelopes = append(envelopes, id)
	}
	for _, kind := range []string{"artifact", "domain-error"} {
		id := HydratedEnvelopeID("https://jaresty.github.io/lsp-trace/mcp/schemas/envelope-" + kind + ".v1.schema.json")
		name := strings.TrimPrefix(id, "https://jaresty.github.io/lsp-trace/mcp/")
		c.Schemas = append(c.Schemas, SchemaRegistration{ID: id, Family: strings.TrimSuffix(strings.TrimPrefix(name, "schemas/"), ".schema.json"), Layer: "envelope", Path: name})
		envelopes = append(envelopes, id)
	}
	c.Tools = append(c.Tools, ToolContract{Name: HydratedTool, Aliases: []string{}, InputSchemaID: ri.InputSchemaV4ID, EnvelopeSchemaIDs: envelopes, ArtifactSchemaIDs: []string{ri.MixedProjectionSchemaID}, Advertised: true, Availability: "ENABLED"})
	return &c
}
func readPublicContractSchema(name string) ([]byte, error) {
	if raw, ok, err := callHierarchyCompositionSchema(name); ok {
		return raw, err
	}
	if raw, ok, err := structuralContextSymbolSchema(name); ok {
		return raw, err
	}
	if raw, ok, err := contextSymbolChurnCaptureSchema(name); ok {
		return raw, err
	}
	if raw, ok, err := contextSymbolChurnSchema(name); ok {
		return raw, err
	}
	if raw, ok, err := contextChurnSchema(name); ok {
		return raw, err
	}
	if raw, ok, err := structuralDeltaSchema(name); ok {
		return raw, err
	}
	if raw, ok, err := structuralContextSchema(name); ok {
		return raw, err
	}
	if raw, ok, err := traceSchema(name); ok {
		return raw, err
	}
	if raw, ok, err := programCInstabilitySchema(name); ok {
		return raw, err
	}
	if raw, ok, err := programCComposeSchema(name); ok {
		return raw, err
	}
	if raw, ok, err := programCLeidenSchema(name); ok {
		return raw, err
	}
	switch name {
	case "testdata/schemas/input-inspect-hydrated.v1.schema.json":
		return hi.InputSchema(), nil
	case "testdata/schemas/output-inspect-hydrated.v1.schema.json":
		return hi.OutputSchema(), nil
	case "testdata/schemas/envelope-inspect-hydrated-mixed-domain-error.v1.schema.json":
		return ri.MixedDomainErrorEnvelopeSchema(), nil
	case "testdata/schemas/input-inspect-hydrated.v4.schema.json":
		return ri.InputSchemaV4(), nil
	case "testdata/schemas/envelope-inspect-hydrated-mixed-artifact.v1.schema.json":
		return ri.MixedArtifactEnvelopeSchema(), nil
	}
	if strings.HasPrefix(name, "testdata/schemas/envelope-inspect-hydrated-mixed-") {
		old := strings.Replace(name, "envelope-inspect-hydrated-mixed-", "envelope-", 1)
		raw, err := contractFiles.ReadFile(old)
		if err != nil {
			return nil, err
		}
		var s map[string]any
		if err = json.Unmarshal(raw, &s); err != nil {
			return nil, err
		}
		id := MixedHydratedEnvelopeID(s["$id"].(string))
		s["$id"] = id
		p := s["properties"].(map[string]any)
		p["envelope_schema_id"] = map[string]any{"const": id}
		p["tool"] = map[string]any{"const": HydratedTool}
		if _, ok := p["artifact_schema_id"]; ok {
			p["artifact_schema_id"] = map[string]any{"const": ri.MixedProjectionSchemaID}
		}
		return json.Marshal(s)
	}
	if strings.HasPrefix(name, "testdata/schemas/envelope-inspect-hydrated-") {
		old := strings.Replace(name, "envelope-inspect-hydrated-", "envelope-", 1)
		raw, err := contractFiles.ReadFile(old)
		if err != nil {
			return nil, err
		}
		var s map[string]any
		if err = json.Unmarshal(raw, &s); err != nil {
			return nil, err
		}
		id := HydratedEnvelopeID(s["$id"].(string))
		s["$id"] = id
		p := s["properties"].(map[string]any)
		p["envelope_schema_id"] = map[string]any{"const": id}
		p["tool"] = map[string]any{"const": HydratedTool}
		if _, ok := p["artifact_schema_id"]; ok {
			p["artifact_schema_id"] = map[string]any{"const": hi.SchemaID}
		}
		return json.Marshal(s)
	}
	return readNeutralContractSchema(name)
}
