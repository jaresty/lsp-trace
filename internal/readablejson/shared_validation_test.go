package readablejson

import (
	"context"
	"encoding/json"
	"testing"
)

// Every shared entry must describe actual repeated occurrences. Otherwise an
// unused malformed value bypasses Restore and is unsafe for the row formatter.
func TestUnusedMalformedSharedRefused(t *testing.T) {
	ctx := context.Background()
	base, err := Build(ctx, []byte(`null`))
	if err != nil {
		t.Fatal(err)
	}
	for _, count := range []int{0, 1, -1} {
		var doc map[string]any
		if err := json.Unmarshal(base, &doc); err != nil {
			t.Fatal(err)
		}
		doc["shared"] = []any{map[string]any{"value": []any{}, "occurrences": count}}
		bad, _ := json.Marshal(doc)
		if _, err := Restore(ctx, bad); err == nil {
			t.Fatalf("unused malformed shared entry accepted: occurrences=%d", count)
		}
		if _, _, err := Reading(ctx, bad); err == nil {
			t.Fatal("formatter accepted invalid shared entry")
		}
	}
}
