//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	jsonschema "github.com/santhosh-tekuri/jsonschema/v6"
	"lsp-trace/internal/censusresult"
)

func TestPacketViewOperationValidation(t *testing.T) {
	f := packetViewFixture([]byte(`{}`))
	for _, args := range [][]string{nil, {"other", "run", "exact", "-", "-", "0", "text"}, {"packet-view", "run", "exact", "-", "-", "oops", "text"}, {"packet-view", "run", "exact", "-", "-", "0", "text", "extra"}} {
		b, e := censusPacketViewOperation(context.Background(), f, args, "/store")
		if e == nil || b != nil || f.calls != 0 {
			t.Fatal("invalid operation read input", args)
		}
	}
	var out, diag bytes.Buffer
	if runCensusDurable([]string{"packet-view", "run", "exact", "-", "-", "0", "text"}, strings.NewReader(""), &out, &diag) == 0 || out.Len() != 0 || !strings.Contains(diag.String(), `"reason":"INVALID_OPERATION"`) {
		t.Fatal("ambient store accepted", diag.String())
	}
}

func TestPacketViewDiagnosticSchemas(t *testing.T) {
	for _, reason := range []censusresult.OperationReason{censusresult.InvalidOperation, censusresult.StoreRootMissing, censusresult.RunUnavailable, censusresult.OperationUnconfirmed, censusresult.UnsupportedStoredVersion} {
		var out bytes.Buffer
		writeCensusOperationFailure(&out, "packet-view", reason, strings.Repeat("a", 64))
		var d censusresult.OperationDiagnostic
		if json.Unmarshal(out.Bytes(), &d) != nil || d.Operation != "packet-view" {
			t.Fatal("lost operation", out.String())
		}
		if e := censusresult.ValidateOperationDiagnostic(d); e != nil {
			t.Fatal(e)
		}
		raw, e := os.ReadFile(filepath.Join("..", "..", "internal", "schema", "schemas", d.SchemaVersion+".schema.json"))
		if e != nil {
			t.Fatal(e)
		}
		doc, e := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
		if e != nil {
			t.Fatal(e)
		}
		compiler := jsonschema.NewCompiler()
		if e = compiler.AddResource("packet-diagnostic.json", doc); e != nil {
			t.Fatal(e)
		}
		compiled, e := compiler.Compile("packet-diagnostic.json")
		if e != nil {
			t.Fatal(e)
		}
		value, e := jsonschema.UnmarshalJSON(bytes.NewReader(out.Bytes()))
		if e != nil {
			t.Fatal(e)
		}
		if e = compiled.Validate(value); e != nil {
			t.Fatal(e, out.String())
		}
	}
}

func TestPacketViewPresentationBoundaries(t *testing.T) {
	for _, raw := range [][]byte{[]byte(""), []byte(`{"x":}`), append([]byte(`"`), 255, '"'), []byte(strings.Repeat("[", 258) + "0" + strings.Repeat("]", 258))} {
		if b, e := censusPacketPresentation(context.Background(), raw); e == nil || b != nil {
			t.Fatal("invalid/deep input normalized")
		}
	}
	raw := []byte(strings.Repeat("[", 255) + `"@ $ string 0\n\n"` + strings.Repeat("]", 255))
	view, e := censusPacketPresentation(context.Background(), raw)
	if e != nil {
		t.Fatal(e)
	}
	back, e := censusRestorePacketPresentation(view)
	if e != nil || !bytes.Equal(back, raw) {
		t.Fatal("boundary loss", e)
	}
	// Every byte of C0, DEL, supplementary format characters, literal escape
	// spellings and marker-like text must survive the readable string codec.
	var source strings.Builder
	for i := 0; i < 128; i++ {
		source.WriteByte(byte(i))
	}
	source.WriteString("\u202e\u2028\U000e0001😀\\u0000\n@ $ string 0\n\n")
	raw, _ = json.Marshal(source.String())
	view, e = censusPacketPresentation(context.Background(), raw)
	if e != nil {
		t.Fatal(e)
	}
	back, e = censusRestorePacketPresentation(view)
	if e != nil || !bytes.Equal(back, raw) {
		t.Fatal("control/marker loss", e)
	}
}

func TestPacketViewRedecoration(t *testing.T) {
	f := packetViewFixture([]byte(`{}`))
	f.t.Contract.Operations = map[string][]string{"read": {"lsp-trace", "census", "durable", "read", "run", "exact", "input", "0", "32768", "--store", "/store"}}
	task := censusAdvertiseSemanticIO(f.t)
	if len(task.Contract.Operations["packet_view"]) == 0 {
		t.Fatal("missing")
	}
	task.Phase = "Reviewer"
	task = censusAdvertiseSemanticIO(task)
	if len(task.Contract.Operations["packet_view"]) != 0 {
		t.Fatal("stale advertisement")
	}
	task.Phase = "Describe"
	task = censusAdvertiseSemanticIO(task)
	task.Status = "PUBLISHED"
	task = censusAdvertiseSemanticIO(task)
	if len(task.Contract.Operations["packet_view"]) != 0 {
		t.Fatal("terminal advertisement")
	}
}
