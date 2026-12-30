package provider

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"unicode/utf8"

	"lsp-trace/internal/lsp"
	"lsp-trace/internal/strictjson"
)

const CapturePlanVersion = "lsp-trace.capture-queries.v2"

// CapturePlan is the sole recursive intent contract. Depths count relationship
// steps, not preparation, source loading or protocol requests. A nil plan only
// requests document symbols; old query-plan versions are not migrated.
type CapturePlan struct {
	Version          string         `json:"version"`
	DownDepth        int            `json:"downDepth"`
	UpDepth          int            `json:"upDepth"`
	ExplorationRoots []string       `json:"explorationRoots,omitempty"`
	Queries          []CaptureQuery `json:"queries"`
}
type CaptureQuery struct {
	Path               string       `json:"path"`
	Digest             string       `json:"digest"`
	ByteLength         uint64       `json:"byteLength"`
	Encoding           string       `json:"encoding"`
	Position           lsp.Position `json:"position"`
	Definition         bool         `json:"definition"`
	References         bool         `json:"references"`
	IncludeDeclaration *bool        `json:"includeDeclaration,omitempty"`
	Prepare            bool         `json:"prepare"`
	Incoming           bool         `json:"incoming"`
	Outgoing           bool         `json:"outgoing"`
}

func captureDecode(raw []byte, dst any) error {
	if !utf8.Valid(raw) {
		return errors.New("capture: invalid UTF-8")
	}
	if err := strictjson.RejectDuplicates(raw); err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("capture: trailing data")
	}
	return nil
}

func DecodeCapturePlan(raw []byte) (*CapturePlan, error) {
	var p CapturePlan
	var top map[string]json.RawMessage
	if json.Unmarshal(raw, &top) != nil || top == nil {
		return nil, errors.New("capture: plan object required")
	}
	for key := range top {
		if key != "version" && key != "queries" && key != "downDepth" && key != "upDepth" && key != "explorationRoots" {
			return nil, errors.New("capture: unknown plan field")
		}
	}
	if err := captureDecode(raw, &p); err != nil {
		return nil, err
	}
	if p.Version != CapturePlanVersion || p.Queries == nil {
		return nil, errors.New("capture: recursive plan v2 and queries required; incompatible plans are not migrated")
	}
	for _, key := range []string{"downDepth", "upDepth"} {
		if len(top[key]) == 0 || bytes.Equal(bytes.TrimSpace(top[key]), []byte("null")) {
			return nil, errors.New("capture: explicit finite downDepth and upDepth required")
		}
	}
	if p.DownDepth < 0 || p.UpDepth < 0 {
		return nil, errors.New("capture: negative relationship depth")
	}
	// Require explicit source coordinates, including zero-valued coordinates and
	// byteLength. Struct zero values alone cannot distinguish omission from zero.
	var wire struct {
		Queries []map[string]json.RawMessage `json:"queries"`
	}
	_ = json.Unmarshal(raw, &wire)
	for i, q := range p.Queries {
		for key, value := range wire.Queries[i] {
			switch key {
			case "path", "digest", "byteLength", "encoding", "position", "definition", "references", "includeDeclaration", "prepare", "incoming", "outgoing":
			default:
				return nil, errors.New("capture: unknown query field")
			}
			if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
				return nil, errors.New("capture: null query field")
			}
		}
		for _, key := range []string{"path", "digest", "byteLength", "encoding", "position"} {
			if len(wire.Queries[i][key]) == 0 || bytes.Equal(wire.Queries[i][key], []byte("null")) {
				return nil, errors.New("capture: missing query binding")
			}
		}
		var pos map[string]json.RawMessage
		_ = json.Unmarshal(wire.Queries[i]["position"], &pos)
		for key := range pos {
			if key != "line" && key != "character" {
				return nil, errors.New("capture: unknown coordinate field")
			}
		}
		for _, key := range []string{"line", "character"} {
			if len(pos[key]) == 0 || bytes.Equal(pos[key], []byte("null")) {
				return nil, errors.New("capture: missing coordinate")
			}
		}
		if q.Path == "" || q.Encoding != "utf-16" || (!q.Definition && !q.References && !q.Prepare) || (q.References != (q.IncludeDeclaration != nil)) || ((q.Incoming || q.Outgoing) && !q.Prepare) {
			return nil, errors.New("capture: invalid query intent")
		}
	}
	return &p, nil
}

// capturePosition validates UTF-16 code-unit boundaries, not byte columns. CRLF
// terminators are excluded and a position splitting a surrogate pair is refused.
func capturePosition(raw []byte, p lsp.Position) bool {
	if !utf8.Valid(raw) {
		return false
	}
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	lines := strings.Split(text, "\n")
	if uint64(p.Line) >= uint64(len(lines)) {
		return false
	}
	line := strings.TrimSuffix(lines[p.Line], "\r")
	units := uint64(0)
	for _, r := range line {
		if units == uint64(p.Character) {
			return true
		}
		units++
		if r > 0xffff {
			units++
		}
	}
	return units == uint64(p.Character)
}

// CaptureSupport distinguishes absent and malformed advertisements from false.
func CaptureSupport(initialization []byte, key string) string {
	var root map[string]json.RawMessage
	if json.Unmarshal(initialization, &root) != nil || root == nil {
		return "unknown"
	}
	var caps map[string]json.RawMessage
	if json.Unmarshal(root["capabilities"], &caps) != nil || caps == nil {
		return "unknown"
	}
	raw, ok := caps[key]
	if !ok {
		return "unadvertised"
	}
	switch string(bytes.TrimSpace(raw)) {
	case "false":
		return "unsupported"
	case "true":
		return "supported"
	}
	var object map[string]json.RawMessage
	if json.Unmarshal(raw, &object) == nil && object != nil {
		if progress, present := object["workDoneProgress"]; present {
			var enabled bool
			if string(progress) == "null" || json.Unmarshal(progress, &enabled) != nil {
				return "unknown"
			}
		}
		return "supported"
	}
	return "unknown"
}

func CaptureEncoding(initialization []byte) (encoding, basis string) {
	var root map[string]json.RawMessage
	var capabilities map[string]json.RawMessage
	if json.Unmarshal(initialization, &root) != nil || root == nil || json.Unmarshal(root["capabilities"], &capabilities) != nil || capabilities == nil {
		return "", "unknown"
	}
	raw, ok := capabilities["positionEncoding"]
	if !ok {
		return "utf-16", "LSP-3.17-default-not-advertised"
	}
	if json.Unmarshal(raw, &encoding) != nil || encoding == "" {
		return "", "invalid-advertisement"
	}
	return encoding, "advertised"
}
