package inventory

import (
	"bytes"
	"context"
	"errors"
	lsp "lsp-trace/internal/graph"
	reading "lsp-trace/internal/inventoryreading"
	"lsp-trace/internal/sourceobject"
	"reflect"
	"strings"
	"testing"
)

// Local dependency fault injection, not a production hook or measurement framework.
type preciseObjects struct {
	ReferenceObjects
	deny *sourceobject.Identity
}

func (s *preciseObjects) Get(id sourceobject.Identity) (sourceobject.Object, error) {
	if s.deny != nil && id == *s.deny {
		return sourceobject.Object{}, errors.New("controlled missing dependency")
	}
	return s.ReferenceObjects.Get(id)
}

func TestPreciseSelectionEvidence(t *testing.T) {
	ctx := context.Background()
	b, deps, _ := sourceBatch(t)
	o, run, index := startGroupFixture(t, b, deps, nil)
	r, e := o.referenceReader(ctx)
	if e != nil {
		t.Fatal(e)
	}
	var task Task
	var ids []string
	for _, entry := range index.Index {
		s, e := r.groupSelector(entry.Task.Evidence)
		if e != nil {
			t.Fatal(e)
		}
		if len(s.Members) >= 2 {
			task = entry.Task
			ids = s.Members
			break
		}
	}
	if len(ids) < 2 {
		t.Fatal("fixture requires two members")
	}
	read := func(q PacketRequest) View {
		t.Helper()
		v, e := o.ReadContext(ctx, run, Selection{Packet: &q})
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	t.Run("resolved-once", func(t *testing.T) {
		var calls []PacketSelection
		selectors := []PacketSelection{{Section: "member", MemberID: ids[1]}, {Section: "member-info", MemberID: ids[0]}, {Section: "member-info", MemberID: ids[0]}}
		got, e := assembleSelectedSections([]string{ids[1], ids[0]}, selectors, func(s reading.Selection) (reading.Section, error) {
			for _, prev := range calls {
				if prev == s {
					return reading.Section{}, errors.New("duplicate resolution")
				}
			}
			calls = append(calls, s)
			return reading.Section{Section: s.Section, MemberID: s.MemberID}, nil
		})
		want := []PacketSelection{{Section: "member", MemberID: ids[1]}, {Section: "member", MemberID: ids[0]}, {Section: "member-info", MemberID: ids[0]}}
		if e != nil || len(got) != 3 || !reflect.DeepEqual(calls, want) {
			t.Fatal("resolution was not a stable union", calls, e)
		}
	})
	t.Run("requested-bytes", func(t *testing.T) {
		orientation := read(PacketRequest{Task: task, Page: PageRequest{Size: 1000}})
		q := PacketRequest{Task: task, Members: []string{ids[1]}, Sections: []PacketSelection{{Section: "root", MemberID: "-"}, {Section: "manifest", MemberID: "-"}, {Section: "dependencies", MemberID: "-"}, {Section: "member-info", MemberID: ids[1]}}, Page: PageRequest{Size: 1000}}
		v := read(q)
		if len(v.Packet.Parts) != 5 || v.Packet.Instructions != "" {
			t.Fatal("implicit content delivered")
		}
		for _, part := range v.Packet.Parts {
			found := false
			for _, original := range orientation.Packet.Parts {
				if part.Section == original.Section && part.MemberID == original.MemberID && part.Offset == original.Offset {
					found = reflect.DeepEqual(part, original)
					break
				}
			}
			if !found {
				t.Fatal("requested bytes/metadata changed", part.Section)
			}
		}
	})
	t.Run("fresh-dependency", func(t *testing.T) {
		objects := &preciseObjects{ReferenceObjects: deps.Objects}
		d := deps
		d.Objects = objects
		owner, op, e := ReopenReferenceReadContext(ctx, o.path, d)
		if e != nil {
			t.Fatal(e)
		}
		q := PacketRequest{Task: task, Members: []string{ids[0]}}
		got, e := op.ReadContext(ctx, run, Selection{Packet: &q})
		if e != nil {
			t.Fatal(e)
		}
		want, e := owner.ReadContext(ctx, run, Selection{Packet: &q})
		if e != nil || !reflect.DeepEqual(got, want) {
			t.Fatal("one-shot differs", e)
		}
		if _, e = op.ReadContext(ctx, run, Selection{Packet: &q}); !errors.Is(e, ErrInvalid) {
			t.Fatal("one-shot reused", e)
		}
		_, op, e = ReopenReferenceReadContext(ctx, o.path, d)
		if e != nil {
			t.Fatal(e)
		}
		if len(op.reader.resolved) == 0 {
			t.Fatal("no mandatory dependency")
		}
		objects.deny = &op.reader.resolved[0]
		if _, e = op.ReadContext(ctx, run, Selection{Packet: &q}); e == nil {
			t.Fatal("missing mandatory dependency accepted")
		}
		if _, e = owner.ReadContext(ctx, run, Selection{Packet: &q}); e == nil {
			t.Fatal("ordinary read skipped fresh dependency")
		}
		objects.deny = nil
		m, e := r.member(ids[0])
		if e != nil || m.Source == nil {
			t.Fatal("missing fixture source", e)
		}
		objects.deny = m.Source
		if _, e = owner.ReadContext(ctx, run, Selection{Packet: &q}); e == nil {
			t.Fatal("missing selected source accepted")
		}
	})
	t.Run("fragments-and-status", func(t *testing.T) {
		// Presentation fixture over admitted bindings; no fabricated partition is admitted.
		rr := *r
		ref := clone(*r.ref)
		rr.ref = &ref
		items, e := replay(o.state)
		if e != nil {
			t.Fatal(e)
		}
		large := []byte(strings.Repeat("λ captured bytes\n", 1700))
		obj, e := deps.Objects.Publish(large)
		if e != nil {
			t.Fatal(e)
		}
		for i := range ref.Members {
			m := &ref.Members[i]
			if m.ID == ids[0] {
				m.Source = &obj
				m.Range = lsp.Range{End: lsp.Position{Line: 1700}}
				m.RangeSource = "CONTROLLED_EXACT_RANGE"
			}
			if m.ID == ids[1] {
				m.Source = nil
				m.Status = "UNAVAILABLE"
				m.Gap = "CONTROLLED_MISSING"
			}
		}
		q := PacketRequest{Task: task, Members: []string{ids[0], ids[1]}, Sections: []PacketSelection{{Section: "member-info", MemberID: ids[1]}}, Page: PageRequest{Size: 1}}
		var body []byte
		fragments := 0
		missing := false
		gap := false
		for {
			p, page, e := packetView(o.state, clone(items), q, &rr)
			if e != nil {
				t.Fatal(e)
			}
			if p.Instructions != "" {
				t.Fatal("implicit instructions")
			}
			for _, part := range p.Parts {
				switch {
				case part.Section == "member" && part.MemberID == ids[0]:
					if part.Offset != len(body) || part.Total != len(large) || part.SHA256 != digest(large) {
						t.Fatal("fragment binding")
					}
					body = append(body, part.Content...)
					fragments++
				case part.Section == "member":
					missing = part.Status == "UNAVAILABLE" && part.Total == 0 && len(part.Content) == 0
				case part.Section == "member-info":
					gap = bytes.Contains(part.Content, []byte("CONTROLLED_MISSING"))
				}
			}
			if page.Next == "" {
				break
			}
			q.Page.After = page.Next
		}
		if fragments < 2 || !bytes.Equal(body, large) || !missing || !gap {
			t.Fatal("reassembly or status distinction lost")
		}
		ref = clone(*r.ref)
		rr.ref = &ref
		for i := range ref.Members {
			m := &ref.Members[i]
			if m.ID == ids[0] {
				m.Range = m.SelectionRange
				m.RangeSource = "SERVER_REPORTED_SELECTION_RANGE"
			}
		}
		q = PacketRequest{Task: task, Members: []string{ids[0]}, Sections: []PacketSelection{{Section: "member-info", MemberID: ids[0]}}, Page: PageRequest{Size: 1000}}
		p, _, e := packetView(o.state, clone(items), q, &rr)
		if e != nil {
			t.Fatal(e)
		}
		m, _ := rr.member(ids[0])
		object, e := deps.Objects.Get(*m.Source)
		if e != nil {
			t.Fatal(e)
		}
		want, e := referenceRange(m, object.Bytes, rr.encoding)
		if e != nil {
			t.Fatal(e)
		}
		if len(p.Parts) != 2 || string(p.Parts[0].Content) != want || !bytes.Contains(p.Parts[1].Content, []byte("SERVER_REPORTED_SELECTION_RANGE")) {
			t.Fatal("identifier capture expanded or provenance lost")
		}
		for i := range ref.Members {
			m := &ref.Members[i]
			if m.ID == ids[0] {
				m.Range.End = m.Range.Start
			}
		}
		p, _, e = packetView(o.state, clone(items), q, &rr)
		if e != nil || p.Parts[0].Status != "EMPTY" || len(p.Parts[0].Content) != 0 {
			t.Fatal("available empty conflated", e)
		}
	})
	t.Run("candidate-orientation", func(t *testing.T) {
		if _, e := fixtureSubmit(t, o, ctx, run, task.ID, task.Revision, Answer{Actor: "precise-author", Description: controlledDescription}); e != nil {
			t.Fatal(e)
		}
		current, e := replay(o.state)
		if e != nil {
			t.Fatal(e)
		}
		var review Task
		for _, entry := range current {
			if entry.Task.Evidence == task.Evidence {
				review = entry.Task
			}
		}
		selected := read(PacketRequest{Task: review, Members: []string{ids[0]}})
		if selected.Packet.Candidate == nil || selected.Packet.Instructions != "" || len(selected.Packet.Parts) != 1 || selected.Packet.Parts[0].Section != "member" {
			t.Fatal("candidate selection broadened")
		}
		var candidate []byte
		q := PacketRequest{Task: review, Page: PageRequest{Size: 1}}
		for {
			v := read(q)
			if v.Packet.Instructions == "" {
				t.Fatal("orientation lacks instructions")
			}
			for _, part := range v.Packet.Parts {
				if part.Section == "candidate" {
					candidate = append(candidate, part.Content...)
				}
			}
			if v.Page.Next == "" {
				break
			}
			q.Page.After = v.Page.Next
		}
		if !bytes.Equal(candidate, controlledDescription) || selected.Packet.Candidate.SHA256 != digest(candidate) {
			t.Fatal("candidate not exact")
		}
	})
}
