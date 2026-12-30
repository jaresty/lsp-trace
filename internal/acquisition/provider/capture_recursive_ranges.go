package provider

import (
	"encoding/json"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/sourceposition"
)

// Only actual returned source ranges are checked. A query location never gains
// the extent or ownership of a nearby/enclosing symbol.
func captureOriginRangesValid(origin *CaptureOrigin, attempts []CaptureAttempt, body []byte) bool {
	if origin == nil {
		return true
	}
	valid := func(r sourceposition.Range) bool {
		_, _, err := sourceposition.Offsets(body, "utf-16", r)
		return err == nil
	}
	for _, a := range attempts {
		if a.ID != origin.Attempt {
			continue
		}
		if a.Method == "textDocument/definition" || a.Method == "textDocument/references" {
			decoded, err := acquisition.DecodeOperationPayload(a.Method, a.Result)
			if err != nil {
				return false
			}
			ordinal := origin.Item
			if ordinal == -1 {
				ordinal = 0
			}
			for _, row := range decoded.Locations.Locations.Items {
				if row.Ordinal != ordinal {
					continue
				}
				r := sourceposition.Range{Start: sourceposition.Position{Line: row.Range.Start.Line, Character: row.Range.Start.Character}, End: sourceposition.Position{Line: row.Range.End.Line, Character: row.Range.End.Character}}
				if !valid(r) {
					return false
				}
				if row.TargetRange != nil {
					target := row.TargetRange
					start, end, err := sourceposition.Offsets(body, "utf-16", sourceposition.Range{Start: sourceposition.Position{Line: target.Start.Line, Character: target.Start.Character}, End: sourceposition.Position{Line: target.End.Line, Character: target.End.Character}})
					innerStart, innerEnd, _ := sourceposition.Offsets(body, "utf-16", r)
					if err != nil || innerStart < start || innerEnd > end {
						return false
					}
				}
				return true
			}
			return false
		}
		rows, ok := captureArray(a.Result)
		if !ok || origin.Item < 0 || origin.Item >= len(rows) {
			return false
		}
		raw := rows[origin.Item]
		if origin.Component != "" {
			wrapper, ok := captureObject(raw)
			if !ok {
				return false
			}
			raw = wrapper[origin.Component]
		}
		item, ok := captureObject(raw)
		if !ok {
			return false
		}
		for _, key := range []string{"range", "selectionRange"} {
			if !captureRange(item[key]) {
				return false
			}
			r, _ := captureObject(item[key])
			start, _ := captureObject(r["start"])
			end, _ := captureObject(r["end"])
			var value sourceposition.Range
			_ = json.Unmarshal(start["line"], &value.Start.Line)
			_ = json.Unmarshal(start["character"], &value.Start.Character)
			_ = json.Unmarshal(end["line"], &value.End.Line)
			_ = json.Unmarshal(end["character"], &value.End.Character)
			if !valid(value) {
				return false
			}
		}
		return true
	}
	return false
}
