package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	ac "lsp-trace/internal/acquisition"
	census "lsp-trace/internal/censusacquisition"
	inv "lsp-trace/inventory"
)

func TestInventoryGroupedCLI(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run.json")
	author := fmt.Sprintf("pid:%d", os.Getpid())
	call := func(input any, args ...string) inv.View {
		t.Helper()
		var in, out, stderr bytes.Buffer
		if input != nil {
			if args[0] == "read" {
				args = append(args, "-")
			}
			if err := json.NewEncoder(&in).Encode(input); err != nil {
				t.Fatal(err)
			}
		}
		code := 0
		if args[0] == "start" {
			var stdout, diagnostic string
			code, stdout, diagnostic = captureProcessOutput(func() int { return run(append([]string{"inventory"}, args...)) })
			out.WriteString(stdout)
			stderr.WriteString(diagnostic)
		} else {
			code = runInventory(context.Background(), args, &in, &out, &stderr)
		}
		if code != 0 {
			t.Fatalf("CLI %v: %s", args, stderr.String())
		}
		var v inv.View
		if err := json.Unmarshal(out.Bytes(), &v); err != nil {
			t.Fatal(err, out.String())
		}
		return v
	}
	v := call(nil, "start", path, "testdata/inventory-grouped-native.json")
	run := string(v.Run)
	v = call(inv.Selection{Structure: true}, "read", path, run)
	if v.Structure == nil || !strings.Contains(string(v.Structure.Proposal), "CANDIDATE_UNQUALIFIED") {
		t.Fatal("native structural proposal missing")
	}
	var structural census.RetainedWorkspaceGroupingDocument
	if err := json.Unmarshal(v.Structure.Proposal, &structural); err != nil {
		t.Fatal(err)
	}
	mass := structural.Input.Occurrences.Mass
	if mass.CallEntries != 2 || mass.CallSites != 2 || mass.Definitions != 2 || mass.References != 0 || len(structural.Math.Graph) != 1 || structural.Math.Graph[0].Weight != 2 || len(structural.Math.Pairs) != 1 || structural.Math.Pairs[0].Numerator != "2" || structural.Math.Pairs[0].Denominator != "1" {
		t.Fatal("expected two directional CALLS sites forming one weight-2 arc; D identity-only and no R occurrences", mass, structural.Math)
	}
	pairs := map[[2]string]int{}
	for _, f := range structural.Input.Occurrences.Facets {
		pairs[[2]string{f.Method, f.State}]++
		if f.Method == "textDocument/references" && (f.State != "UNAVAILABLE" || f.EntryCount != nil || f.SiteCount != nil) {
			t.Fatal("unavailable references became observed-empty", f)
		}
		if f.Method == "callHierarchy/outgoingCalls" && f.State == "OBSERVED_EMPTY" && (f.EntryCount == nil || *f.EntryCount != 0 || f.SiteCount == nil || *f.SiteCount != 0) {
			t.Fatal("outgoing observed-empty lacks explicit zero counts", f)
		}
	}
	wantPairs := map[[2]string]int{
		{"callHierarchy/incomingCalls", "OBSERVED_NONEMPTY"}: 1,
		{"callHierarchy/outgoingCalls", "OBSERVED_NONEMPTY"}: 1,
		{"callHierarchy/outgoingCalls", "OBSERVED_EMPTY"}:    1,
		{"textDocument/definition", "OBSERVED_NONEMPTY"}:     2,
		{"textDocument/references", "UNAVAILABLE"}:           1,
	}
	if !reflect.DeepEqual(pairs, wantPairs) {
		t.Fatal("method/state evidence differs; references observed-empty is not witnessed", pairs)
	}
	definitions, weightedCalls := 0, 0
	for _, d := range structural.Input.Dispositions {
		if d.Key.Method == "textDocument/definition" {
			definitions++
			if d.Disposition != census.MixedIdentityOnlyDisposition || d.WeightNumerator != 0 {
				t.Fatal("identity-only definition entered numerical weight", d)
			}
		}
		if d.Disposition == "INCLUDED_UNIT" {
			weightedCalls++
			if (d.Key.Method != "callHierarchy/incomingCalls" && d.Key.Method != "callHierarchy/outgoingCalls") || d.WeightNumerator != 1 || d.WeightDenominator != 1 || d.From != structural.Math.Graph[0].From || d.To != structural.Math.Graph[0].To {
				t.Fatal("unexpected weighted contribution", d)
			}
		}
	}
	if definitions != 2 || weightedCalls != 2 {
		t.Fatal("definition/CALLS disposition accounting changed", definitions, weightedCalls)
	}
	var native census.MixedCollection
	if err := json.Unmarshal(v.Structure.Native, &native); err != nil {
		t.Fatal(err)
	}
	frontiers := 0
	for _, batch := range native.Results {
		if batch.Request.Root.DownDepth != 1 || batch.Request.Root.UpDepth != 1 {
			t.Fatal("recorded depth changed")
		}
		var projection struct{ Targets []ac.TargetResult }
		if err := json.Unmarshal(batch.Projection, &projection); err != nil {
			t.Fatal(err)
		}
		for _, target := range projection.Targets {
			for _, direction := range []ac.DirectionResult{target.Outgoing, target.Incoming} {
				frontiers += len(direction.FrontierIDs)
				for _, id := range direction.FrontierIDs {
					for _, empty := range direction.SuccessfulEmptyIDs {
						if id == empty {
							t.Fatal("outside depth conflated with observed empty")
						}
					}
				}
			}
		}
	}
	if frontiers == 0 || len(native.Discovery.Filters.Excludes) != 1 || native.Discovery.Filters.Excludes[0] != "excluded.go" {
		t.Fatal("bounded depth/excluded source witness missing")
	}
	for _, source := range native.Discovery.Sources {
		if strings.HasSuffix(source.Supply.URI, "excluded.go") {
			t.Fatal("excluded source supplied")
		}
	}
	v = call(inv.Selection{Index: &inv.PageRequest{Size: 10}}, "read", path, run)
	if len(v.Index) != 2 {
		t.Fatalf("root assignments: %+v", v)
	}
	submit := func(task inv.Task, a inv.Answer) {
		t.Helper()
		call(a, "submit", path, run, string(task.ID), strconv.FormatUint(uint64(task.Revision), 10), a.Actor)
	}
	var reviewed []string
	var descriptions []inv.ReviewedDescription
	for _, entry := range v.Index {
		p := call(inv.Selection{Packet: &inv.PacketRequest{Task: entry.Task, Page: inv.PageRequest{Size: 100}}}, "read", path, run)
		if p.Packet == nil || len(p.Packet.Parts) == 0 {
			t.Fatal("missing native packet")
		}
		description := []byte(`{"verdict":"COMPLETE","target_role":"controlled synthetic value operation","consumer_need":{"status":"UNRESOLVED","value":""},"provided_behavior":{"value":"declares a synthetic function","consumer_relative":false},"boundary_contribution":"bounded supplied-source observation","limitations":["runtime use unknown"]}`)
		var pretty bytes.Buffer
		if err := json.Indent(&pretty, description, "", "\t"); err != nil {
			t.Fatal(err)
		}
		description = append([]byte(" \n"), bytes.ReplaceAll(pretty.Bytes(), []byte("synthetic function"), []byte("synthetic function λ <&>"))...)
		description = append(description, '\n')
		submit(entry.Task, inv.Answer{Actor: author, Description: description})
		p = call(inv.Selection{Evidence: []inv.EvidenceRef{entry.Evidence}}, "read", path, run)
		it := p.Items[0]
		reviewed = append(reviewed, it.Candidate.ID)
		packet := call(inv.Selection{Packet: &inv.PacketRequest{Task: it.Task, Page: inv.PageRequest{Size: 100}}}, "read", path, run)
		submit(it.Task, groupedProcessReview(t, groupedReviewInput{Candidate: *it.Candidate, Packet: packet.Packet}))
		descriptions = append(descriptions, inv.ReviewedDescription{Evidence: entry.Evidence, Candidate: it.Candidate.ID, Revision: it.Candidate.Revision, Description: it.Candidate.Description})
	}
	v = call(inv.Selection{Grouping: true}, "read", path, run)
	proposal := inv.GroupProposal{Groups: []inv.Group{{ID: "values", Label: "Value operations", Reason: "bounded synthetic declarations", Members: reviewed[:1]}}, RejectionConditions: []string{"behavior differs from supplied definition"}, Uncertainty: "synthetic protocol fixture; production use unknown"}
	raw, _ := json.Marshal(proposal)
	submit(v.Grouping.Task, inv.Answer{Actor: author, Grouping: raw})
	v = call(inv.Selection{Grouping: true}, "read", path, run)
	if v.Grouping.Reviewed != nil {
		t.Fatal("unreviewed grouping published")
	}
	submit(v.Grouping.Task, groupedProcessReview(t, groupedReviewInput{Candidate: *v.Grouping.Candidate, Descriptions: descriptions}))
	v = call(nil, "read", path, run)
	if len(v.Grouping.Groups) != 1 || len(v.Grouping.Unassigned) != 1 || v.Grouping.Stale || !strings.Contains(string(v.Grouping.Groups[0].Descriptions[0].Description), "synthetic function") {
		t.Fatal("grouped content", v.Grouping)
	}
	for _, d := range []inv.ReviewedDescription{v.Grouping.Groups[0].Descriptions[0], v.Grouping.Unassigned[0], v.Grouping.History[0].Groups[0].Descriptions[0], v.Grouping.History[0].Descriptions[0]} {
		var expected []byte
		for _, original := range descriptions {
			if original.Candidate == d.Candidate {
				expected = original.Description
			}
		}
		if !bytes.Equal(d.Description, expected) {
			t.Fatal("CLI read lost exact description bytes")
		}
		if !json.Valid(d.Content) || !strings.Contains(string(d.Content), "synthetic function λ") {
			t.Fatal("CLI readable content missing")
		}
	}
	t.Logf("PROVISIONAL — %s: %s; unassigned=%d; completeness UNKNOWN", v.Grouping.Groups[0].Label, v.Grouping.Groups[0].Reason, len(v.Grouping.Unassigned))
	v = call(nil, "cancel", path, run)
	if v.Status != "canceled" || v.Grouping.Reviewed == nil {
		t.Fatal("cancel lost grouping")
	}
}
