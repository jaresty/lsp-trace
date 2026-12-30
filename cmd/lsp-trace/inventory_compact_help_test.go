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
	for _, text := range []string{"snapshot format 6", "never migrated", "describe/review/group-propose/group-review", `inventory read DIRECTORY '{"Grouping":true}'`, "This read returns a flattened View: use Grouping.Task and Grouping.Candidate.ID; grouping.json uses the same paths.", "Acquisition responses and claim.json wrap View: use View.Grouping.Task and View.Grouping.Candidate.ID.", "all four Task fields", "Do not acquire a claim merely to obtain pre-claim metadata", "does not bypass pending record work", "does not reopen approved grouping", "current candidate ID", "ordinary acquisition remains supported", "native admission excludes only the current candidate author", "independent of all contributors", "StructureRead", `"communities"`, `"roots"`, `"members"`, `"detail"`, `"evidence"`, "Page.After", "occurrence and role context", "root-first-packet-only-v4", "--out NEW_DIRECTORY", "Receipt.Current", "respond and submit both emit JSON", "Directory only; no implicit context read", "skills show lsp-trace-retained-work", "native help/handoffs", "explicit launch constraints", "packet.json authoritative", "Selective provisional authoring", "without changing retained acquisition identity", "Member bodies remain original source bytes", "freshly validated at submission/review"} {
		if !strings.Contains(out.String(), text) {
			t.Fatalf("missing help contract: %q", text)
		}
	}
}
