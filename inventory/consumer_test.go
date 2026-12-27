package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"lsp-trace/internal/inventoryconsumer"
	"lsp-trace/internal/readablejson"
	"reflect"
	"testing"
)

func TestCurrentFormatOfflineConsumer(t *testing.T) {
	b, deps, _ := sourceBatch(t)
	o, run, start := startGroupFixture(t, b, deps, nil)
	if start.Status != "ready" {
		t.Fatal(start.Failure)
	}
	read := func(raw []byte) ([]byte, error) {
		var q Selection
		if err := json.Unmarshal(raw, &q); err != nil {
			return nil, err
		}
		v, err := o.ReadContext(context.Background(), run, q)
		if err != nil {
			return nil, err
		}
		return json.Marshal(v)
	}
	collected, err := inventoryconsumer.CollectStructure(context.Background(), read)
	if err != nil {
		t.Fatal(err)
	}
	var native View
	if err = json.Unmarshal(collected, &native); err != nil {
		t.Fatal(err)
	}
	reader, err := o.referenceReader(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	wantEvidence, err := reader.evidence.View()
	if err != nil {
		t.Fatal(err)
	}
	wantRaw, _ := json.Marshal(wantEvidence)
	gotRaw, _ := json.Marshal(native.ReferenceEvidence)
	if !bytes.Equal(wantRaw, gotRaw) || !bytes.Equal(native.Structure.Proposal, o.state.Partition.Structure) {
		t.Fatal("consumer lost exact native graph/input/math/evidence")
	}
	wantStructure, err := reader.structure(nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(native.Structure.Roots, wantStructure.Roots) || !reflect.DeepEqual(native.Structure.Communities, wantStructure.Communities) {
		t.Fatal("consumer lost actual root/community correspondence")
	}
	task := start.Index[0].Task
	checkPacket := func(task Task) *Packet {
		t.Helper()
		packet, parts := readWholePacket(t, o, run, task)
		sections := map[string][]byte{}
		for _, part := range parts {
			key := part.Section + "/" + part.MemberID
			if part.Offset != len(sections[key]) {
				t.Fatal("packet offset")
			}
			sections[key] = append(sections[key], part.Content...)
		}
		for _, part := range parts {
			raw := sections[part.Section+"/"+part.MemberID]
			if len(raw) != part.Total || digest(raw) != part.SHA256 {
				t.Fatal("packet exact bytes")
			}
		}
		selected, err := reader.groupSelector(task.Evidence)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(packet.Members, selected.Members) || !reflect.DeepEqual(packet.Roots, selected.Roots) {
			t.Fatal("packet membership changed")
		}
		roots := []ReferenceMember{}
		for _, id := range selected.Roots {
			m, err := reader.member(id)
			if err != nil {
				t.Fatal(err)
			}
			roots = append(roots, m)
		}
		rootRaw, err := readablejson.Restore(context.Background(), sections["root/-"])
		expectedRoots, _ := json.Marshal(roots)
		if err != nil || !bytes.Equal(rootRaw, expectedRoots) {
			t.Fatal("root metadata changed", err)
		}
		wantContext, err := reader.groupContext(selected)
		if err != nil {
			t.Fatal(err)
		}
		expected, _ := json.Marshal(wantContext)
		decoded, err := readablejson.Restore(context.Background(), sections["dependencies/-"])
		if err != nil || !bytes.Equal(expected, decoded) {
			t.Fatal("consumer lost scoped occurrences/facets/endpoints", err)
		}
		manifestRaw, err := readablejson.Restore(context.Background(), sections["manifest/-"])
		if err != nil {
			t.Fatal(err)
		}
		var manifest struct {
			Selector           ReferenceTask
			SharedReading      Selection
			SharedReadingScope string
		}
		if json.Unmarshal(manifestRaw, &manifest) != nil || !reflect.DeepEqual(manifest.Selector, selected) || !manifest.SharedReading.Structure || manifest.SharedReadingScope != groupSharedReadingScope {
			t.Fatal("manifest selection/reading scope")
		}
		for _, id := range packet.Members {
			m, err := reader.member(id)
			if err != nil {
				t.Fatal(err)
			}
			body, err := reader.body(m)
			if err != nil || !bytes.Equal([]byte(body), sections["member/"+id]) {
				t.Fatal("body changed", err)
			}
			raw, err := readablejson.Restore(context.Background(), sections["member-info/"+id])
			if err != nil {
				t.Fatal(err)
			}
			expected, _ := json.Marshal(m)
			if !bytes.Equal(raw, expected) {
				t.Fatal("member identity changed")
			}
		}
		if task.Kind == "review" && !bytes.Equal(sections["candidate/"], controlledDescription) {
			t.Fatal("candidate changed")
		}
		return packet
	}
	checkPacket(task)
	if _, err = fixtureSubmit(t, o, context.Background(), run, task.ID, task.Revision, Answer{Actor: "controlled-consumer-author", Description: controlledDescription}); err != nil {
		t.Fatal(err)
	}
	items, err := replay(o.state)
	if err != nil {
		t.Fatal(err)
	}
	var review Item
	for _, item := range items {
		if item.Task.Evidence == task.Evidence {
			review = item
		}
	}
	packet := checkPacket(review.Task)
	if _, err = fixtureSubmit(t, o, context.Background(), run, review.Task.ID, review.Task.Revision, Answer{Actor: "controlled-consumer-reviewer", Review: &Decision{Candidate: packet.Candidate.ID, Approve: true, Reason: "Controlled exact consumer protocol only"}}); err != nil {
		t.Fatal(err)
	}
	if _, err = ReopenReferenceContext(context.Background(), o.path, deps); err != nil {
		t.Fatal(err)
	}
}

func TestCurrentFormatConsumerRefusesBrokenPages(t *testing.T) {
	b, deps, _ := sourceBatch(t)
	o, run, v := startGroupFixture(t, b, deps, nil)
	if v.Status != "ready" {
		t.Fatal(v.Failure)
	}
	for _, mode := range []string{"truncated", "offset", "digest", "revision"} {
		t.Run(mode, func(t *testing.T) {
			_, err := inventoryconsumer.CollectStructure(context.Background(), func(raw []byte) ([]byte, error) {
				var q Selection
				if err := json.Unmarshal(raw, &q); err != nil {
					return nil, err
				}
				v, err := o.ReadContext(context.Background(), run, q)
				if err != nil {
					return nil, err
				}
				switch mode {
				case "truncated":
					v.Page.Next = ""
				case "offset":
					if len(v.Structure.Parts) > 0 {
						v.Structure.Parts[0].Offset++
					}
				case "digest":
					if len(v.Structure.Parts) > 0 {
						v.Structure.Parts[0].SHA256 = digest([]byte("other"))
					}
				case "revision":
					if q.StructureRead.Page.After != "" {
						v.Page.Revision = digest([]byte("changed"))
					}
				}
				return json.Marshal(v)
			})
			if err == nil {
				t.Fatal("broken current pages accepted")
			}
		})
	}
}

func TestCompactGroupIndexRevision(t *testing.T) {
	b, deps, _ := sourceBatch(t)
	o, run, v := startGroupFixture(t, b, deps, nil)
	if v.Status != "ready" {
		t.Fatal(v.Failure)
	}
	for _, entry := range v.Index[:2] {
		task := entry.Task
		if _, err := fixtureSubmit(t, o, context.Background(), run, task.ID, task.Revision, Answer{Actor: "author", Description: controlledDescription}); err != nil {
			t.Fatal(err)
		}
		items, _ := replay(o.state)
		for _, item := range items {
			if item.Task.Evidence == task.Evidence {
				if _, err := fixtureSubmit(t, o, context.Background(), run, item.Task.ID, item.Task.Revision, Answer{Actor: "reviewer", Review: &Decision{Candidate: item.Candidate.ID, Approve: true, Reason: "controlled"}}); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	first, err := o.ReadContext(context.Background(), run, Selection{GroupIndex: &PageRequest{Size: 1}})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(persistedSnapshot(o.state))
	if first.Page.Revision != digest(raw) || first.Page.Next == "" {
		t.Fatal("group index did not bind compact current snapshot")
	}
	_, groups, err := replayWithGroups(o.state)
	if err != nil {
		t.Fatal(err)
	}
	all, _, err := groupIndexView(o.state, groups, PageRequest{Size: 100})
	if err != nil {
		t.Fatal(err)
	}
	second, err := o.ReadContext(context.Background(), run, Selection{GroupIndex: &PageRequest{After: first.Page.Next}})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(append(first.GroupIndex.Rows, second.GroupIndex.Rows...), all.Rows) {
		t.Fatal("row meaning changed")
	}
	items, _ := replay(o.state)
	// Another pending description transition invalidates the global cursor.
	task := items[2].Task
	if _, err := fixtureSubmit(t, o, context.Background(), run, task.ID, task.Revision, Answer{Actor: "correction", Description: controlledDescription}); err != nil {
		t.Fatal(err)
	}
	if _, err := o.ReadContext(context.Background(), run, Selection{GroupIndex: &PageRequest{After: first.Page.Next}}); !errors.Is(err, ErrStale) {
		t.Fatal("group-index stale cursor accepted", err)
	}
}
