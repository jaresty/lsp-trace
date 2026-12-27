package readablejson_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	reading "lsp-trace/internal/inventoryreading"
	"lsp-trace/internal/readablejson"
)

// Real formatter witness from the independent review: a fitting outer row has
// internal nested-row LF boundaries and trailing enclosing-document bytes.
func TestFittingNestedRowAtPartStart(t *testing.T) {
	const bound = 16384
	for _, slack := range []int{0, 1, 14, 32} {
		t.Run(fmt.Sprintf("slack-%d", slack), func(t *testing.T) {
			makeDoc := func(pad int) ([]byte, []readablejson.Record) {
				raw, err := json.Marshal([]struct {
					Nested []struct{ N int }
					Pad    string
				}{{Nested: []struct{ N int }{{1}, {2}}, Pad: strings.Repeat("z", pad)}})
				if err != nil {
					t.Fatal(err)
				}
				compact, err := readablejson.Build(context.Background(), raw)
				if err != nil {
					t.Fatal(err)
				}
				formatted, records, err := readablejson.Reading(context.Background(), compact)
				if err != nil {
					t.Fatal(err)
				}
				return formatted, records
			}
			findRow := func(records []readablejson.Record) readablejson.Record {
				for _, row := range records {
					if row.Path == "/data/0" {
						return row
					}
				}
				t.Fatal("missing outer row")
				return readablejson.Record{}
			}
			_, base := makeDoc(0)
			baseRow := findRow(base)
			raw, records := makeDoc(bound - slack - (baseRow.End - baseRow.Start))
			row := findRow(records)
			if row.End-row.Start != bound-slack || bytes.Count(raw[row.Start:row.End], []byte{'\n'}) >= 1000 {
				t.Fatal("invalid witness")
			}
			chunks, err := reading.SplitRecords(raw, records, bound, 1000)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(bytes.Join(chunks, nil), raw) {
				t.Fatal("concat changed")
			}
			offset := 0
			for _, chunk := range chunks {
				next := offset + len(chunk)
				if len(chunk) == 0 || len(chunk) > bound || !utf8.Valid(chunk) || bytes.Count(chunk, []byte{'\n'}) > 1000 {
					t.Fatal("invalid part bounds/progress")
				}
				if next > row.Start && next < row.End {
					t.Errorf("fitting row split at %d despite rowBytes=%d and native bound=%d", next, row.End-row.Start, bound)
				}
				offset = next
			}
		})
	}
	for _, tc := range []struct{ name, source string }{
		{"oversized-utf8", `[{"Text":"` + strings.Repeat("日本語", 2000) + `"}]`},
		{"tall-nested", `[{"Nested":[` + strings.TrimSuffix(strings.Repeat(`{"N":1},`, 1001), ",") + `]}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			compact, err := readablejson.Build(context.Background(), []byte(tc.source))
			if err != nil {
				t.Fatal(err)
			}
			raw, records, err := readablejson.Reading(context.Background(), compact)
			if err != nil {
				t.Fatal(err)
			}
			chunks, err := reading.SplitRecords(raw, records, bound, 1000)
			if err != nil || len(chunks) < 2 || !bytes.Equal(bytes.Join(chunks, nil), raw) {
				t.Fatal("continuation lost", err)
			}
			for _, chunk := range chunks {
				lines := bytes.Count(chunk, []byte{'\n'})
				if !bytes.HasSuffix(chunk, []byte{'\n'}) {
					lines++
				}
				if len(chunk) == 0 || len(chunk) > bound || !utf8.Valid(chunk) || lines > 1000 {
					t.Fatal("native bounds/progress violated")
				}
			}
		})
	}
}
