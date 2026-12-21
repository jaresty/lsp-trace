package main

import (
	"fmt"
	"strings"
	"unicode"
)

// censusDisplaySafe preserves the existing record/packet terminal display
// policy. It is presentation-only, not a lossless machine encoding. Newlines
// and tabs remain readable; other controls and format characters are escaped.
// This is the sole retained algorithm from the retired inventoryview reader.
func censusDisplaySafe(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (unicode.IsControl(r) && r != '\n' && r != '\t') || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029' {
			if r <= 0xffff {
				b.WriteString(fmt.Sprintf(`\u%04x`, r))
			} else {
				b.WriteString(fmt.Sprintf(`\U%08x`, r))
			}
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}
