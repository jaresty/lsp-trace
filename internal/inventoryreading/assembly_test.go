package inventoryreading

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestAssemblyNativeOrder(t *testing.T) {
	members := []string{"second", "first"}
	var visited []Selection
	got, err := Assemble(members, []Selection{{"facets", "-"}}, func(s Selection) (Section, error) {
		visited = append(visited, s)
		return Section{Section: s.Section, MemberID: s.MemberID, Content: []byte(s.Section)}, nil
	})
	want := []Selection{{"root", "-"}, {"manifest", "-"}, {"dependencies", "-"}, {"member", "second"}, {"member-info", "second"}, {"member", "first"}, {"member-info", "first"}, {"facets", "-"}}
	if err != nil || !reflect.DeepEqual(visited, want) || len(got) != len(want) {
		t.Fatal("native order changed", err)
	}
	for _, ids := range [][]string{nil, {"same", "same"}, {"-"}, {""}} {
		if _, err := Assemble(ids, nil, func(s Selection) (Section, error) { return Section{}, nil }); err == nil {
			t.Fatal("invalid selection accepted")
		}
	}
}
func TestSplitExactUnboundedTotal(t *testing.T) {
	for _, body := range []string{"", strings.Repeat("α\nβ", 20000), strings.Repeat("x", 100000)} {
		parts, err := Split([]byte(body), 127, 9)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(bytes.Join(parts, nil), []byte(body)) {
			t.Fatal("changed original bytes")
		}
		for _, part := range parts {
			if len(part) > 127 || !utf8.Valid(part) {
				t.Fatal("invalid part")
			}
		}
	}
	for _, args := range [][2]int{{0, 1}, {1, 0}, {1, 1}} {
		if _, err := Split([]byte("α"), args[0], args[1]); err == nil {
			t.Fatal("zero progress accepted")
		}
	}
}
