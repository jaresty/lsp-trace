package inventory

import (
	"reflect"
	"testing"
)

func TestPacketExplicitContextSelection(t *testing.T) {
	e := packetSample(t).Evidence[0]
	for _, tc := range []struct {
		name          string
		request       PacketRequest
		bodies, infos []string
	}{
		{"default", PacketRequest{}, []string{"root", "helper", "missing", "empty"}, []string{"root", "helper", "missing", "empty"}},
		{"explicit none", PacketRequest{Members: []string{}}, nil, nil},
		{"one member", PacketRequest{Members: []string{"helper"}}, []string{"helper"}, []string{"helper"}},
		{"info only", PacketRequest{Sections: []PacketSelection{{Section: "member-info", MemberID: "helper"}}}, nil, []string{"helper"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, ids, sections, err := mixedSections(e, tc.request)
			if err != nil {
				t.Fatal(err)
			}
			if root != "root" || !reflect.DeepEqual(ids, []string{"root", "helper", "missing", "empty"}) {
				t.Fatal("selection changed original membership")
			}
			var bodies, infos []string
			for _, section := range sections {
				if section.Section == "member" {
					bodies = append(bodies, section.MemberID)
				}
				if section.Section == "member-info" {
					infos = append(infos, section.MemberID)
				}
			}
			if !reflect.DeepEqual(bodies, tc.bodies) || !reflect.DeepEqual(infos, tc.infos) {
				t.Fatal("context selection ignored", bodies, infos)
			}
		})
	}
	for _, q := range []PacketRequest{
		{Members: []string{"foreign"}}, {Members: []string{"helper", "helper"}},
		{Sections: []PacketSelection{{Section: "root", MemberID: "helper"}}},
		{Sections: []PacketSelection{{Section: "member-info", MemberID: "foreign"}}},
		{Sections: []PacketSelection{{Section: "unknown", MemberID: "-"}}},
	} {
		if _, _, sections, err := mixedSections(e, q); err == nil || sections != nil {
			t.Fatal("invalid selection returned content", q, err)
		}
	}
}
