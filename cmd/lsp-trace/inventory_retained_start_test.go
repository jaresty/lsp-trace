package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"reflect"
	"strings"

	"lsp-trace/internal/acquisition/provider"
	"path/filepath"
	"testing"

	inv "lsp-trace/inventory"
)

func TestInventoryRetiredStartupCommandsRefused(t *testing.T) {
	for _, command := range []string{"retained-start", "source-start"} {
		t.Run(command, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "must-not-exist")
			var out, diagnostic bytes.Buffer
			if runInventory(t.Context(), []string{command, path, "unopened-input.json"}, nil, &out, &diagnostic) == 0 || out.Len() != 0 || !strings.Contains(diagnostic.String(), "unsupported inventory command") {
				t.Fatal("retired startup did not fail before input/store effects", diagnostic.String())
			}
			if _, err := os.Lstat(path); !os.IsNotExist(err) {
				t.Fatal("retired startup created state", err)
			}
		})
	}
}

func TestInventoryRetainedLibraryStart(t *testing.T) {
	raw, err := os.ReadFile("testdata/inventory-provider-record.json")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	input := filepath.Join(dir, "retained.json")
	if err = os.WriteFile(input, raw, 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "snapshot.json")
	// This test compares the existing retained library's exact provider record,
	// not a public startup command (canonical CLI uses source references).
	v := inventoryNativeFixture(t, path)
	if v.Run == "" || v.Status != "ready" {
		t.Fatalf("not ready: %+v", v)
	}
	persisted, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var saved struct{ State struct{ Origin string } }
	if err := json.Unmarshal(persisted, &saved); err != nil || saved.State.Origin != "retained-start" {
		t.Fatalf("persisted origin: got %q, want retained-start (%v)", saved.State.Origin, err)
	}
	owner, err := inv.Reopen(path)
	if err != nil {
		t.Fatal(err)
	}
	structure, err := owner.Read(v.Run, inv.Selection{Structure: true})
	if err != nil {
		t.Fatal(err)
	}
	var original provider.Record
	if err := json.Unmarshal(raw, &original); err != nil {
		t.Fatal(err)
	}
	if structure.Structure == nil || structure.Source == nil || !reflect.DeepEqual(*structure.Source, original) {
		t.Fatal("original provider observations lost")
	}
	after, err := os.ReadFile(input)
	if err != nil || !bytes.Equal(after, raw) {
		t.Fatal("input changed", err)
	}
}

func TestInventoryRetainedLibraryRejectsInvalid(t *testing.T) {
	raw, err := os.ReadFile("testdata/inventory-provider-record.json")
	if err != nil {
		t.Fatal(err)
	}
	invalid := map[string][]byte{
		"unknown":        append([]byte(`{"unknown":true,`), raw[1:]...),
		"duplicate":      append([]byte(`{"Version":1,`), raw[1:]...),
		"utf8":           append(bytes.Clone(raw), 0xff),
		"trailing":       append(bytes.Clone(raw), []byte(`{}`)...),
		"batch":          []byte(`{"Evidence":[],"Coverage":{"PlanMembers":0}}`),
		"legacy wrapper": []byte(`{"pinned_seal":{"path":"unopened"}}`),
	}
	old, err := os.ReadFile("testdata/inventory-grouped-native.json")
	if err != nil {
		t.Fatal(err)
	}
	invalid["retired collection"] = old
	for _, field := range []string{"scope", "result", "source", "completion", "traversal"} {
		var c provider.Record
		if err = json.Unmarshal(raw, &c); err != nil {
			t.Fatal(err)
		}
		switch field {
		case "scope":
			c.Scope.Workspace += "/other"
		case "result":
			c.Observations[0].Result = []byte(`{}`)
		case "source":
			c.Sources[0].Content = append(c.Sources[0].Content, 'x')
		case "completion", "traversal":
			policy := []byte(`"completion_policy":"CENSUS_EVIDENCE_V1",`)
			if field == "traversal" {
				policy = []byte(`"root_traversal_policy":"CENSUS_FRONTIERS_V1",`)
			}
			if bytes.Count(c.Execution, policy) != 1 || bytes.Count(c.Inputs.Request, policy) != 1 {
				t.Fatal("policy removal fixture ineffective")
			}
			c.Execution = bytes.Replace(c.Execution, policy, nil, 1)
			c.Inputs.Request = bytes.Replace(c.Inputs.Request, policy, nil, 1)
		}
		b, e := json.Marshal(c)
		if e != nil {
			t.Fatal(e)
		}
		invalid[field] = append(b, '\n')
	}
	for name, bad := range invalid {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			input := filepath.Join(dir, "input.json")
			path := filepath.Join(dir, "snapshot.json")
			if e := os.WriteFile(input, bad, 0600); e != nil {
				t.Fatal(e)
			}
			if _, _, err := inv.RetainedBatch(t.Context(), bad); err == nil {
				t.Fatal("invalid provider record accepted")
			}
			if after, err := os.ReadFile(input); err != nil || !bytes.Equal(after, bad) {
				t.Fatal("invalid input changed", err)
			}
			if _, e := os.Stat(path); !os.IsNotExist(e) {
				t.Fatal("invalid input created snapshot", e)
			}
			if _, e := os.Stat(path + ".inventory-writer"); !os.IsNotExist(e) {
				t.Fatal("guard leaked", e)
			}
		})
	}
}

func TestInventoryCanonicalAdmissionCancellation(t *testing.T) {
	workspace := t.TempDir()
	if err := os.WriteFile(filepath.Join(workspace, "main.go"), []byte("package p\nfunc A() { B() }\nfunc B() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	configureSourceCensusPeer(t, t.TempDir())
	directory := filepath.Join(t.TempDir(), "inventory")
	if err := os.Mkdir(directory, 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, "inventory.json")
	config := inventorySourceConfig{Workspace: workspace, Roots: []string{"."}, DownDepth: 1, UpDepth: 1, Command: os.Args[0], Args: []string{"-test.run=^TestInventorySourcePeer$"}, Env: []string{"INVENTORY_SOURCE_PEER=1"}}
	call := func(ctx context.Context) int {
		var out, diagnostic bytes.Buffer
		return runCensusDirectory(ctx, directory, config, &out, &diagnostic)
	}
	_, release, err := inventoryAdmit(path)
	if err != nil {
		t.Fatal(err)
	}
	if call(t.Context()) == 0 {
		t.Fatal("writer conflict admitted")
	}
	if err = release(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(directory); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if call(ctx) == 0 {
		t.Fatal("canceled caller admitted")
	}
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("canceled startup wrote snapshot", err)
	}
	if call(t.Context()) != 0 {
		t.Fatal("valid startup failed")
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if call(t.Context()) == 0 {
		t.Fatal("overwrite admitted")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("existing snapshot changed", err)
	}
}

// This independently executed fixture inspects exact candidate and root bytes.
// Its lexical choice is intentionally controlled, not a semantic-quality claim.
func TestInventoryRetainedReviewerProcess(t *testing.T) {
	if os.Getenv("INVENTORY_RETAINED_REVIEWER") != "1" {
		return
	}
	var input groupedReviewInput
	if json.NewDecoder(os.Stdin).Decode(&input) != nil || input.Packet == nil || input.Packet.Candidate == nil || input.Packet.Candidate.ID != input.Candidate.ID || input.Candidate.Author == fmt.Sprintf("pid:%d", os.Getpid()) {
		os.Exit(20)
	}
	var candidate []byte
	root := false
	for _, p := range input.Packet.Parts {
		if p.Section == "candidate" {
			candidate = append(candidate, p.Content...)
		}
		if p.Section == "root" && len(p.Content) > 0 {
			root = true
		}
		if p.Section == "instructions" {
			os.Exit(21)
		}
	}
	if !root || !bytes.Equal(candidate, input.Candidate.Description) {
		os.Exit(22)
	}
	approve := !bytes.Contains(candidate, []byte("first draft"))
	if json.NewEncoder(os.Stdout).Encode(inv.Decision{Candidate: input.Candidate.ID, Approve: approve, Reason: "controlled exact-byte review; first draft requires correction"}) != nil {
		os.Exit(23)
	}
	os.Exit(0)
}

func retainedProcessReview(t *testing.T, candidate inv.Candidate, packet *inv.Packet) inv.Answer {
	t.Helper()
	raw, err := json.Marshal(groupedReviewInput{Candidate: candidate, Packet: packet})
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestInventoryRetainedReviewerProcess$")
	cmd.Env = append(os.Environ(), "INVENTORY_RETAINED_REVIEWER=1")
	cmd.Stdin = bytes.NewReader(raw)
	var out, diagnostic bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &diagnostic
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	actor := fmt.Sprintf("pid:%d", cmd.Process.Pid)
	if err = cmd.Wait(); err != nil {
		t.Fatal(err, diagnostic.String())
	}
	var d inv.Decision
	if err = json.Unmarshal(out.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	return inv.Answer{Actor: actor, Review: &d}
}

func TestInventoryRetainedLibraryConsumerLifecycle(t *testing.T) {
	raw, err := os.ReadFile("testdata/inventory-provider-record.json")
	if err != nil {
		t.Fatal(err)
	}
	var carrier provider.Record
	if err = json.Unmarshal(raw, &carrier); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(carrier.Scope.Workspace); !os.IsNotExist(err) {
		t.Fatalf("synthetic original workspace must be unavailable: %s: %v", carrier.Scope.Workspace, err)
	}
	dir := t.TempDir()
	input := filepath.Join(dir, "retained.json")
	path := filepath.Join(dir, "snapshot.json")
	if err = os.WriteFile(input, raw, 0600); err != nil {
		t.Fatal(err)
	}
	// Retained provider-record correspondence is a library contract. Reopen
	// before every operation; reviewer subprocesses still inspect exact bytes.
	started := inventoryNativeFixture(t, path)
	read := func(s inv.Selection) inv.View {
		t.Helper()
		owner, err := inv.Reopen(path)
		if err != nil {
			t.Fatal(err)
		}
		v, err := owner.Read(started.Run, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	submit := func(task inv.Task, a inv.Answer) {
		t.Helper()
		owner, err := inv.Reopen(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := owner.Submit(t.Context(), started.Run, task.ID, task.Revision, a); err != nil {
			t.Fatal(err)
		}
	}
	index := read(inv.Selection{Index: &inv.PageRequest{Size: 100}})
	if len(index.Index) != 2 {
		t.Fatal("assignments", len(index.Index))
	}
	// The shared current projection is the oracle, not a second retained adapter.
	want, e := inv.SourceBatch(t.Context(), carrier)
	if e != nil {
		t.Fatal(e)
	}
	structure := read(inv.Selection{Structure: true})
	var compact bytes.Buffer
	if structure.Structure == nil {
		t.Fatal("missing structure")
	}
	if err = json.Compact(&compact, structure.Structure.Proposal); err != nil {
		t.Fatal(err)
	}
	structure.Structure.Proposal = compact.Bytes()
	if !reflect.DeepEqual(structure.Structure, want.Structure) {
		t.Fatal("carrier structural projection drift")
	}
	var reviewed []string
	var descriptions []inv.ReviewedDescription
	for i, entry := range index.Index {
		item := read(inv.Selection{Evidence: []inv.EvidenceRef{entry.Evidence}}).Items[0]
		if !reflect.DeepEqual(item.Evidence, want.Evidence[i]) {
			t.Fatal("original evidence drift")
		}
		packet := func(task inv.Task) *inv.Packet {
			q := inv.PacketRequest{Task: task, Members: []string{item.Evidence.Unit.InputID}, Page: inv.PageRequest{Size: 1}}
			var all *inv.Packet
			for {
				v := read(inv.Selection{Packet: &q})
				if all == nil {
					all = v.Packet
				} else {
					all.Parts = append(all.Parts, v.Packet.Parts...)
				}
				q.Page.After = v.Page.Next
				if q.Page.After == "" {
					break
				}
			}
			var root, member []byte
			for _, p := range all.Parts {
				if p.Section == "root" {
					root = append(root, p.Content...)
				}
				if p.Section == "member" {
					member = append(member, p.Content...)
				}
			}
			if !bytes.Equal(root, []byte(item.Evidence.Unit.Body)) || !bytes.Equal(member, []byte(item.Evidence.Unit.Body)) {
				t.Fatal("selected original source bytes drift")
			}
			return all
		}
		packet(item.Task)
		original := []byte(" {\n\"verdict\":\"COMPLETE\",\"target_role\":\"first draft\",\"consumer_need\":{\"status\":\"UNRESOLVED\",\"value\":\"\"},\"provided_behavior\":{\"value\":\"synthetic function\",\"consumer_relative\":false},\"boundary_contribution\":\"controlled fixture\",\"limitations\":[\"not semantic acceptance\"]}\n")
		answer := inv.Answer{Actor: fmt.Sprintf("pid:%d", os.Getpid()), Description: original}
		submit(item.Task, answer)
		submit(item.Task, answer) // Exact retry remains valid after library reopen.
		item = read(inv.Selection{Evidence: []inv.EvidenceRef{entry.Evidence}}).Items[0]
		review := retainedProcessReview(t, *item.Candidate, packet(item.Task))
		if review.Review.Approve {
			t.Fatal("expected independent rejection")
		}
		rejected := item.Candidate.ID
		submit(item.Task, review)
		rejection := read(inv.Selection{Rejection: &entry.Evidence})
		if rejection.Rejection == nil || rejection.Rejection.Candidate.ID != rejected || !bytes.Equal(rejection.Rejection.Candidate.Description, original) {
			t.Fatal("rejection bytes lost")
		}
		item = read(inv.Selection{Evidence: []inv.EvidenceRef{entry.Evidence}}).Items[0]
		corrected := bytes.Replace(original, []byte("first draft"), []byte("corrected declaration"), 1)
		submit(item.Task, inv.Answer{Actor: answer.Actor, Description: corrected})
		item = read(inv.Selection{Evidence: []inv.EvidenceRef{entry.Evidence}}).Items[0]
		review = retainedProcessReview(t, *item.Candidate, packet(item.Task))
		if !review.Review.Approve || review.Review.Candidate == rejected {
			t.Fatal("correction binding")
		}
		submit(item.Task, review)
		item = read(inv.Selection{Evidence: []inv.EvidenceRef{entry.Evidence}}).Items[0]
		if item.Reviewed == nil || !bytes.Equal(item.Reviewed.Description, corrected) {
			t.Fatal("reviewed bytes lost")
		}
		reviewed = append(reviewed, item.Reviewed.ID)
		descriptions = append(descriptions, inv.ReviewedDescription{Candidate: item.Reviewed.ID, Description: corrected})
	}
	grouping := read(inv.Selection{Grouping: true})
	proposal, _ := json.Marshal(inv.GroupProposal{Groups: []inv.Group{{ID: "controlled", Label: "Synthetic declarations", Reason: "protocol witness only", Members: reviewed}}, RejectionConditions: []string{"unsupported meaning"}, Uncertainty: "no semantic quality claim"})
	submit(grouping.Grouping.Task, inv.Answer{Actor: fmt.Sprintf("pid:%d", os.Getpid()), Grouping: proposal})
	grouping = read(inv.Selection{Grouping: true})
	submit(grouping.Grouping.Task, groupedProcessReview(t, groupedReviewInput{Candidate: *grouping.Grouping.Candidate, Descriptions: descriptions}))
	grouping = read(inv.Selection{Grouping: true})
	if len(grouping.Grouping.Groups) != 1 || len(grouping.Grouping.Groups[0].Descriptions) != 2 {
		t.Fatal("grouped content missing")
	}
	after, err := os.ReadFile(input)
	if err != nil || !bytes.Equal(after, raw) || inventoryDigest(after) != inventoryDigest(raw) {
		t.Fatal("input bytes changed", err)
	}
	t.Logf("retained library start/reopen/selected reading/rejection/correction/grouping; carrier=%s; source unavailable; exact provider record retained; no semantic acceptance", inventoryDigest(raw))
}
