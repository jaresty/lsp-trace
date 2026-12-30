package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func TestPreciseSelection(t *testing.T) {
	ctx := context.Background()
	b, deps, _ := captureLifecycleBatch(t)
	o, run, index := startGroupFixture(t, b, deps, nil)
	r, err := o.referenceReader(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var task Task
	var ids []string
	for _, entry := range index.Index {
		native, e := r.groupSelector(entry.Task.Evidence)
		if e != nil {
			t.Fatal(e)
		}
		if len(native.Members) >= 2 {
			task, ids = entry.Task, native.Members
			break
		}
	}
	if len(ids) < 2 {
		t.Fatal("fixture needs two members")
	}
	read := func(q PacketRequest) View {
		t.Helper()
		v, e := o.ReadContext(ctx, run, Selection{Packet: &q})
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	orientation := read(PacketRequest{Task: task, Page: PageRequest{Size: 1000}})
	t.Run("presence", func(t *testing.T) {
		for _, form := range []string{`{}`, `{"Members":null,"Sections":null}`, `{"Members":[]}`, `{"Sections":[]}`, `{"Members":[],"Sections":[]}`} {
			var q PacketRequest
			if e := json.Unmarshal([]byte(form), &q); e != nil {
				t.Fatal(e)
			}
			q.Task = task
			q.Page.Size = 1000
			raw, _ := json.Marshal(q)
			var rt PacketRequest
			if e := json.Unmarshal(raw, &rt); e != nil {
				t.Fatal(e)
			}
			if !reflect.DeepEqual(q, rt) {
				t.Fatal("JSON loses selector presence")
			}
			v := read(rt)
			explicit := q.Members != nil || q.Sections != nil
			if explicit {
				if len(v.Packet.Parts) != 0 || v.Packet.Instructions != "" {
					t.Fatal("empty selector broadened")
				}
			} else if !reflect.DeepEqual(v.Packet, orientation.Packet) || !reflect.DeepEqual(v.Page, orientation.Page) {
				t.Fatal("null differs from omitted")
			}
		}
	})
	t.Run("union-and-cursor", func(t *testing.T) {
		q := PacketRequest{Task: task, Page: PageRequest{Size: 1}, Members: []string{ids[1], ids[0]}, Sections: []PacketSelection{{Section: "member", MemberID: ids[1]}, {Section: "member-info", MemberID: ids[0]}, {Section: "member-info", MemberID: ids[0]}}}
		first := read(q)
		if first.Page.Total != 3 || first.Page.Next == "" || first.Packet.Parts[0].MemberID != ids[1] {
			t.Fatal("stable dedup/order failed")
		}
		next := q
		next.Page.After = first.Page.Next
		second := read(next)
		if second.Packet.Parts[0].MemberID != ids[0] {
			t.Fatal("wrong continuation")
		}
		defaultSize := q
		defaultSize.Page.Size = 0
		if got := read(defaultSize); len(got.Packet.Parts) != 2 {
			t.Fatal("selected default is not two parts")
		}
		for _, kind := range []string{"reorder", "remove-duplicate", "empty-members-to-nil", "empty-sections-to-nil"} {
			changed := q
			switch kind {
			case "reorder":
				changed.Members = []string{ids[0], ids[1]}
			case "remove-duplicate":
				changed.Sections = changed.Sections[:2]
			case "empty-members-to-nil":
				changed.Members = []string{}
				changed.Sections = []PacketSelection{{Section: "member", MemberID: ids[0]}, {Section: "member", MemberID: ids[1]}}
				v := read(changed)
				changed.Page.After = v.Page.Next
				changed.Members = nil
			case "empty-sections-to-nil":
				changed.Sections = []PacketSelection{}
				v := read(changed)
				changed.Page.After = v.Page.Next
				changed.Sections = nil
			}
			if kind == "reorder" || kind == "remove-duplicate" {
				changed.Page.After = first.Page.Next
			}
			_, e := o.ReadContext(ctx, run, Selection{Packet: &changed})
			if !errors.Is(e, ErrStale) {
				t.Fatalf("%s cursor accepted: %v", kind, e)
			}
		}
	})
	t.Run("validation", func(t *testing.T) {
		for _, s := range []PacketSelection{{Section: "instructions", MemberID: "-"}, {Section: "review-instructions", MemberID: "-"}, {Section: "candidate", MemberID: "-"}, {Section: "overview", MemberID: "-"}, {Section: "relationships", MemberID: "-"}, {Section: "manifest", MemberID: ""}, {Section: "root", MemberID: ids[0]}, {Section: "member", MemberID: ""}, {Section: "member-info", MemberID: "unknown"}} {
			bad := PacketRequest{Task: task, Members: []string{ids[0]}, Sections: []PacketSelection{s}}
			if _, e := o.ReadContext(ctx, run, Selection{Packet: &bad}); !errors.Is(e, ErrInvalid) {
				t.Fatalf("invalid mixed selector accepted %v: %v", s, e)
			}
		}
		duplicate := PacketRequest{Task: task, Members: []string{ids[0], ids[0]}}
		if _, e := o.ReadContext(ctx, run, Selection{Packet: &duplicate}); !errors.Is(e, ErrInvalid) {
			t.Fatal("duplicate Members accepted", e)
		}
	})
}
