package census

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"lsp-trace/internal/sourceposition"
)

func TestCaptureSymbolsNestedIdentity(t *testing.T) {
	responses := symbolResponses()
	call := symbolWire("main", 1, 5, 9, true)
	call = strings.Replace(call, `"character":0`, `"character":5`, 1)
	call = strings.Replace(call, `"character":21`, `"character":9`, 1)
	responses[symbolPrepare] = "[" + call + "]"
	d, m, _ := captureSymbolFixtureFiles(t, symbolBody, `{"documentSymbolProvider":true,"callHierarchyProvider":true}`, true, responses, map[string]string{"y.go": symbolBody})
	all := symbolList(t, d, m, CaptureSymbolsRequest{Path: "x.go", Name: "main"})
	if len(all.Occurrences) < 2 {
		t.Fatal("missing nested observations")
	}
	base := all.Occurrences[0]
	other := symbolList(t, d, m, CaptureSymbolsRequest{Path: "y.go", Name: "main"})
	if len(other.Occurrences) == 0 || other.Occurrences[0].Subject == base.Subject {
		t.Fatal("different selected source merged")
	}
	for _, row := range all.Occurrences {
		if row.Subject != base.Subject || !row.Readable || len(row.Conflicts) != 0 {
			t.Fatal("nested identity/diagnostics changed")
		}
	}
	view, err := InspectCapture(context.Background(), m, d)
	if err != nil {
		t.Fatal(err)
	}
	// These are source-backed qualification controls, not fabricated identities or
	// claims that a provider returned mixed encodings in one capture.
	for _, name := range []string{"name", "kind", "selection-start", "selection-end", "encoding", "source", "contained-neighbor", "outer-extent"} {
		t.Run(name, func(t *testing.T) {
			row := base
			row.Subject = ""
			row.Readable = false
			row.Limitations = nil
			extent, selection := *row.Range, *row.SelectionRange
			row.Range = &extent
			row.SelectionRange = &selection
			switch name {
			case "name":
				row.Name = "other"
			case "kind":
				row.Kind++
			case "selection-start":
				row.SelectionRange.Start.Character++
			case "selection-end":
				row.SelectionRange.End.Character--
			case "encoding":
				row.Encoding = "utf-8"
			case "source":
				for _, s := range view.Invocation.Sources {
					if s.File.Path == "y.go" {
						row.URI = s.File.URI
					}
				}
				if row.URI == base.URI {
					t.Fatal("second selected source missing")
				}
			case "contained-neighbor":
				row.Name = "run"
				row.Range.Start.Character, row.Range.End.Character = 14, 19
				row.SelectionRange.Start.Character, row.SelectionRange.End.Character = 14, 17
			case "outer-extent":
				row.Range = row.SelectionRange
			}
			qualifyCaptureSymbol(context.Background(), view, &row)
			if !row.Readable || row.Subject == "" {
				t.Fatalf("valid source-backed control unavailable: %+v", row)
			}
			if (row.Subject == base.Subject) != (name == "outer-extent") {
				t.Fatalf("identity conflated %s", name)
			}
		})
	}
	for _, tc := range []struct {
		name              string
		extent, selection sourceposition.Range
	}{
		{"out-of-source", sourceposition.Range{Start: base.Range.Start, End: sourceposition.Position{Line: 999}}, *base.SelectionRange},
		{"inverted", sourceposition.Range{Start: base.Range.End, End: base.Range.Start}, *base.SelectionRange},
		{"selection-outside", sourceposition.Range{Start: base.Range.Start, End: sourceposition.Position{Line: 1, Character: 6}}, *base.SelectionRange},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := base
			row.Subject = ""
			row.Readable = false
			row.Limitations = nil
			row.Range = &tc.extent
			row.SelectionRange = &tc.selection
			qualifyCaptureSymbol(context.Background(), view, &row)
			if row.Readable || row.Subject != "" {
				t.Fatal("invalid observation acquired identity")
			}
		})
	}
	// Diagnostics do not replace range pointers or provenance in the original rows.
	again := symbolList(t, d, m, CaptureSymbolsRequest{Path: "x.go", Name: "main"})
	if !reflect.DeepEqual(all, again) {
		t.Fatal("qualification mutated retained observations")
	}
}
