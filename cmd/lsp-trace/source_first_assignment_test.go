package main

import (
	"bytes"
	inv "lsp-trace/inventory"
	"strings"
	"testing"
)

func TestSourceFirstAssignmentDefaults(t *testing.T) {
	args := []string{"assignment", "unused", "run", "task", "1", "evidence", "describe"}
	_, selection, err := parseInventoryAssignment(args)
	if err != nil || selection.Packet.Page.Size != 0 {
		t.Fatal("assignment did not preserve source-first native default", err)
	}
	_, explicit, err := parseInventoryAssignment(append(args, "--size", "8"))
	if err != nil || explicit.Packet.Page.Size != 8 {
		t.Fatal("explicit part count changed", err)
	}
	view := inv.View{Run: "run", Status: "ready", Packet: &inv.Packet{Task: selection.Packet.Task, Members: []string{"member"}, Parts: []inv.PacketPart{
		{Section: "instructions", Content: []byte("Selective provisional authoring is permitted.")},
		{Section: "overview", Content: []byte("one member F at selected.go")},
		{Section: "member", MemberID: "member", ContentPath: "file:///fixture/selected.go [0:0-0:12; zero-based utf-16]", Content: []byte("func F() {}")},
	}}, Page: &inv.PageInfo{Next: "next", Total: 8}}
	var out bytes.Buffer
	if err := renderInventoryAssignment(&out, selection, view); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	at := strings.Index(text, "func F() {}")
	if at < 0 || at >= 16384 || !strings.Contains(text, "file:///fixture/selected.go") {
		t.Fatal("source/locator not visible within 16KB", at)
	}
	if strings.Contains(text, "Read all record content") || strings.Contains(text, "mandatory manifest") {
		t.Fatal("exhaustive-reading instruction survived")
	}
	t.Logf("synthetic singleton renderer: bodyOffset=%d displayBytes=%d", at, out.Len())
}
