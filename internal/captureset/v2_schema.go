package captureset

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"sync"

	jsonschema "github.com/santhosh-tekuri/jsonschema/v6"
	"lsp-trace/internal/strictjson"
)

//go:embed schema_v2.json
var schemaJSONV2 []byte
var schemaOnceV2 sync.Once
var compiledSchemaV2 *jsonschema.Schema
var schemaErrV2 error

func SchemaJSONV2() []byte { return bytes.Clone(schemaJSONV2) }

// ValidateSchemaV2 is shape-only. Use DecodeV2 for canonical identity and
// container joins, VerifyEvidenceV2 for exact mixed carrier evidence.
func ValidateSchemaV2(raw []byte) error {
	if err := strictjson.RejectDuplicates(raw); err != nil {
		return err
	}
	schemaOnceV2.Do(func() {
		resource, err := jsonschema.UnmarshalJSON(bytes.NewReader(schemaJSONV2))
		if err != nil {
			schemaErrV2 = err
			return
		}
		c := jsonschema.NewCompiler()
		if schemaErrV2 = c.AddResource("schema_v2.json", resource); schemaErrV2 != nil {
			return
		}
		compiledSchemaV2, schemaErrV2 = c.Compile("schema_v2.json")
	})
	if schemaErrV2 != nil {
		return schemaErrV2
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var value any
	if err := d.Decode(&value); err != nil {
		return err
	}
	if err := d.Decode(&struct{}{}); err != io.EOF {
		return errors.New("one V2 JSON value required")
	}
	return compiledSchemaV2.Validate(value)
}
