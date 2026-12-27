package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

// Help exits before opening a store, snapshot, provider or input stream.
func TestInventoryCompactStructureHelp(t *testing.T) {
	var out, stderr bytes.Buffer
	code := runInventoryWithQuestion(context.Background(), []string{"--help"}, nil, &out, &stderr, nil)
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("help failed: %d %s", code, stderr.String())
	}
	for _, text := range []string{"snapshot format 4", "never migrated", "StructureRead", `"communities"`, `"roots"`, `"members"`, `"detail"`, `"evidence"`, "Page.After", "every occurrence and role", "Member bodies remain original source bytes", "freshly validated at submission/review"} {
		if !strings.Contains(out.String(), text) {
			t.Fatalf("missing help contract: %q", text)
		}
	}
}
