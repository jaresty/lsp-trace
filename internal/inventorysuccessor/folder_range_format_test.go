package inventorysuccessor

import (
	"strings"
	"testing"

	"lsp-trace/internal/publication"
)

func TestPreparedTerminalAuditPrefixFormatBound(t *testing.T) {
	// Pin the retained format, not a platform's producer or resource policy.
	if FolderRangePrefixMax != 4096 {
		t.Fatalf("prefix format bound = %d, want 4096", FolderRangePrefixMax)
	}
	for _, tc := range []struct {
		name  string
		bytes int
		want  bool
	}{
		{"empty", 0, false},
		{"minimum", 1, true},
		{"boundary", 4096, true},
		{"oversized", 4097, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := PreparedTerminalAudit{Remaining: 1, Link: publication.StoredObject{ID: strings.Repeat("a", 64), Bytes: tc.bytes}}
			if got := a.Valid(2, 0, 0); got != tc.want {
				t.Fatalf("prefix bytes %d: valid = %v, want %v", tc.bytes, got, tc.want)
			}
		})
	}
}
