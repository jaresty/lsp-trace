package provider

import (
	"bytes"
	"encoding/json"
	"errors"

	"lsp-trace/internal/acquisition"
)

// Validate wire fields, not internal LSP projection structs. Unknown properties
// remain opaque, including collisions with projection-only Go fields such as Flat.
// This classifier never rewrites or returns a replacement for the original token.
func captureWire(method string, raw []byte) error {
	if method == "textDocument/definition" || method == "textDocument/references" {
		_, err := acquisition.DecodeOperationPayload(method, json.RawMessage(raw))
		return err
	}
	invalid := errors.New("capture: invalid method result shape")
	if !json.Valid(raw) {
		return invalid
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil
	}
	rows, ok := captureArray(raw)
	if !ok {
		return invalid
	}
	for _, rawRow := range rows {
		row, ok := captureObject(rawRow)
		if !ok {
			return invalid
		}
		switch method {
		case "textDocument/documentSymbol":
			if !captureSymbol(row, true) {
				return invalid
			}
		case "textDocument/prepareCallHierarchy":
			if !captureCallItem(row) {
				return invalid
			}
		case "callHierarchy/incomingCalls", "callHierarchy/outgoingCalls":
			key := "from"
			if method == "callHierarchy/outgoingCalls" {
				key = "to"
			}
			item, ok := captureObject(row[key])
			if !ok || !captureCallItem(item) {
				return invalid
			}
			ranges, ok := captureArray(row["fromRanges"])
			if !ok {
				return invalid
			}
			for _, r := range ranges {
				if !captureRange(r) {
					return invalid
				}
			}
		default:
			return invalid
		}
	}
	return nil
}
func captureObject(raw []byte) (map[string]json.RawMessage, bool) {
	var out map[string]json.RawMessage
	err := json.Unmarshal(raw, &out)
	return out, err == nil && out != nil
}
func captureArray(raw []byte) ([]json.RawMessage, bool) {
	var out []json.RawMessage
	err := json.Unmarshal(raw, &out)
	return out, err == nil && out != nil
}
func captureString(raw []byte) bool {
	var out string
	return len(raw) > 0 && !bytes.Equal(bytes.TrimSpace(raw), []byte("null")) && json.Unmarshal(raw, &out) == nil
}
func captureInteger(raw []byte) bool {
	var out int32
	return len(raw) > 0 && !bytes.Equal(bytes.TrimSpace(raw), []byte("null")) && json.Unmarshal(raw, &out) == nil
}
func captureBool(raw []byte) bool {
	var out bool
	return len(raw) > 0 && !bytes.Equal(bytes.TrimSpace(raw), []byte("null")) && json.Unmarshal(raw, &out) == nil
}
func captureRange(raw []byte) bool {
	r, ok := captureObject(raw)
	if !ok {
		return false
	}
	for _, key := range []string{"start", "end"} {
		p, ok := captureObject(r[key])
		if !ok {
			return false
		}
		for _, key := range []string{"line", "character"} {
			var n uint32
			v := p[key]
			if len(v) == 0 || bytes.Equal(bytes.TrimSpace(v), []byte("null")) || json.Unmarshal(v, &n) != nil {
				return false
			}
		}
	}
	return true
}
func captureOptional(row map[string]json.RawMessage, key string, valid func([]byte) bool) bool {
	v, exists := row[key]
	return !exists || valid(v)
}
func captureTags(raw []byte) bool {
	tags, ok := captureArray(raw)
	if !ok {
		return false
	}
	for _, v := range tags {
		if !captureInteger(v) {
			return false
		}
	}
	return true
}
func captureNamed(row map[string]json.RawMessage) bool {
	return captureString(row["name"]) && captureInteger(row["kind"]) && captureOptional(row, "tags", captureTags)
}
func captureCallItem(row map[string]json.RawMessage) bool {
	return captureNamed(row) && captureString(row["uri"]) && captureRange(row["range"]) && captureRange(row["selectionRange"]) && captureOptional(row, "detail", captureString)
}
func captureSymbol(row map[string]json.RawMessage, allowInformation bool) bool {
	if !captureNamed(row) || !captureOptional(row, "deprecated", captureBool) {
		return false
	}
	hierarchical := captureRange(row["range"]) && captureRange(row["selectionRange"]) && captureOptional(row, "detail", captureString)
	if hierarchical {
		if children, present := row["children"]; present {
			rows, ok := captureArray(children)
			if !ok {
				hierarchical = false
			} else {
				for _, raw := range rows {
					child, ok := captureObject(raw)
					if !ok || !captureSymbol(child, false) {
						hierarchical = false
						break
					}
				}
			}
		}
	}
	if hierarchical {
		return true
	}
	if !allowInformation {
		return false
	}
	location, ok := captureObject(row["location"])
	return ok && captureString(location["uri"]) && captureRange(location["range"]) && captureOptional(row, "containerName", captureString)
}
