package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"testing"

	inv "lsp-trace/inventory"
)

func TestInventoryReferenceHelpValidationBoundary(t *testing.T) {
	var out, stderr bytes.Buffer
	if code := runInventory(context.Background(), []string{"--help"}, nil, &out, &stderr); code != 0 {
		t.Fatal(stderr.String())
	}
	for _, want := range []string{"not semantic replay", "source content is checked when selected", "global semantic correspondence", "ReferenceMembers", "no application byte quotas"} {
		if !strings.Contains(out.String(), want) {
			t.Fatal("missing native validation qualification", want)
		}
	}
	if strings.Contains(out.String(), "reconstruct the entire acquisition") {
		t.Fatal("obsolete reconstruction claim")
	}
}

// This peer is the ordinary controlled stdio peer, never a configured provider.
func TestInventoryReferenceCLI(t *testing.T) { inventoryReferenceCLIStorage(t, false) }

func TestInventoryReferenceSubmitCLI(t *testing.T) { inventoryReferenceCLIStorage(t, true) }

func inventoryReferenceCLIStorage(t *testing.T, submit bool) {
	t.Helper()
	dir := t.TempDir()
	workspace := filepath.Join(dir, "workspace")
	root := filepath.Join(dir, "artifacts")
	for _, p := range []string{workspace, root} {
		if err := os.Mkdir(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	// Ordinary artifact storage does not require private root/file modes.
	if err := os.Chmod(root, 0755); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(root)
	if err != nil {
		t.Fatal(err)
	}
	source := "package p\nfunc A() { B() }\nfunc B() {}\n"
	if err := os.WriteFile(filepath.Join(workspace, "main.go"), []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	configureSourceCensusPeer(t, root)
	path := filepath.Join(dir, "inventory")
	call := func(args ...string) inv.View {
		t.Helper()
		var out, stderr bytes.Buffer
		if code := runInventory(context.Background(), args, nil, &out, &stderr); code != 0 {
			t.Fatalf("reference CLI: %s", stderr.String())
		}
		var v inv.View
		if err := json.Unmarshal(out.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	var acquired, acquisitionErrors bytes.Buffer
	if code := runCensusWithDependencies([]string{workspace, path, "--down-depth", "1", "--up-depth", "1"}, &acquired, &acquisitionErrors, censusRunnerDependencies{}); code != 0 {
		t.Fatal(acquisitionErrors.String())
	}
	var v inv.View
	if err := json.Unmarshal(acquired.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(acquired.Bytes(), &fields); err != nil {
		t.Fatal(err)
	}
	if _, exists := fields["ReferencePolicies"]; exists {
		t.Fatal("canonical census emitted retired byte policies")
	}
	after, err := os.Stat(root)
	if err != nil || before.Mode() != after.Mode() {
		t.Fatal("artifact root mode changed", err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if err := os.Chmod(filepath.Join(root, entry.Name()), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.RemoveAll(workspace); err != nil {
		t.Fatal(err)
	}
	metadataPath := filepath.Join(dir, "metadata.json")
	if err := os.WriteFile(metadataPath, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	index := call("read", path, string(v.Run), metadataPath)
	if index.Next == nil {
		t.Fatal("no reference task")
	}
	selection, _ := json.Marshal(inv.Selection{Packet: &inv.PacketRequest{Task: *index.Next, Page: inv.PageRequest{Size: 100}}})
	selectionPath := filepath.Join(dir, "selection.json")
	if err := os.WriteFile(selectionPath, selection, 0600); err != nil {
		t.Fatal(err)
	}
	packet := call("read", path, string(v.Run), selectionPath)
	if packet.Packet == nil {
		t.Fatal("no reference packet")
	}
	found := false
	for _, p := range packet.Packet.Parts {
		if p.Section == "root" && strings.Contains(string(p.Content), "func ") {
			found = true
		}
	}
	if !found {
		t.Fatal("reference root missing after workspace removal")
	}
	exported := call("export-references", path, string(v.Run))
	if submit {
		// Every CLI call reopens fresh host capabilities. The original workspace
		// is already gone; neither selected reading nor submission uses a provider.
		if exported.References == nil {
			t.Fatal("configured reference export absent")
		}
		answer := inv.Answer{Description: json.RawMessage(`{"verdict":"COMPLETE","target_role":"configured storage witness","consumer_need":{"status":"UNRESOLVED","value":""},"provided_behavior":{"value":"retained source behavior","consumer_relative":false},"boundary_contribution":"controlled storage fixture","limitations":["no production qualification"]}`)}
		raw, e := json.Marshal(answer)
		if e != nil {
			t.Fatal(e)
		}
		answerPath := filepath.Join(dir, "answer.json")
		if e = os.WriteFile(answerPath, raw, 0600); e != nil {
			t.Fatal(e)
		}
		call("submit", path, string(v.Run), string(index.Next.ID), strconv.FormatUint(uint64(index.Next.Revision), 10), "controlled-author", answerPath)
		selected, e := json.Marshal(inv.Selection{Evidence: []inv.EvidenceRef{index.Next.Evidence}})
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(selectionPath, selected, 0600); e != nil {
			t.Fatal(e)
		}
		checked := call("read", path, string(v.Run), selectionPath)
		if len(checked.Items) != 1 || checked.Items[0].Candidate == nil || checked.Items[0].Reviewed != nil {
			t.Fatal("configured submit/reopen lost provisional candidate")
		}
	}
	stored, err := os.ReadFile(filepath.Join(path, "inventory.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{`"Body":`, `"Prompt":`, `"Observations":`, `"Content":`} {
		if bytes.Contains(stored, []byte(forbidden)) {
			t.Fatalf("reference state duplicates %s", forbidden)
		}
	}
	configureGlobalFixture(t, filepath.Join(t.TempDir(), "missing-store"), "")
	var out, stderr bytes.Buffer
	if code := runInventory(context.Background(), []string{"read", path, string(v.Run)}, nil, &out, &stderr); code == 0 {
		t.Fatal("reference reopen accepted missing host dependency")
	}
}
