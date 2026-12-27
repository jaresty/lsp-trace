package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	reading "lsp-trace/internal/inventoryreading"
	"lsp-trace/internal/readablejson"
	inv "lsp-trace/inventory"
)

func TestTableAssignmentRows(t *testing.T) {
	raw, _ := json.Marshal([]struct{ Role, Body string }{{"first", "visible prose"}, {"oversized", strings.Repeat("日本語", 8000)}, {"last", "visible final"}})
	compact, err := readablejson.Build(context.Background(), raw)
	if err != nil {
		t.Fatal(err)
	}
	formatted, records, err := readablejson.Reading(context.Background(), compact)
	if err != nil {
		t.Fatal(err)
	}
	chunks, err := reading.SplitRecords(formatted, records, 16384, 1000)
	if err != nil {
		t.Fatal(err)
	}
	task := inv.Task{ID: "task", Evidence: "evidence", Revision: 1, Kind: "describe"}
	selection := inv.Selection{Packet: &inv.PacketRequest{Task: task}}
	offset := 0
	var joined []byte
	sawBefore, sawAfter := false, false
	for _, chunk := range chunks {
		part := inv.PacketPart{Section: "dependencies", Offset: offset, Total: len(formatted), Content: chunk, Records: readablejson.RecordsForPart(records, offset, len(chunk))}
		view := inv.View{Packet: &inv.Packet{Task: task, Parts: []inv.PacketPart{part}}, Page: &inv.PageInfo{Total: len(chunks)}}
		var output bytes.Buffer
		if err := renderInventoryAssignment(&output, selection, view); err != nil {
			t.Fatal(err)
		}
		text := output.String()
		if !strings.Contains(text, "Record: Path=") || !strings.Contains(text, "Schema=") || !strings.Contains(text, "schema columns in complete section") {
			t.Fatal("P2 missing record/schema surface")
		}
		sawBefore = sawBefore || strings.Contains(text, "ContinuesBefore=true")
		sawAfter = sawAfter || strings.Contains(text, "ContinuesAfter=true")
		if !strings.Contains(text, inventoryBrowseBody(string(chunk))) {
			t.Fatal("display omitted bytes")
		}
		joined = append(joined, chunk...)
		offset += len(chunk)
	}
	if !sawBefore || !sawAfter || !bytes.Equal(joined, formatted) {
		t.Fatal("continuation or bytes lost")
	}
	// Context labels use the same terminal-safe quoting as source identifiers.
	view := inv.View{Packet: &inv.Packet{Task: task, Parts: []inv.PacketPart{{Content: []byte("line\n\t\x1b[31m"), Records: []readablejson.Record{{Path: "/data/\x1b[31m", Schema: 0, End: 100}}}}}, Page: &inv.PageInfo{}}
	var output bytes.Buffer
	if err := renderInventoryAssignment(&output, selection, view); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(output.Bytes(), []byte{0x1b}) || !bytes.Contains(output.Bytes(), []byte("line\n\t")) {
		t.Fatal("terminal escaping changed")
	}
}

func TestAssignmentEconomicalMetadata(t *testing.T) {
	task := inv.Task{ID: "task", Evidence: "evidence", Revision: 1, Kind: "describe"}
	selection := inv.Selection{Packet: &inv.PacketRequest{Task: task}}
	part := inv.PacketPart{Section: "dependencies", Content: []byte(strings.Repeat("all dictionary schemas rows remain visible\n日本語\t\x1b[31m", 5))}
	for i := 0; i < 205; i++ {
		part.Records = append(part.Records, readablejson.Record{Path: fmt.Sprintf("/dictionary/%d", i), Schema: -1, Start: i, End: i + 1})
	}
	// Complete records are presentation metadata, not content to repeat. Boundary
	// records still explain continuation; the original JSON View remains complete.
	part.Total = 1000
	part.Records = append(part.Records, readablejson.Record{Path: "/data", Schema: -1, End: 1000})
	view := inv.View{Packet: &inv.Packet{Task: task, Roots: []string{"root-context"}, Parts: []inv.PacketPart{part}}, Page: &inv.PageInfo{Total: 2, Next: "next"}}
	for i := 0; i < 104; i++ {
		view.Packet.Members = append(view.Packet.Members, fmt.Sprintf("member-%d", i))
	}
	before, _ := json.Marshal(view)
	var output bytes.Buffer
	if err := renderInventoryAssignment(&output, selection, view); err != nil {
		t.Fatal(err)
	}
	after, _ := json.Marshal(view)
	text := output.String()
	if !bytes.Equal(before, after) {
		t.Fatal("JSON view mutated")
	}
	if strings.Contains(text, "Member: ") || strings.Contains(text, "Record: Path=\"/dictionary/") {
		t.Fatal("repeated complete metadata")
	}
	for _, want := range []string{"root-context", "Members: 104", "Packet.Parts[].Records", "manifest", "presentation aids", "ContinuesAfter=true", inventoryBrowseBody(string(part.Content))} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q", want)
		}
	}
	if bytes.Contains(output.Bytes(), []byte{0x1b}) {
		t.Fatal("raw terminal control")
	}
	if output.Len() >= 50000 {
		t.Fatal("synthetic ordinary display budget", output.Len())
	}

	// Escaping can exceed 50KB at one native part: retain everything and disclose
	// the deterministic file-first bounded-display fallback, never truncate.
	view.Packet.Parts = []inv.PacketPart{{Section: "member", Content: []byte(strings.Repeat("\x1b", 16384))}}
	output.Reset()
	if err := renderInventoryAssignment(&output, selection, view); err != nil {
		t.Fatal(err)
	}
	if output.Len() <= 50000 || !strings.Contains(output.String(), inventoryBrowseBody(string(view.Packet.Parts[0].Content))) {
		t.Fatal("escape expansion lost")
	}
	if !strings.Contains(output.String(), "save the complete output to a file") {
		t.Fatal("missing overflow fallback")
	}
	path := filepath.Join(t.TempDir(), "escape-expanded.rendered.txt")
	if dir := os.Getenv("LSP_TRACE_OFFLINE_OUTPUT"); dir != "" {
		path = filepath.Join(dir, "escape-expanded.rendered.txt")
	}
	if err := os.WriteFile(path, output.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	retained, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(retained, output.Bytes()) {
		t.Fatal("file-first display lost bytes", err)
	}
	t.Logf("escape-expanded actual renderer: contentBytes=%d displayBytes=%d (file-first fallback required)", len(view.Packet.Parts[0].Content), output.Len())
}

// Render only named offline qualification windows, not an admitted old Owner.
func TestOfflineTableAssignmentWindows(t *testing.T) {
	dir := os.Getenv("LSP_TRACE_OFFLINE_OUTPUT")
	if dir == "" {
		t.Skip("optional offline output absent")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "render-selections.json"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	if err := json.Unmarshal(raw, &names); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		var view inv.View
		if err := json.Unmarshal(raw, &view); err != nil || view.Packet == nil {
			t.Fatal("offline window", err)
		}
		var out bytes.Buffer
		selection := inv.Selection{Packet: &inv.PacketRequest{Task: view.Packet.Task}}
		if err := renderInventoryAssignment(&out, selection, view); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name+".rendered.txt"), out.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		contentBytes := 0
		for _, part := range view.Packet.Parts {
			contentBytes += len(part.Content)
			if !bytes.Contains(out.Bytes(), []byte(inventoryBrowseBody(string(part.Content)))) {
				t.Fatal("offline display omitted part content", name)
			}
		}
		t.Logf("actual assignment renderer: %s parts=%d contentBytes=%d displayBytes=%d (offline byte qualification; not Owner admission or authorship)", name, len(view.Packet.Parts), contentBytes, out.Len())
		if len(view.Packet.Parts) != 1 || out.Len() >= 50000 {
			t.Fatal("named one-part window exceeds measured display budget", name, out.Len())
		}
	}
}
