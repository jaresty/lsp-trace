package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestSourceFirstPresentation(t *testing.T) {
	b, deps, _ := sourceBatch(t)
	o, run, v := startGroupFixture(t, b, deps, nil)
	reader, err := o.referenceReader(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	task := v.Index[0].Task
	items, err := replay(o.state)
	if err != nil {
		t.Fatal(err)
	}
	const oldFormat = "sha256:6b4e032e1bb886bf70a898dcaf773a326e86a1750cd6852ccd31596b879fc413"
	if groupFormatID() == oldFormat {
		t.Fatal("capture format reused legacy acquisition formatter")
	}
	t.Logf("acquisition format pin: %s", groupFormatID())
	t.Run("default-source-page", func(t *testing.T) {
		// A singleton presentation fixture uses the admitted retained source, without
		// changing persisted partition membership or exercising admission on a fake partition.
		r := *reader
		ref := clone(*reader.ref)
		for i := range ref.Tasks {
			if ref.Tasks[i].Ref == task.Evidence {
				// Member hashes include temporary source paths; the first member
				// may be context.go. Select the known root, not hash order.
				ref.Tasks[i].Roots = ref.Tasks[i].Roots[:1]
				ref.Tasks[i].Members = append([]string(nil), ref.Tasks[i].Roots...)
			}
		}
		r.ref = &ref
		p, page, err := packetView(o.state, items, PacketRequest{Task: task}, &r)
		if err != nil {
			t.Fatal(err)
		}
		if p.Presentation != "root-first-packet-only-v4" {
			t.Fatal("presentation revision not exposed")
		}
		var joined []byte
		body := false
		for _, part := range p.Parts {
			joined = append(joined, part.Content...)
			if part.Section == "member" {
				body = len(part.Content) > 0 && strings.Contains(part.ContentPath, "selected.go")
			}
			if part.Section == "dependencies" || part.Section == "manifest" {
				t.Error("default page delivered detailed metadata before continuation")
			}
		}
		if !body || len(joined) > 16384 || page.Next == "" {
			t.Errorf("source-first singleton: body=%t contentBytes=%d next=%t", body, len(joined), page.Next != "")
		}
		t.Logf("singleton first page: contentBytes=%d parts=%d bodyWithPath=%t", len(joined), len(p.Parts), body)
	})
	t.Run("selective-instructions", func(t *testing.T) {
		p, parts := readWholePacket(t, o, run, task)
		active := p.Coverage + "\n" + p.Delivery
		for _, part := range parts {
			if part.Section == "instructions" || part.Section == "overview" {
				active += string(part.Content)
			}
		}
		if !strings.Contains(active, "Selective") || !strings.Contains(active, "COMPLETE does not mean") {
			t.Error("selective provisional authoring permission missing")
		}
		for _, forbidden := range []string{"Read every selected", "read every dictionary", "Read all selected parts"} {
			if strings.Contains(active, forbidden) {
				t.Errorf("contradictory active instruction: %s", forbidden)
			}
		}
	})
	t.Run("old-cursor-refused", func(t *testing.T) {
		raw, _ := json.Marshal(persistedSnapshot(o.state))
		selection, _ := json.Marshal(struct {
			Task     Task
			Members  []string
			Sections []PacketSelection
		}{task, nil, nil})
		for _, presentation := range []string{"", "\x00source-first-invariants-v2", "\x00root-first-handoff-v3"} {
			oldRevision := digest(append(append(raw, selection...), []byte(presentation)...))
			_, _, err := packetView(o.state, items, PacketRequest{Task: task, Page: PageRequest{After: "packet/" + oldRevision + "/1"}}, reader)
			if !errors.Is(err, ErrStale) {
				t.Errorf("old presentation %q cursor accepted: %v", presentation, err)
			}
		}
	})
	t.Run("missing-source-honesty", func(t *testing.T) {
		// Exercise presentation of an unavailable retained binding, not admission of
		// a fabricated partition. The production admission/validation path is unchanged.
		r := *reader
		ref := clone(*reader.ref)
		selector, err := r.groupSelector(task.Evidence)
		if err != nil {
			t.Fatal(err)
		}
		missing := selector.Members[len(selector.Members)-1]
		for i := range ref.Members {
			if ref.Members[i].ID == missing {
				ref.Members[i].Source = nil
				ref.Members[i].Status = "UNAVAILABLE"
				ref.Members[i].Gap = "CONTROLLED_MISSING"
			}
		}
		r.ref = &ref
		_, _, _, sections, err := r.sections(items[0].Evidence, PacketRequest{Task: task})
		if err != nil {
			t.Fatal(err)
		}
		found, disclosed := false, false
		for _, section := range sections {
			if section.Section == "member" && section.MemberID == missing {
				found = section.Status == "UNAVAILABLE" && len(section.Content) == 0 && strings.Contains(section.ContentPath, ".go")
			}
			if section.Section == "overview" {
				disclosed = bytes.Contains(section.Content, []byte("CONTROLLED_MISSING"))
			}
		}
		if !found || !disclosed {
			t.Fatal("missing source became empty/available or lost its reason")
		}
	})
	t.Run("capture-format-six-reopens-unchanged", func(t *testing.T) {
		before, err := os.ReadFile(o.path)
		if err != nil {
			t.Fatal(err)
		}
		reopened, err := ReopenReferenceContext(context.Background(), o.path, deps)
		if err != nil {
			t.Fatal(err)
		}
		if reopened.state.Version != 6 || effectiveReference(reopened.state).Format != groupFormatID() {
			t.Fatal("capture format-6 binding changed")
		}
		if _, err = reopened.ReadContext(context.Background(), run, Selection{Packet: &PacketRequest{Task: task}}); err != nil {
			t.Fatal(err)
		}
		after, err := os.ReadFile(o.path)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatal("presentation rewrote snapshot", err)
		}
	})
	t.Run("review-exact-candidate-first", func(t *testing.T) {
		if _, err := fixtureSubmit(t, o, context.Background(), run, task.ID, task.Revision, Answer{Actor: "fixture-author", Description: controlledDescription}); err != nil {
			t.Fatal(err)
		}
		current, err := replay(o.state)
		if err != nil {
			t.Fatal(err)
		}
		p, _, err := packetView(o.state, current, PacketRequest{Task: current[0].Task}, reader)
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Parts) != 4 || p.Parts[0].Section != "review-instructions" || p.Parts[1].Section != "candidate" || !bytes.Equal(p.Parts[1].Content, controlledDescription) || p.Parts[2].Section != "overview" || p.Parts[3].Section != "member" {
			t.Fatal("exact candidate not delivered before source/context")
		}
		if p.RejectionReading != nil || !strings.Contains(p.Delivery, "independently spot-review") {
			t.Fatal("review isolation/spot-review instruction lost")
		}
	})
}
