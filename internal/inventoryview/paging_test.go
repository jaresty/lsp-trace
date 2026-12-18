package inventoryview

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestInventoryManyRootsAndAlternatives(t *testing.T) {
	v := fixture()
	groups := []any{}
	items := object{}
	ids := object{}
	alternatives := []any{}
	for i := 0; i < 61; i++ {
		a := fmt.Sprintf("anchor-%03d", i)
		g := fmt.Sprintf("group-%03d", i)
		groups = append(groups, object{"ID": g, "Name": g, "Description": "retained", "Members": []any{object{"Anchor": a, "File": "f.go", "Evidence": a}}})
		items[a] = object{"File": "f.go"}
		ids[a] = a
		alternatives = append(alternatives, a)
	}
	v["Groups"] = groups
	v["EvidenceIDs"] = ids
	v["Explanation"].(map[string]any)["Items"] = items
	v["Explanation"].(map[string]any)["ProposedGroups"] = []any{object{"ID": "alternative", "Name": "Alternative", "Description": "retained alternate", "Members": alternatives}}
	p := file(t, v)
	hash := ""
	seen := map[string]bool{}
	for offset := 0; offset < 61; offset += 7 {
		args := []string{"overview", "--offset", fmt.Sprint(offset), "--limit", "7"}
		if hash != "" {
			args = append(args, "--snapshot", hash)
		}
		out := run(t, p, args...)
		hash = out["snapshot"].(string)
		for _, v := range out["data"].(map[string]any)["groups"].([]any) {
			id := v.(map[string]any)["ID"].(string)
			if seen[id] {
				t.Fatal("duplicate group")
			}
			seen[id] = true
		}
	}
	if len(seen) != 61 {
		t.Fatalf("lost groups: %d", len(seen))
	}
	out := run(t, p, "rationale", "--offset", "60", "--limit", "7", "--snapshot", hash)
	rows := out["data"].(map[string]any)["proposed_memberships"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["Anchor"] != "anchor-060" {
		t.Fatal(rows)
	}
	reject(t, p, "overview", "--offset", "62", "--snapshot", hash)
}
func TestInventoryLongSourceContinues(t *testing.T) {
	v := fixture()
	body := strings.Repeat("🙂界", 10000)
	v["MixedTraces"].(map[string]any)["a"].(map[string]any)["RootUnit"].(map[string]any)["Body"] = body
	p := file(t, v)
	hash := ""
	var got strings.Builder
	for offset := 0; offset < 20000; offset += 4096 {
		args := []string{"source", "a", "--offset", fmt.Sprint(offset), "--limit", "4096"}
		if hash != "" {
			args = append(args, "--snapshot", hash)
		}
		out := run(t, p, args...)
		hash = out["snapshot"].(string)
		got.WriteString(out["data"].(map[string]any)["body"].(string))
	}
	if got.String() != body {
		t.Fatal("body clipped or Unicode split")
	}
}
func TestInventoryParserBudget(t *testing.T) {
	d := json.NewDecoder(strings.NewReader(`[1,2,3]`))
	remaining := 3
	if _, e := parseValue(d, 0, &remaining); e == nil {
		t.Fatal("value budget ignored")
	}
	d = json.NewDecoder(strings.NewReader(`[1,2]`))
	remaining = 3
	if _, e := parseValue(d, 0, &remaining); e != nil {
		t.Fatal(e)
	}
}
func TestInventoryReferenceSizeAndIdentity(t *testing.T) {
	for _, field := range []string{"Bytes", "NodeID", "InputID"} {
		v := fixture()
		m := v["MixedTraces"].(map[string]any)["a"].(map[string]any)
		switch field {
		case "Bytes":
			m["SharedContext"].(map[string]any)[field] = "content is not a size"
		case "NodeID":
			m["Root"].(map[string]any)[field] = 12
		case "InputID":
			m["RootUnit"].(map[string]any)[field] = 12
		}
		reject(t, file(t, v), "symbol", "a")
	}
}
func TestInventoryProjectionLabel(t *testing.T) {
	v := fixture()
	v["MixedTraces"].(map[string]any)["a"].(map[string]any)["Root"].(map[string]any)["Projection"].(map[string]any)["SymbolIdentity"] = "ReadableSymbol"
	p := file(t, v)
	for _, args := range [][]string{{"group", "g"}, {"symbol", "a"}} {
		b, _ := json.Marshal(run(t, p, args...))
		if !bytes.Contains(b, []byte("ReadableSymbol")) || bytes.Contains(b, []byte("secret occurrence")) {
			t.Fatal(string(b))
		}
	}
}
