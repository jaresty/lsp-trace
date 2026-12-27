package readablejson_test

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	reading "lsp-trace/internal/inventoryreading"
	"lsp-trace/internal/readablejson"
)

func TestReadingRowsAndContinuations(t *testing.T) {
	ctx := context.Background()
	raw, _ := json.Marshal([]struct {
		Tag, Prose string
		Nested     []struct{ N int }
	}{
		{Tag: "t", Prose: "literal tag row\n\t日本語", Nested: []struct{ N int }{{1}, {2}}},
		{Tag: "o", Prose: strings.Repeat("日本語 ", 6000)},
		{Tag: "end", Prose: "last visible row"},
	})
	compact, err := readablejson.Build(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	formatted, records, err := readablejson.Reading(ctx, compact)
	if err != nil {
		t.Fatal(err)
	}
	again, againRecords, err := readablejson.Reading(ctx, compact)
	if err != nil || !bytes.Equal(formatted, again) || !reflect.DeepEqual(records, againRecords) {
		t.Fatal("nondeterministic reading")
	}
	if !bytes.Contains(formatted, []byte(",\n[\"t\",")) {
		t.Fatal("P2 structural row newline missing")
	}
	if !bytes.Contains(formatted, []byte(`literal tag row\n\t日本語`)) {
		t.Fatal("source prose changed/hidden")
	}
	restored, err := readablejson.Restore(ctx, formatted)
	if err != nil || !bytes.Equal(restored, raw) {
		t.Fatal("formatted exact reconstruction", err)
	}
	chunks, err := reading.SplitRecords(formatted, records, 16384, 1000)
	if err != nil {
		t.Fatal(err)
	}
	var joined []byte
	offset, oversizedParts := 0, 0
	for _, chunk := range chunks {
		context := readablejson.RecordsForPart(records, offset, len(chunk))
		for _, record := range context {
			if record.Start < 0 || record.End > len(formatted) || record.Start >= record.End {
				t.Fatal("record bounds")
			}
			if record.Path == "/data/1" {
				oversizedParts++
			}
			if record.End-record.Start <= 16384 && record.Schema >= 0 && (record.Start < offset || record.End > offset+len(chunk)) {
				t.Fatal("fitting row split", record)
			}
		}
		joined = append(joined, chunk...)
		offset += len(chunk)
	}
	if oversizedParts < 3 {
		t.Fatal("oversized row continuation missing", oversizedParts)
	}
	if !bytes.Equal(joined, formatted) {
		t.Fatal("part bytes lost")
	}
	var columns [][]string
	var doc readablejson.Document
	if json.Unmarshal(formatted, &doc) != nil {
		t.Fatal("invalid formatted JSON")
	}
	columns = doc.Schemas
	for _, r := range records {
		if r.Schema >= 0 && (r.Schema >= len(columns) || formatted[r.Start] != '[' || formatted[r.End-1] != ']') {
			t.Fatal("row/schema context", r)
		}
	}
}

func TestReadingRefusesInvalidCarrier(t *testing.T) {
	ctx := context.Background()
	compact, err := readablejson.Build(ctx, []byte(`[{"x":"valid"}]`))
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]byte{bytes.Replace(compact, []byte("valid"), []byte{0xff}, 1), bytes.Replace(compact, []byte("valid"), []byte("other"), 1), append(append([]byte{}, compact...), []byte(` {}`)...)} {
		if _, _, err := readablejson.Reading(ctx, bad); err == nil {
			t.Fatal("accepted invalid reading")
		}
	}
}
