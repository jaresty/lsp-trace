package census

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"lsp-trace/internal/acquisition/provider"
)

func TestCaptureRecursiveRelationshipReading(t *testing.T) {
	responses := symbolResponses()
	responses[symbolPrepare] = "[" + strings.ReplaceAll(symbolWire("main", 1, 5, 9, true), "$URI", "$OTHER") + "]"
	responses[symbolOutgoing] = `[{"to":` + strings.ReplaceAll(symbolWire("run", 2, 5, 8, true), "$URI", "$OTHER") + `,"fromRanges":[{"start":{"line":2,"character":5},"end":{"line":2,"character":8}}]}]`
	d, m, root := captureSymbolFixtureConfigured(t, symbolBody, relationCaps, true, responses, map[string]string{"y.go": symbolBody}, func(scope *provider.Scope, plan *provider.CapturePlan) {
		scope.Roots = []string{"x.go"}
		plan.DownDepth = 3
		plan.UpDepth = 0
		plan.ExplorationRoots = []string{"."}
		plan.Queries[0].Incoming = false
	})
	for _, name := range []string{"x.go", "y.go"} {
		if e := os.Remove(filepath.Join(root, name)); e != nil {
			t.Fatal(e)
		}
	}
	out := relationshipList(t, d, m, CaptureRelationshipsRequest{Method: "outgoing"})
	if len(out.Occurrences) != 2 {
		t.Fatalf("P3 recursive observed calls=%d", len(out.Occurrences))
	}
	row := out.Occurrences[1]
	if row.Locator.Component != "to" || row.Query.Item == nil || row.Query.Item.Locator.ID != out.Occurrences[0].Locator.ID {
		t.Fatalf("P2 originating call result not preserved: %+v", row)
	}
	if _, e := ListCaptureSymbols(context.Background(), m, d, CaptureSymbolsRequest{Path: "y.go"}); e == nil {
		t.Fatal("P3 support widened selected symbol selector")
	}
	for _, role := range []string{"caller", "callee", "call-site"} {
		c := relationshipComponent(t, row, role, 0)
		if !c.Readable || c.SourceResolution != "verified-support-source" || c.Path != "y.go" {
			t.Fatalf("P3 %s not support-qualified: %+v", role, c)
		}
		if _, e := ReadCaptureSource(context.Background(), m, d, CaptureSourceRequest{Path: "y.go", Encoding: c.Encoding, Range: *c.Range}); e == nil {
			t.Fatal("P3 support widened ordinary source selector")
		}
		page, e := ReadCaptureReading(context.Background(), m, d, CaptureReadingRequest{Selection: &CaptureReadingSelection{Mode: "relationship", Relationship: c.Token}})
		if e != nil || page.Relationship == nil || page.Source == nil || len(page.Parts) == 0 {
			t.Fatal("P3 recursive component reading", e)
		}
		want := "func run() {}"
		if role == "call-site" {
			want = "run"
		}
		if page.Parts[0].Text != want {
			t.Fatalf("P3 exact recursive %s excerpt %q", role, page.Parts[0].Text)
		}
		replay, e := ReadCaptureReading(context.Background(), m, d, CaptureReadingRequest{After: page.Replay})
		if e != nil || !reflect.DeepEqual(page, replay) {
			t.Fatal("P3 exact recursive replay", e)
		}
		if role == "call-site" {
			blob := filepath.Join(root, ".git", "objects", c.Source.Blob[:2], c.Source.Blob[2:])
			raw, e := os.ReadFile(blob)
			if e != nil {
				t.Fatal(e)
			}
			if e = os.Remove(blob); e != nil {
				t.Fatal(e)
			}
			failed, e := ReadCaptureReading(context.Background(), m, d, CaptureReadingRequest{After: page.Replay})
			if e == nil || len(failed.Parts) != 0 || !strings.Contains(e.Error(), "capturegit: missing blob object") {
				t.Fatal("P3 missing support blob not explicit", e)
			}
			if e = os.WriteFile(blob, raw, 0600); e != nil {
				t.Fatal(e)
			}
			t.Setenv("PATH", "")
			failed, e = ReadCaptureReading(context.Background(), m, d, CaptureReadingRequest{After: page.Replay})
			if e == nil || len(failed.Parts) != 0 || !strings.Contains(e.Error(), "git unavailable") {
				t.Fatal("P3 missing Git not explicit", e)
			}
		}
	}
}
