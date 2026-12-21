package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"reflect"
	"runtime"
	"strconv"

	census "lsp-trace/internal/censusacquisition"
	"path/filepath"
	"testing"

	inv "lsp-trace/inventory"
)

func TestInventoryRetainedStart(t *testing.T) {
	raw, err := os.ReadFile("testdata/inventory-grouped-native.json")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	input := filepath.Join(dir, "retained.json")
	if err = os.WriteFile(input, raw, 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "snapshot.json")
	var out, diagnostic bytes.Buffer
	if code := runInventory(context.Background(), []string{"retained-start", path, input}, nil, &out, &diagnostic); code != 0 {
		t.Fatalf("retained-start: %s", diagnostic.String())
	}
	var v inv.View
	if err = json.Unmarshal(out.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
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
	if structure.Structure == nil || !bytes.Equal(structure.Structure.Native, raw) {
		t.Fatal("original carrier lost")
	}
	after, err := os.ReadFile(input)
	if err != nil || !bytes.Equal(after, raw) {
		t.Fatal("input changed", err)
	}
}

func TestInventoryRetainedStartRejectsInvalid(t *testing.T) {
	raw, err := os.ReadFile("testdata/inventory-grouped-native.json")
	if err != nil {
		t.Fatal(err)
	}
	invalid := map[string][]byte{
		"unknown":        append([]byte(`{"unknown":true,`), raw[1:]...),
		"duplicate":      append([]byte(`{"version":"duplicate",`), raw[1:]...),
		"utf8":           append(bytes.Clone(raw), 0xff),
		"trailing":       append(bytes.Clone(raw), []byte(`{}`)...),
		"batch":          []byte(`{"Evidence":[],"Coverage":{"PlanMembers":0}}`),
		"legacy wrapper": []byte(`{"pinned_seal":{"path":"unopened"}}`),
	}
	for _, field := range []string{"scope", "result", "source"} {
		var c census.MixedCollection
		if err = json.Unmarshal(raw, &c); err != nil {
			t.Fatal(err)
		}
		switch field {
		case "scope":
			c.Discovery.Discovery.Workspace += "/other"
		case "result":
			c.Results[0].Projection = []byte(`{}`)
		case "source":
			c.Discovery.Sources[0].Supply.Content = append(c.Discovery.Sources[0].Supply.Content, 'x')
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
			var out, diagnostic bytes.Buffer
			if runInventory(t.Context(), []string{"retained-start", path, input}, nil, &out, &diagnostic) == 0 || out.Len() != 0 {
				t.Fatal("invalid accepted", out.String())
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

func TestInventoryRetainedAdmissionCancellation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "snapshot.json")
	input := "testdata/inventory-grouped-native.json"
	call := func(ctx context.Context) int {
		var out, diagnostic bytes.Buffer
		return runInventory(ctx, []string{"retained-start", path, input}, nil, &out, &diagnostic)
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

func TestInventoryRetainedOnlyConsumerLifecycle(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ordinary whole CLI retains known legacy Windows build limitation")
	}
	raw, err := os.ReadFile("testdata/inventory-grouped-native.json")
	if err != nil {
		t.Fatal(err)
	}
	var carrier census.MixedCollection
	if err = json.Unmarshal(raw, &carrier); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(carrier.Discovery.Discovery.Workspace); !os.IsNotExist(err) {
		t.Fatalf("synthetic original workspace must be unavailable: %s: %v", carrier.Discovery.Discovery.Workspace, err)
	}
	dir := t.TempDir()
	input := filepath.Join(dir, "retained.json")
	path := filepath.Join(dir, "snapshot.json")
	binary := filepath.Join(dir, "lsp-trace")
	if err = os.WriteFile(input, raw, 0600); err != nil {
		t.Fatal(err)
	}
	build := exec.Command("go", "build", "-o", binary, ".")
	build.Env = append(os.Environ(), "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local", "GOWORK=off", "GOTELEMETRY=off")
	if output, e := build.CombinedOutput(); e != nil {
		t.Fatalf("build: %v %s", e, output)
	}
	forbidden := filepath.Join(dir, "forbidden")
	if err = os.Mkdir(forbidden, 0700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(dir, "provider-called")
	for _, name := range []string{"gopls", "typescript-language-server", "dotnet", "codex", "claude", "provider"} {
		if err = os.WriteFile(filepath.Join(forbidden, name), []byte("#!/bin/sh\nprintf invoked >> '"+marker+"'\nexit 97\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	call := func(a any, args ...string) inv.View {
		t.Helper()
		cmd := exec.Command(binary, append([]string{"inventory"}, args...)...)
		cmd.Env = append(os.Environ(), "PATH="+forbidden)
		if a != nil {
			b, e := json.Marshal(a)
			if e != nil {
				t.Fatal(e)
			}
			cmd.Stdin = bytes.NewReader(b)
		}
		var out, diagnostic bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &diagnostic
		if e := cmd.Run(); e != nil {
			t.Fatalf("public CLI %v: %v %s", args, e, diagnostic.String())
		}
		var v inv.View
		if e := json.Unmarshal(out.Bytes(), &v); e != nil {
			t.Fatal(e)
		}
		return v
	}
	started := call(nil, "retained-start", path, input)
	run := string(started.Run)
	read := func(s inv.Selection) inv.View { return call(s, "read", path, run, "-") }
	submit := func(task inv.Task, a inv.Answer) inv.View {
		return call(a, "submit", path, run, string(task.ID), strconv.FormatUint(uint64(task.Revision), 10), a.Actor)
	}
	index := read(inv.Selection{Index: &inv.PageRequest{Size: 100}})
	if len(index.Index) != 2 {
		t.Fatal("assignments", len(index.Index))
	}
	// Compare to the pre-existing test-only bridge; it is not startup injection.
	_, want, e := inventoryNativeAcquire(t.Context(), raw)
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
		submit(item.Task, answer) // Exact retry remains valid after process reopen.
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
	if _, err = os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("forbidden executable invoked", err)
	}
	after, err := os.ReadFile(input)
	if err != nil || !bytes.Equal(after, raw) || inventoryDigest(after) != inventoryDigest(raw) {
		t.Fatal("input bytes changed", err)
	}
	t.Logf("ordinary CLI retained start/reopen/selected reading/rejection/correction/grouping; carrier=%s; provider counter absent; source unavailable; no semantic acceptance", inventoryDigest(raw))
}
