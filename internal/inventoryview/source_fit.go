package inventoryview

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// encodeView measures exactly the bytes Run will write, including the final
// newline. Human and JSON escaping and continuation metadata differ.
func encodeView(result object, path string, limit int, machine bool) ([]byte, error) {
	var b []byte
	var err error
	if machine {
		b, err = json.Marshal(result)
	} else {
		b, err = renderHuman(result, path, limit)
	}
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

func sourceRemainder(body string, offset int) (string, int, error) {
	total := utf8.RuneCountInString(body)
	if offset > total {
		return "", 0, errors.New("source offset exceeds body")
	}
	start := 0
	for n := 0; n < offset; n++ {
		_, size := utf8.DecodeRuneInString(body[start:])
		start += size
	}
	return body[start:], total, nil
}
func runePrefix(s string, count int) string {
	n := 0
	for i := range s {
		if n == count {
			return s[:i]
		}
		n++
	}
	return s
}
func bytePrefix(s string, size int) string {
	if size >= len(s) {
		return s
	}
	for size > 0 && !utf8.RuneStart(s[size]) {
		size--
	}
	return s[:size]
}
func setSourcePage(result object, body string, total, offset int) {
	returned := utf8.RuneCountInString(body)
	next := -1
	if offset+returned < total {
		next = offset + returned
	}
	data := obj(result["data"])
	data["body"] = body
	// "complete" still means the whole embedded root body is in this response,
	// not merely that this is its final continuation or that the corpus is complete.
	data["complete"] = offset == 0 && returned == total
	result["page"] = paging(total, offset, returned, next, "Unicode code points")
}

// fitSourceResponse never renders an unbounded body candidate. Both renderers
// include at least the raw UTF-8 byte count of Body, so a remainder larger than
// MaxOutput cannot fit. Only total/offset discovery scans the full body; fitting
// renders at most MaxOutput body bytes per candidate, halving on refusal.
// This is a useful deterministic fit, not a globally maximal-prefix search.
func fitSourceResponse(result object, path string, machine bool, remaining string, total, offset int) ([]byte, error) {
	render := func(body string) ([]byte, error) {
		setSourcePage(result, body, total, offset)
		return encodeView(result, path, 0, machine)
	}
	// The entire remainder must get priority: its absent continuation command
	// can make it smaller than a partial response with the same fixed metadata.
	if len(remaining) <= MaxOutput {
		b, err := render(remaining)
		if err != nil {
			return nil, err
		}
		if len(b) <= MaxOutput {
			return b, nil
		}
		if remaining == "" {
			return nil, fmt.Errorf("source metadata cannot fit the %d-byte output bound even with an empty body; inspect this indivisible metadata separately; no output written", MaxOutput)
		}
	}
	minimumBody := runePrefix(remaining, 1)
	minimum, err := render(minimumBody)
	if err != nil {
		return nil, err
	}
	if len(minimum) > MaxOutput {
		return nil, fmt.Errorf("source metadata leaves no room for a positive source page within %d bytes, even with one Unicode code point; inspect this indivisible metadata separately; no output written", MaxOutput)
	}
	size := len(remaining)
	if size > MaxOutput {
		size = MaxOutput
	} else {
		// The full remainder was already measured and refused. Search partial pages.
		_, lastSize := utf8.DecodeLastRuneInString(remaining)
		size -= lastSize
	}
	for size > len(minimumBody) {
		candidate := bytePrefix(remaining, size)
		if len(candidate) <= len(minimumBody) {
			break
		}
		b, err := render(candidate)
		if err != nil {
			return nil, err
		}
		if len(b) <= MaxOutput {
			// Prefer a nearby natural line boundary without turning a useful page into
			// a tiny early line. Remeasure all metadata after choosing that boundary.
			end := strings.LastIndexByte(candidate, '\n') + 1
			if end > 0 && end < len(candidate) && end >= len(candidate)/2 {
				lineBytes, err := render(candidate[:end])
				if err != nil {
					return nil, err
				}
				if len(lineBytes) <= MaxOutput {
					return lineBytes, nil
				}
			}
			return b, nil
		}
		size = len(candidate) / 2
	}
	// The one-code-point response was measured independently. Never return a
	// zero-progress continuation even when fixed metadata nearly fills the cap.
	return minimum, nil
}
