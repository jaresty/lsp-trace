//go:build darwin || linux

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	jsonschema "github.com/santhosh-tekuri/jsonschema/v6"
	"lsp-trace/internal/censusresult"
	"lsp-trace/internal/publication"
)

func TestCensusOperationPrivacyAttribution(t *testing.T) {
	p, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	root, e := publication.OpenRoot(p)
	if e != nil {
		t.Fatal(e)
	}
	if e = root.Close(); e != nil {
		t.Fatal(e)
	}
	if e = root.ValidatePrivate(); e == nil || errors.Is(e, publication.ErrRootPrivacy) || errors.Is(e, publication.ErrRootOwner) {
		t.Fatalf("closed root misclassified: %v", e)
	}
	if censusConfigReason(censusStoreIOError(e)) == censusresult.StorePermissions {
		t.Fatal("closed root classified permissions")
	}
}
func TestCensusOperationSchemaParity(t *testing.T) {
	s := operationSchema(t)
	for _, op := range []string{"start", "task", "read", "submit", "result", "unknown", "bad"} {
		for _, reason := range []censusresult.OperationReason{censusresult.StoreRootMissing, censusresult.ConfigUnclassified, censusresult.InvalidOperation, censusresult.RunUnavailable, censusresult.OperationUnconfirmed, "bad"} {
			for _, action := range []string{"CORRECT_CONFIG", "OBSERVE_CURRENT_TASK", "STOP", "bad"} {
				for _, retry := range []bool{false, true} {
					for _, recovery := range []*censusresult.OperationRecovery{nil, {RunID: strings.Repeat("a", 64), StoreContext: "SAME_SELECTION"}} {
						d := censusresult.OperationDiagnostic{SchemaVersion: censusresult.OperationDiagnosticSchemaVersion, Operation: op, Reason: reason, Action: action, Retry: retry, Recovery: recovery}
						raw, e := json.Marshal(d)
						if e != nil {
							t.Fatal(e)
						}
						v, e := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
						if e != nil {
							t.Fatal(e)
						}
						schemaOK := s.Validate(v) == nil
						_, e = censusresult.DecodeOperationDiagnostic(raw)
						if schemaOK != (e == nil) {
							t.Fatalf("schema/codec mismatch: %s", raw)
						}
					}
				}
			}
		}
	}
}
