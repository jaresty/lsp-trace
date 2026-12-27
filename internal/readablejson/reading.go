package readablejson

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// ReadingFormat is bound into the inventory consumer generation together with
// Grammar. Whitespace changes delivery identities, never original source bytes.
const ReadingFormat = "lsp-trace.readable-json.rows.v1"

// Record identifies an actual structural record in a complete formatted section.
// Offsets are UTF-8 bytes, end exclusive. Schema -1 means not an object row.
// Path is presentation-local, not a durable source citation.
type Record struct {
	Path       string
	Schema     int
	Start, End int
}

// Reading formats a verified complete document, before native splitting. The
// renderer need not parse fragments or reconstruct the carrier. Only whitespace
// outside strings is added; every value/occurrence remains in the document.
func Reading(ctx context.Context, raw []byte) ([]byte, []Record, error) {
	if _, err := Restore(ctx, raw); err != nil {
		return nil, nil, err
	}
	n, err := parse(ctx, raw)
	if err != nil {
		return nil, nil, err
	}
	var schemas [][]string
	schemaBytes, _ := n.field("schemas").MarshalJSON()
	if err := json.Unmarshal(schemaBytes, &schemas); err != nil {
		return nil, nil, err
	}
	var b bytes.Buffer
	var records []Record
	literal := func(n *node) { raw, _ := n.MarshalJSON(); b.Write(raw) }
	start := func(path string, schema int) int {
		records = append(records, Record{Path: path, Schema: schema, Start: b.Len()})
		return len(records) - 1
	}
	end := func(i int) { records[i].End = b.Len() }
	childPath := func(path, key string) string {
		return path + "/" + strings.ReplaceAll(strings.ReplaceAll(key, "~", "~0"), "/", "~1")
	}
	var value func(*node, string)
	var cells func([]*node, []string, string)
	cells = func(values []*node, keys []string, path string) {
		b.WriteByte('[')
		for i, v := range values {
			if i > 0 {
				b.WriteByte(',')
			}
			key := strconv.Itoa(i)
			if keys != nil {
				key = keys[i]
			}
			value(v, childPath(path, key))
		}
		b.WriteByte(']')
	}
	value = func(n *node, path string) {
		if n.kind != 'a' {
			literal(n)
			return
		}
		tag, _ := n.values[0].scalar.(string)
		switch tag {
		case "t", "o":
			number := n.values[1].scalar.(json.Number)
			id, _ := strconv.Atoi(number.String())
			b.WriteByte('[')
			literal(n.values[0])
			b.WriteByte(',')
			literal(n.values[1])
			if tag == "o" {
				b.WriteByte(',')
				cells(n.values[2].values, schemas[id], path)
			} else {
				for i, row := range n.values[2:] {
					b.WriteString(",\n")
					rowPath := childPath(path, strconv.Itoa(i))
					record := start(rowPath, id)
					cells(row.values, schemas[id], rowPath)
					end(record)
				}
			}
			b.WriteByte(']')
		case "a":
			b.WriteString(`["a",`)
			cells(n.values[1].values, nil, path)
			b.WriteByte(']')
		default:
			literal(n) // r/s handles; literal arrays were already tagged by Build.
		}
	}
	b.WriteString("{\n")
	for i, key := range n.keys {
		if i > 0 {
			b.WriteString(",\n")
		}
		k, _ := json.Marshal(key)
		b.Write(k)
		b.WriteByte(':')
		v := n.values[i]
		switch key {
		case "dictionary", "schemas", "shared":
			b.WriteByte('[')
			for j, entry := range v.values {
				if j > 0 {
					b.WriteByte(',')
				}
				b.WriteByte('\n')
				path := fmt.Sprintf("/%s/%d", key, j)
				record := start(path, -1)
				if key == "shared" {
					b.WriteString(`{"value":`)
					value(entry.field("value"), path+"/value")
					b.WriteString(`,"occurrences":`)
					literal(entry.field("occurrences"))
					b.WriteByte('}')
				} else {
					literal(entry)
				}
				end(record)
			}
			b.WriteString("\n]")
		case "data":
			record := start("/data", -1)
			value(v, "/data")
			end(record)
		default:
			literal(v)
		}
	}
	b.WriteString("\n}\n")
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	// Nested records are retained; stable start order makes context deterministic.
	sort.SliceStable(records, func(i, j int) bool { return records[i].Start < records[j].Start })
	return b.Bytes(), records, nil
}

// RecordsForPart supplies only intersecting producer-known records. It neither
// interprets the fragment nor treats record identity as semantic evidence.
func RecordsForPart(records []Record, offset, size int) []Record {
	var out []Record
	for _, r := range records {
		if r.Start >= offset+size {
			break
		}
		if r.End > offset {
			out = append(out, r)
		}
	}
	return out
}
