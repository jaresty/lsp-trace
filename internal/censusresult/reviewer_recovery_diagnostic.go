package censusresult

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"

	"lsp-trace/internal/strictjson"
)

// A separate closed schema: existing operation diagnostic vocabularies do not
// silently acquire new operations or causes.
const ReviewerRecoveryDiagnosticSchemaVersion = "lsp-trace.reviewer-recovery-diagnostic.v2"

type ReviewerRecoveryDiagnostic struct {
	OperationDiagnostic
	Cause string `json:"recovery_cause"`
}

func ValidateReviewerRecoveryDiagnostic(d ReviewerRecoveryDiagnostic) error {
	bad := errors.New("invalid reviewer recovery diagnostic")
	if d.SchemaVersion != ReviewerRecoveryDiagnosticSchemaVersion || (d.Operation != "recovery-binding" && d.Operation != "recover-review" && d.Operation != "result") {
		return bad
	}
	base := d.OperationDiagnostic
	base.SchemaVersion = OperationDiagnosticSchemaVersion
	base.Operation = "task"
	if ValidateOperationDiagnostic(base) != nil {
		return bad
	}
	switch {
	case IsOperationConfigReason(d.Reason):
		if d.Cause != "CONFIG" {
			return bad
		}
	case d.Reason == InvalidOperation:
		if d.Cause != "INPUT" {
			return bad
		}
	default:
		switch d.Cause {
		case "BINDING", "UNSUPPORTED", "OUTPUT", "BUDGET", "CANCELED", "DEADLINE", "OVERFLOW", "ACCOUNTING", "BUSY", "UNCONFIRMED":
		default:
			return bad
		}
	}
	return nil
}
func MarshalReviewerRecoveryDiagnostic(d ReviewerRecoveryDiagnostic) ([]byte, error) {
	if e := ValidateReviewerRecoveryDiagnostic(d); e != nil {
		return nil, e
	}
	raw, e := json.Marshal(d)
	return append(raw, '\n'), e
}
func DecodeReviewerRecoveryDiagnostic(raw []byte) (ReviewerRecoveryDiagnostic, error) {
	var d ReviewerRecoveryDiagnostic
	bad := errors.New("invalid reviewer recovery diagnostic")
	if len(raw) > 4096 || strictjson.RejectDuplicates(raw) != nil {
		return d, bad
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return d, bad
	}
	for key := range fields {
		switch key {
		case "schema_version", "operation", "reason", "action", "retry", "recovery_cause", "recovery":
		default:
			return d, bad
		}
	}
	if nested, ok := fields["recovery"]; ok {
		var f map[string]json.RawMessage
		if json.Unmarshal(nested, &f) != nil || len(f) != 2 || f["run_id"] == nil || f["store_context"] == nil {
			return d, bad
		}
	}
	for _, key := range []string{"schema_version", "operation", "reason", "action", "retry", "recovery_cause"} {
		v, ok := fields[key]
		if !ok || bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			return d, bad
		}
	}
	if v, ok := fields["recovery"]; ok && bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
		return d, bad
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&d) != nil || decoder.Decode(new(any)) != io.EOF || ValidateReviewerRecoveryDiagnostic(d) != nil {
		return ReviewerRecoveryDiagnostic{}, bad
	}
	return d, nil
}
