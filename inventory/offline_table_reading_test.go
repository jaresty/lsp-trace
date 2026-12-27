package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	reading "lsp-trace/internal/inventoryreading"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/readablejson"
	"lsp-trace/internal/sourceobject"
)

// This helper never constructs/reopens an Owner or changes a saved format. It
// qualifies the exact historical selector through existing checked object/range
// readers; current-format admission remains a separate, deliberately unmet gate.
func qualifyCompleteOfflineReading(t *testing.T, base, out string, state snapshot, manifestRaw, dependencies []byte, read func(string) []byte) {
	t.Helper()
	storePath := os.Getenv("LSP_TRACE_OFFLINE_OBJECTS")
	if storePath == "" {
		t.Fatal("complete offline qualification requires explicit LSP_TRACE_OFFLINE_OBJECTS read-only root")
	}
	root, err := publication.OpenRoot(storePath)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	objects, err := sourceobject.NewUnbounded(root)
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Selector ReferenceTask
		Members  []json.RawMessage
		Roots    []ReferenceMember
	}
	if err := json.Unmarshal(manifestRaw, &manifest); err != nil {
		t.Fatal(err)
	}
	ref := clone(state.Batch.Reference)
	ref.Tasks, ref.Members = clone(state.Partition.Tasks), clone(state.Partition.Members)
	reader := &referenceReader{ctx: context.Background(), ref: ref, partition: state.Partition, encoding: ref.Context.PositionEncoding, deps: ReferenceDependencies{Artifacts: root, Objects: objects}, objects: map[sourceobject.Identity][]byte{}}
	rootRaw := read("semantic/first-author/root.bin")
	if len(rootRaw) != 23289 || digest(rootRaw) != "sha256:d4c0eea9138459ef96ef9daf843dd07c3983269e04dc475d7bf701db3b60ceef" {
		t.Fatal("saved root binding")
	}
	var savedRoots []ReferenceMember
	if json.Unmarshal(rootRaw, &savedRoots) != nil || !reflect.DeepEqual(savedRoots, manifest.Roots) || len(savedRoots) != len(manifest.Selector.Roots) {
		t.Fatal("saved root descriptor correspondence")
	}
	for i, id := range manifest.Selector.Roots {
		member, err := reader.member(id)
		if err != nil || !reflect.DeepEqual(member, savedRoots[i]) {
			t.Fatal("selected root order", err)
		}
	}
	info := map[string][]byte{}
	for _, raw := range manifest.Members {
		var member ReferenceMember
		if err := json.Unmarshal(raw, &member); err != nil {
			t.Fatal(err)
		}
		actual, err := reader.member(member.ID)
		if err != nil || !reflect.DeepEqual(actual, member) || info[member.ID] != nil {
			t.Fatal("saved member descriptor correspondence", member.ID, err)
		}
		info[member.ID] = raw
	}
	if len(info) != len(manifest.Selector.Members) {
		t.Fatal("saved member denominator")
	}
	instructions := read("semantic/first-author/page-001-part-0.bin")
	if len(instructions) != 1214 || digest(instructions) != "sha256:ba3430b48303d8364e593ece5ad57b1337fb6e6440d6d9372df1b459ff529a57" {
		t.Fatal("saved instructions binding")
	}
	var saved struct {
		Task Task `json:"task"`
		Page PageInfo
	}
	if json.Unmarshal(read("semantic/first-author/page-001-metadata.json"), &saved) != nil || saved.Task.Evidence != manifest.Selector.Ref || saved.Page.Total != 657 {
		t.Fatal("saved task/part denominator")
	}
	originals, err := reading.Assemble(manifest.Selector.Members, nil, func(sel reading.Selection) (reading.Section, error) {
		section := reading.Section{Section: sel.Section, MemberID: sel.MemberID, Status: "COMPLETE", ContentPath: "retained offline selector/" + sel.Section}
		switch sel.Section {
		case "root":
			section.Content = rootRaw
		case "manifest":
			section.Content = manifestRaw
		case "dependencies":
			section.Content = dependencies
		case "member-info":
			section.Content = info[sel.MemberID]
		case "member":
			member, err := reader.member(sel.MemberID)
			if err != nil {
				return section, err
			}
			body, err := reader.body(member)
			if err != nil {
				return section, err
			}
			section.Content = []byte(body)
			if member.Source == nil {
				section.Status = "UNAVAILABLE"
			} else if body == "" {
				section.Status = "EMPTY"
			}
		}
		return section, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	originals = append([]reading.Section{{Section: "instructions", Status: "COMPLETE", Content: instructions}}, originals...)
	type sectionIndex struct {
		Section, MemberID, Status, OriginalSHA256, ReadingSHA256 string
		OriginalBytes, ReadingBytes, Lines, OriginalParts, Parts int
	}
	type partIndex struct {
		File string
		Part PacketPart
	}
	index := struct {
		ObjectStore                                                                                                             string
		Qualification, Base, SnapshotSHA256, ManifestSHA256, PartitionSHA256, Format, ReadingFormat                             string
		Task                                                                                                                    Task
		Selector                                                                                                                ReferenceTask
		Sections                                                                                                                []sectionIndex
		Parts                                                                                                                   []partIndex
		Members, AvailableBodies, UnavailableBodies, BodyBytes, OriginalBytes, ReadingBytes, Lines, OriginalParts, ReadingParts int
	}{Qualification: "COMPLETE_OFFLINE_BYTE_QUALIFICATION_ONLY; saved format 3 is not admitted by current Owner; no migration, semantic authorship, acceptance or capacity claim", Base: base, ObjectStore: storePath, SnapshotSHA256: digest(read("inventory/inventory.json")), ManifestSHA256: digest(manifestRaw), PartitionSHA256: digest(state.Partition.Structure), Format: readablejson.Format, ReadingFormat: readablejson.ReadingFormat, Task: saved.Task, Selector: manifest.Selector, Members: len(manifest.Selector.Members)}
	write := func(name string, raw []byte) {
		t.Helper()
		if out != "" {
			if err := os.WriteFile(filepath.Join(out, name), raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	var windows []string
	windowKinds := map[string]bool{}
	for _, section := range originals {
		original := section.Content
		if section.Section != "member" && section.Section != "instructions" {
			compact, err := readablejson.Build(context.Background(), original)
			if err != nil {
				t.Fatal(section.Section, err)
			}
			section.Content, section.Records, err = readablejson.Reading(context.Background(), compact)
			if err != nil {
				t.Fatal(err)
			}
			restored, err := readablejson.Restore(context.Background(), section.Content)
			if err != nil || !bytes.Equal(restored, original) {
				t.Fatal("complete original reconstruction", section.Section, err)
			}
		}
		if section.Section == "member" {
			index.BodyBytes += len(original)
			if section.Status == "UNAVAILABLE" {
				index.UnavailableBodies++
			} else {
				index.AvailableBodies++
			}
			if !bytes.Equal(section.Content, original) {
				t.Fatal("body changed")
			}
		}
		oldParts, err := reading.Split(original, 16384, 1000)
		if err != nil {
			t.Fatal(err)
		}
		parts, err := reading.SplitRecords(section.Content, section.Records, 16384, 1000)
		if err != nil {
			t.Fatal(err)
		}
		lines := bytes.Count(section.Content, []byte{'\n'})
		if len(section.Content) > 0 && section.Content[len(section.Content)-1] != '\n' {
			lines++
		}
		row := sectionIndex{section.Section, section.MemberID, section.Status, digest(original), digest(section.Content), len(original), len(section.Content), lines, len(oldParts), len(parts)}
		index.Sections = append(index.Sections, row)
		index.OriginalBytes += len(original)
		index.ReadingBytes += len(section.Content)
		index.Lines += lines
		index.OriginalParts += len(oldParts)
		index.ReadingParts += len(parts)
		offset := 0
		var joined []byte
		for partNumber, chunk := range parts {
			part := PacketPart{Section: section.Section, MemberID: section.MemberID, ContentPath: section.ContentPath, Status: section.Status, SHA256: digest(section.Content), Offset: offset, Total: len(section.Content), Content: chunk, Records: readablejson.RecordsForPart(section.Records, offset, len(chunk))}
			file := fmt.Sprintf("part-%04d.bin", len(index.Parts)+1)
			write(file, chunk)
			descriptor := part
			descriptor.Content = nil
			index.Parts = append(index.Parts, partIndex{file, descriptor})
			// Representative known-source windows only, explicitly not live Owner pages.
			kind := ""
			if !windowKinds[section.Section] && (section.Section == "root" || section.Section == "dependencies" || section.Section == "member") {
				kind = section.Section
			}
			if section.Section == "member" && partNumber == 0 && bytes.Contains(chunk, []byte{'\n'}) && !windowKinds["member-multiline"] {
				kind = "member-multiline"
			}
			if section.Section == "dependencies" && partNumber == len(parts)/2 {
				kind = "dependencies-middle"
			}
			if kind != "" && !windowKinds[kind] {
				windowKinds[kind] = true
				name := "window-" + kind + ".json"
				windows = append(windows, name)
				view := View{Run: state.Run, Status: "OFFLINE_BYTE_QUALIFICATION_NOT_ADMITTED", Packet: &Packet{Task: saved.Task, Evidence: manifest.Selector.Ref, Roots: manifest.Selector.Roots, Members: manifest.Selector.Members, Version: readablejson.Format, Coverage: index.Qualification + "; this window contains only the named part, not complete semantic reading; reading-index.json enumerates every mandatory part", Parts: []PacketPart{part}}, Page: &PageInfo{Revision: digest(manifestRaw), Total: len(parts)}}
				raw, _ := json.MarshalIndent(view, "", "  ")
				write(name, raw)
			}
			joined = append(joined, chunk...)
			offset += len(chunk)
		}
		if !bytes.Equal(joined, section.Content) {
			t.Fatal("complete part reconstruction")
		}
	}
	if index.AvailableBodies+index.UnavailableBodies != index.Members || len(index.Sections) != 4+2*index.Members || index.OriginalParts != saved.Page.Total {
		t.Fatalf("complete mandatory denominator mismatch: members=%d bodies=%d/%d sections=%d originalParts=%d saved=%d", index.Members, index.AvailableBodies, index.UnavailableBodies, len(index.Sections), index.OriginalParts, saved.Page.Total)
	}
	// Re-read resolved immutable objects through the same checked store, bypassing
	// the operation-local reader map. No Publish or workspace resolver is used.
	for id, before := range reader.objects {
		after, err := objects.Get(id)
		if err != nil || !bytes.Equal(before, after.Bytes) {
			t.Fatal("retained source object changed", id, err)
		}
	}
	encoded, _ := json.MarshalIndent(index, "", "  ")
	write("reading-index.json", encoded)
	names, _ := json.MarshalIndent(windows, "", "  ")
	write("render-selections.json", names)
	t.Logf("COMPLETE sections=%d members=%d availableBodies=%d unavailableBodies=%d bodyBytes=%d originalBytes=%d readingBytes=%d lines=%d originalParts=%d readingParts=%d indexSHA256=%s", len(index.Sections), index.Members, index.AvailableBodies, index.UnavailableBodies, index.BodyBytes, index.OriginalBytes, index.ReadingBytes, index.Lines, index.OriginalParts, index.ReadingParts, digest(encoded))
}
