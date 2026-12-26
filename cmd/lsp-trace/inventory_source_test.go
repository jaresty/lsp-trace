package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	ca "lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/lsp"
	inv "lsp-trace/inventory"
)

// Detailed provider-record projection/correspondence is tested at its library
// owner. Canonical CLI startup and reference continuation have separate tests.
func TestInventorySourceOwnerLifecycle(t *testing.T) {
	dir := t.TempDir()
	workspace := filepath.Join(dir, "workspace")
	if err := os.Mkdir(workspace, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "main.go"), []byte("package p\nfunc A() { B() }\nfunc B() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "excluded.go"), []byte("package p\nfunc Excluded() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	config := map[string]any{"Workspace": workspace, "Roots": []string{"."}, "Filters": map[string]any{"Excludes": []string{"excluded.go"}}, "DownDepth": 1, "UpDepth": 1, "Command": os.Args[0], "Args": []string{"-test.run=^TestInventorySourcePeer$"}, "Env": []string{"INVENTORY_SOURCE_PEER=1"}}
	raw, _ := json.Marshal(config)
	input := filepath.Join(dir, "source.json")
	if err := os.WriteFile(input, raw, 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "snapshot.json")
	var sourceConfig inventorySourceConfig
	if err := json.Unmarshal(raw, &sourceConfig); err != nil {
		t.Fatal(err)
	}
	owner, err := inv.New(path, func(ctx context.Context, _ inv.Scope) (inv.Batch, error) {
		return inventorySourceAcquire(ctx, sourceConfig)
	})
	if err != nil {
		t.Fatal(err)
	}
	run, err := startInventoryOwner(t.Context(), owner, inv.Scope{Roots: sourceConfig.Roots})
	if err != nil {
		t.Fatal(err)
	}
	v, err := owner.Read(run, inv.Selection{})
	if err != nil || v.Status != "ready" {
		t.Fatalf("source owner not ready: %+v %v", v, err)
	}
	index, err := owner.Read(v.Run, inv.Selection{Index: &inv.PageRequest{Size: 100}})
	if err != nil {
		t.Fatal(err)
	}
	if len(index.Index) != 2 {
		t.Fatalf("index=%+v", index)
	}
	packet, err := owner.Read(v.Run, inv.Selection{Packet: &inv.PacketRequest{Task: index.Index[0].Task, Page: inv.PageRequest{Size: 100}}})
	if err != nil {
		t.Fatal(err)
	}
	var bodies string
	for _, p := range packet.Packet.Parts {
		bodies += string(p.Content)
		if p.Section == "root" {
			t.Logf("source packet root: %s", p.Content)
		}
	}
	if !strings.Contains(bodies, "func A()") {
		t.Fatal("source body missing")
	}
	structure, err := owner.Read(v.Run, inv.Selection{Structure: true})
	if err != nil {
		t.Fatal(err)
	}
	if structure.Structure == nil || len(structure.Structure.Proposal) == 0 || len(structure.Structure.Native) != 0 {
		t.Fatal("missing payload structure or fabricated native carrier")
	}
	if structure.Source == nil || structure.Source.Validate() != nil {
		t.Fatal("persisted source record absent or invalid")
	}
	if len(structure.Source.Sources) != 1 || len(structure.Source.Observations) == 0 {
		t.Fatal("source payload references missing")
	}
	var sharedProposal struct {
		Math struct {
			Pairs     []struct{ From, To, Numerator, Denominator string }
			Graph     []json.RawMessage
			Partition struct{ Communities []json.RawMessage }
		}
	}
	if err := json.Unmarshal(structure.Structure.Proposal, &sharedProposal); err != nil {
		t.Fatal(err)
	}
	math := sharedProposal.Math
	if len(math.Graph) == 0 || len(math.Partition.Communities) == 0 {
		t.Fatal("nonempty Leiden nomination missing")
	}
	policy, policyErr := structure.Source.GroupingInput(context.Background())
	if policyErr != nil {
		t.Fatal(policyErr)
	}
	if policy.WeightPolicy != ca.MixedWeightPolicyV2 || len(policy.Nodes) != 2 || policy.Occurrences.Mass.CallSites != 6 {
		t.Fatalf("source policy: %+v", policy)
	}
	identityOnly := 0
	for _, d := range policy.Dispositions {
		if d.Disposition == ca.MixedIdentityOnlyDisposition {
			identityOnly++
		}
	}
	if identityOnly != 3 {
		t.Fatalf("identity-only D/R=%d, want 3", identityOnly)
	}
	for _, n := range policy.Nodes {
		if len(n.Witnesses) == 0 {
			t.Fatal("source endpoint has no witnesses")
		}
		if n.ID == n.Node.ID || n.Source.Version != 0 || n.Source.ContentSHA256 == "" {
			t.Fatal("source/namespace endpoint identity missing")
		}
	}
	for _, s := range policy.SourceObservations {
		if s.RevisionKind != "CONTENT_SHA256" || s.VersionPresence != "NOT_REPORTED" || s.Identity.Version != 0 || s.Identity.ContentSHA256 == "" {
			t.Fatal("source-only adapter invented document version", s)
		}
	}
	if len(math.Pairs) != 1 || math.Pairs[0].Numerator != "6" || math.Pairs[0].Denominator != "1" {
		t.Fatalf("raw repeated-site weight: %+v; want one pair of weight 6", math.Pairs)
	}
	execution, e := structure.Source.Projection()
	if e != nil {
		t.Fatal(e)
	}
	if len(execution.Definitions) == 0 || len(execution.References) == 0 || len(execution.Graph.Edges) == 0 {
		t.Fatal("D/R/CALLS observations missing")
	}
	methods := map[string]bool{}
	emptyOutgoing := false
	for _, ob := range structure.Source.Observations {
		methods[ob.Method] = true
		if ob.Method == "callHierarchy/outgoingCalls" && ob.Error == "" && bytes.Equal(bytes.TrimSpace(ob.Result), []byte("[]")) {
			emptyOutgoing = true
		}
	}
	for _, method := range []string{"textDocument/documentSymbol", "textDocument/prepareCallHierarchy", "textDocument/definition", "textDocument/references", "callHierarchy/incomingCalls", "callHierarchy/outgoingCalls"} {
		if !methods[method] {
			t.Fatalf("no real request for %s", method)
		}
	}
	if !emptyOutgoing || structure.Source.Scope.DownDepth != 1 || structure.Source.Scope.UpDepth != 1 {
		t.Fatal("method-paired empty or scoped depth missing")
	}
	var reviewed []string
	var descriptions []inv.ReviewedDescription
	submit := func(task inv.Task, answer inv.Answer) {
		t.Helper()
		if _, err := owner.Submit(t.Context(), v.Run, task.ID, task.Revision, answer); err != nil {
			t.Fatal(err)
		}
		owner, err = inv.Reopen(path)
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, entry := range index.Index {
		description := []byte(`{"verdict":"COMPLETE","target_role":"controlled source declaration","consumer_need":{"status":"UNRESOLVED","value":""},"provided_behavior":{"value":"declares a synthetic function","consumer_relative":false},"boundary_contribution":"bounded source observation","limitations":["protocol fixture only"]}`)
		submit(entry.Task, inv.Answer{Actor: fmt.Sprintf("pid:%d", os.Getpid()), Description: description})
		itemView, e := owner.Read(v.Run, inv.Selection{Evidence: []inv.EvidenceRef{entry.Evidence}})
		if e != nil {
			t.Fatal(e)
		}
		item := itemView.Items[0]
		if item.Evidence.Unit.DocumentVersion != "NOT_REPORTED" || item.Evidence.Unit.Revision == "" {
			t.Fatal("source assignment invented document version")
		}
		review, e := owner.Read(v.Run, inv.Selection{Packet: &inv.PacketRequest{Task: item.Task, Page: inv.PageRequest{Size: 100}}})
		if e != nil {
			t.Fatal(e)
		}
		submit(item.Task, groupedProcessReview(t, groupedReviewInput{Candidate: *item.Candidate, Packet: review.Packet}))
		reviewed = append(reviewed, item.Candidate.ID)
		descriptions = append(descriptions, inv.ReviewedDescription{Candidate: item.Candidate.ID, Description: description})
	}
	grouping, _ := owner.Read(v.Run, inv.Selection{Grouping: true})
	proposal, _ := json.Marshal(inv.GroupProposal{Groups: []inv.Group{{ID: "source-group", Label: "Controlled source declarations", Reason: "protocol fixture", Members: reviewed}}, RejectionConditions: []string{"unsupported behavior"}, Uncertainty: "not semantic acceptance"})
	submit(grouping.Grouping.Task, inv.Answer{Actor: fmt.Sprintf("pid:%d", os.Getpid()), Grouping: proposal})
	grouping, _ = owner.Read(v.Run, inv.Selection{Grouping: true})
	submit(grouping.Grouping.Task, groupedProcessReview(t, groupedReviewInput{Candidate: *grouping.Grouping.Candidate, Descriptions: descriptions}))
	grouping, _ = owner.Read(v.Run, inv.Selection{Grouping: true})
	if len(grouping.Grouping.Groups) != 1 || len(grouping.Grouping.Groups[0].Descriptions) != 2 {
		t.Fatal("source-acquired grouped content missing")
	}
	// Recompute the ordinary snapshot checksum after changing an independent
	// recorded request: rejection must come from DTO correspondence, not the hash.
	data, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	var envelope struct {
		Digest string
		State  json.RawMessage
	}
	if e = json.Unmarshal(data, &envelope); e != nil {
		t.Fatal(e)
	}
	original, _ := json.Marshal(structure.Source.Observations[0].Params)
	changed, _ := json.Marshal([]byte(`{}`))
	needle := append([]byte(`"Params":`), original...)
	replacement := append([]byte(`"Params":`), changed...)
	if !bytes.Contains(envelope.State, needle) {
		t.Fatal("missing recorded params")
	}
	envelope.State = bytes.Replace(envelope.State, needle, replacement, 1)
	envelope.Digest = inventoryDigest(envelope.State)
	data, _ = json.Marshal(envelope)
	tampered := path + ".tampered"
	if e = os.WriteFile(tampered, data, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = inv.Reopen(tampered); e == nil {
		t.Fatal("tampered persisted DTO accepted")
	}
	t.Logf("run=%s status=%s assignments=%d root body present; grouped label=%s; structure=%s", v.Run, v.Status, len(index.Index), grouping.Grouping.Groups[0].Label, structure.Structure.Qualification)
}

func TestInventorySourceOwnerCancellation(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "main.go"), []byte("package p\nfunc A() { B() }\nfunc B() {}\n"), 0600)
	marker := filepath.Join(dir, "blocked")
	config := map[string]any{"Workspace": dir, "Roots": []string{"."}, "DownDepth": 1, "UpDepth": 1, "Command": os.Args[0], "Args": []string{"-test.run=^TestInventorySourcePeer$"}, "Env": []string{"INVENTORY_SOURCE_PEER=1", "INVENTORY_SOURCE_BLOCK=" + marker}}
	raw, _ := json.Marshal(config)
	input := filepath.Join(dir, "source.json")
	_ = os.WriteFile(input, raw, 0600)
	path := filepath.Join(dir, "snapshot")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var sourceConfig inventorySourceConfig
	if err := json.Unmarshal(raw, &sourceConfig); err != nil {
		t.Fatal(err)
	}
	owner, err := inv.New(path, func(active context.Context, _ inv.Scope) (inv.Batch, error) {
		return inventorySourceAcquire(active, sourceConfig)
	})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := startInventoryOwner(ctx, owner, inv.Scope{Roots: sourceConfig.Roots})
		done <- err
	}()
	deadline := time.After(3 * time.Second)
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
waiting:
	for {
		select {
		case <-deadline:
			t.Fatal("provider never reached blocked request")
		case <-tick.C:
			if _, err := os.Stat(marker); err == nil {
				break waiting
			}
		}
	}
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("canceled run succeeded")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("provider cancellation leaked")
	}
	_, release, err := inventoryAdmit(path)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	owner, err = inv.Reopen(path)
	if err != nil {
		t.Fatal(err)
	}
	// Run identity is available from the terminal snapshot, not a new run.
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var state struct{ State struct{ Run inv.RunID } }
	if json.Unmarshal(data, &state) != nil {
		t.Fatal("snapshot")
	}
	v, err := owner.Read(state.State.Run, inv.Selection{Structure: true})
	if err != nil {
		t.Fatal(err)
	}
	if v.Status != "canceled" || v.Source == nil || v.Source.Failure == "" || len(v.Source.Observations) == 0 || v.Coverage.EvidenceRecords != 0 {
		t.Fatalf("partial lost or admitted: %+v", v)
	}
	if err = v.Source.Validate(); err != nil {
		t.Fatal(err)
	}
}

// A controlled ordinary stdio process. Definitions are derived from didOpen
// source lines, and requests must address that opened document and its symbols.
func TestInventorySourcePeer(t *testing.T) {
	if os.Getenv("INVENTORY_SOURCE_PEER") != "1" {
		return
	}
	reader := bufio.NewReader(os.Stdin)
	docs := map[string][]lsp.CallHierarchyItem{}
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		n, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "Content-Length:")))
		if err != nil {
			os.Exit(3)
		}
		if _, err = reader.ReadString('\n'); err != nil {
			return
		}
		raw := make([]byte, n)
		if _, err = io.ReadFull(reader, raw); err != nil {
			return
		}
		var q struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(raw, &q) != nil {
			os.Exit(4)
		}
		if q.Method == "exit" {
			os.Exit(0)
		}
		if q.Method == "textDocument/didOpen" {
			var d lsp.DidOpenTextDocumentParams
			_ = json.Unmarshal(q.Params, &d)
			for i, s := range strings.Split(d.TextDocument.Text, "\n") {
				if strings.HasPrefix(s, "func ") {
					name := strings.Split(strings.TrimPrefix(s, "func "), "(")[0]
					docs[d.TextDocument.URI] = append(docs[d.TextDocument.URI], lsp.CallHierarchyItem{Name: name, Kind: 12, URI: d.TextDocument.URI, Range: lsp.Range{Start: lsp.Position{Line: uint32(i)}, End: lsp.Position{Line: uint32(i), Character: uint32(len(s))}}, SelectionRange: lsp.Range{Start: lsp.Position{Line: uint32(i), Character: 5}, End: lsp.Position{Line: uint32(i), Character: uint32(5 + len(name))}}})
				}
			}
		}
		if len(q.ID) == 0 {
			continue
		}
		var p struct {
			TextDocument lsp.TextDocumentIdentifier `json:"textDocument"`
			Position     lsp.Position               `json:"position"`
			Item         lsp.CallHierarchyItem      `json:"item"`
		}
		_ = json.Unmarshal(q.Params, &p)
		uri := p.TextDocument.URI
		if uri == "" {
			uri = p.Item.URI
		}
		items := docs[uri]
		if q.Method == "callHierarchy/outgoingCalls" && os.Getenv("INVENTORY_SOURCE_BLOCK") != "" {
			_ = os.WriteFile(os.Getenv("INVENTORY_SOURCE_BLOCK"), []byte("blocked"), 0600)
			continue
		}
		var result any = []any{}
		switch q.Method {
		case "initialize":
			result = map[string]any{"capabilities": map[string]any{"documentSymbolProvider": true, "callHierarchyProvider": true}}
		case "shutdown":
			result = nil
		case "textDocument/documentSymbol":
			var symbols []lsp.DocumentSymbol
			for _, i := range items {
				symbols = append(symbols, lsp.DocumentSymbol{Name: i.Name, Kind: i.Kind, Range: i.Range, SelectionRange: i.SelectionRange})
			}
			result = symbols
		case "textDocument/prepareCallHierarchy":
			var selected []lsp.CallHierarchyItem
			for _, i := range items {
				if i.SelectionRange.Start.Line == p.Position.Line {
					selected = append(selected, i)
				}
			}
			result = selected
		case "textDocument/definition", "textDocument/references":
			var locations []lsp.Location
			for _, i := range items {
				if i.SelectionRange.Start.Line == p.Position.Line {
					locations = append(locations, lsp.Location{URI: uri, Range: &i.SelectionRange})
				}
			}
			result = locations
		case "callHierarchy/outgoingCalls":
			if len(items) == 2 && p.Item.Name == items[0].Name {
				result = []lsp.CallHierarchyOutgoingCall{{To: items[1], FromRanges: []lsp.Range{items[0].SelectionRange, items[0].SelectionRange, items[0].SelectionRange}}}
			}
		case "callHierarchy/incomingCalls":
			if len(items) == 2 && p.Item.Name == items[1].Name {
				result = []lsp.CallHierarchyIncomingCall{{From: items[0], FromRanges: []lsp.Range{items[0].SelectionRange, items[0].SelectionRange, items[0].SelectionRange}}}
			}
		default:
			os.Exit(5)
		}
		body, _ := json.Marshal(result)
		response := []byte(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result": %s}`, q.ID, body))
		if q.Method == "textDocument/references" && os.Getenv("INVENTORY_SOURCE_REFERENCE_UNAVAILABLE") == "1" {
			response = []byte(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"error":{"code":-32601,"message":"controlled reference method unavailable"}}`, q.ID))
		}
		if _, err = fmt.Fprintf(os.Stdout, "Content-Length: %d\r\n\r\n%s", len(response), response); err != nil {
			return
		}
	}
}
