package inventoryview

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

func humanRun(t *testing.T, p string, args ...string) string {
	t.Helper()
	var b bytes.Buffer
	if err := Run(append([]string{p}, args...), &b); err != nil {
		t.Fatal(err)
	}
	if b.Len() > MaxOutput {
		t.Fatalf("human output exceeds %d", MaxOutput)
	}
	return b.String()
}
func presentationFixture() object {
	v := fixture()
	m := v["MixedTraces"].(map[string]any)["a"].(map[string]any)
	m["SourceCeiling"] = "retained source only"
	m["Root"].(map[string]any)["Projection"].(map[string]any)["SymbolIdentity"] = "ReadableAlpha"
	u := m["RootUnit"].(map[string]any)
	u["Body"] = "func demo() {\n\treturn \"🙂界\"\n}\n"
	u["ClaimCeiling"] = "not current source"
	u["DisplayRange"] = object{"Start": object{"Line": 3, "Character": 1}, "End": object{"Line": 6, "Character": 2}}
	u["SelectionRange"] = object{"Start": object{"Line": 3, "Character": 6}, "End": object{"Line": 3, "Character": 10}}
	x := v["Explanation"].(map[string]any)
	x["ProposedGroups"] = []any{object{"ID": "p", "Name": "Proposed", "Description": "one retained alternative description", "Members": []any{"a", "b"}}}
	x["AffectedProposalGroups"] = []any{"p"}
	v["Absence"] = "not inferred"
	return v
}
func TestInventoryPresentationSourceDefault(t *testing.T) {
	v := presentationFixture()
	u := v["MixedTraces"].(map[string]any)["a"].(map[string]any)["RootUnit"].(map[string]any)
	body := strings.Repeat("界", 1161)
	u["Body"] = body
	p := file(t, v)
	got := run(t, p, "source", "a")
	if got["data"].(map[string]any)["body"] != body {
		t.Error("source default must return all 1161 code points")
	}
	if !reflect.DeepEqual(got, run(t, p, "source", "a", "--limit", "4096")) {
		t.Error("fitting short body differs from explicit 4096")
	}
	explicit := run(t, p, "source", "a", "--limit", "20")
	if utf8.RuneCountInString(explicit["data"].(map[string]any)["body"].(string)) != 20 {
		t.Error("explicit source limit 20 changed")
	}
	u["Body"] = strings.Repeat("🙂", 4100)
	p = file(t, v)
	page := run(t, p, "source", "a")["page"].(map[string]any)
	if page["returned"] != float64(4100) || page["next_offset"] != nil {
		t.Errorf("fitting source should not be split at 4096: %v", page)
	}
	explicitPage := run(t, p, "source", "a", "--limit", "4096")["page"].(map[string]any)
	if explicitPage["returned"] != float64(4096) || explicitPage["next_offset"] != float64(4096) {
		t.Errorf("explicit source 4096 changed: %v", explicitPage)
	}
}
func TestInventoryPresentationListDefaults(t *testing.T) {
	v := presentationFixture()
	groups := []any{}
	members := []any{}
	items := object{}
	ids := object{}
	gaps := []any{}
	anchors := []any{}
	for i := 0; i < 25; i++ {
		a := fmt.Sprintf("anchor-%02d", i)
		groups = append(groups, object{"ID": fmt.Sprintf("g-%02d", i), "Name": "Group", "Description": "meaning", "Members": []any{}})
		members = append(members, object{"Anchor": a, "File": "f.go", "Evidence": a})
		items[a] = object{"File": "f.go"}
		ids[a] = a
		gaps = append(gaps, a)
		anchors = append(anchors, a)
	}
	groups[0].(map[string]any)["Members"] = members
	v["Groups"] = groups
	v["EvidenceIDs"] = ids
	v["UntouchedGaps"] = gaps
	x := v["Explanation"].(map[string]any)
	x["Items"] = items
	x["ProposedGroups"] = []any{object{"ID": "p", "Name": "P", "Description": "alternative", "Members": anchors}}
	p := file(t, v)
	for _, args := range [][]string{{"overview"}, {"group", "g-00"}, {"rationale"}, {"scope"}} {
		t.Run(args[0], func(t *testing.T) {
			got := run(t, p, args...)
			if got["page"].(map[string]any)["returned"] != float64(20) {
				t.Errorf("list default changed: %v", got["page"])
			}
			explicit := run(t, p, append(args, "--limit", "20")...)
			if !reflect.DeepEqual(got, explicit) {
				t.Error("list default must remain explicit 20")
			}
		})
	}
}
func TestInventoryPresentationHumanViews(t *testing.T) {
	p := file(t, presentationFixture())
	hash := run(t, p, "overview")["snapshot"].(string)
	for _, tc := range []struct {
		args    []string
		heading string
	}{{[]string{"overview"}, "Groups"}, {[]string{"group", "g"}, "Members"}, {[]string{"symbol", "a"}, "Retained judgment"}, {[]string{"source", "a"}, "Retained source body"}, {[]string{"rationale"}, "Proposal reason"}, {[]string{"scope"}, "Scope records"}} {
		t.Run(tc.args[0], func(t *testing.T) {
			out := humanRun(t, p, tc.args...)
			for _, want := range []string{tc.heading, "Snapshot: " + hash, "Global qualifications", "PROVISIONAL", "Authority: 0", "Accepted: false", "UNKNOWN", "UNRESOLVED", "not inferred", ceiling} {
				if !strings.Contains(out, want) {
					t.Errorf("missing human content %q", want)
				}
			}
			if strings.Contains(out, `"data":`) || strings.Contains(out, `"schema":`) {
				t.Error("human view remains a wholesale JSON envelope")
			}
			if out != humanRun(t, p, tc.args...) {
				t.Error("human output is nondeterministic")
			}
		})
	}
}
func TestInventoryPresentationMultilineAndIdentity(t *testing.T) {
	v := presentationFixture()
	p := file(t, v)
	body := v["MixedTraces"].(map[string]any)["a"].(map[string]any)["RootUnit"].(map[string]any)["Body"].(string)
	out := humanRun(t, p, "source", "a")
	if !strings.Contains(out, body) {
		t.Error("source must be actual multiline text with tabs")
	}
	if strings.Index(out, body) < 0 || strings.Index(out, "Source identity") < strings.Index(out, body) {
		t.Error("source body must precede supporting identity metadata")
	}
	for _, want := range []string{"Root NodeID: node", "SymbolID: symbol", "ReadableAlpha", "SourceDigest: digest", "Revision: rev", "DisplayRange", "SelectionRange", "PositionEncoding: utf-16", "retained source only", "not current source", "SharedContext: reference; 123 bytes; not fetched", "Complete embedded body in this response: true"} {
		if !strings.Contains(out, want) {
			t.Errorf("source omitted %q", want)
		}
	}
	symbol := humanRun(t, p, "symbol", "a")
	for _, want := range []string{"exact behavior", "exact boundary", "Limitations", "uncertain", "lexical unknown", "UNKNOWN", "embedded", "Root NodeID: node", "retained source only", lexical} {
		if !strings.Contains(symbol, want) {
			t.Errorf("symbol omitted %q", want)
		}
	}
}
func TestInventoryPresentationRationaleGrouping(t *testing.T) {
	v := presentationFixture()
	x := v["Explanation"].(map[string]any)
	x["ProposedGroups"] = []any{
		object{"ID": "p1", "Name": "Same name", "Description": "shared exact description", "Members": []any{"a", "b"}},
		object{"ID": "p2", "Name": "Same name", "Description": "shared exact description", "Members": []any{"b", "a"}},
		object{"ID": "p3", "Name": "Same name", "Description": "different exact description", "Members": []any{}},
	}
	p := file(t, v)
	out := humanRun(t, p, "rationale")
	if n := strings.Count(out, "shared exact description"); n != 2 {
		t.Errorf("description should occur once for each distinct group, got %d", n)
	}
	if n := strings.Count(out, "different exact description"); n != 1 {
		t.Errorf("description variant lost: %d", n)
	}
	for _, want := range []string{"Proposed group: p1", "Proposed group: p2", "Proposed group: p3", "- Anchor: a\n- Anchor: b", "- Anchor: b\n- Anchor: a", "alternative retained", "review retained", "unauthenticated", "returned 5 of 5"} {
		if !strings.Contains(out, want) {
			t.Errorf("grouped rationale omitted %q", want)
		}
	}
	machine := run(t, p, "rationale")
	rows := machine["data"].(map[string]any)["proposed_memberships"].([]any)
	if len(rows) != 5 || rows[0].(map[string]any)["Description"] != rows[1].(map[string]any)["Description"] {
		t.Fatal("machine memberships changed")
	}
}
func TestInventoryPresentationUnicodeContinuation(t *testing.T) {
	v := presentationFixture()
	v["MixedTraces"].(map[string]any)["a"].(map[string]any)["RootUnit"].(map[string]any)["Body"] = "A🙂界\nB"
	p := file(t, v)
	hash := run(t, p, "overview")["snapshot"].(string)
	for _, tc := range []struct {
		offset int
		body   string
		next   string
	}{{0, "A🙂", "2"}, {2, "界\n", "4"}, {4, "B", ""}} {
		args := []string{"source", "a", "--offset", fmt.Sprint(tc.offset), "--limit", "2", "--snapshot", hash}
		out := humanRun(t, p, args...)
		if !strings.Contains(out, "--- BEGIN RETAINED BODY ---\n"+tc.body) {
			t.Errorf("Unicode page changed at %d", tc.offset)
		}
		if tc.next != "" {
			for _, want := range []string{"Continue:", "--offset " + tc.next, "--limit 2", "--snapshot '" + hash + "'"} {
				if !strings.Contains(out, want) {
					t.Errorf("continuation missing %q", want)
				}
			}
		} else if !strings.Contains(out, "Continuation: none (end of selection).") {
			t.Error("end of body is not explicit")
		}
		if out != humanRun(t, p, args...) {
			t.Error("Unicode page nondeterministic")
		}
	}
	reject(t, p, "source", "a", "--offset", "2", "--limit", "2", "--snapshot", strings.Repeat("0", 64))
}
func TestInventoryPresentationControlsAndBounds(t *testing.T) {
	v := presentationFixture()
	body := "line\n\ttab\x1b[31m\rback\b\u202e"
	v["MixedTraces"].(map[string]any)["a"].(map[string]any)["RootUnit"].(map[string]any)["Body"] = body
	p := file(t, v)
	out := humanRun(t, p, "source", "a")
	for _, r := range out {
		if (unicode.IsControl(r) && r != '\n' && r != '\t') || unicode.Is(unicode.Cf, r) {
			t.Errorf("executable terminal/display control %U", r)
		}
	}
	for _, want := range []string{"line\n\ttab", `\u001b`, `\u000d`, `\u0008`, `\u202e`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing safe display %q", want)
		}
	}
	if run(t, p, "source", "a")["data"].(map[string]any)["body"] != body {
		t.Error("machine exact body changed")
	}
	for _, machine := range []bool{false, true} {
		v := presentationFixture()
		v["Groups"].([]any)[0].(map[string]any)["Description"] = strings.Repeat("oversized", 7000)
		p := file(t, v)
		args := []string{"overview"}
		if machine {
			args = append(args, "--json")
		}
		reject(t, p, args...)
		p = file(t, presentationFixture())
		args = append([]string{p}, args...)
		if err := Run(args, brokenWriter{}); err == nil {
			t.Error("writer error lost")
		}
	}
	if MaxOutput != 48*1024 {
		t.Error("output cap changed")
	}
}
