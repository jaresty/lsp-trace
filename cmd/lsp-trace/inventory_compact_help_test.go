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
	for _, text := range []string{"snapshot format 5", "never migrated", "StructureRead", `"communities"`, `"roots"`, `"members"`, `"detail"`, `"evidence"`, "Page.After", "occurrence and role context", "root-first-packet-only-v4", "--out NEW_DIRECTORY", "Receipt.Current", "respond and submit both emit JSON", "Directory only; no implicit context read", "lsp-trace-feature-inventory/SKILL.md", "packet.json authoritative", "Selective provisional authoring", "without changing retained acquisition identity", "Member bodies remain original source bytes", "freshly validated at submission/review"} {
		if !strings.Contains(out.String(), text) {
			t.Fatalf("missing help contract: %q", text)
		}
	}
}
