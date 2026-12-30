package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/readablejson"
	"lsp-trace/internal/sourceobject"
	"os"
	"testing"
)

func TestStructureAbsentProposalWire(t *testing.T) {
	view := clone(View{Structure: &StructuralEvidence{Kind: "communities"}})
	if len(view.Structure.Proposal) != 0 {
		t.Fatalf("absent proposal became %q", view.Structure.Proposal)
	}
	raw, err := json.Marshal(view.Structure)
	if err != nil || bytes.Contains(raw, []byte(`"Proposal"`)) {
		t.Fatalf("absent proposal on wire: %s %v", raw, err)
	}
	populated := json.RawMessage(`{"actual":"evidence"}`)
	retained := clone(StructuralEvidence{Proposal: populated})
	if !bytes.Equal(retained.Proposal, populated) {
		t.Fatal("populated proposal lost")
	}
}

func TestCompactPartitionStorageAndReading(t *testing.T) {
	b, deps, _ := captureLifecycleBatch(t)
	o, run, v := startGroupFixture(t, b, deps, nil)
	if v.Status != "ready" {
		t.Fatal(v.Failure)
	}
	raw, err := os.ReadFile(o.path)
	if err != nil {
		t.Fatal(err)
	}
	var disk envelope
	if json.Unmarshal(raw, &disk) != nil {
		t.Fatal("snapshot JSON")
	}
	if disk.State.Version != 6 || disk.State.Partition.Detail == nil || len(disk.State.Partition.Structure) != 0 {
		t.Fatal("snapshot embeds full detail")
	}
	restored, err := resolvePartition(context.Background(), disk.State.Partition, deps)
	if err != nil || !bytes.Equal(restored, o.state.Partition.Structure) {
		t.Fatal("detail reconstruction", err)
	}
	t.Logf("snapshot=%d originalStructure=%d detail=%d", len(raw), len(restored), disk.State.Partition.Detail.Bytes)
	reopened, err := ReopenReferenceContext(context.Background(), o.path, deps)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"communities", "roots", "members"} {
		q := StructureRequest{Kind: kind, Page: PageRequest{Size: 2}}
		count := 0
		ids := map[string]bool{}
		for {
			view, err := reopened.ReadContext(context.Background(), run, Selection{StructureRead: &q})
			if err != nil {
				t.Fatal(err)
			}
			if view.ReferenceEvidence != nil || view.Source != nil || len(view.Structure.Proposal) != 0 || len(view.ReferenceGlobalDependencies) != 0 {
				t.Fatalf("implicit full evidence: Proposal=%q ReferenceEvidence=%t Source=%t GlobalDependencies=%d", view.Structure.Proposal, view.ReferenceEvidence != nil, view.Source != nil, len(view.ReferenceGlobalDependencies))
			}
			if len(view.Structure.Communities)+len(view.Structure.CaptureRoots)+len(view.Structure.Members) > 2 {
				t.Fatal("unbounded rows")
			}
			for _, c := range view.Structure.Communities {
				if ids[c.ID] {
					t.Fatal("duplicate community")
				}
				ids[c.ID] = true
				count++
			}
			count += len(view.Structure.CaptureRoots) + len(view.Structure.Members)
			if view.Page.Next == "" {
				if count != view.Page.Total {
					t.Fatal("lost rows")
				}
				break
			}
			q.Page.After = view.Page.Next
		}
		want := map[string]int{"communities": len(o.state.Partition.Communities), "roots": len(o.state.Partition.CaptureRoots), "members": len(o.state.Partition.Members)}[kind]
		if count != want {
			t.Fatal("not actual partition", kind, count, want)
		}
	}
	for _, community := range o.state.Partition.Communities {
		q := StructureRequest{Kind: "members", Community: community.ID, Page: PageRequest{Size: 1}}
		seen := map[string]bool{}
		for {
			view, err := reopened.ReadContext(context.Background(), run, Selection{StructureRead: &q})
			if err != nil {
				t.Fatal(err)
			}
			for _, member := range view.Structure.Members {
				if seen[member.ID] {
					t.Fatal("duplicate selected member")
				}
				seen[member.ID] = true
			}
			if view.Page.Next == "" {
				break
			}
			q.Page.After = view.Page.Next
		}
		if len(seen) != len(community.Members) {
			t.Fatal("community member count changed")
		}
		for _, id := range community.Members {
			if !seen[id] {
				t.Fatal("community selector lost actual member")
			}
		}
	}
	for _, q := range []StructureRequest{{Kind: "members", Community: "unknown"}, {Kind: "detail", Community: o.state.Partition.Communities[0].ID}, {Kind: "invented"}} {
		if _, err := reopened.ReadContext(context.Background(), run, Selection{StructureRead: &q}); !errors.Is(err, ErrInvalid) {
			t.Fatal("invalid Structure selector accepted", err)
		}
	}
	first, err := reopened.ReadContext(context.Background(), run, Selection{StructureRead: &StructureRequest{Kind: "members", Page: PageRequest{Size: 1}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.ReadContext(context.Background(), run, Selection{StructureRead: &StructureRequest{Kind: "roots", Page: PageRequest{After: first.Page.Next}}}); !errors.Is(err, ErrStale) {
		t.Fatal("cross-selector cursor", err)
	}
	var detail []byte
	q := StructureRequest{Kind: "detail", Page: PageRequest{Size: 3}}
	for {
		view, err := reopened.ReadContext(context.Background(), run, Selection{StructureRead: &q})
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range view.Structure.Parts {
			if p.Offset != len(detail) {
				t.Fatal("part offset")
			}
			detail = append(detail, p.Content...)
		}
		if view.Page.Next == "" {
			break
		}
		q.Page.After = view.Page.Next
	}
	stored, err := publication.ReadObjectExactContext(context.Background(), deps.Artifacts, partitionDetailPrefix, *o.state.Partition.Detail)
	if err != nil || !bytes.Equal(detail, stored) {
		t.Fatal("explicit detail lost bytes", err)
	}
	reader, err := o.referenceReader(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	task := v.Index[0].Task
	selector, err := reader.groupSelector(task.Evidence)
	if err != nil {
		t.Fatal(err)
	}
	original, err := reader.groupContext(selector)
	if err != nil {
		t.Fatal(err)
	}
	originalBytes, _ := json.Marshal(original)
	if reader.capture == nil {
		t.Fatal("admitted document not retained within operation")
	}
	fallback := &referenceReader{ctx: context.Background(), partition: reader.partition, capture: reader.capture}
	baselineContext, err := fallback.groupContext(selector)
	if err != nil {
		t.Fatal(err)
	}
	baselineBytes, _ := json.Marshal(baselineContext)
	if !bytes.Equal(originalBytes, baselineBytes) {
		t.Fatal("same-operation reuse changed context selection")
	}
	_, _, _, sections, err := reader.sections(Evidence{Ref: task.Evidence}, PacketRequest{Task: task})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, section := range sections {
		if section.Section == "dependencies" {
			found = true
			decoded, err := readablejson.Restore(context.Background(), section.Content)
			if err != nil || !bytes.Equal(decoded, originalBytes) {
				t.Fatal("selected dependency reconstruction", err)
			}
			t.Logf("dependencies original=%d readable=%d", len(originalBytes), len(section.Content))
		}
	}
	if !found {
		t.Fatal("dependencies omitted")
	}
}

type changingSelectedObjects struct {
	ReferenceObjects
	blocked sourceobject.Identity
	deny    bool
}

func (s *changingSelectedObjects) Get(id sourceobject.Identity) (sourceobject.Object, error) {
	if s.deny && id == s.blocked {
		return sourceobject.Object{}, errors.New("controlled selected source unavailable")
	}
	return s.ReferenceObjects.Get(id)
}

func TestCompactFreshMandatorySourceValidation(t *testing.T) {
	b, deps, _ := captureLifecycleBatch(t)
	objects := &changingSelectedObjects{ReferenceObjects: deps.Objects}
	deps.Objects = objects
	o, run, view := startGroupFixture(t, b, deps, nil)
	if view.Status != "ready" {
		t.Fatal(view.Failure)
	}
	var selected Task
	var contextMember ReferenceMember
	for _, task := range o.state.Partition.Tasks {
		root := map[string]bool{}
		for _, id := range task.Roots {
			root[id] = true
		}
		for _, id := range task.Members {
			if root[id] {
				continue
			}
			for _, m := range o.state.Partition.Members {
				if m.ID == id && m.Source != nil {
					objects.blocked = *m.Source
					contextMember = m
					for _, entry := range view.Index {
						if entry.Evidence == task.Ref {
							selected = entry.Task
						}
					}
				}
			}
		}
	}
	if selected.ID == "" {
		t.Fatal("fixture lacks mandatory non-root source")
	}
	_, parts := readWholePacket(t, o, run, selected)
	bodies := map[string][]byte{}
	for _, part := range parts {
		if part.Section == "member" {
			bodies[part.MemberID] = append(bodies[part.MemberID], part.Content...)
		}
	}
	reader, err := o.referenceReader(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for id, delivered := range bodies {
		member, err := reader.member(id)
		if err != nil {
			t.Fatal(err)
		}
		body, err := reader.body(member)
		if err != nil || !bytes.Equal(delivered, []byte(body)) {
			t.Fatal("source body bytes changed", err)
		}
	}
	if _, err := fixtureAssignment(t, o, run, selected.ID, "author"); err != nil {
		t.Fatal(err)
	}
	before, _ := json.Marshal(o.state)
	restore := captureSourceFault(t, contextMember, "missing")
	defer restore()
	if _, err := fixtureSubmit(t, o, context.Background(), run, selected.ID, selected.Revision, Answer{Actor: "author", Description: controlledDescription}); err == nil {
		t.Fatal("cached reading authorized missing mandatory non-root source")
	}
	after, _ := json.Marshal(o.state)
	if !bytes.Equal(before, after) {
		t.Fatal("refused submission mutated state")
	}
	restore()
	if _, err := fixtureSubmit(t, o, context.Background(), run, selected.ID, selected.Revision, Answer{Actor: "author", Description: controlledDescription}); err != nil {
		t.Fatal(err)
	}
	items, err := replay(o.state)
	if err != nil {
		t.Fatal(err)
	}
	var review Item
	for _, item := range items {
		if item.Task.Evidence == selected.Evidence {
			review = item
		}
	}
	restore = captureSourceFault(t, contextMember, "missing")
	if _, err := fixtureSubmit(t, o, context.Background(), run, review.Task.ID, review.Task.Revision, Answer{Actor: "independent-reviewer", Review: &Decision{Candidate: review.Candidate.ID, Approve: true, Reason: "Controlled protocol only"}}); err == nil {
		t.Fatal("review reused stale mandatory-source validation")
	}
}

func TestCompactPartitionDetailRefusal(t *testing.T) {
	b, deps, _ := sourceBatch(t)
	o, _, v := startGroupFixture(t, b, deps, nil)
	if v.Status != "ready" {
		t.Fatal(v.Failure)
	}
	for _, mode := range []string{"digest", "length", "missing", "structure-digest"} {
		t.Run(mode, func(t *testing.T) {
			p := clone(*o.state.Partition)
			switch mode {
			case "digest":
				p.Detail.ID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
			case "length":
				p.Detail.Bytes++
			case "missing":
				p.Detail = nil
			case "structure-digest":
				p.StructureSHA256 = digest([]byte("other"))
			}
			if _, err := resolvePartition(context.Background(), &p, deps); err == nil {
				t.Fatal("corrupt detail admitted")
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := resolvePartition(ctx, o.state.Partition, deps); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation", err)
	}
}
