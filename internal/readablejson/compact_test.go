package readablejson

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	raw := []byte(`{"Sources":{"uri":"file:///aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","Body":"func f() { println(\"hi\") }"},"other":{"Sources":{"uri":"file:///aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","Body":"func f() { println(\"hi\") }"}},"literal":["s",0],"empty":[],"null":null,"object":{},"unicode":"日本語","escape":"\u003c\u0026\u2028","number":9007199254740993,"exponent":-0.2e+3}`)
	b, err := Build(context.Background(), raw)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := Restore(context.Background(), b)
	if err != nil || !bytes.Equal(raw, restored) {
		t.Fatal("exact reconstruction", err)
	}
	again, err := Build(context.Background(), raw)
	if err != nil || !bytes.Equal(again, b) {
		t.Fatal("nondeterministic")
	}
	var d Document
	if json.Unmarshal(b, &d) != nil || len(d.Shared) != 1 || d.Shared[0].Occurrences != 2 {
		t.Fatal("missing sharing")
	}
	if !bytes.Contains(b, []byte("func f()")) {
		t.Fatal("source hidden")
	}
	for _, bad := range []string{`{"x":1,"x":2}`, `{ "x":1}`, `{"x":1}` + "\n", `{"x":"<"}`, `null null`} {
		if _, err := Build(context.Background(), []byte(bad)); err == nil {
			t.Fatal("normalized noncanonical input", bad)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Build(ctx, raw); err == nil {
		t.Fatal("ignored cancellation")
	}
}

func TestSourceSetIdentityAndOccurrences(t *testing.T) {
	raw := []byte(`{"Executions":[{"ID":"first","Sources":{"a":{"URI":"x","Version":1,"Observation":"one","Body":"visible prose"}},"Role":"RETURNED"},{"ID":"second","Sources":{"a":{"URI":"x","Version":1,"Observation":"one","Body":"visible prose"}},"Role":"ORIGIN"},{"ID":"third","Sources":{"a":{"URI":"x","Version":2,"Observation":"one","Body":"visible prose"}}},{"ID":"fourth","Sources":{"a":{"URI":"x","Version":1,"Observation":"two","Body":"visible prose"}}},{"ID":"nil","Sources":null},{"ID":"empty","Sources":{}},{"ID":"ordered","Sources":{"a":1,"b":2}},{"ID":"reordered","Sources":{"b":2,"a":1}}]}`)
	b, err := Build(context.Background(), raw)
	if err != nil {
		t.Fatal(err)
	}
	var d Document
	_ = json.Unmarshal(b, &d)
	if len(d.Shared) != 1 || d.Shared[0].Occurrences != 2 {
		t.Fatalf("sharing changed identities: %+v", d.Shared)
	}
	out, err := Restore(context.Background(), b)
	if err != nil || !bytes.Equal(out, raw) {
		t.Fatal("occurrences/roles/order changed", err)
	}
	for _, mutation := range []struct{ name, old, next string }{
		{"deleted occurrence", `["s",0]`, `null`},
		{"redirected occurrence", `["s",0]`, `["s",99]`},
		{"changed value", `visible prose`, `changed prose`},
		{"changed role", `RETURNED`, `ORIGIN`},
	} {
		t.Run(mutation.name, func(t *testing.T) {
			bad := bytes.Replace(b, []byte(mutation.old), []byte(mutation.next), 1)
			if bytes.Equal(b, bad) {
				t.Fatal("ineffective mutation")
			}
			if _, e := Restore(context.Background(), bad); e == nil {
				t.Fatal("accepted corrupt occurrence")
			}
		})
	}
}

func TestValidSharedEntryRedirection(t *testing.T) {
	raw := []byte(`{"Executions":[{"ID":"one","Sources":{"URI":"a","Body":"same visible body"}},{"ID":"two","Sources":{"URI":"a","Body":"same visible body"}},{"ID":"three","Sources":{"URI":"b","Body":"same visible body"}},{"ID":"four","Sources":{"URI":"b","Body":"same visible body"}}]}`)
	encoded, err := Build(context.Background(), raw)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err = json.Unmarshal(encoded, &doc); err != nil {
		t.Fatal(err)
	}
	shared := doc["shared"].([]any)
	if len(shared) != 2 {
		t.Fatal("descriptor URI identity was merged")
	}
	// Swap two valid values, retaining both valid indexes and exact use counts.
	// Counts alone cannot detect this: original-byte correspondence must refuse it.
	a, b := shared[0].(map[string]any), shared[1].(map[string]any)
	a["value"], b["value"] = b["value"], a["value"]
	redirected, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Restore(context.Background(), redirected); err == nil {
		t.Fatal("accepted valid-entry redirection with preserved counts")
	}
	restored, err := Restore(context.Background(), encoded)
	if err != nil || !bytes.Equal(restored, raw) {
		t.Fatal("original occurrences did not restore", err)
	}
}

func TestRepresentationStrictTypes(t *testing.T) {
	base, err := Build(context.Background(), []byte(`null`))
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"missing-data", "null-dictionary-entry", "null-schema-key", "null-schema-row", "null-shared", "missing-count", "null-count", "unknown-field"} {
		t.Run(mode, func(t *testing.T) {
			var d map[string]any
			_ = json.Unmarshal(base, &d)
			switch mode {
			case "missing-data":
				delete(d, "data")
			case "null-dictionary-entry":
				d["dictionary"] = []any{nil}
				d["data"] = []any{"r", 0}
			case "null-schema-key":
				d["schemas"] = []any{[]any{nil}}
				d["data"] = []any{"o", 0, []any{1}}
			case "null-schema-row":
				d["schemas"] = []any{nil}
				d["data"] = []any{"o", 0, []any{}}
			case "null-shared":
				d["shared"] = nil
			case "missing-count":
				d["shared"] = []any{map[string]any{"value": nil}}
			case "null-count":
				d["shared"] = []any{map[string]any{"value": nil, "occurrences": nil}}
			case "unknown-field":
				d["extra"] = 1
			}
			bad, _ := json.Marshal(d)
			if _, e := Restore(context.Background(), bad); e == nil {
				t.Fatal("accepted malformed representation")
			}
		})
	}
}

func TestEncodedDepthBound(t *testing.T) {
	for _, depth := range []int{127, 128} {
		raw := []byte(strings.Repeat("[", depth) + "0" + strings.Repeat("]", depth))
		_, err := Build(context.Background(), raw)
		if (err == nil) != (depth == 127) {
			t.Fatal("encoded depth boundary", depth, err)
		}
	}
}

// Offline qualification only: accepts a saved canonical native selected section.
func TestRetainedInput(t *testing.T) {
	path := os.Getenv("LSP_TRACE_READABLE_INPUT")
	if path == "" {
		t.Fatal("required native section prerequisite: LSP_TRACE_READABLE_INPUT; run python scripts/check_native_contracts.py")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Build(context.Background(), raw)
	if err != nil {
		t.Fatal(err)
	}
	out, err := Restore(context.Background(), b)
	if err != nil || !bytes.Equal(out, raw) {
		t.Fatal("retained exact equality", err)
	}
	var d Document
	_ = json.Unmarshal(b, &d)
	occ := 0
	for _, s := range d.Shared {
		occ += s.Occurrences
	}
	t.Logf("input=%d representation=%d shared=%d occurrences=%d exact=true", len(raw), len(b), len(d.Shared), occ)
}
