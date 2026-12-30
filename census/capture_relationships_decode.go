package census

import (
	"bytes"
	"fmt"
	"reflect"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/acquisition/provider"
	syntax "lsp-trace/internal/adr0011methodsyntax"
	"lsp-trace/internal/sourceposition"
)

func relationshipRange(r syntax.Range) *sourceposition.Range {
	return &sourceposition.Range{Start: sourceposition.Position{Line: r.Start.Line, Character: r.Start.Character}, End: sourceposition.Position{Line: r.End.Line, Character: r.End.Character}}
}
func relationshipSymbol(rows []CaptureSymbol, attempt string, path []CaptureSymbolStep) *CaptureSymbol {
	for _, row := range rows {
		if row.Locator.ID == attempt && reflect.DeepEqual(row.Locator.ResultPath, path) {
			copy := row
			return &copy
		}
	}
	return nil
}
func relationshipSymbolComponent(role string, row *CaptureSymbol) CaptureRelationshipComponent {
	c := CaptureRelationshipComponent{Role: role, Ordinal: 0, Symbol: row}
	if row == nil {
		c.Limitations = []string{"exact symbol locator unavailable"}
		return c
	}
	c.URI, c.Range, c.SelectionRange = row.URI, row.Range, row.SelectionRange
	return c
}
func relationshipQuery(a provider.CaptureAttempt) (CaptureRelationshipQuery, []string) {
	var q CaptureRelationshipQuery
	m, err := symbolObject(a.Params, "textDocument", "position", "context")
	if err != nil {
		return q, []string{"invalid query parameters: " + err.Error()}
	}
	doc, err := symbolObject(m["textDocument"], "uri")
	if err != nil || !symbolValue(doc["uri"], &q.URI) {
		return q, []string{"invalid query document URI"}
	}
	p, err := symbolObject(m["position"], "line", "character")
	q.Position = new(sourceposition.Position)
	if err != nil || !symbolValue(p["line"], &q.Position.Line) || !symbolValue(p["character"], &q.Position.Character) {
		return q, []string{"invalid query position"}
	}
	if a.Method == "textDocument/references" {
		c, e := symbolObject(m["context"], "includeDeclaration")
		q.IncludeDeclaration = new(bool)
		if e != nil || !symbolValue(c["includeDeclaration"], q.IncludeDeclaration) {
			return q, []string{"invalid includeDeclaration"}
		}
	}
	return q, nil
}
func decodeCaptureRelationships(a provider.CaptureAttempt, loc CaptureSymbolLocator, symbols []CaptureSymbol, attempts []provider.CaptureAttempt) []CaptureRelationship {
	if bytes.Equal(bytes.TrimSpace(a.Result), []byte("null")) {
		return nil
	}
	if a.Method == "textDocument/definition" || a.Method == "textDocument/references" {
		q, diagnostics := relationshipQuery(a)
		value, err := acquisition.DecodeOperationPayload(a.Method, a.Result)
		if err != nil {
			loc.ResultPath = []CaptureSymbolStep{{"result", -1}}
			return []CaptureRelationship{{Locator: loc, Query: q, Variant: "malformed-result", Diagnostics: append(diagnostics, err.Error()), Components: []CaptureRelationshipComponent{}}}
		}
		out := []CaptureRelationship{}
		single := bytes.HasPrefix(bytes.TrimSpace(a.Result), []byte("{"))
		for _, item := range value.Locations.Locations.Items {
			rowLoc := loc
			index := item.Ordinal
			if single {
				index = -1
			}
			rowLoc.ResultPath = []CaptureSymbolStep{{"result", index}}
			row := CaptureRelationship{Locator: rowLoc, Query: q, Diagnostics: append([]string(nil), diagnostics...), Variant: "Location[]", From: "query", To: "location", Components: []CaptureRelationshipComponent{}}
			if single {
				row.Variant = "Location"
			}
			if item.Kind == syntax.LocationLink {
				row.Variant, row.To = "LocationLink[]", "target"
				target := relationshipRange(*item.TargetRange)
				selection := relationshipRange(item.Range)
				row.Components = append(row.Components, CaptureRelationshipComponent{Role: "target", URI: item.URI, Range: target, SelectionRange: selection})
				row.Components = append(row.Components, CaptureRelationshipComponent{Role: "target-selection", URI: item.URI, Range: selection, ContainerRange: target})
				if item.OriginSelectionRange != nil {
					row.OriginSelectionRange = relationshipRange(*item.OriginSelectionRange)
					row.Components = append(row.Components, CaptureRelationshipComponent{Role: "origin-selection", URI: q.URI, Range: row.OriginSelectionRange})
				}
			} else {
				row.Components = append(row.Components, CaptureRelationshipComponent{Role: "location", URI: item.URI, Range: relationshipRange(item.Range)})
			}
			out = append(out, row)
		}
		return out
	}
	q, diagnostics := captureCallQuery(a, symbols, attempts)
	prepared := q.Item
	decodedItems := decodeCaptureSymbols(a, loc)
	return decodeCaptureCallRows(a, loc, symbols, q, prepared, diagnostics, decodedItems)
}

// captureCallQuery attributes only the exact retained originating result path.
// Both relationship and attempt projections use this, including empty results.
func captureCallQuery(a provider.CaptureAttempt, symbols []CaptureSymbol, attempts []provider.CaptureAttempt) (CaptureRelationshipQuery, []string) {
	originPath := []CaptureSymbolStep{{"result", a.Item}}
	if a.Component != "" {
		originPath = symbolStep(originPath, a.Component, -1)
	}
	prepared := relationshipSymbol(symbols, a.Preparation, originPath)
	q := CaptureRelationshipQuery{Item: prepared}
	diagnostics := []string{}
	for _, preparation := range attempts {
		if preparation.ID == a.Preparation {
			for _, item := range decodeCaptureSymbols(preparation, CaptureSymbolLocator{}) {
				if reflect.DeepEqual(item.Locator.ResultPath, originPath) {
					diagnostics = append(diagnostics, item.Limitations...)
				}
			}
		}
	}
	if prepared == nil {
		diagnostics = append(diagnostics, "queried originating result/item locator unavailable")
	} else {
		q.URI = prepared.URI
		// Replay establishes exact request/item correspondence. Check the interpreted
		// endpoint again without accepting case-folded aliases or hybrid request keys.
		params, e := symbolObject(a.Params, "item")
		if e != nil {
			diagnostics = append(diagnostics, e.Error())
		}
		item, e := symbolObject(params["item"], "uri", "name", "kind", "range", "selectionRange")
		var uri string
		extent, re := symbolRange(item["range"])
		selection, se := symbolRange(item["selectionRange"])
		if e != nil || !symbolValue(item["uri"], &uri) || uri != prepared.URI || re != nil || se != nil || !reflect.DeepEqual(extent, prepared.Range) || !reflect.DeepEqual(selection, prepared.SelectionRange) {
			diagnostics = append(diagnostics, "queried item differs from exact originating endpoint")
		}
	}
	return q, diagnostics
}

func decodeCaptureCallRows(a provider.CaptureAttempt, loc CaptureSymbolLocator, symbols []CaptureSymbol, q CaptureRelationshipQuery, prepared *CaptureSymbol, diagnostics []string, decodedItems []CaptureSymbol) []CaptureRelationship {
	rows, ok := symbolArray(a.Result)
	if !ok {
		loc.ResultPath = []CaptureSymbolStep{{"result", -1}}
		return []CaptureRelationship{{Locator: loc, Query: q, Variant: "malformed-result", Diagnostics: append(diagnostics, "call result is not an array"), Components: []CaptureRelationshipComponent{}}}
	}
	out := []CaptureRelationship{}
	for i, raw := range rows {
		rowLoc := loc
		rowLoc.ResultPath = []CaptureSymbolStep{{"result", i}}
		key, opposite := "from", "to"
		if a.Method == "callHierarchy/outgoingCalls" {
			key, opposite = "to", "from"
		}
		row := CaptureRelationship{Locator: rowLoc, Query: q, Variant: "call", From: "caller", To: "callee", Diagnostics: append([]string(nil), diagnostics...), Components: []CaptureRelationshipComponent{}}
		wrapper, e := symbolObject(raw, "from", "to", "fromRanges", "name", "kind", "uri", "range", "selectionRange", "location", "children")
		if e != nil {
			row.Diagnostics = append(row.Diagnostics, e.Error())
		}
		if _, exists := wrapper[opposite]; exists {
			row.Diagnostics = append(row.Diagnostics, "mixed incoming/outgoing wrapper")
		}
		for _, k := range []string{"name", "kind", "uri", "range", "selectionRange", "location", "children"} {
			if _, exists := wrapper[k]; exists {
				row.Diagnostics = append(row.Diagnostics, "hybrid call item/wrapper shape")
				break
			}
		}
		returned := relationshipSymbol(symbols, a.ID, symbolStep(rowLoc.ResultPath, key, -1))
		caller, callee := returned, prepared
		if key == "to" {
			caller, callee = prepared, returned
		}
		row.Components = append(row.Components, relationshipSymbolComponent("caller", caller), relationshipSymbolComponent("callee", callee))
		ranges, valid := symbolArray(wrapper["fromRanges"])
		if !valid {
			row.Diagnostics = append(row.Diagnostics, "missing or invalid fromRanges")
		}
		for j, rawRange := range ranges {
			r, e := symbolRange(rawRange)
			c := CaptureRelationshipComponent{Role: "call-site", Ordinal: j, Range: r}
			if caller != nil {
				c.URI = caller.URI
			}
			if e != nil {
				// This range is one observation unit; its failure does not revoke
				// otherwise valid siblings. Wrapper/endpoint diagnostics remain global.
				c.Limitations = append(c.Limitations, fmt.Sprintf("invalid fromRanges[%d]: %v", j, e))
				if symbolDuplicateKey(e) {
					row.Diagnostics = append(row.Diagnostics, c.Limitations...)
				}
			}
			row.Components = append(row.Components, c)
		}
		// Malformed interpreted item fields also invalidate site authority.
		for _, endpoint := range []*CaptureSymbol{caller, callee} {
			if endpoint == nil {
				row.Diagnostics = append(row.Diagnostics, "call endpoint unavailable")
				continue
			}
			// A shape failure is distinct from unavailable Git bytes. The shared symbol
			// decoder supplies shape diagnostics independently of source qualification.
		}
		for _, endpoint := range decodedItems {
			if reflect.DeepEqual(endpoint.Locator.ResultPath, symbolStep(rowLoc.ResultPath, key, -1)) && len(endpoint.Limitations) > 0 {
				row.Diagnostics = append(row.Diagnostics, endpoint.Limitations...)
			}
		}
		if prepared != nil {
			// Prepared malformed shapes cannot lend authority to sites either. Source
			// availability is independently recorded by each component's reader.
			if prepared.Range == nil || prepared.SelectionRange == nil || prepared.URI == "" {
				row.Diagnostics = append(row.Diagnostics, "invalid prepared endpoint")
			}
		}
		out = append(out, row)
	}
	return out
}
