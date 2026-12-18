package aggregateview

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	manifest := `{"Root":{"ID":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","Body":"func f() { println(\"hi\") }"},"empty":[],"unavailable":null,"number":9007199254740993}`
	prompt, _ := json.Marshal("instructions\nRoot manifest:\n" + manifest)
	raw := []byte(`{"evidence":[{"MixedTrace":` + manifest + `,"Request":{"envelope":{"prompt":` + string(prompt) + `}}}],"same":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","literal":["r",0],"object":{},"unicode":"日本語","escape":"\u003c\u0026\u2028","number":-0.2e+3}`)
	b, e := Build(context.Background(), raw)
	if e != nil {
		t.Fatal(e)
	}
	out, e := Restore(context.Background(), b)
	if e != nil || !bytes.Equal(out, raw) {
		t.Fatalf("exact round trip: %s %v", out, e)
	}
	b2, e := Build(context.Background(), raw)
	if e != nil || !bytes.Equal(b, b2) {
		t.Fatal("nondeterministic")
	}
	var doc Document
	if json.Unmarshal(b, &doc) != nil || len(doc.Prompts) != 1 || len(doc.Dictionary) != 1 {
		t.Fatal("factoring missing")
	}
	if !bytes.Contains(b, []byte("func f()")) {
		t.Fatal("source hidden")
	}
	for _, bad := range []string{`{"x":1,"x":2}`, `{ "x":1}`, `{"x":1}` + "\n", `{"x":"<"}`, `null null`} {
		if _, e := Build(context.Background(), []byte(bad)); e == nil {
			t.Fatal("normalized unsupported input", bad)
		}
	}
	for _, bad := range [][]byte{bytes.Replace(b, []byte(`"format":"`+Format+`"`), []byte(`"format":"other"`), 1), bytes.Replace(b, []byte(`["r",0]`), []byte(`["r",999999]`), 1), b[:len(b)-1]} {
		if bytes.Equal(b, bad) {
			t.Fatal("ineffective mutation")
		}
		if _, e := Restore(context.Background(), bad); e == nil {
			t.Fatal("accepted corrupt representation")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e := Build(ctx, raw); e == nil {
		t.Fatal("ignored cancellation")
	}
}

func TestRepresentationStrictTypes(t *testing.T) {
	base, err := Build(context.Background(), []byte(`null`))
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"missing-data", "null-dictionary-entry", "null-schema-key", "null-schema-row", "missing-prompt-index", "null-prompt-prefix"} {
		t.Run(mode, func(t *testing.T) {
			var doc map[string]any
			_ = json.Unmarshal(base, &doc)
			switch mode {
			case "missing-data":
				delete(doc, "data")
			case "null-dictionary-entry":
				doc["dictionary"] = []any{nil}
				doc["data"] = []any{"r", 0}
			case "null-schema-key":
				doc["schemas"] = []any{[]any{nil}}
				doc["data"] = []any{"o", 0, []any{1}}
			case "null-schema-row":
				doc["schemas"] = []any{nil}
				doc["data"] = []any{"o", 0, []any{}}
			case "missing-prompt-index":
				doc["prompts"] = []any{map[string]any{"prefix": "x"}}
			case "null-prompt-prefix":
				doc["prompts"] = []any{map[string]any{"index": 0, "prefix": nil}}
			}
			raw, _ := json.Marshal(doc)
			if restored, err := Restore(context.Background(), raw); err == nil {
				t.Fatalf("accepted malformed representation: %s", restored)
			}
		})
	}
}

func TestEncodedDepthBound(t *testing.T) {
	for _, depth := range []int{127, 128} {
		raw := []byte(strings.Repeat("[", depth) + "0" + strings.Repeat("]", depth))
		if _, err := parse(context.Background(), raw); err != nil {
			t.Fatal("original input rejected", err)
		}
		_, err := Build(context.Background(), raw)
		if (err == nil) != (depth == 127) {
			t.Fatal("encoded depth boundary", depth, err)
		}
	}
}

func TestManifestMismatchRemainsLiteral(t *testing.T) {
	raw := []byte(`{"evidence":[{"MixedTrace":{},"Request":{"envelope":{"prompt":"Root manifest:\n{different}"}}}]}`)
	b, e := Build(context.Background(), raw)
	if e != nil {
		t.Fatal(e)
	}
	var doc Document
	_ = json.Unmarshal(b, &doc)
	if len(doc.Prompts) != 0 || !strings.Contains(string(b), "different") {
		t.Fatal("factored unequal manifest")
	}
}

// Optional local retained-byte qualification; no native owner or acquisition.
func TestRetainedInput(t *testing.T) {
	path := os.Getenv("LSP_TRACE_AGGREGATE_INPUT")
	if path == "" {
		t.Skip("optional retained input not supplied")
	}
	raw, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	b, e := Build(context.Background(), raw)
	if e != nil {
		t.Fatal(e)
	}
	out, e := Restore(context.Background(), b)
	if e != nil || !bytes.Equal(out, raw) {
		t.Fatal("retained exact equality", e)
	}
	t.Logf("input=%d representation=%d exact=true", len(raw), len(b))
}
