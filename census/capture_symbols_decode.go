package census

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/sourceposition"
)

type symbolDuplicateKeyError struct{ key string }

func (e *symbolDuplicateKeyError) Error() string {
	return fmt.Sprintf("duplicate interpreted key %q", e.key)
}

func symbolDuplicateKey(err error) bool {
	var duplicate *symbolDuplicateKeyError
	return errors.As(err, &duplicate)
}

// This deliberately does not use acquisition projections. Unknown fields remain
// opaque in the retained original; only fields interpreted here are duplicate checked.
func symbolObject(raw []byte, known ...string) (map[string]json.RawMessage, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	token, err := d.Token()
	if err != nil || token != json.Delim('{') {
		return nil, fmt.Errorf("expected object")
	}
	out := map[string]json.RawMessage{}
	relevant := map[string]bool{}
	for _, key := range known {
		relevant[key] = true
	}
	duplicate := ""
	for d.More() {
		keyToken, e := d.Token()
		if e != nil {
			return nil, e
		}
		key, ok := keyToken.(string)
		if !ok {
			return nil, fmt.Errorf("invalid object key")
		}
		var value json.RawMessage
		if e = d.Decode(&value); e != nil {
			return nil, e
		}
		if _, exists := out[key]; exists && relevant[key] {
			duplicate = key
		}
		out[key] = value
	}
	if _, err = d.Token(); err != nil {
		return nil, err
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return nil, fmt.Errorf("trailing object data")
	}
	if duplicate != "" {
		return out, &symbolDuplicateKeyError{key: duplicate}
	}
	return out, nil
}
func symbolArray(raw []byte) ([]json.RawMessage, bool) {
	var rows []json.RawMessage
	err := json.Unmarshal(raw, &rows)
	return rows, err == nil && rows != nil
}
func symbolValue(raw []byte, value any) bool {
	return len(raw) > 0 && !bytes.Equal(bytes.TrimSpace(raw), []byte("null")) && json.Unmarshal(raw, value) == nil
}
func symbolRange(raw []byte) (*sourceposition.Range, error) {
	m, err := symbolObject(raw, "start", "end")
	if err != nil {
		return nil, err
	}
	// Inspect both interpreted positions before returning a local shape failure.
	// Otherwise a malformed start masks a duplicate key in end. Unknown extension
	// bodies are deliberately not traversed: only start/end and line/character count.
	positions := map[string]map[string]json.RawMessage{}
	var shapeErr error
	for _, key := range []string{"start", "end"} {
		p, e := symbolObject(m[key], "line", "character")
		if symbolDuplicateKey(e) {
			return nil, e
		}
		if e != nil && shapeErr == nil {
			shapeErr = e
		}
		positions[key] = p
	}
	if shapeErr != nil {
		return nil, shapeErr
	}
	out := new(sourceposition.Range)
	for _, item := range []struct {
		key string
		p   *sourceposition.Position
	}{{"start", &out.Start}, {"end", &out.End}} {
		p := positions[item.key]
		if !symbolValue(p["line"], &item.p.Line) || !symbolValue(p["character"], &item.p.Character) {
			return nil, fmt.Errorf("invalid position coordinate")
		}
	}
	return out, nil
}
func symbolStep(path []CaptureSymbolStep, kind string, index int) []CaptureSymbolStep {
	out := append([]CaptureSymbolStep(nil), path...)
	return append(out, CaptureSymbolStep{kind, index})
}
func decodeCaptureSymbols(a provider.CaptureAttempt, base CaptureSymbolLocator) []CaptureSymbol {
	if bytes.Equal(bytes.TrimSpace(a.Result), []byte("null")) {
		return nil
	}
	rows, ok := symbolArray(a.Result)
	if !ok {
		base.ResultPath = []CaptureSymbolStep{{"result", -1}}
		return []CaptureSymbol{{Locator: base, Variant: "malformed-result", Limitations: []string{"method result is not an array or null"}}}
	}
	uri := ""
	var params struct {
		TextDocument struct {
			URI string `json:"uri"`
		} `json:"textDocument"`
	}
	if json.Unmarshal(a.Params, &params) == nil {
		uri = params.TextDocument.URI
	}
	// A documentSymbol array is either DocumentSymbol[] or SymbolInformation[].
	// A mixed array is retained, but does not silently choose a readable variant.
	mixed := false
	if a.Method == "textDocument/documentSymbol" {
		flat, hier := false, false
		for _, raw := range rows {
			m, _ := symbolObject(raw)
			if _, exists := m["location"]; exists {
				flat = true
			}
			if _, exists := m["range"]; exists {
				hier = true
			}
		}
		mixed = flat && hier
	}
	var out []CaptureSymbol
	var visit func(json.RawMessage, CaptureSymbolLocator, string, string, []string)
	visit = func(raw json.RawMessage, loc CaptureSymbolLocator, kind, inheritedURI string, inherited []string) {
		row := CaptureSymbol{Locator: loc, Variant: kind, URI: inheritedURI, Limitations: append([]string(nil), inherited...)}
		m, e := symbolObject(raw, "name", "kind", "range", "selectionRange", "uri", "location", "children")
		if e != nil {
			row.Limitations = append(row.Limitations, e.Error())
		}
		if !symbolValue(m["name"], &row.Name) {
			row.Limitations = append(row.Limitations, "missing or invalid name")
		}
		if !symbolValue(m["kind"], &row.Kind) {
			row.Limitations = append(row.Limitations, "missing or invalid numeric kind")
		}
		_, flat := m["location"]
		_, hasRange := m["range"]
		_, hasSelection := m["selectionRange"]
		_, hasURI := m["uri"]
		_, hasChildren := m["children"]
		if kind == "document" && flat {
			row.Variant = "symbol-information"
			row.ExtentBasis = "reported-location-range"
			if hasRange || hasSelection || hasURI || hasChildren {
				row.Limitations = append(row.Limitations, "hybrid symbol-information/document/call shape")
			}
			location, err := symbolObject(m["location"], "uri", "range")
			if err != nil {
				row.Limitations = append(row.Limitations, err.Error())
			}
			if !symbolValue(location["uri"], &row.URI) {
				row.URI = ""
				row.Limitations = append(row.Limitations, "missing or invalid location URI")
			}
			row.Range, err = symbolRange(location["range"])
			if err != nil {
				row.Limitations = append(row.Limitations, "invalid location range: "+err.Error())
			}
		} else {
			row.ExtentBasis = "reported-range"
			if kind == "document" || kind == "document-child" {
				row.Variant = "document-symbol"
				if flat || hasURI {
					row.Limitations = append(row.Limitations, "incompatible hierarchical symbol variant")
				}
			} else {
				row.Variant = "call-hierarchy-item"
				if flat || hasChildren {
					row.Limitations = append(row.Limitations, "incompatible call item variant")
				}
				if !symbolValue(m["uri"], &row.URI) {
					row.URI = ""
					row.Limitations = append(row.Limitations, "missing or invalid call item URI")
				}
			}
			var err error
			row.Range, err = symbolRange(m["range"])
			if err != nil {
				row.Limitations = append(row.Limitations, "invalid range: "+err.Error())
			}
			row.SelectionRange, err = symbolRange(m["selectionRange"])
			if err != nil {
				row.Limitations = append(row.Limitations, "invalid selectionRange: "+err.Error())
			}
		}
		if hasChildren && (kind == "document" || kind == "document-child") {
			children, ok := symbolArray(m["children"])
			if !ok {
				row.Limitations = append(row.Limitations, "children is not an array")
			}
			out = append(out, row)
			for i, child := range children {
				childLoc := loc
				childLoc.ResultPath = symbolStep(loc.ResultPath, "children", i)
				// A malformed ancestor's field or duplicate children key cannot authorize descendants.
				visit(child, childLoc, "document-child", inheritedURI, row.Limitations)
			}
			return
		}
		out = append(out, row)
	}
	for i, raw := range rows {
		loc := base
		loc.ResultPath = []CaptureSymbolStep{{"result", i}}
		var limitations []string
		if mixed {
			limitations = append(limitations, "mixed documentSymbol result variants")
		}
		switch a.Method {
		case "textDocument/documentSymbol":
			visit(raw, loc, "document", uri, limitations)
		case "textDocument/prepareCallHierarchy":
			visit(raw, loc, "call", "", nil)
		case "callHierarchy/incomingCalls", "callHierarchy/outgoingCalls":
			key, opposite := "from", "to"
			if a.Method == "callHierarchy/outgoingCalls" {
				key, opposite = "to", "from"
			}
			wrapper, e := symbolObject(raw, "from", "to", "fromRanges", "name", "kind", "uri", "range", "selectionRange", "location", "children")
			if e != nil {
				limitations = append(limitations, e.Error())
			}
			if _, ok := wrapper[opposite]; ok {
				limitations = append(limitations, "mixed incoming/outgoing wrapper")
			}
			for _, field := range []string{"name", "kind", "uri", "range", "selectionRange", "location", "children"} {
				if _, present := wrapper[field]; present {
					limitations = append(limitations, "hybrid call item/wrapper shape")
					break
				}
			}
			ranges, ok := symbolArray(wrapper["fromRanges"])
			if !ok {
				limitations = append(limitations, "missing or invalid fromRanges")
			}
			// Individual invalid ranges are local observations, but duplicate
			// interpreted keys remain an integrity failure for the whole wrapper.
			for _, rawRange := range ranges {
				if _, err := symbolRange(rawRange); symbolDuplicateKey(err) {
					limitations = append(limitations, "invalid fromRanges: "+err.Error())
				}
			}
			loc.ResultPath = symbolStep(loc.ResultPath, key, -1)
			visit(wrapper[key], loc, "call", "", limitations)
		}
	}
	return out
}
