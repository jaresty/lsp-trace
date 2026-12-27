package acquisition

import (
	bytes "bytes"
	json "encoding/json"
	fmt "fmt"
	syntax "lsp-trace/internal/adr0011methodsyntax"
	lsp "lsp-trace/internal/lsp"
)

// DecodeOperationPayload applies the existing acquisition wire-shape rules to an
// original JSON result token. It confers no native-frame or session authority.
// The returned location Pair contains result bytes, not a native pair carrier.
func DecodeOperationPayload(method string, raw json.RawMessage) (OperationValue, error) {
	var v OperationValue
	if method == "textDocument/definition" || method == "textDocument/references" {
		parsed, err := syntax.ParseRaw(method, raw, len(raw)+1)
		if err != nil {
			return v, err
		}
		v.Locations = &DefinitionObservation{Pair: append([]byte(nil), raw...), Locations: parsed}
		return v, nil
	}
	if len(raw) == 0 {
		return v, fmt.Errorf("missing result payload")
	}
	if !bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		if err := validateWireShapeUnbounded(method, raw); err != nil {
			return v, err
		}
	}
	var into any
	switch method {
	case "textDocument/documentSymbol":
		v.Symbols = new([]lsp.DocumentSymbol)
		into = v.Symbols
	case "textDocument/prepareCallHierarchy":
		v.Prepared = new([]lsp.CallHierarchyItem)
		into = v.Prepared
	case "callHierarchy/incomingCalls":
		v.Incoming = new([]lsp.CallHierarchyIncomingCall)
		into = v.Incoming
	case "callHierarchy/outgoingCalls":
		v.Outgoing = new([]lsp.CallHierarchyOutgoingCall)
		into = v.Outgoing
	default:
		return v, fmt.Errorf("unsupported payload method %q", method)
	}
	if err := json.Unmarshal(raw, into); err != nil {
		return OperationValue{}, err
	}
	return v, nil
}
