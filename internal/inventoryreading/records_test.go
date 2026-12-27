package inventoryreading

import (
	"bytes"
	"lsp-trace/internal/readablejson"
	"strings"
	"testing"
)

func TestNestedRowAlignment(t *testing.T) {
	prefix := strings.Repeat("p", 69) + "\n"
	row := "[" + strings.Repeat("a", 18) + "\n" + strings.Repeat("b", 38) + "]"
	raw := []byte(prefix + row + "\n" + strings.Repeat("z", 200))
	record := readablejson.Record{Path: "/data/0", Schema: 0, Start: len(prefix), End: len(prefix) + len(row)}
	chunks, err := SplitRecords(raw, []readablejson.Record{record}, 100, 1000)
	if err != nil {
		t.Fatal(err)
	}
	offset := 0
	for _, chunk := range chunks {
		next := offset + len(chunk)
		if next > record.Start && next < record.End {
			t.Fatal("fitting nested row split", next, record)
		}
		offset = next
	}
	if !bytes.Equal(bytes.Join(chunks, nil), raw) {
		t.Fatal("bytes changed")
	}
	// A row exceeding the line bound must remain explicitly continuable, not
	// silently breach the bound or disappear.
	tall := []byte("[\n1,\n2,\n3,\n4\n]")
	chunks, err = SplitRecords(tall, []readablejson.Record{{Path: "/data/0", Schema: 0, End: len(tall)}}, 100, 2)
	if err != nil || len(chunks) < 3 || !bytes.Equal(bytes.Join(chunks, nil), tall) {
		t.Fatal("tall continuation", err)
	}
}
