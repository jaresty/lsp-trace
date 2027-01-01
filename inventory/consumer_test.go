package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"lsp-trace/census"
	"lsp-trace/internal/inventoryconsumer"
	"lsp-trace/internal/readablejson"
	"lsp-trace/structure"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

func TestCurrentFormatOfflineConsumer(t *testing.T) {
	cd, ref, _, _ := projectionFixture(t, projectionOptions{})
	// Derive the oracle from the retained capture, independently of the packet
	// context builder. A consistently dropped/reordered dependency must not pass.
	captured, err := structure.DeriveCapture(context.Background(), ref, cd, structure.CaptureRequest{})
	if err != nil {
		t.Fatal(err)
	}
	deps := ReferenceDependencies{Artifacts: cd.Artifacts, Objects: cd.Objects}
	b, err := BatchFromCensus(context.Background(), ref, deps)
	if err != nil {
		t.Fatal(err)
	}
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
	wantEvidence, err := census.InspectCaptureReference(context.Background(), reader.capture.Capture, census.Dependencies{Artifacts: reader.deps.Artifacts, Objects: reader.deps.Objects})
	if err != nil {
		t.Fatal(err)
	}
	wantRaw, _ := json.Marshal(wantEvidence)
	gotRaw, _ := json.Marshal(native.CaptureEvidence)
	if !bytes.Equal(wantRaw, gotRaw) || !bytes.Equal(native.Structure.Proposal, o.state.Partition.Structure) {
		t.Fatal("consumer lost exact native graph/input/math/evidence")
	}
	wantStructure, err := reader.structure(nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(native.Structure.CaptureRoots, wantStructure.CaptureRoots) || !reflect.DeepEqual(native.Structure.Communities, wantStructure.Communities) {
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
		wantContext := groupPacketContext{
			Qualification:            referenceQualification,
			RelationshipAvailability: captured.RelationshipAvailability,
			SymbolAvailability:       captured.SymbolAvailability,
		}
		for _, unit := range captured.Units {
			if slices.Contains(selected.Members, unit.From) || slices.Contains(selected.Members, unit.To) {
				wantContext.CaptureUnits = append(wantContext.CaptureUnits, unit)
			}
		}
		for _, root := range captured.Roots {
			if slices.Contains(selected.Members, root.Subject) {
				wantContext.CaptureRoots = append(wantContext.CaptureRoots, root)
			}
		}
		if len(wantContext.CaptureUnits) < 2 || len(wantContext.CaptureRoots) == 0 || len(wantContext.RelationshipAvailability) == 0 || len(wantContext.SymbolAvailability) == 0 {
			t.Fatal("dependency oracle fixture is vacuous")
		}
		decoded, err := readablejson.Restore(context.Background(), sections["dependencies/-"])
		var gotContext groupPacketContext
		if err != nil || json.Unmarshal(decoded, &gotContext) != nil || !reflect.DeepEqual(gotContext, wantContext) {
			t.Fatal("consumer lost ordered capture dependencies/roots/availability", err)
		}
		expected, _ := json.Marshal(wantContext)
		if !bytes.Equal(expected, decoded) {
			t.Fatal("consumer lost exact dependency serialization")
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
	b, deps, _ := captureLifecycleBatch(t)
	o, run, v := startGroupFixture(t, b, deps, nil)
	if v.Status != "ready" {
		t.Fatal(v.Failure)
	}
	retainedPages := map[string][]byte{} // Immutable producer outputs; only transport copies are mutated below.
	for _, mode := range []string{"truncated", "offset", "digest", "revision", "run", "reference", "detail", "membership", "implicit", "implicit-capture"} {
		t.Run(mode, func(t *testing.T) {
			_, err := inventoryconsumer.CollectStructure(context.Background(), func(raw []byte) ([]byte, error) {
				var q Selection
				if err := json.Unmarshal(raw, &q); err != nil {
					return nil, err
				}
				saved, ok := retainedPages[string(raw)]
				if !ok {
					v, e := o.ReadContext(context.Background(), run, q)
					if e != nil {
						return nil, e
					}
					saved, _ = json.Marshal(v)
					retainedPages[string(raw)] = saved
				}
				var v View
				if e := json.Unmarshal(saved, &v); e != nil {
					return nil, e
				}
				switch mode {
				case "run":
					if q.StructureRead.Page.After != "" {
						v.Run = "other"
					}
				case "reference":
					v.Structure.Capture.Bytes++
				case "detail":
					v.Structure.Detail.Bytes++
				case "membership":
					if len(v.Structure.Communities) > 0 {
						v.Structure.Communities[0].Members = []string{"invented"}
					}
				case "implicit-capture":
					v.CaptureEvidence = &census.CaptureInspection{}
				case "implicit":
					v.Structure.Proposal = json.RawMessage(`{}`)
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

func TestCurrentFormatSubjectConsumer(t *testing.T) {
	cd, ref, _, _ := projectionFixture(t, projectionOptions{noPlan: true})
	ctx := context.Background()
	projected, err := census.ProjectCaptureReference(ctx, ref, cd)
	if err != nil {
		t.Fatal(err)
	}
	token := ""
	for _, s := range projected.Symbols.Occurrences {
		if s.Name == "a" && s.Readable {
			token = s.Occurrence
			break
		}
	}
	request := structure.CaptureRequest{Mode: structure.CaptureSubjects, Occurrences: []string{token}}
	o, run, err := StartRetained(ctx, filepath.Join(t.TempDir(), "inventory.json"), ref, &request, ReferenceDependencies{Artifacts: cd.Artifacts, Objects: cd.Objects})
	if err != nil {
		t.Fatal(err)
	}
	retainedPages := map[string][]byte{}
	read := func(qraw []byte) ([]byte, error) {
		if saved, ok := retainedPages[string(qraw)]; ok {
			return saved, nil
		}
		var q Selection
		if err := json.Unmarshal(qraw, &q); err != nil {
			return nil, err
		}
		v, e := o.ReadContext(ctx, run, q)
		if e != nil {
			return nil, e
		}
		saved, e := json.Marshal(v)
		if e == nil {
			retainedPages[string(qraw)] = saved
		}
		return saved, e
	}
	raw, err := inventoryconsumer.CollectStructure(ctx, read)
	if err != nil {
		t.Fatal(err)
	}
	_, err = inventoryconsumer.CollectStructure(ctx, func(qraw []byte) ([]byte, error) {
		saved, e := read(qraw)
		if e != nil {
			return nil, e
		}
		var v View
		if e = json.Unmarshal(saved, &v); e != nil {
			return nil, e
		}
		v.Structure.Partition = digest([]byte("fabricated subject partition"))
		return json.Marshal(v)
	})
	if err == nil || err.Error() != "consumer: fabricated subject partition" {
		t.Fatal("subject partition guard", err)
	}
	var v View
	if json.Unmarshal(raw, &v) != nil || v.Structure.Partition != "" || len(v.Structure.Communities) != 0 || v.CaptureEvidence == nil {
		t.Fatal("subject consumer fabricated partition or lost evidence")
	}
	var detail structure.CaptureResult
	if json.Unmarshal(v.Structure.Proposal, &detail) != nil || detail.Numerical != nil || len(detail.Selections) != 1 || detail.Selections[0].Occurrence != token {
		t.Fatal("subject detail binding")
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
