// Package aggregateview provides a reversible presentation, never semantic evidence admission.
package aggregateview

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
)

var ErrFormat = errors.New("aggregate view: unsupported or invalid representation")

const Format = "lsp-trace.aggregate-readable.v1"
const Grammar = `Presentation only; read every dictionary, schema and data value. Scalars retain their JSON type. ["r",n] is dictionary[n]; ["o",n,values] is an ordered object using schemas[n]; ["a",values] is an array. All original containers are tagged. Prompts entries restore evidence[index].Request.envelope.prompt as prefix plus ordered compact Go-escaped JSON of that record's MixedTrace. Empty prompt placeholders are not missing evidence. No semantic reading or acceptance claim.`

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

type Prompt struct {
	Index  int    `json:"index"`
	Prefix string `json:"prefix"`
}
type Document struct {
	Format     string     `json:"format"`
	Grammar    string     `json:"grammar"`
	Dictionary []string   `json:"dictionary"`
	Schemas    [][]string `json:"schemas"`
	Prompts    []Prompt   `json:"prompts"`
	Data       any        `json:"data"`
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
	doc := Document{Format: Format, Grammar: Grammar, Dictionary: []string{}, Schemas: [][]string{}, Prompts: []Prompt{}}
	evidence := n.field("evidence")
	if evidence != nil && evidence.kind == 'a' {
		for i, record := range evidence.values {
			manifest := record.field("MixedTrace")
			prompt := record.field("Request").field("envelope").field("prompt")
			if manifest == nil || prompt == nil || prompt.kind != 0 {
				continue
			}
			s, ok := prompt.scalar.(string)
			if !ok {
				continue
			}
			marker := "Root manifest:\n"
			if strings.Count(s, marker) != 1 {
				continue
			}
			at := strings.Index(s, marker) + len(marker)
			m, err := manifest.MarshalJSON()
			if err != nil {
				return nil, err
			}
			if s[at:] != string(m) {
				continue
			}
			doc.Prompts = append(doc.Prompts, Prompt{i, s[:at]})
			prompt.scalar = ""
		}
	}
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
	var pack func(*node) (any, error)
	pack = func(n *node) (any, error) {
		if e := ctx.Err(); e != nil {
			return nil, e
		}
		if n.kind == 0 {
			if s, ok := n.scalar.(string); ok {
				if i, yes := refs[s]; yes {
					return []any{"r", i}, nil
				}
			}
			return n.scalar, nil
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
		k, _ := json.Marshal(n.keys)
		i, ok := schemas[string(k)]
		if !ok {
			i = len(doc.Schemas)
			schemas[string(k)] = i
			keys := append([]string{}, n.keys...)
			doc.Schemas = append(doc.Schemas, keys)
		}
		return []any{"o", i, values}, nil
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
	if envelope.kind != 'o' || len(envelope.keys) != 6 {
		return nil, ErrFormat
	}
	for _, key := range []string{"format", "grammar", "dictionary", "schemas", "prompts", "data"} {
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
	prompts := envelope.field("prompts")
	if prompts.kind != 'a' {
		return nil, ErrFormat
	}
	for _, prompt := range prompts.values {
		if prompt.kind != 'o' || len(prompt.keys) != 2 {
			return nil, ErrFormat
		}
		index, prefix := prompt.field("index"), prompt.field("prefix")
		if index == nil || prefix == nil || index.kind != 0 || prefix.kind != 0 {
			return nil, ErrFormat
		}
		if _, ok := index.scalar.(json.Number); !ok {
			return nil, ErrFormat
		}
		if _, ok := prefix.scalar.(string); !ok {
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
	if doc.Format != Format || doc.Grammar != Grammar || doc.Dictionary == nil || doc.Schemas == nil || doc.Prompts == nil {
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
	evidence := n.field("evidence")
	seen := map[int]bool{}
	for _, p := range doc.Prompts {
		if evidence == nil || evidence.kind != 'a' || p.Index < 0 || p.Index >= len(evidence.values) || seen[p.Index] {
			return nil, ErrFormat
		}
		seen[p.Index] = true
		record := evidence.values[p.Index]
		m := record.field("MixedTrace")
		dest := record.field("Request").field("envelope").field("prompt")
		if m == nil || dest == nil || dest.kind != 0 || dest.scalar != "" {
			return nil, ErrFormat
		}
		b, e := m.MarshalJSON()
		if e != nil {
			return nil, e
		}
		dest.scalar = p.Prefix + string(b)
	}
	b, e := n.MarshalJSON()
	if e != nil {
		return nil, e
	}
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	return b, nil
}
