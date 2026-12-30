package census

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/sourceposition"
)

func TestCaptureSymbolsMissingGit(t *testing.T) {
	d, m, root := captureSymbolFixture(t, symbolBody, `{"documentSymbolProvider":true,"callHierarchyProvider":true}`, true, symbolResponses())
	before := symbolList(t, d, m, CaptureSymbolsRequest{})
	if !before.Occurrences[0].Readable {
		t.Fatal("P1 positive source control required")
	}
	if e := os.Remove(filepath.Join(root, "x.go")); e != nil {
		t.Fatal(e)
	}
	t.Setenv("PATH", "")
	got := symbolList(t, d, m, CaptureSymbolsRequest{})
	if len(got.Occurrences) != len(before.Occurrences) || !reflect.DeepEqual(got.Availability, before.Availability) {
		t.Fatal("P1 missing Git erased observations/availability")
	}
	t.Logf("P1 empty-PATH cause: %s", strings.Join(got.Occurrences[0].Limitations, ";"))
	for i, row := range got.Occurrences {
		if row.Occurrence != before.Occurrences[i].Occurrence || row.Readable || row.Subject != "" || row.SourceResolution != "unavailable" || !strings.Contains(strings.Join(row.Limitations, ";"), "git unavailable") {
			t.Fatalf("P1 explicit missing Git qualification: %+v", row)
		}
		if row.Source == nil || row.Repository == nil {
			t.Fatal("P1 unavailable source lost retained source identity")
		}
		page, e := ReadCaptureReading(context.Background(), m, d, CaptureReadingRequest{Selection: &CaptureReadingSelection{Mode: "symbol", Symbol: row.Occurrence}})
		if e == nil || !strings.Contains(e.Error(), "git unavailable") || !reflect.DeepEqual(page, CaptureReadingPage{}) {
			t.Fatal("P3 missing Git must reject without text/page", e)
		}
	}
	evidence := readingPage(t, d, m, CaptureReadingRequest{Selection: &CaptureReadingSelection{Mode: "evidence"}})
	if evidence.Source != nil || evidence.SourceVerification != "DEFERRED" {
		t.Fatal("P3 evidence-only reading acquired a Git dependency")
	}
}

func TestCaptureSymbolsCallWrappers(t *testing.T) {
	item := symbolWire("main", 1, 5, 9, true)
	for _, method := range []string{symbolIncoming, symbolOutgoing} {
		key, other := "from", "to"
		if method == symbolOutgoing {
			key, other = "to", "from"
		}
		good := `{"` + key + `":` + item + `,"fromRanges":[]}`
		cases := []struct {
			name, wrapper string
			readable      bool
		}{
			{"opaque", strings.TrimSuffix(good, "}") + `,"extension":{"from":1,"from":2}}`, true},
			{"missing-ranges", `{"` + key + `":` + item + `}`, false},
			{"duplicate-endpoint", `{"` + key + `":` + item + `,"` + key + `":` + item + `,"fromRanges":[]}`, false},
			{"duplicate-ranges", strings.TrimSuffix(good, "}") + `,"fromRanges":[]}`, false},
			{"both-directions", strings.TrimSuffix(good, "}") + `,"` + other + `":` + item + `}`, false},
			{"item-wrapper-hybrid", strings.TrimSuffix(good, "}") + `,"name":"hybrid","kind":12,"uri":$URI,"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":0}}}`, false},
			{"invalid-range", `{"` + key + `":` + item + `,"fromRanges":[{"start":{"line":-1,"character":0},"end":{"line":0,"character":0}}]}`, false},
			{"foreign-endpoint", strings.Replace(good, "$URI", `"file:///foreign.go"`, 1), false},
			{"missing-endpoint", `{"fromRanges":[]}`, false},
		}
		for _, c := range cases {
			t.Run(strings.TrimPrefix(method, "callHierarchy/")+"/"+c.name, func(t *testing.T) {
				responses := map[string]string{symbolPrepare: "[" + item + "]", method: "[" + c.wrapper + "," + good + "]"}
				d, m, _ := captureSymbolFixture(t, symbolBody, `{"callHierarchyProvider":true}`, true, responses)
				got := symbolList(t, d, m, CaptureSymbolsRequest{})
				var rows []CaptureSymbol
				for _, row := range got.Occurrences {
					if row.Locator.Method == method {
						rows = append(rows, row)
					}
				}
				if len(rows) != 2 || rows[0].Readable != c.readable || !rows[1].Readable {
					t.Fatalf("P1 malformed call wrapper must be local, not dropped or readable: %+v", rows)
				}
				if rows[0].Locator.Preparation == "" || rows[0].Locator.Item != 0 || rows[0].Locator.Query != 0 || rows[0].Locator.ResultPath[1].Kind != key {
					t.Fatal("P1 lost preparation/item/query/result-tree locator")
				}
				if !c.readable {
					page, e := ReadCaptureReading(context.Background(), m, d, CaptureReadingRequest{Selection: &CaptureReadingSelection{Mode: "symbol", Symbol: rows[0].Occurrence}})
					if e == nil || !reflect.DeepEqual(page, CaptureReadingPage{}) {
						t.Fatal("P3 malformed call item produced source", e)
					}
				}
			})
		}
	}
}

func TestCaptureSymbolsInvalidUTF8(t *testing.T) {
	// Provider correctly refuses supply of invalid UTF-8, so this is a selected-
	// source consumer unit control, not a claimed server-observed symbol capture.
	d, m, _ := sourceFixture(t, []byte{'x', '\n', 0xff}, false)
	view, e := InspectCapture(context.Background(), m, d)
	if e != nil {
		t.Fatal(e)
	}
	params, _ := json.Marshal(map[string]any{"textDocument": map[string]string{"uri": view.Invocation.Sources[0].File.URI}})
	attempt := provider.CaptureAttempt{Method: symbolDoc, Params: params, Result: []byte(`[{"name":"x","kind":12,"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":1}},"selectionRange":{"start":{"line":0,"character":0},"end":{"line":0,"character":1}}}]`)}
	row := decodeCaptureSymbols(attempt, CaptureSymbolLocator{})[0]
	row.Encoding = "utf-16"
	qualifyCaptureSymbol(context.Background(), view, &row)
	if row.Readable || row.Subject != "" || !strings.Contains(strings.Join(row.Limitations, ";"), sourceposition.ErrInvalidUTF8.Error()) {
		t.Fatalf("P1 invalid UTF8 anywhere in selected source must deny text: %+v", row)
	}
	src, e := ReadCaptureSource(context.Background(), m, d, CaptureSourceRequest{Path: "x.go", Encoding: "utf-16", Range: *row.Range})
	if !errors.Is(e, sourceposition.ErrInvalidUTF8) || src.Text != "" {
		t.Fatal("P3 invalid UTF8 must return specific cause and no text", e)
	}
	t.Logf("P1 invalid UTF8 cause: %v", e)
}

func TestCaptureSymbolsCrossCaptureAndSelection(t *testing.T) {
	d, m, _ := captureSymbolFixture(t, symbolBody, `{"documentSymbolProvider":true}`, false, symbolResponses())
	all := symbolList(t, d, m, CaptureSymbolsRequest{})
	first := readingPage(t, d, m, CaptureReadingRequest{Selection: &CaptureReadingSelection{Mode: "symbol", Symbol: all.Occurrences[0].Occurrence}})
	otherDeps, other, _ := captureSymbolFixture(t, symbolBody, `{"documentSymbolProvider":true}`, false, symbolResponses())
	if _, e := InspectCaptureSymbol(context.Background(), other, otherDeps, all.Occurrences[0].Occurrence); e == nil || !strings.Contains(e.Error(), "stale or foreign") {
		t.Fatal("P2 cross-capture occurrence accepted", e)
	}
	if page, e := ReadCaptureReading(context.Background(), other, otherDeps, CaptureReadingRequest{After: first.Replay}); e == nil || !reflect.DeepEqual(page, CaptureReadingPage{}) {
		t.Fatal("P3 cross-capture reading returned page", e)
	}
	cursor, e := decodeCaptureReadingCursor(first.Replay)
	if e != nil {
		t.Fatal(e)
	}
	cursor.Selection.Symbol = all.Occurrences[1].Occurrence
	if page, e := ReadCaptureReading(context.Background(), m, d, CaptureReadingRequest{After: encodeCaptureReadingCursor(cursor)}); e == nil || !strings.Contains(e.Error(), "stale revision") || !reflect.DeepEqual(page, CaptureReadingPage{}) {
		t.Fatal("P3 changed valid selection did not fail revision", e)
	}
	if _, e := ReadCaptureReading(context.Background(), m, d, CaptureReadingRequest{After: first.Replay, Selection: &cursor.Selection}); e == nil || !strings.Contains(e.Error(), "conflicting selection") {
		t.Fatal("P3 changed explicit selection accepted", e)
	}
	for _, s := range []CaptureReadingSelection{{Mode: "source", Symbol: all.Occurrences[0].Occurrence, Source: &CaptureSourceRequest{}}, {Mode: "evidence", Symbol: all.Occurrences[0].Occurrence}, {Mode: "symbol", Symbol: all.Occurrences[0].Occurrence, Source: &CaptureSourceRequest{}}} {
		if validCaptureReadingSelection(s) {
			t.Fatal("P3 mixed selector admitted")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e := ListCaptureSymbols(ctx, m, d, CaptureSymbolsRequest{}); !errors.Is(e, context.Canceled) {
		t.Fatal("P1 canceled list", e)
	}
	if page, e := ReadCaptureReading(ctx, m, d, CaptureReadingRequest{After: first.Replay}); !errors.Is(e, context.Canceled) || !reflect.DeepEqual(page, CaptureReadingPage{}) {
		t.Fatal("P3 canceled read returned page", e)
	}
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	d.Objects = &readingObjects{Objects: d.Objects, onGet: cancel}
	if page, e := ReadCaptureReading(ctx, m, d, CaptureReadingRequest{After: first.Replay}); !errors.Is(e, context.Canceled) || !reflect.DeepEqual(page, CaptureReadingPage{}) {
		t.Fatal("P3 mid-inspection cancellation returned partial success", e)
	}
}
