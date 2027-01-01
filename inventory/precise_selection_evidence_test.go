package inventory

import (
	"bytes"
	"context"
	"errors"
	"lsp-trace/census"
	reading "lsp-trace/internal/inventoryreading"
	"lsp-trace/internal/sourceobject"
	"lsp-trace/structure"
	"path/filepath"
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
	b, deps, _ := captureLifecycleBatch(t)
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
		sections := map[PacketSelection]bool{}
		for _, p := range v.Packet.Parts {
			sections[PacketSelection{Section: p.Section, MemberID: p.MemberID}] = true
		}
		if len(sections) != 5 || v.Packet.Instructions != "" {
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
		restore := captureSourceFault(t, m, "missing")
		defer restore()
		if _, e = owner.ReadContext(ctx, run, Selection{Packet: &q}); e == nil {
			t.Fatal("missing selected source accepted")
		}
	})
	t.Run("fragments-and-status", func(t *testing.T) {
		// Fragment delivery over actual committed capture bytes, not a replaced source store.
		cd, refCapture, _, _ := projectionFixture(t, projectionOptions{largeBody: true, lifecycle: true, pairedRoots: true})
		d := ReferenceDependencies{Artifacts: cd.Artifacts, Objects: cd.Objects}
		batch, err := BatchFromCensus(ctx, refCapture, d)
		if err != nil {
			t.Fatal(err)
		}
		o, _, index := startGroupFixture(t, batch, d, nil)
		r, err := o.referenceReader(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var task Task
		ids := []string{"", ""}
		for _, m := range o.state.Partition.Members {
			if m.Provenance != nil {
				if m.Provenance.Name == "a" {
					ids[0] = m.ID
				}
				if m.Provenance.Name == "b" {
					ids[1] = m.ID
				}
			}
		}
		for _, entry := range index.Index {
			sel, _ := r.groupSelector(entry.Task.Evidence)
			for _, id := range sel.Members {
				if id == ids[0] {
					task = entry.Task
				}
			}
		}
		source, err := r.member(ids[0])
		if err != nil {
			t.Fatal(err)
		}
		sourceBody, err := r.body(source)
		if err != nil {
			t.Fatal(err)
		}
		// Fixture-owned construction, not returned source or fragment metadata.
		large := []byte("func a() { /*" + strings.Repeat("λ captured bytes ", 1700) + "*/ }")
		if !bytes.Equal([]byte(sourceBody), large) {
			t.Fatal("captured large body differs from fixture literal")
		}
		if len(large) < 16000 {
			t.Fatal("fixture does not require fragmentation")
		}
		rr := *r
		ref := clone(*r.ref)
		rr.ref = &ref
		items, e := replay(o.state)
		if e != nil {
			t.Fatal(e)
		}
		for i := range ref.Members {
			m := &ref.Members[i]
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
		for _, empty := range []bool{false, true} {
			cd, ref, _, _ := projectionFixture(t, projectionOptions{selectionOnly: true, emptyRange: empty, noPlan: true})
			projected, e := census.ProjectCaptureReference(ctx, ref, cd)
			if e != nil {
				t.Fatal(e)
			}
			token := ""
			id := ""
			for _, s := range projected.Symbols.Occurrences {
				if s.Name == "a" {
					token = s.Occurrence
					id = s.Subject
					break
				}
			}
			request := structure.CaptureRequest{Mode: structure.CaptureSubjects, Occurrences: []string{token}}
			exact, run, e := StartRetained(ctx, filepath.Join(t.TempDir(), "inventory.json"), ref, &request, ReferenceDependencies{Artifacts: cd.Artifacts, Objects: cd.Objects})
			if e != nil {
				t.Fatal(e)
			}
			task := initial(exact.state)[0].Task
			view, e := exact.ReadContext(ctx, run, Selection{Packet: &PacketRequest{Task: task, Members: []string{id}, Sections: []PacketSelection{{Section: "member-info", MemberID: id}}, Page: PageRequest{Size: 1000}}})
			if e != nil {
				t.Fatal(e)
			}
			if len(view.Packet.Parts) != 2 {
				t.Fatal("exact extent selection broadened")
			}
			part := view.Packet.Parts[0]
			if empty {
				if part.Status != "EMPTY" || len(part.Content) != 0 {
					t.Fatal("available empty conflated")
				}
			} else if string(part.Content) != "a" || !bytes.Contains(view.Packet.Parts[1].Content, []byte("CAPTURE_EXACT_OCCURRENCE")) {
				t.Fatal("identifier extent expanded or provenance lost")
			}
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
