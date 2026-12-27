// Package readablejson provides a reversible presentation, never semantic evidence admission.
// Adapted from internal/aggregateview; no aggregate workflow or prompt rewriting.
package readablejson

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"
)

var ErrFormat = errors.New("readable JSON: unsupported or invalid representation")

const Format = "lsp-trace.readable-json.v2"
const Grammar = `Presentation only. Read every dictionary, schema, shared value and data value PLUS every occurrence and role. Scalars retain their JSON type. ["r",n] is dictionary[n]; ["o",n,values] is an ordered object using schemas[n]; ["a",values] is an array; ["t",n,...rows] is a nonempty array of ordered objects using schemas[n] as columns. Each row is a structural list of typed values, NOT a tagged node; singleton tables retain array identity. Column and row order are exact. ["s",n] is shared[n].value, occurring exactly shared[n].occurrences times. All original containers are tagged. Only exactly identical canonical Sources objects share values; executions and observations never share identity. originalSHA256 and originalBytes check exact ordered compact Go JSON reconstruction, not comprehension or semantic acceptance. Source prose remains visible. Null and empty remain distinct.`

type node struct {
	kind   byte
	keys   []string
	values []*node
	scalar any
}

func (n *node) field(k string) *node {
	if n == nil || n.kind != 'o' {
		return nil
	}
	for i, s := range n.keys {
		if s == k {
			return n.values[i]
		}
	}
	return nil
}
func (n *node) MarshalJSON() ([]byte, error) {
	if n.kind == 0 {
		return json.Marshal(n.scalar)
	}
	var b bytes.Buffer
	open, close := byte('['), byte(']')
	if n.kind == 'o' {
		open, close = '{', '}'
	}
	b.WriteByte(open)
	for i, v := range n.values {
		if i > 0 {
			b.WriteByte(',')
		}
		if n.kind == 'o' {
			k, _ := json.Marshal(n.keys[i])
			b.Write(k)
			b.WriteByte(':')
		}
		raw, e := v.MarshalJSON()
		if e != nil {
			return nil, e
		}
		b.Write(raw)
	}
	b.WriteByte(close)
	return b.Bytes(), nil
}
func parse(ctx context.Context, raw []byte) (*node, error) {
	// encoding/json repairs invalid UTF-8. A reversible carrier must refuse it.
	if !utf8.Valid(raw) {
		return nil, ErrFormat
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var read func(int) (*node, error)
	read = func(depth int) (*node, error) {
		if e := ctx.Err(); e != nil {
			return nil, e
		}
		if depth > 256 {
			return nil, ErrFormat
		}
		t, e := d.Token()
		if e != nil {
			return nil, e
		}
		delim, ok := t.(json.Delim)
		if !ok {
			return &node{scalar: t}, nil
		}
		n := &node{}
		switch delim {
		case '{':
			n.kind = 'o'
		case '[':
			n.kind = 'a'
		default:
			return nil, ErrFormat
		}
		seen := map[string]bool{}
		for d.More() {
			if n.kind == 'o' {
				k, e := d.Token()
				if e != nil {
					return nil, e
				}
				s, ok := k.(string)
				if !ok || seen[s] {
					return nil, ErrFormat
				}
				seen[s] = true
				n.keys = append(n.keys, s)
			}
			v, e := read(depth + 1)
			if e != nil {
				return nil, e
			}
			n.values = append(n.values, v)
		}
		_, e = d.Token()
		return n, e
	}
	n, e := read(0)
	if e != nil {
		return nil, e
	}
	if _, e = d.Token(); e != io.EOF {
		return nil, ErrFormat
	}
	return n, nil
}

type Shared struct {
	Value       any `json:"value"`
	Occurrences int `json:"occurrences"`
}
type Document struct {
	Format         string     `json:"format"`
	Grammar        string     `json:"grammar"`
	Dictionary     []string   `json:"dictionary"`
	Schemas        [][]string `json:"schemas"`
	Shared         []Shared   `json:"shared"`
	OriginalSHA256 string     `json:"originalSHA256"`
	OriginalBytes  int        `json:"originalBytes"`
	Data           any        `json:"data"`
}

var identifier = regexp.MustCompile(`^[A-Za-z0-9_./:#@%+?=&~\-]{32,}$`)
var hexpart = regexp.MustCompile(`[a-fA-F0-9]{32,}`)

func eligible(s string) bool {
	return identifier.MatchString(s) && (strings.HasPrefix(s, "/") || hexpart.MatchString(s))
}

// Build accepts compact ordered Go JSON only. Refusing another serialization is
// intentional: semantic JSON equality is not an exact-byte reconstruction proof.
func Build(ctx context.Context, raw []byte) ([]byte, error) {
	n, e := parse(ctx, raw)
	if e != nil {
		return nil, e
	}
	canonical, e := n.MarshalJSON()
	if e != nil || !bytes.Equal(canonical, raw) {
		return nil, ErrFormat
	}
	doc := Document{Format: Format, Grammar: Grammar, Dictionary: []string{}, Schemas: [][]string{}, Shared: []Shared{}, OriginalSHA256: fingerprint(raw), OriginalBytes: len(raw)}
	// Equivalence is exact canonical payload equality, never execution identity.
	sets := map[string]int{}
	setKeys := map[*node]string{}
	var findSets func(*node)
	findSets = func(n *node) {
		for i, v := range n.values {
			if n.kind == 'o' && n.keys[i] == "Sources" && v.kind == 'o' {
				b, _ := v.MarshalJSON()
				key := string(b)
				sets[key]++
				setKeys[v] = key
				continue // Sources is an opaque value for interning, not for reading.
			}
			findSets(v)
		}
	}
	findSets(n)
	sharedIDs := map[string]int{}
	counts := map[string]int{}
	var order []string
	var walk func(*node)
	walk = func(n *node) {
		if s, ok := n.scalar.(string); ok && eligible(s) {
			if counts[s] == 0 {
				order = append(order, s)
			}
			counts[s]++
		}
		for _, v := range n.values {
			walk(v)
		}
	}
	walk(n)
	refs := map[string]int{}
	for _, s := range order {
		if counts[s] > 1 {
			refs[s] = len(doc.Dictionary)
			doc.Dictionary = append(doc.Dictionary, s)
		}
	}
	schemas := map[string]int{}
	schemaID := func(keys []string) int {
		k, _ := json.Marshal(keys)
		if i, ok := schemas[string(k)]; ok {
			return i
		}
		i := len(doc.Schemas)
		schemas[string(k)] = i
		doc.Schemas = append(doc.Schemas, append([]string{}, keys...))
		return i
	}
	var pack func(*node) (any, error)
	pack = func(n *node) (any, error) {
		if e := ctx.Err(); e != nil {
			return nil, e
		}
		if key, ok := setKeys[n]; ok && sets[key] > 1 {
			if id, exists := sharedIDs[key]; exists {
				return []any{"s", id}, nil
			}
			delete(setKeys, n)
			value, err := pack(n)
			if err != nil {
				return nil, err
			}
			id := len(doc.Shared)
			sharedIDs[key] = id
			doc.Shared = append(doc.Shared, Shared{Value: value, Occurrences: sets[key]})
			return []any{"s", id}, nil
		}
		if n.kind == 0 {
			if s, ok := n.scalar.(string); ok {
				if i, yes := refs[s]; yes {
					return []any{"r", i}, nil
				}
			}
			return n.scalar, nil
		}
		if n.kind == 'a' && len(n.values) > 0 && n.values[0].kind == 'o' {
			keys := n.values[0].keys
			homogeneous := true
			for _, row := range n.values {
				if row.kind != 'o' || len(row.keys) != len(keys) {
					homogeneous = false
					break
				}
				for i, key := range keys {
					if row.keys[i] != key {
						homogeneous = false
						break
					}
				}
				if !homogeneous {
					break
				}
			}
			if homogeneous {
				table := []any{"t", schemaID(keys)}
				for _, row := range n.values {
					values := make([]any, 0, len(keys))
					for _, cell := range row.values {
						value, err := pack(cell)
						if err != nil {
							return nil, err
						}
						values = append(values, value)
					}
					table = append(table, values)
				}
				return table, nil
			}
		}
		values := make([]any, 0, len(n.values))
		for _, v := range n.values {
			x, e := pack(v)
			if e != nil {
				return nil, e
			}
			values = append(values, x)
		}
		if n.kind == 'a' {
			return []any{"a", values}, nil
		}
		return []any{"o", schemaID(n.keys), values}, nil
	}
	doc.Data, e = pack(n)
	if e != nil {
		return nil, e
	}
	out, e := json.Marshal(doc)
	if e != nil {
		return nil, e
	}
	restored, e := Restore(ctx, out)
	if e != nil || !bytes.Equal(restored, raw) {
		return nil, ErrFormat
	}
	return out, ctx.Err()
}

// Restore is also the producer's independent decoding path. The wire remains
// ordinary readable JSON, not a compressed blob or a semantic summary.
func Restore(ctx context.Context, raw []byte) ([]byte, error) {
	// Validate presence and element types before encoding/json can coerce null
	// into a string's zero value or conflate absent data with explicit null.
	envelope, err := parse(ctx, raw)
	if err != nil {
		return nil, err
	}
	if envelope.kind != 'o' || len(envelope.keys) != 8 {
		return nil, ErrFormat
	}
	for _, key := range []string{"format", "grammar", "dictionary", "schemas", "shared", "originalSHA256", "originalBytes", "data"} {
		if envelope.field(key) == nil {
			return nil, ErrFormat
		}
	}
	stringsOnly := func(n *node) bool {
		if n == nil || n.kind != 'a' {
			return false
		}
		for _, value := range n.values {
			if value.kind != 0 {
				return false
			}
			if _, ok := value.scalar.(string); !ok {
				return false
			}
		}
		return true
	}
	if !stringsOnly(envelope.field("dictionary")) {
		return nil, ErrFormat
	}
	schemas := envelope.field("schemas")
	if schemas.kind != 'a' {
		return nil, ErrFormat
	}
	for _, schema := range schemas.values {
		if !stringsOnly(schema) {
			return nil, ErrFormat
		}
	}
	shared := envelope.field("shared")
	if shared.kind != 'a' {
		return nil, ErrFormat
	}
	for _, item := range shared.values {
		if item.kind != 'o' || len(item.keys) != 2 || item.field("value") == nil || item.field("occurrences") == nil {
			return nil, ErrFormat
		}
		number, ok := item.field("occurrences").scalar.(json.Number)
		count, err := number.Int64()
		if !ok || err != nil || count < 2 {
			return nil, ErrFormat
		}
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	d.DisallowUnknownFields()
	var doc Document
	if e := d.Decode(&doc); e != nil {
		return nil, e
	}
	if doc.Format != Format || doc.Grammar != Grammar || doc.Dictionary == nil || doc.Schemas == nil || doc.Shared == nil || doc.OriginalBytes < 1 || len(doc.OriginalSHA256) != 64 {
		return nil, ErrFormat
	}
	index := func(v any, size int) (int, error) {
		num, ok := v.(json.Number)
		if !ok {
			return 0, ErrFormat
		}
		i, e := num.Int64()
		if e != nil || i < 0 || i >= int64(size) {
			return 0, ErrFormat
		}
		return int(i), nil
	}
	uses := make([]int, len(doc.Shared))
	inShared := false
	var unpack func(any, int) (*node, error)
	unpack = func(v any, depth int) (*node, error) {
		if e := ctx.Err(); e != nil {
			return nil, e
		}
		if depth > 256 {
			return nil, ErrFormat
		}
		a, ok := v.([]any)
		if !ok {
			switch v.(type) {
			case nil, string, bool, json.Number:
				return &node{scalar: v}, nil
			default:
				return nil, ErrFormat
			}
		}
		if len(a) < 2 {
			return nil, ErrFormat
		}
		tag, ok := a[0].(string)
		if !ok {
			return nil, ErrFormat
		}
		if tag == "s" {
			if len(a) != 2 || inShared {
				return nil, ErrFormat
			}
			i, e := index(a[1], len(doc.Shared))
			if e != nil || doc.Shared[i].Occurrences < 2 {
				return nil, ErrFormat
			}
			uses[i]++
			if uses[i] > doc.Shared[i].Occurrences {
				return nil, ErrFormat
			}
			inShared = true
			n, e := unpack(doc.Shared[i].Value, depth+1)
			inShared = false
			if e != nil || n.kind != 'o' {
				return nil, ErrFormat
			}
			return n, nil
		}
		if tag == "r" {
			if len(a) != 2 {
				return nil, ErrFormat
			}
			i, e := index(a[1], len(doc.Dictionary))
			if e != nil {
				return nil, e
			}
			return &node{scalar: doc.Dictionary[i]}, nil
		}
		n := &node{}
		var vals any
		switch tag {
		case "t":
			if len(a) < 3 {
				return nil, ErrFormat
			}
			i, e := index(a[1], len(doc.Schemas))
			if e != nil {
				return nil, e
			}
			n.kind = 'a'
			for _, row := range a[2:] {
				// A row is structural, not a node: reuse strict object decoding
				// only after wrapping it with its explicit schema identity.
				child, e := unpack([]any{"o", json.Number(fmt.Sprint(i)), row}, depth+1)
				if e != nil {
					return nil, e
				}
				n.values = append(n.values, child)
			}
			return n, nil
		case "a":
			if len(a) != 2 {
				return nil, ErrFormat
			}
			n.kind = 'a'
			vals = a[1]
		case "o":
			if len(a) != 3 {
				return nil, ErrFormat
			}
			i, e := index(a[1], len(doc.Schemas))
			if e != nil {
				return nil, e
			}
			n.kind = 'o'
			n.keys = doc.Schemas[i]
			vals = a[2]
		default:
			return nil, ErrFormat
		}
		children, ok := vals.([]any)
		if !ok || n.kind == 'o' && len(children) != len(n.keys) {
			return nil, ErrFormat
		}
		seen := map[string]bool{}
		for _, k := range n.keys {
			if seen[k] {
				return nil, ErrFormat
			}
			seen[k] = true
		}
		for _, x := range children {
			child, e := unpack(x, depth+1)
			if e != nil {
				return nil, e
			}
			n.values = append(n.values, child)
		}
		return n, nil
	}
	n, e := unpack(doc.Data, 0)
	if e != nil {
		return nil, e
	}
	for i, count := range uses {
		if count != doc.Shared[i].Occurrences {
			return nil, ErrFormat
		}
	}
	b, e := n.MarshalJSON()
	if e != nil {
		return nil, e
	}
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	if len(b) != doc.OriginalBytes || fingerprint(b) != doc.OriginalSHA256 {
		return nil, ErrFormat
	}
	return b, nil
}

func fingerprint(raw []byte) string { return fmt.Sprintf("%x", sha256.Sum256(raw)) }
