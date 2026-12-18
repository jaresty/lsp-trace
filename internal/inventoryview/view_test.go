package inventoryview

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture() map[string]any {
	return map[string]any{
		"Schema": "lsp-trace.ordinary-discovery-inventory.v1", "Status": "PROVISIONAL", "Authority": 0, "Accepted": false, "Completeness": "UNKNOWN", "Consumer": "UNRESOLVED", "UntouchedGaps": []string{"unseen"},
		"Groups":      []any{map[string]any{"ID": "g", "Name": "Group", "Description": "exact rationale", "Members": []any{map[string]any{"Anchor": "a", "File": "a.go", "Evidence": "e"}, map[string]any{"Anchor": "b", "File": "b.go", "Evidence": "f"}}}},
		"EvidenceIDs": map[string]any{"a": "e", "b": "f"},
		"Explanation": map[string]any{"ProposalReason": "alternative retained", "ReviewReason": "review retained", "AuditNote": "unauthenticated", "Items": map[string]any{"a": map[string]any{"File": "a.go", "Judgment": map[string]any{"Behavior": "exact behavior", "Boundary": "exact boundary", "Limitations": []string{"uncertain"}}, "Observation": map[string]any{"Status": "UNKNOWN", "Basis": "lexical unknown", "Identifier": "Alpha"}}, "b": map[string]any{"File": "b.go", "Judgment": map[string]any{"Limitations": []string{"uncertain"}}}}},
		"MixedTraces": map[string]any{"a": map[string]any{"Version": "lsp-trace.retained-workspace-root-manifest.v3", "Root": map[string]any{"NodeID": "node", "Projection": map[string]any{"Occurrences": []string{strings.Repeat("secret occurrence", 10000)}}}, "RootUnit": map[string]any{"InputID": "node", "SymbolID": "symbol", "Body": "A🙂界\nB", "PositionEncoding": "utf-16", "SourceDigest": "digest", "Revision": "rev"}, "SharedContext": map[string]any{"ID": "ref", "Bytes": 123}}},
	}
}
func file(t *testing.T, v any) string {
	t.Helper()
	b, e := json.Marshal(v)
	if e != nil {
		t.Fatal(e)
	}
	p := filepath.Join(t.TempDir(), "inventory.json")
	if e = os.WriteFile(p, b, 0600); e != nil {
		t.Fatal(e)
	}
	return p
}
func run(t *testing.T, p string, args ...string) map[string]any {
	t.Helper()
	var b bytes.Buffer
	args = append([]string{p}, args...)
	args = append(args, "--json")
	if e := Run(args, &b); e != nil {
		t.Fatal(e)
	}
	if b.Len() > 48*1024 {
		t.Fatal("output exceeds bound")
	}
	var v map[string]any
	if e := json.Unmarshal(b.Bytes(), &v); e != nil {
		t.Fatal(e)
	}
	return v
}
func reject(t *testing.T, p string, args ...string) {
	t.Helper()
	var b bytes.Buffer
	if e := Run(append([]string{p}, args...), &b); e == nil || b.Len() != 0 {
		t.Fatalf("expected refusal without stdout, got %v %q", e, b.String())
	}
}
func TestInventoryViews(t *testing.T) {
	p := file(t, fixture())
	v := run(t, p, "overview")
	if v["snapshot"] == "" {
		t.Fatal("missing snapshot")
	}
	g := run(t, p, "group", "g", "--limit", "1")
	s, _ := json.Marshal(g)
	if !bytes.Contains(s, []byte("exact rationale")) || bytes.Contains(s, []byte("secret occurrence")) {
		t.Fatal(string(s))
	}
	v = run(t, p, "symbol", "a")
	s, _ = json.Marshal(v)
	for _, want := range []string{"exact behavior", "exact boundary", "uncertain", "lexical", "embedded", "123", "symbol", "node"} {
		if !bytes.Contains(s, []byte(want)) {
			t.Fatalf("missing %s: %s", want, s)
		}
	}
	if bytes.Contains(s, []byte("secret occurrence")) {
		t.Fatal("projection leaked")
	}
	run(t, p, "rationale")
}
func TestInventoryRefusals(t *testing.T) {
	for _, kind := range []string{"schema", "evidence", "file", "anchor", "group", "source"} {
		t.Run(kind, func(t *testing.T) {
			v := fixture()
			g := v["Groups"].([]any)[0].(map[string]any)
			switch kind {
			case "schema":
				v["Schema"] = "wrong"
			case "evidence":
				v["EvidenceIDs"].(map[string]any)["a"] = "wrong"
			case "file":
				g["Members"].([]any)[0].(map[string]any)["File"] = "wrong"
			case "anchor":
				g["Members"] = append(g["Members"].([]any), g["Members"].([]any)[0])
			case "group":
				v["Groups"] = append(v["Groups"].([]any), g)
			case "source":
				v["MixedTraces"].(map[string]any)["a"].(map[string]any)["RootUnit"].(map[string]any)["InputID"] = "wrong"
			}
			reject(t, file(t, v), "symbol", "a")
		})
	}
	p := file(t, fixture())
	for _, args := range [][]string{{"group", "missing"}, {"symbol", "missing"}, {"overview", "extra"}, {"overview", "--bad"}, {"overview", "--offset", "-1"}, {"source", "a", "--offset", "1"}, {"overview", "--snapshot", strings.Repeat("0", 64)}} {
		reject(t, p, args...)
	}
}
func TestInventoryJSONStrict(t *testing.T) {
	for _, bad := range []string{`{"Schema":"x","Schema":"y"}`, `{"Schema":"x"} {}`, `{"Schema":`, `{"Schema":"x","nested":{"a":1,"a":2}}`} {
		p := filepath.Join(t.TempDir(), "bad.json")
		os.WriteFile(p, []byte(bad), 0600)
		reject(t, p, "overview")
	}
}
func TestInventoryPaginationSource(t *testing.T) {
	p := file(t, fixture())
	first := run(t, p, "group", "g", "--limit", "1")
	hash := first["snapshot"].(string)
	second := run(t, p, "group", "g", "--offset", "1", "--limit", "1", "--snapshot", hash)
	a, _ := json.Marshal(first)
	b, _ := json.Marshal(second)
	if !bytes.Contains(a, []byte(`"Anchor":"a"`)) || !bytes.Contains(b, []byte(`"Anchor":"b"`)) {
		t.Fatal(string(a), string(b))
	}
	var joined string
	for i := 0; i < 5; i++ {
		s := run(t, p, "source", "a", "--offset", string(rune('0'+i)), "--limit", "1", "--snapshot", hash)
		joined += s["data"].(map[string]any)["body"].(string)
	}
	if joined != "A🙂界\nB" {
		t.Fatalf("Unicode body %q", joined)
	}
	raw, _ := os.ReadFile(p)
	os.WriteFile(p, append(raw, ' '), 0600)
	reject(t, p, "group", "g", "--offset", "1", "--snapshot", hash)
}
func TestInventoryAvailability(t *testing.T) {
	for _, state := range []string{"missing", "null", "empty", "unsupported"} {
		t.Run(state, func(t *testing.T) {
			v := fixture()
			m := v["MixedTraces"].(map[string]any)["a"].(map[string]any)
			u := m["RootUnit"].(map[string]any)
			switch state {
			case "missing":
				delete(u, "Body")
			case "null":
				u["Body"] = nil
			case "empty":
				u["Body"] = ""
			case "unsupported":
				m["Version"] = "future"
			}
			out := run(t, file(t, v), "source", "a")
			b, _ := json.Marshal(out)
			want := state
			if state == "empty" {
				want = "embedded"
			}
			if !bytes.Contains(b, []byte(want)) {
				t.Fatalf("%s: %s", state, b)
			}
		})
	}
	v := fixture()
	delete(v, "MixedTraces")
	b, _ := json.Marshal(run(t, file(t, v), "source", "a"))
	if !bytes.Contains(b, []byte("unavailable")) {
		t.Fatal(string(b))
	}
}
func TestInventoryLongField(t *testing.T) {
	v := fixture()
	v["Groups"].([]any)[0].(map[string]any)["Description"] = strings.Repeat("x", 50000)
	reject(t, file(t, v), "overview")
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }
func TestInventoryWriteError(t *testing.T) {
	if e := Run([]string{file(t, fixture()), "overview"}, brokenWriter{}); e == nil {
		t.Fatal("writer error ignored")
	}
}
