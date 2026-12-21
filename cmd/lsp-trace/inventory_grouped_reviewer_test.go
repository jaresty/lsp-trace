package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"testing"

	inv "lsp-trace/inventory"
)

type groupedReviewInput struct {
	Candidate    inv.Candidate
	Packet       *inv.Packet
	Descriptions []inv.ReviewedDescription
}

// Controlled separate execution: this establishes delivery/identity mechanics,
// not independent model judgment or stakeholder acceptance.
func TestInventoryGroupedReviewerProcess(t *testing.T) {
	if os.Getenv("INVENTORY_GROUP_REVIEWER") != "1" {
		return
	}
	var input groupedReviewInput
	if json.NewDecoder(os.Stdin).Decode(&input) != nil || input.Candidate.ID == "" || !json.Valid(input.Candidate.Description) || input.Candidate.Author == fmt.Sprintf("pid:%d", os.Getpid()) {
		os.Exit(2)
	}
	if input.Packet != nil {
		p := input.Packet
		if p.Task.Kind != "review" || p.Candidate == nil || p.Candidate.ID != input.Candidate.ID {
			os.Exit(3)
		}
		var candidate []byte
		root := false
		for _, part := range p.Parts {
			if part.Section == "candidate" {
				candidate = append(candidate, part.Content...)
			}
			if part.Section == "root" && len(part.Content) > 0 {
				root = true
			}
			if part.Section == "instructions" {
				os.Exit(4)
			}
		}
		if !root || !bytes.Equal(candidate, input.Candidate.Description) {
			os.Exit(5)
		}
	} else {
		var proposal inv.GroupProposal
		if json.Unmarshal(input.Candidate.Description, &proposal) != nil || len(proposal.Groups) == 0 {
			os.Exit(6)
		}
		ids := map[string]bool{}
		for _, d := range input.Descriptions {
			if !json.Valid(d.Description) {
				os.Exit(7)
			}
			ids[d.Candidate] = true
		}
		for _, g := range proposal.Groups {
			for _, id := range g.Members {
				if !ids[id] {
					os.Exit(8)
				}
			}
		}
	}
	if json.NewEncoder(os.Stdout).Encode(inv.Decision{Candidate: input.Candidate.ID, Approve: true, Reason: "separate controlled process inspected exact candidate and supplied claim-critical material; protocol-only"}) != nil {
		os.Exit(9)
	}
	os.Exit(0)
}
func groupedProcessReview(t *testing.T, input groupedReviewInput) inv.Answer {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestInventoryGroupedReviewerProcess$")
	cmd.Env = append(os.Environ(), "INVENTORY_GROUP_REVIEWER=1")
	cmd.Stdin = bytes.NewReader(raw)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	actor := fmt.Sprintf("pid:%d", cmd.Process.Pid)
	if err = cmd.Wait(); err != nil {
		t.Fatal(err, stderr.String())
	}
	var d inv.Decision
	if err = json.Unmarshal(stdout.Bytes(), &d); err != nil {
		t.Fatal(err, stdout.String())
	}
	return inv.Answer{Actor: actor, Review: &d}
}
