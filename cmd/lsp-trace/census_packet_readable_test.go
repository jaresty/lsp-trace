//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	dr "lsp-trace/internal/describerequest"
)

// Entirely synthetic: the private retained packet must never become a fixture.
// Small scalar metadata, ordered members, repeated trace/source and retained
// prompt instructions exercise the legacy shape that per-token paths inflated.
func packetReadableFixture(t *testing.T) []byte {
	t.Helper()
	type unit struct {
		Name, URI, Role string
		Line            int
		Empty           any
		Calls           []string
		Body            string
	}
	var units []unit
	for i := 0; i < 48; i++ {
		units = append(units, unit{
			Name: fmt.Sprintf("handler_%d", i), URI: fmt.Sprintf("file:///synthetic/module%d.go", i), Role: "unresolved", Line: i + 1,
			Calls: []string{"shared", "shared"}, Body: fmt.Sprintf("func handler_%d() int {\n\t// Synthetic retained source.\n\treturn %d\n}\n", i, i),
		})
	}
	trace, e := json.Marshal(struct {
		Schema  string
		Members []unit
	}{"synthetic-trace", units})
	if e != nil {
		t.Fatal(e)
	}
	raw, e := json.Marshal(struct {
		Schema string
		Trace  json.RawMessage
		Prompt string
	}{"legacy-shaped", trace, dr.VariantEPromptPrefix + "Synthetic instructions.\n" + string(trace)})
	if e != nil {
		t.Fatal(e)
	}
	return raw
}

func TestPacketReadableInlineLayout(t *testing.T) {
	raw := []byte(`{"Schema":"legacy-shaped","Count":2,"ok":true,"none":null,"same":1,"same":2,"nested":{"items":[false,3,"plain"]},"Body":"line one\n\tline two\n"}`)
	view, e := censusPacketPresentation(context.Background(), raw)
	if e != nil {
		t.Fatal(e)
	}
	for _, want := range []string{`"Schema": "legacy-shaped"`, `"Count": 2`, `"ok": true`, `"none": null`, `"same": 1`, `"same": 2`, `"items": [false, 3, "plain"]`, "line one\n\tline two\n"} {
		if !bytes.Contains(view, []byte(want)) {
			t.Errorf("readable inline layout missing %q", want)
		}
	}
	if strings.Contains(string(view), "$/m") || strings.Contains(string(view), "object-begin") {
		t.Error("token/path labelling returned")
	}
	if !bytes.HasPrefix(view, []byte("Packet readable v2")) {
		t.Error("compact grammar missing")
	}
	back, e := censusRestorePacketPresentation(view)
	if e != nil || !bytes.Equal(back, raw) {
		t.Fatal("byte reconstruction", e)
	}
}

func TestPacketReadableFraming(t *testing.T) {
	text := "~text 0\n\n~prompt 4 5\nprefix\n{}\n" + packetReadableGrammar + "\\u001b\x1b\u202e\U000e0001"
	encoded, _ := json.Marshal(text)
	inputs := [][]byte{
		encoded,
		append(append([]byte(" {\n\t\"Body\" : "), encoded...), []byte(", \"same\": -0, \"same\": 1e+09 }\r\n")...),
		[]byte(`{"Body":"line\n\u0061","literal":"\\u000a","surrogate":"\ud800","escaped":"\/"}`),
	}
	for _, raw := range inputs {
		view, e := censusPacketPresentation(context.Background(), raw)
		if e != nil {
			t.Fatal("framing refused valid input", e)
		}
		restored, e := censusRestorePacketPresentation(view)
		if e != nil || !bytes.Equal(restored, raw) {
			t.Fatal("framing changed original bytes", e)
		}
		if bytes.Contains(view, []byte{27}) || bytes.Contains(view, []byte("\u202e")) || bytes.Contains(view, []byte("\U000e0001")) {
			t.Fatal("unsafe display")
		}
	}
	// Declared lengths, opaque bodies, exact grammar and marker arity are checked.
	for _, body := range []string{"~text 999\na\n", "~text -1\n", "~text 0 extra\n\n", "~unknown 1\nx\n", "~prompt 0 1\n\nx\n", "~space 1\nx\n{}", "~lexeme 1 0\nx\n\n"} {
		if _, e := censusRestorePacketPresentation([]byte(packetReadableGrammar + body)); e == nil {
			t.Fatal("accepted malformed framing")
		}
	}
	if _, e := censusRestorePacketPresentation([]byte(`{}`)); e == nil {
		t.Fatal("missing grammar accepted")
	}
}

func TestPacketReadableOverhead(t *testing.T) {
	raw := packetReadableFixture(t)
	var pretty bytes.Buffer
	if e := json.Indent(&pretty, raw, "", "  "); e != nil {
		t.Fatal(e)
	}
	view, e := censusPacketPresentation(context.Background(), raw)
	if e != nil {
		t.Fatal(e)
	}
	// This is a presentation byte ceiling, not a token/capacity estimate. Twice
	// compact JSON permits normal readable layout plus one grammar and string
	// frames; per-field/per-punctuation path labels are not ordinary layout.
	t.Logf("synthetic input=%d ordinary-indented-json=%d presentation=%d ratio=%.3f", len(raw), pretty.Len(), len(view), float64(len(view))/float64(len(raw)))
	if len(view) > 2*len(raw) {
		t.Errorf("presentation exceeds 2x simple-readable allowance: %d > %d", len(view), 2*len(raw))
	}
	back, e := censusRestorePacketPresentation(view)
	if e != nil || !bytes.Equal(back, raw) {
		t.Fatal("byte reconstruction", e)
	}
}
