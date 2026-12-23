package mcpcontract

import (
	"bytes"
	ri "lsp-trace/internal/retainedinspection"
	"lsp-trace/internal/schema"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMixedReferenceRegisteredSchemaCopies(t *testing.T) {
	ids := []string{ri.InputSchemaV4ID, ri.MixedArtifactEnvelopeSchemaID, ri.MixedDomainErrorEnvelopeSchemaID, MixedReferenceValidationEnvelopeID}
	for _, kind := range []string{"publication", "compact-publication", "publication-error"} {
		ids = append(ids, MixedHydratedEnvelopeID("https://jaresty.github.io/lsp-trace/mcp/schemas/envelope-"+kind+".v1.schema.json"))
	}
	for _, id := range ids {
		want, err := SchemaJSON(id)
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join("testdata", "schemas", filepath.Base(id)))
		if err != nil || !bytes.Equal(bytes.TrimSpace(want), bytes.TrimSpace(got)) {
			t.Fatal("public contract schema copy drift", id, err)
		}
	}
	for _, family := range []struct{ name, version string }{{schema.FamilyRetainedAvailability, "v1"}, {schema.FamilyMixedSourceProjection, "v1"}} {
		raw, err := schema.BytesFor(family.name, family.version)
		if err != nil {
			t.Fatal(err)
		}
		file := "lsp-trace." + family.name + "." + family.version + ".schema.json"
		public, err := os.ReadFile(filepath.Join("..", "..", "schema", "schemas", file))
		if err != nil || !bytes.Equal(raw, public) {
			t.Fatal("public artifact schema copy drift", file, err)
		}
	}
	valid := `{"mode":"MIXED_REFERENCE_PROJECTION","manifest":"metadata supplied separately","validation":"METADATA","body":"OMIT","selections":[]}`
	if err := ValidateJSON(ri.InputSchemaV4ID, []byte(valid)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{strings.Replace(valid, `"OMIT"`, `"INCLUDE"`, 1), strings.Replace(valid, `"selections":[]`, `"selections":[],"limits":{"max_source_bytes":0}`, 1), strings.Replace(valid, `"selections":[]`, `"selections":[],"artifact_store":"/caller-authored/root"`, 1), strings.Replace(valid, `"selections":[]`, `"selections":[],"limits":null`, 1)} {
		if err := ValidateJSON(ri.InputSchemaV4ID, []byte(bad)); err == nil {
			t.Fatal("invalid mixed contract admitted", bad)
		}
	}
}
