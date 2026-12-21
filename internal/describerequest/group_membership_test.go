package describerequest_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	contract "lsp-trace/internal/describerequest"
)

func TestGroupMembershipContract(t *testing.T) {
	valid := contract.Group{ID: "g", Label: "label", Reason: "reason", Members: []string{"a"}}
	eligible := map[string]bool{"a": true, "b": true, "false": false}
	cases := []struct {
		name   string
		groups []contract.Group
		valid  bool
	}{
		{"nil", nil, false}, {"empty", []contract.Group{}, true},
		{"unassigned eligible allowed", []contract.Group{valid}, true},
	}
	for _, field := range []string{"ID", "Label", "Reason", "Members"} {
		g := valid
		switch field {
		case "ID":
			g.ID = ""
		case "Label":
			g.Label = ""
		case "Reason":
			g.Reason = ""
		case "Members":
			g.Members = nil
		}
		cases = append(cases, struct {
			name   string
			groups []contract.Group
			valid  bool
		}{"empty " + field, []contract.Group{g}, false})
	}
	for _, field := range []string{"ID", "Label", "Reason"} {
		g := valid
		switch field {
		case "ID":
			g.ID = "\xff"
		case "Label":
			g.Label = "\xff"
		case "Reason":
			g.Reason = "\xff"
		}
		cases = append(cases, struct {
			name   string
			groups []contract.Group
			valid  bool
		}{"invalid UTF8 " + field, []contract.Group{g}, false})
	}
	for _, members := range [][]string{{"unknown"}, {"false"}, {"a", "a"}, {}} {
		g := valid
		g.Members = members
		cases = append(cases, struct {
			name   string
			groups []contract.Group
			valid  bool
		}{fmt.Sprint("members ", members), []contract.Group{g}, false})
	}
	other := valid
	other.ID = "other"
	cases = append(cases, struct {
		name   string
		groups []contract.Group
		valid  bool
	}{"cross-group duplicate", []contract.Group{valid, other}, false})
	other = valid
	other.Members = []string{"b"}
	cases = append(cases, struct {
		name   string
		groups []contract.Group
		valid  bool
	}{"duplicate group ID", []contract.Group{valid, other}, false})
	other.ID = "other"
	cases = append(cases, struct {
		name   string
		groups []contract.Group
		valid  bool
	}{"disjoint", []contract.Group{valid, other}, true})
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before, _ := json.Marshal(tc.groups)
			for _, validate := range []func([]contract.Group, map[string]bool) error{contract.ValidateGroupMembership, contract.ValidateGroupMembershipUnbounded} {
				err := validate(tc.groups, eligible)
				if tc.valid {
					if err != nil {
						t.Fatal(err)
					}
				} else if err != contract.ErrGroupMembership || !errors.Is(err, contract.ErrGroupMembership) {
					t.Fatalf("wrong sentinel: %v", err)
				}
			}
			after, _ := json.Marshal(tc.groups)
			if string(before) != string(after) {
				t.Fatal("validator mutated groups")
			}
			if !reflect.DeepEqual(eligible, map[string]bool{"a": true, "b": true, "false": false}) {
				t.Fatal("validator mutated eligibility")
			}
		})
	}
}

func TestGroupMembershipBounds(t *testing.T) {
	for _, field := range []string{"ID", "Label", "Reason", "Members", "Groups"} {
		t.Run(field, func(t *testing.T) {
			eligible := map[string]bool{}
			groups := []contract.Group{{ID: "g", Label: "l", Reason: "r", Members: []string{"a"}}}
			eligible["a"] = true
			switch field {
			case "ID":
				groups[0].ID = strings.Repeat("x", 256)
			case "Label":
				groups[0].Label = strings.Repeat("x", 4096)
			case "Reason":
				groups[0].Reason = strings.Repeat("x", 4096)
			case "Members":
				groups[0].Members = nil
				for i := 0; i < 100; i++ {
					id := fmt.Sprint(i)
					eligible[id] = true
					groups[0].Members = append(groups[0].Members, id)
				}
			case "Groups":
				groups = nil
				for i := 0; i < 100; i++ {
					id := fmt.Sprint(i)
					eligible[id] = true
					groups = append(groups, contract.Group{ID: id, Label: "l", Reason: "r", Members: []string{id}})
				}
			}
			if err := contract.ValidateGroupMembership(groups, eligible); err != nil {
				t.Fatalf("at bound: %v", err)
			}
			switch field {
			case "ID":
				groups[0].ID += "x"
			case "Label":
				groups[0].Label += "x"
			case "Reason":
				groups[0].Reason = strings.Repeat("x", (8<<20)+1)
			case "Members":
				eligible["extra"] = true
				groups[0].Members = append(groups[0].Members, "extra")
			case "Groups":
				eligible["extra"] = true
				groups = append(groups, contract.Group{ID: "extra", Label: "l", Reason: "r", Members: []string{"extra"}})
			}
			if err := contract.ValidateGroupMembership(groups, eligible); err != contract.ErrGroupMembership {
				t.Fatalf("bounded: %v", err)
			}
			if err := contract.ValidateGroupMembershipUnbounded(groups, eligible); err != nil {
				t.Fatalf("unbounded: %v", err)
			}
		})
	}
}

func TestGroupWireContract(t *testing.T) {
	for _, tc := range []struct {
		g    contract.Group
		want string
	}{
		{contract.Group{}, `{"id":"","label":"","reason":"","members":null}`},
		{contract.Group{ID: "g", Label: "l", Reason: "r", Members: []string{}}, `{"id":"g","label":"l","reason":"r","members":[]}`},
		{contract.Group{ID: "g", Label: "l", Reason: "r", Members: []string{"b", "a"}}, `{"id":"g","label":"l","reason":"r","members":["b","a"]}`},
	} {
		raw, err := json.Marshal(tc.g)
		if err != nil || string(raw) != tc.want {
			t.Fatalf("wire: %s, %v", raw, err)
		}
		var got contract.Group
		if err = json.Unmarshal(raw, &got); err != nil || !reflect.DeepEqual(got, tc.g) {
			t.Fatalf("roundtrip: %#v, %v", got, err)
		}
	}
}
