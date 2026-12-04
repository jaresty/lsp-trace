//go:build darwin || linux

package applicationinventory

import (
	"encoding/json"
	"go/token"
	"regexp"
	"strings"
)

const localInventoryBytes = 128 << 10

func encodeLocalInventory(inventory *LocalInventory) ([]byte, error) {
	raw, e := json.Marshal(inventory)
	if e != nil || len(raw) > localInventoryBytes {
		return nil, ErrDurableInventory
	}
	return raw, nil
}

// This is a single-line ASCII spelling recognizer, not a parser or resolver.
// Entire-match and byte/position checks are prerequisites for quoting the span.
var declaredCall = regexp.MustCompile(`^(func|function)[ \t]+([A-Za-z_][A-Za-z0-9_]{0,63})[ \t]*\([ \t]*\)[ \t]*\{[ \t]*([A-Za-z_][A-Za-z0-9_]{0,63})[ \t]*\([ \t]*\)[ \t]*;?[ \t]*\}$`)

func attributeForm(o *portableObservation, lang, body string) {
	o.Language = lang
	o.Status = "UNKNOWN"
	o.Basis = "Provider-reported document symbol and ranges. The declared language or captured form does not support this lexical observation; no absence or target is inferred."
	if len(body) > 256 || o.Start.Line != o.End.Line || o.End.Character-o.Start.Character != len(body) {
		return
	}
	m := declaredCall.FindStringSubmatch(body)
	if m == nil {
		return
	}
	switch lang {
	case "go":
		if m[1] != "func" || token.Lookup(m[2]).IsKeyword() || token.Lookup(m[3]).IsKeyword() {
			return
		}
	case "typescript":
		if m[1] != "function" {
			return
		}
		const keywords = " await break case catch class const continue debugger default delete do else enum export extends false finally for function if implements import in instanceof interface let new null package private protected public return static super switch this throw true try typeof var void while with yield "
		if strings.Contains(keywords, " "+m[2]+" ") || strings.Contains(keywords, " "+m[3]+" ") {
			return
		}
	default:
		return
	}
	o.Identifier = m[2]
	o.SoleCallSpelling = m[3]
	o.Status = "OBSERVED_LEXICAL_FORM"
	o.Excerpt = body
	o.Basis = "Bounded census excerpt at this item's file and zero-based display range. The sole statement has this call spelling, not a resolved target or verified consumer."
}
