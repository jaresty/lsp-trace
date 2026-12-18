package directionalraw

import (
	"bytes"
	"errors"
)

// ItemToken selects a raw preparation item or nested endpoint by original entry
// ordinal. This syntax utility confers NO authority; the managed runtime binds
// its output to a successful owned transaction and a live epoch capability.
func ItemToken(raw []byte, method string, ordinal int) ([]byte, error) {
	if ordinal < 0 {
		return nil, errors.New("negative item ordinal")
	}
	spans, err := Elements(raw)
	if err != nil || ordinal >= len(spans) {
		return nil, errors.New("item ordinal unavailable")
	}
	span := spans[ordinal]
	token := raw[span[0]:span[1]]
	switch method {
	case "textDocument/prepareCallHierarchy":
	case "callHierarchy/incomingCalls", "callHierarchy/outgoingCalls":
		fields, err := Fields(token)
		if err != nil {
			return nil, err
		}
		name := "from"
		if method == "callHierarchy/outgoingCalls" {
			name = "to"
		}
		token = fields[name]
		if len(token) == 0 {
			return nil, errors.New("endpoint unavailable")
		}
	default:
		return nil, errors.New("unsupported item origin")
	}
	return bytes.Clone(token), nil
}
