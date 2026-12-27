package readablejson

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
)

func TestTableRepresentation(t *testing.T) {
	ctx := context.Background()
	for _, raw := range []string{`[{"x":1,"y":"日本語"},{"x":-0.20e+3,"y":"t"}]`, `[{"x":null,"y":[]}]`, `[{},{}]`} {
		encoded, err := Build(ctx, []byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		var d Document
		dec := json.NewDecoder(bytes.NewReader(encoded))
		dec.UseNumber()
		if err = dec.Decode(&d); err != nil {
			t.Fatal(err)
		}
		a, ok := d.Data.([]any)
		if !ok || a[0] != "t" {
			t.Errorf("P1 table missing for %s", raw)
			continue
		}
		restored, err := Restore(ctx, encoded)
		if err != nil || !bytes.Equal(restored, []byte(raw)) {
			t.Fatal("exact table reconstruction", err)
		}
	}
}

func TestTableFallbackAndMutations(t *testing.T) {
	ctx := context.Background()
	for _, raw := range []string{`[]`, `null`, `["t",0,[1,2]]`, `[{"x":1,"y":2},{"y":3,"x":4}]`, `[{"x":1},null]`, `[{"x":"\u003c\u0026\u2028\n\t"}]`} {
		b, err := Build(ctx, []byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		restored, err := Restore(ctx, b)
		if err != nil || string(restored) != raw {
			t.Fatal(raw, err)
		}
	}
	raw := []byte(`[{"x":1,"y":"first"},{"x":2,"y":"second"}]`)
	b, err := Build(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, mutation := range []struct{ name, old, next string }{
		{"delete-row", `,[2,"second"]`, ``},
		{"change-row", `[2,"second"]`, `[3,"second"]`},
		{"reorder-rows", `[1,"first"],[2,"second"]`, `[2,"second"],[1,"first"]`},
		{"delete-column", `["x","y"]`, `["x"]`},
		{"change-column", `["x","y"]`, `["x","z"]`},
		{"null-column", `["x","y"]`, `["x",null]`},
		{"reorder-columns", `["x","y"]`, `["y","x"]`},
		{"duplicate-column", `["x","y"]`, `["x","x"]`},
		{"short-row", `[1,"first"]`, `[1]`},
		{"long-row", `[1,"first"]`, `[1,"first",null]`},
		{"wrong-value-type", `[1,"first"]`, `["1","first"]`},
		{"null-row", `[1,"first"]`, `null`},
		{"bad-schema", `["t",0,`, `["t",99,`},
		{"null-schema", `["t",0,`, `["t",null,`},
		{"fractional-schema", `["t",0,`, `["t",0.0,`},
		{"missing-type", `["t",0,`, `[0,0,`},
		{"untyped-object", `[1,"first"]`, `{"x":1,"y":"first"}`},
	} {
		t.Run(mutation.name, func(t *testing.T) {
			bad := bytes.Replace(b, []byte(mutation.old), []byte(mutation.next), 1)
			if bytes.Equal(b, bad) {
				t.Fatal("ineffective mutation", mutation.name)
			}
			if _, err := Restore(ctx, bad); err == nil {
				t.Fatal("accepted malformed/changed table")
			}
		})
	}
}
