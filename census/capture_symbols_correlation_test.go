package census

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"lsp-trace/internal/sourceposition"
)

func TestCaptureSymbolsCorrelationRepeatedGroups(t *testing.T) {
	// Unit controls for correlation of already-assigned subject keys, not an
	// identity/admission fixture. Source-backed qualification is tested separately.
	rng := func(start, end uint32) *sourceposition.Range {
		return &sourceposition.Range{Start: sourceposition.Position{Line: 1, Character: start}, End: sourceposition.Position{Line: 1, Character: end}}
	}
	clone := func(rows []CaptureSymbol) []CaptureSymbol {
		t.Helper()
		raw, err := json.Marshal(rows)
		if err != nil {
			t.Fatal(err)
		}
		var copied []CaptureSymbol
		if err := json.Unmarshal(raw, &copied); err != nil {
			t.Fatal(err)
		}
		return copied
	}
	var original []CaptureSymbol
	for i := 0; i < 12; i++ {
		for _, subject := range []string{"equal", "nested", "crossing"} {
			extent := rng(0, 20)
			switch subject {
			case "nested":
				if i%3 == 1 {
					extent = rng(4, 12)
				} else if i%3 == 2 {
					extent = rng(5, 8)
				}
			case "crossing":
				if i%3 == 1 {
					extent = rng(0, 9)
				} else if i%3 == 2 {
					extent = rng(5, 15)
				}
			}
			method := symbolDoc
			if i%2 == 1 {
				method = symbolPrepare
			}
			id := fmt.Sprintf("%s-%02d", subject, i)
			row := CaptureSymbol{
				Subject: subject, Occurrence: id, Name: "same", Kind: 12, Path: "x.go",
				URI: "file:///fixture/x.go", Encoding: "utf-16", EncodingBasis: "fixture",
				SourceResolution: "verified-selected-source", Readable: true,
				Range: extent, SelectionRange: rng(5, 8), ExtentBasis: "original",
				Locator: CaptureSymbolLocator{ID: id, Method: method, Attempt: i, ResultPath: []CaptureSymbolStep{{Kind: "result", Index: i}}},
			}
			if i == 0 {
				row.Supporting = []CaptureSymbolLocator{{ID: "existing-" + subject}}
				row.Conflicts = []string{"existing diagnostic " + subject}
			}
			original = append(original, row)
		}
	}
	original = append(original,
		CaptureSymbol{Subject: "single", Occurrence: "single", Name: "same", Kind: 12, Path: "x.go", Range: rng(5, 8), Locator: CaptureSymbolLocator{ID: "single", Method: symbolDoc}},
		CaptureSymbol{Subject: "unrelated", Occurrence: "unrelated", Name: "different", Kind: 12, Path: "x.go", Range: rng(5, 8), Locator: CaptureSymbolLocator{ID: "unrelated", Method: symbolDoc}},
		CaptureSymbol{Occurrence: "unresolved", Name: "same", Kind: 12, Path: "x.go", Range: rng(0, 20), Correspondence: "old", Conflicts: []string{"unavailable"}, Supporting: []CaptureSymbolLocator{{ID: "retained"}}},
	)
	for _, order := range []string{"original", "reverse", "rotated"} {
		t.Run(order, func(t *testing.T) {
			rows := clone(original)
			switch order {
			case "reverse":
				for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
					rows[i], rows[j] = rows[j], rows[i]
				}
			case "rotated":
				rows = append(rows[7:], rows[:7]...)
			}
			want := clone(rows)
			for i := range want {
				row := &want[i]
				switch row.Subject {
				case "":
					row.Correspondence = "unresolved"
					continue
				case "single":
					row.Correspondence = "ambiguous-name-correspondence; exact-selection-subject-retained"
				case "unrelated":
					row.Correspondence = "exact-source-selection"
				default:
					row.Correspondence = "multiple-observed-candidates; exact-selection-subject-retained"
				}
				for _, other := range rows {
					if other.Subject == row.Subject {
						row.Supporting = append(row.Supporting, other.Locator)
					}
				}
				if row.Subject == "crossing" && len(row.Conflicts) == 0 {
					row.Conflicts = []string{"same subject has non-nested reported outer extents; no canonical extent"}
				}
			}
			correlateCaptureSymbols(rows)
			if !reflect.DeepEqual(rows, want) {
				for i := range rows {
					if !reflect.DeepEqual(rows[i], want[i]) {
						t.Errorf("row %d (%s): got %+v; want %+v", i, rows[i].Occurrence, rows[i], want[i])
					}
				}
			}
		})
	}
	// Reuse the same subject key in independent calls with changed observations.
	// A function-local nonconflict result must not become a persistent cache.
	rows := clone(original[:1])
	rows[0].Conflicts = nil
	correlateCaptureSymbols(rows)
	if len(rows[0].Conflicts) != 0 {
		t.Fatal("singleton should not conflict")
	}
	rows = clone(original[:1])
	rows[0].Conflicts = nil
	rows[0].Range = rng(0, 9)
	second := clone(rows)[0]
	second.Range = rng(5, 15)
	second.Occurrence, second.Locator.ID = "second", "second"
	rows = append(rows, second)
	correlateCaptureSymbols(rows)
	for _, row := range rows {
		if len(row.Conflicts) != 1 {
			t.Fatal("prior nonconflict leaked into independent invocation", row.Occurrence)
		}
	}
}
