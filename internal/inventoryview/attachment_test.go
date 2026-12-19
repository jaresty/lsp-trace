package inventoryview

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestAttachmentSelection(t *testing.T) {
	v := fixture()
	v["RunID"] = "run"
	m := obj(obj(v["MixedTraces"])["a"])
	m["ExactNumber"] = json.Number("9007199254740993")
	obj(m["RootUnit"])["URI"] = "file:///nonexistent/never-open-this-source"
	t.Setenv("LSP_TRACE_CENSUS_STORE", "/nonexistent/never-open-this-store")
	p := file(t, v)
	_, hash, err := read(p)
	if err != nil {
		t.Fatal(err)
	}
	got, err := SelectAttachment(p, "a", hash)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := json.Marshal(m)
	if got.Snapshot != hash || got.RunID != "run" || got.Anchor != "a" || !bytes.Equal(got.Manifest, want) {
		t.Fatal("P1/P2 selection lost complete manifest or identity")
	}
	for _, tc := range []struct{ a, h string }{{"absent", hash}, {"b", hash}, {"a", ""}, {"a", "bad"}, {"a", strings.Repeat("0", 64)}} {
		if _, err := SelectAttachment(p, tc.a, tc.h); err == nil {
			t.Fatalf("accepted %q %q", tc.a, tc.h)
		}
	}
	for _, kind := range []string{"run", "version", "root"} {
		v := fixture()
		v["RunID"] = "run"
		switch kind {
		case "run":
			delete(v, "RunID")
		case "version":
			obj(obj(v["MixedTraces"])["a"])["Version"] = "future"
		case "root":
			obj(obj(obj(v["MixedTraces"])["a"])["Root"])["NodeID"] = "other"
		}
		p := file(t, v)
		_, h, _ := read(p)
		if _, err := SelectAttachment(p, "a", h); err == nil {
			t.Fatal("accepted", kind)
		}
	}
}

func TestAttachmentCommandQuoting(t *testing.T) {
	v := fixture()
	p := file(t, v)
	r := run(t, p, "symbol", "a")
	r["selector"] = "--store"
	raw, err := renderHuman(r, "bad'file\nname", 20)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "inventory-context "+shellWord("bad'file\nname")+" '--store' --store 'STORE'") {
		t.Fatal("unquoted positional argument", string(raw))
	}
}

func TestAttachmentNavigation(t *testing.T) {
	p := file(t, fixture())
	for _, view := range []string{"symbol", "source"} {
		result := run(t, p, view, "a")
		hint := obj(obj(result["navigation"])["inventory_context"])
		want := []any{"lsp-trace", "census", "durable", "inventory-context", p, "a", "--store", "STORE", "--snapshot", result["snapshot"]}
		if !reflect.DeepEqual(hint["argv"], want) {
			t.Fatalf("P4 actionable argv: %#v", hint)
		}
		var out bytes.Buffer
		if err := Run([]string{p, view, "a"}, &out); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "durable inventory-context "+shellWord(p)+" 'a' --store 'STORE' --snapshot "+shellWord(str(result["snapshot"]))) {
			t.Fatal("P4 human companion missing")
		}
		if !strings.Contains(out.String(), "explicit") {
			t.Fatal("missing attachment boundary")
		}
	}
}
