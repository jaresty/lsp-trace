package inventory

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"lsp-trace/census"
	ac "lsp-trace/internal/acquisition"
	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/capturegit"
	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/jsonrpc"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceobject"
	sg "lsp-trace/internal/structuralgrouping"
	"lsp-trace/structure"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Controlled in-process protocol fixture. No executable, installed provider,
// downloads, workspace fallback, or actual semantic reviewer is involved.
func sourceBatch(t *testing.T) (Batch, ReferenceDependencies, provider.Record) {
	t.Helper()
	// This is an incidental setup allowance, not a production latency contract.
	// Include real filesystem publication with CI headroom; keep a finite watchdog.
	// Intentional cancellation tests create their own contexts after this returns.
	return sourceBatchWithSetupTimeout(t, 30*time.Second)
}

func sourceBatchWithSetupTimeout(t *testing.T, setupTimeout time.Duration) (Batch, ReferenceDependencies, provider.Record) {
	t.Helper()
	started := time.Now()
	phase := "workspace"
	complete := false
	defer func() {
		if !complete {
			t.Logf("sourceBatch setup failed: phase=%s elapsed=%s context_budget=%s", phase, time.Since(started), setupTimeout)
		}
	}()
	workspace, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for i := 0; i < 8; i++ {
		lines = append(lines, fmt.Sprintf("func F%d() { F%d() }", i, i^1))
	}
	raw := []byte(strings.Join(lines, "\n") + "\n")
	for name, body := range map[string][]byte{"selected.go": raw, "context.go": []byte("func Context() {}\n")} {
		if err := os.WriteFile(filepath.Join(workspace, name), body, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"commit", "-qm", "controlled capture inventory fixture"}} {
		cmd := exec.Command("git", append([]string{"-c", "core.hooksPath=" + os.DevNull, "-c", "commit.gpgsign=false", "-c", "user.name=CaptureFixture", "-c", "user.email=capture@invalid", "-C", workspace}, args...)...)
		cmd.Env = capturegit.Environment()
		if out, e := cmd.CombinedOutput(); e != nil {
			t.Fatalf("fixture git: %v %s", e, out)
		}
	}
	uri := fileuri.FromPath(filepath.Join(workspace, "selected.go"))
	item := func(i int) lsp.CallHierarchyItem {
		return lsp.CallHierarchyItem{Name: fmt.Sprintf("F%d", i), Kind: 12, URI: uri, Range: lsp.Range{Start: lsp.Position{Line: uint32(i)}, End: lsp.Position{Line: uint32(i), Character: uint32(len(lines[i]))}}, SelectionRange: lsp.Range{Start: lsp.Position{Line: uint32(i), Character: 5}, End: lsp.Position{Line: uint32(i), Character: 7}}}
	}
	contextItem := lsp.CallHierarchyItem{Name: "Context", Kind: 12, URI: fileuri.FromPath(filepath.Join(workspace, "context.go")), Range: lsp.Range{End: lsp.Position{Character: 17}}, SelectionRange: lsp.Range{Start: lsp.Position{Character: 5}, End: lsp.Position{Character: 12}}}
	left, right := net.Pipe()
	conn := jsonrpc.New(left, left)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer right.Close()
		reader := bufio.NewReader(right)
		for {
			size := 0
			for {
				line, err := reader.ReadString('\n')
				if err != nil {
					return
				}
				if line == "\r\n" {
					break
				}
				if strings.HasPrefix(line, "Content-Length: ") {
					size, _ = strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "Content-Length: ")))
				}
			}
			raw := make([]byte, size)
			if _, err := io.ReadFull(reader, raw); err != nil {
				return
			}
			var m struct {
				Method     string
				ID, Params json.RawMessage
			}
			if json.Unmarshal(raw, &m) != nil {
				return
			}
			if m.Method == "exit" {
				return
			}
			if len(m.ID) == 0 {
				continue
			}
			var result any = []any{}
			switch m.Method {
			case "initialize":
				result = map[string]any{"capabilities": map[string]any{"documentSymbolProvider": true, "callHierarchyProvider": true, "definitionProvider": true, "referencesProvider": true}}
			case "shutdown":
				result = nil
			case "textDocument/documentSymbol":
				symbols := []lsp.DocumentSymbol{}
				for i := 0; i < 8; i++ {
					n := item(i)
					symbols = append(symbols, lsp.DocumentSymbol{Name: n.Name, Kind: n.Kind, Range: n.Range, SelectionRange: n.SelectionRange})
				}
				result = symbols
			case "textDocument/prepareCallHierarchy":
				var p lsp.PrepareCallHierarchyParams
				_ = json.Unmarshal(m.Params, &p)
				result = []lsp.CallHierarchyItem{item(int(p.Position.Line))}
			case "callHierarchy/outgoingCalls":
				var p struct{ Item lsp.CallHierarchyItem }
				_ = json.Unmarshal(m.Params, &p)
				i := int(p.Item.Range.Start.Line)
				calls := []lsp.CallHierarchyOutgoingCall{{To: item(i ^ 1), FromRanges: []lsp.Range{item(i).SelectionRange}}}
				if i < 2 {
					calls = append(calls, lsp.CallHierarchyOutgoingCall{To: contextItem, FromRanges: []lsp.Range{item(i).SelectionRange}})
				}
				result = calls
			case "callHierarchy/incomingCalls":
				var p struct{ Item lsp.CallHierarchyItem }
				_ = json.Unmarshal(m.Params, &p)
				i := int(p.Item.Range.Start.Line)
				result = []lsp.CallHierarchyIncomingCall{{From: item(i ^ 1), FromRanges: []lsp.Range{item(i ^ 1).SelectionRange}}}
			}
			response, _ := json.Marshal(struct {
				JSONRPC string          `json:"jsonrpc"`
				ID      json.RawMessage `json:"id"`
				Result  any             `json:"result"`
			}{"2.0", m.ID, result})
			if _, err := fmt.Fprintf(right, "Content-Length: %d\r\n\r\n%s", len(response), response); err != nil {
				return
			}
		}
	}()
	t.Cleanup(func() { left.Close(); right.Close(); <-conn.Done(); <-done })
	ctx, cancel := context.WithTimeout(context.Background(), setupTimeout)
	defer cancel()
	phase = "initialize"
	client := lsp.NewClient(conn)
	init, initErr := client.InitializeObserved(ctx, fileuri.FromPath(workspace))
	if initErr != nil {
		t.Fatal(initErr)
	}
	phase = "acquire"
	evidence, err := provider.Acquire(ctx, client, provider.Scope{Workspace: workspace, Roots: []string{"selected.go"}, DownDepth: 1, UpDepth: 1, Context: ac.AcquisitionContext{ID: "controlled", SessionID: "controlled", Generation: 1, PositionEncoding: "utf-16"}})
	if err != nil {
		t.Fatal(err)
	}
	// Keep this controlled protocol connection for the independent capture owner.
	// The legacy record below remains only for tests of unchanged legacy owners.
	phase = "record"
	record, err := evidence.Record()
	if err != nil {
		t.Fatal(err)
	}
	phase = "publication-root"
	root, err := publication.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	phase = "source-store"
	objects, err := sourceobject.NewUnbounded(root)
	if err != nil {
		t.Fatal(err)
	}
	deps := ReferenceDependencies{Artifacts: root, Objects: objects}
	phase = "capture"
	plan := &provider.CapturePlan{Version: provider.CapturePlanVersion, DownDepth: 1, UpDepth: 1, ExplorationRoots: []string{"."}}
	for i := 0; i < 8; i += 2 {
		plan.Queries = append(plan.Queries, provider.CaptureQuery{Path: "selected.go", Digest: capturegit.Digest(raw), ByteLength: uint64(len(raw)), Encoding: "utf-16", Position: lsp.Position{Line: uint32(i), Character: 5}, Prepare: true, Outgoing: true})
	}
	cd := census.Dependencies{Artifacts: root, Objects: objects}
	captured, err := census.CaptureIndependent(ctx, filepath.Join(t.TempDir(), "capture.json"), cd, func(ctx context.Context) (provider.CaptureResult, error) {
		session, e := provider.PrepareCapture(ctx, provider.Scope{Workspace: workspace, Roots: []string{"selected.go"}}, plan, objects.Publish)
		if e != nil {
			return session.Finish(e), e
		}
		e = session.Execute(ctx, client, init)
		return session.Finish(e), e
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = client.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	batch, err := BatchFromCensus(ctx, *captured.Evidence, deps)
	if err != nil {
		t.Fatal(err)
	}
	phase = "remove-workspace-source"
	for _, name := range []string{"selected.go", "context.go"} {
		if err = os.Remove(filepath.Join(workspace, name)); err != nil {
			t.Fatal(err)
		}
	}
	complete = true
	return batch, deps, record
}
func startGroupFixture(t *testing.T, b Batch, d ReferenceDependencies, acquireErr error) (*Owner, RunID, View) {
	t.Helper()
	o, run, err := StartRetained(context.Background(), filepath.Join(t.TempDir(), "inventory.json"), b.Reference.Acquisition, nil, d)
	if err != nil {
		t.Fatal(err)
	}
	// Explicit failed-state fixture for read/refusal tests; not an acquisition API.
	if acquireErr != nil {
		o.state.Status = "failed"
		o.state.Failure = referenceFailure(acquireErr, nil)
		o.state.Partition = nil
		if err = o.save(context.Background(), o.state); err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		v, err := o.ReadContext(context.Background(), run, Selection{Index: &PageRequest{Size: 100}})
		if err != nil {
			t.Fatal(err)
		}
		if v.Status != "acquiring" {
			return o, run, v
		}
		if time.Now().After(deadline) {
			t.Fatal("fixture acquisition timeout")
		}
		time.Sleep(time.Millisecond)
	}
}
func readWholePacket(t *testing.T, o *Owner, run RunID, task Task) (*Packet, []PacketPart) {
	t.Helper()
	q := PacketRequest{Task: task, Page: PageRequest{Size: 128}}
	var parts []PacketPart
	var packet *Packet
	for {
		v, err := o.ReadContext(context.Background(), run, Selection{Packet: &q})
		if err != nil {
			t.Fatal(err)
		}
		packet = v.Packet
		parts = append(parts, packet.Parts...)
		if v.Page.Next == "" {
			break
		}
		q.Page.After = v.Page.Next
	}
	return packet, parts
}

var controlledDescription = []byte(" {\"verdict\":\"COMPLETE\",\"target_role\":\"Controlled community\",\"consumer_need\":{\"status\":\"UNRESOLVED\",\"value\":\"\"},\"provided_behavior\":{\"value\":\"Controlled behavior\",\"consumer_relative\":false},\"boundary_contribution\":\"Controlled boundary\",\"limitations\":[\"Not semantic acceptance\"]} \n")

func TestGroupedDescribeWorkflow(t *testing.T) {
	cd, ref, _, _ := projectionFixture(t, projectionOptions{pairedRoots: true})
	deps := ReferenceDependencies{Artifacts: cd.Artifacts, Objects: cd.Objects}
	b, err := BatchFromCensus(context.Background(), ref, deps)
	if err != nil {
		t.Fatal(err)
	}
	before, err := publication.ReadObjectExactContext(context.Background(), deps.Artifacts, census.CaptureArtifactPrefix, b.Reference.Acquisition)
	if err != nil {
		t.Fatal(err)
	}
	o, run, v := startGroupFixture(t, b, deps, nil)
	if v.Status != "ready" {
		t.Fatalf("fresh grouped path not ready: %+v", v)
	}
	if o.state.Partition == nil {
		t.Fatal("fresh grouped path missing persisted partition")
	}
	expected, err := structure.DeriveCapture(context.Background(), b.Reference.Acquisition, census.Dependencies{Artifacts: deps.Artifacts, Objects: deps.Objects}, structure.CaptureRequest{})
	if err != nil {
		t.Fatal(err)
	}
	expectedBytes, _ := json.Marshal(expected)
	if !bytes.Equal(o.state.Partition.Structure, expectedBytes) {
		t.Fatal("fresh tasks not bound to actual canonical capture partition")
	}
	eligible := 0
	for _, g := range o.state.Partition.Communities {
		if len(g.Targets) > 0 {
			eligible++
		}
	}
	if len(v.Index) != eligible || eligible != 2 || len(o.state.Partition.CaptureRoots) != 5 || len(b.Reference.Tasks) != 0 {
		t.Fatalf("group/root accounting tasks=%d communities=%d roots=%d oldtasks=%d", len(v.Index), eligible, len(o.state.Partition.Roots), len(b.Reference.Tasks))
	}
	seenContext := false
	pluralRoots := false
	for _, entry := range v.Index {
		packet, parts := readWholePacket(t, o, run, entry.Task)
		if packet.Version != ReferenceVersion || len(packet.Roots) == 0 {
			t.Fatal("plural root identity missing")
		}
		pluralRoots = pluralRoots || len(packet.Roots) == 2
		delivered := map[string]bool{}
		for _, part := range parts {
			if part.Section == "member" {
				if len(part.Content) == 0 {
					t.Fatal("available body omitted")
				}
				delivered[part.MemberID] = true
			}
			if part.Section == "member-info" && bytes.Contains(part.Content, []byte("y.go")) {
				seenContext = true
			}
		}
		for _, id := range packet.Members {
			if !delivered[id] {
				t.Fatal("community member not delivered")
			}
		}
		selector, _ := (&referenceReader{ref: effectiveReference(o.state)}).groupSelector(entry.Evidence)
		if len(packet.Members) != len(selector.Members) {
			t.Fatal("whole-run manifest leaked into group")
		}
	}
	if !seenContext || !pluralRoots {
		t.Fatal("nonroot source not delivered")
	}
	first := v.Index[0].Task
	page, err := o.ReadContext(context.Background(), run, Selection{Packet: &PacketRequest{Task: first, Page: PageRequest{Size: 1}}})
	if err != nil {
		t.Fatal(err)
	}
	submit := func(task Task, a Answer) {
		t.Helper()
		if _, err := fixtureSubmit(t, o, context.Background(), run, task.ID, task.Revision, a); err != nil {
			t.Fatal(err)
		}
	}
	submit(first, Answer{Actor: "controlled-author", Description: controlledDescription})
	if _, err := o.ReadContext(context.Background(), run, Selection{Packet: &PacketRequest{Task: first, Page: PageRequest{After: page.Page.Next}}}); !errors.Is(err, ErrStale) {
		t.Fatalf("stale author packet accepted: %v", err)
	}
	items, _ := replay(o.state)
	review := items[0].Task
	packet, parts := readWholePacket(t, o, run, review)
	var candidate []byte
	for _, part := range parts {
		if part.Section == "candidate" {
			candidate = append(candidate, part.Content...)
		}
	}
	if !bytes.Equal(candidate, controlledDescription) || packet.RejectionReading != nil {
		t.Fatal("review changed bytes or inherited rejection")
	}
	if _, err := fixtureSubmit(t, o, context.Background(), run, review.ID, review.Revision, Answer{Actor: "controlled-author", Review: &Decision{Candidate: items[0].Candidate.ID, Approve: true, Reason: "fixture"}}); !errors.Is(err, ErrInvalid) {
		t.Fatal("author self review allowed")
	}
	submit(review, Answer{Actor: "controlled-reviewer", Review: &Decision{Candidate: items[0].Candidate.ID, Approve: true, Reason: "Controlled protocol approval; not semantic acceptance"}})
	items, _ = replay(o.state)
	approved := items[0].Reviewed
	q := ReviewedRequest{Evidence: first.Evidence, Candidate: approved.ID, Revision: approved.Revision}
	approvedView, err := o.ReadContext(context.Background(), run, Selection{Reviewed: &q})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(approvedView.Reviewed.Description, controlledDescription) || len(approvedView.Reviewed.Sources) < 2 {
		t.Fatal("approved exact bytes or plural sources lost")
	}
	wire, _ := json.Marshal(approvedView.Reviewed)
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(wire, &fields)
	if _, ok := fields["Source"]; ok {
		t.Fatal("scalar source survived current format")
	}
	correction := bytes.Replace(controlledDescription, []byte("Controlled behavior"), []byte("Corrected behavior"), 1)
	submit(items[0].Task, Answer{Actor: "controlled-correction-author", Description: correction})
	current, err := o.ReadContext(context.Background(), run, Selection{Reviewed: &q})
	if err != nil || !bytes.Equal(current.Reviewed.Description, controlledDescription) {
		t.Fatal("pending correction replaced approval", err)
	}
	items, _ = replay(o.state)
	readWholePacket(t, o, run, items[0].Task)
	submit(items[0].Task, Answer{Actor: "controlled-rejector", Review: &Decision{Candidate: items[0].Candidate.ID, Approve: false, Reason: "Controlled correction feedback"}})
	items, _ = replay(o.state)
	authorPacket, _ := readWholePacket(t, o, run, items[0].Task)
	if authorPacket.RejectionReading == nil {
		t.Fatal("correction feedback unreachable")
	}
	submit(items[0].Task, Answer{Actor: "controlled-correction-author-2", Description: correction})
	items, _ = replay(o.state)
	readWholePacket(t, o, run, items[0].Task)
	submit(items[0].Task, Answer{Actor: "controlled-reviewer-2", Review: &Decision{Candidate: items[0].Candidate.ID, Approve: true, Reason: "Controlled exact correction approval"}})
	if _, err := o.ReadContext(context.Background(), run, Selection{Reviewed: &q}); !errors.Is(err, ErrStale) {
		t.Fatal("old reviewed selection not stale")
	}
	items, _ = replay(o.state)
	q.Candidate, q.Revision = items[0].Reviewed.ID, items[0].Reviewed.Revision
	final, err := o.ReadContext(context.Background(), run, Selection{Reviewed: &q})
	if err != nil || !bytes.Equal(final.Reviewed.Description, correction) {
		t.Fatal("correction replay lost", err)
	}
	reopened, err := ReopenReferenceContext(context.Background(), o.path, deps)
	if err != nil {
		t.Fatal(err)
	}
	items, _ = replay(reopened.state)
	if !bytes.Equal(items[0].Reviewed.Description, correction) {
		t.Fatal("offline correction lost")
	}
	discovered, err := reopened.ReadContext(context.Background(), run, Selection{Discovery: &DiscoveryRequest{Name: "F0", Page: PageRequest{Size: 100}}})
	if err != nil || discovered.Discovery == nil {
		t.Fatal("native discovery unavailable after grouping", err)
	}
	structure, err := reopened.ReadContext(context.Background(), run, Selection{Structure: true})
	if err != nil || len(structure.Structure.Proposal) != 0 || structure.ReferenceEvidence != nil || structure.Structure.Partition != digest(expectedBytes) || structure.Page.Total != len(o.state.Partition.Communities) {
		t.Fatalf("Structure is not a bounded actual partition page: err=%v Proposal=%q ReferenceEvidence=%t PartitionMatch=%t Total=%d ExpectedTotal=%d", err, structure.Structure.Proposal, structure.ReferenceEvidence != nil, structure.Structure.Partition == digest(expectedBytes), structure.Page.Total, len(o.state.Partition.Communities))
	}
	after, err := publication.ReadObjectExactContext(context.Background(), deps.Artifacts, census.CaptureArtifactPrefix, b.Reference.Acquisition)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("acquisition object mutated", err)
	}
	entries, err := os.ReadDir(deps.Artifacts.Path())
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), "preparation") {
			t.Fatal("standalone preparation artifact created")
		}
	}
}

func TestGroupedSnapshotAdmission(t *testing.T) {
	b, deps, _ := sourceBatch(t)
	o, _, v := startGroupFixture(t, b, deps, nil)
	if v.Status != "ready" {
		t.Fatal(v.Failure)
	}
	for _, version := range []int{1, 2, 3, 4, 5, 7} {
		s := clone(o.state)
		s.Version = version
		body, _ := json.Marshal(s)
		raw, _ := json.Marshal(envelope{Digest: digest(body), State: s})
		path := filepath.Join(t.TempDir(), "old.json")
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := ReopenReferenceContext(context.Background(), path, deps); !errors.Is(err, ErrUnsupported) {
			t.Fatalf("unsupported snapshot %d admitted: %v", version, err)
		}
	}
	writeCompact := func(s snapshot) string {
		t.Helper()
		s = persistedSnapshot(s)
		body, _ := json.Marshal(s)
		raw, _ := json.Marshal(envelope{Digest: digest(body), State: s})
		path := filepath.Join(t.TempDir(), "compact.json")
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	if _, err := ReopenReferenceContext(context.Background(), writeCompact(o.state), deps); err != nil {
		t.Fatal("valid compact admission control", err)
	}
	for name, mutate := range map[string]func(*snapshot){
		"membership": func(s *snapshot) { s.Partition.Communities[0].Members = []string{"unknown"} },
		"tasks":      func(s *snapshot) { s.Partition.Tasks[0].Members = s.Partition.Tasks[0].Members[:1] },
		"source":     func(s *snapshot) { s.Partition.Members[0].Source.Digest = digest([]byte("other")) },
		"missing":    func(s *snapshot) { s.Partition = nil },
	} {
		t.Run(name, func(t *testing.T) {
			s := clone(o.state)
			mutate(&s)
			_, err := ReopenReferenceContext(context.Background(), writeCompact(s), deps)
			if !errors.Is(err, ErrInvalid) {
				t.Fatal("rehashed corrupted partition admitted", err)
			}
			want := map[string]string{"membership": "capture selector/source binding", "tasks": "capture selector/source binding", "source": "capture selector/source binding"}[name]
			if want != "" && !strings.Contains(err.Error(), want) {
				t.Fatalf("did not reach named semantic guard: want %q, got %v", want, err)
			}
		})
	}
	failed, _, v := startGroupFixture(t, b, deps, errors.New("controlled cleanup failure"))
	if v.Status != "failed" || len(initial(failed.state)) != 0 {
		t.Fatal("failed acquisition fell back to per-root readiness")
	}
}

func TestGroupedNoEligibleOwner(t *testing.T) {
	cd, ref, _, _ := projectionFixture(t, projectionOptions{noPlan: true})
	deps := ReferenceDependencies{Artifacts: cd.Artifacts, Objects: cd.Objects}
	b, err := BatchFromCensus(context.Background(), ref, deps)
	if err != nil {
		t.Fatal(err)
	}
	o, _, v := startGroupFixture(t, b, deps, nil)
	if v.Status != "failed" || !strings.Contains(v.Failure, "INSUFFICIENT") || len(initial(o.state)) != 0 {
		t.Fatalf("zero eligible became ready/fallback: %+v", v)
	}
	if o.state.Partition == nil || len(o.state.Partition.Members) == 0 {
		t.Fatal("taskless capture coverage lost")
	}
	bad := persistedSnapshot(o.state)
	bad.Status = "ready"
	bad.Failure = ""
	body, _ := json.Marshal(bad)
	encoded, _ := json.Marshal(envelope{Digest: digest(body), State: bad})
	path := o.path + ".invalid-ready"
	if err = os.WriteFile(path, encoded, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = ReopenReferenceContext(context.Background(), path, deps); !errors.Is(err, ErrInvalid) {
		t.Fatal("zero eligible ready snapshot admitted", err)
	}
}

func TestGroupedNoEligibleDoesNotReady(t *testing.T) {
	cd, ref, _, _ := projectionFixture(t, projectionOptions{supportOnly: true})
	deps := ReferenceDependencies{Artifacts: cd.Artifacts, Objects: cd.Objects}
	b, err := BatchFromCensus(context.Background(), ref, deps)
	if err != nil {
		t.Fatal(err)
	}
	o, _, v := startGroupFixture(t, b, deps, nil)
	if v.Status != "ready" {
		t.Fatal(v.Failure)
	}
	reader, err := o.referenceReader(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	view, err := reader.structure(&StructuralEvidence{})
	if err != nil {
		t.Fatal(err)
	}
	noTarget := false
	for _, c := range view.Communities {
		if c.Disposition == "NO_SELECTED_TARGET" {
			noTarget = true
			if c.Evidence != "" || len(c.Targets) != 0 {
				t.Fatal("support-only community has phantom task")
			}
		}
	}
	if !noTarget || len(view.Communities) != len(o.state.Partition.Communities) {
		t.Fatal("support-only community coverage vanished")
	}
}

type unavailableGroupObjects struct{ ReferenceObjects }

func (s unavailableGroupObjects) Get(sourceobject.Identity) (sourceobject.Object, error) {
	return sourceobject.Object{}, errors.New("controlled grouping dependency missing")
}

func validSourceBatchDeadlineDiagnostic(line string) bool {
	// Initialize's RPC select can take a ready response instead of ctx.Done.
	// Acquire then checks ctx.Err at entry, so no later phase is valid here.
	fields := strings.Fields(line)
	if len(fields) != 3 || (fields[0] != "phase=initialize" && fields[0] != "phase=acquire") || fields[2] != "context_budget=0s" || !strings.HasPrefix(fields[1], "elapsed=") {
		return false
	}
	elapsed, err := time.ParseDuration(strings.TrimPrefix(fields[1], "elapsed="))
	return err == nil && elapsed >= 0
}

// Run the real Fatal/Goexit path in this test executable, retaining Go's cleanup
// behavior without failing the parent. The existing root owns qualification.
func checkSourceBatchSetupDeadline(t *testing.T) {
	const childEnv = "LSP_TRACE_SOURCE_BATCH_DEADLINE_CHILD"
	const cleanupMarker = "sourceBatch setup child cleanup complete"
	if os.Getenv(childEnv) == "1" {
		// Registered first, so this runs after the helper's pipe and temp cleanup.
		t.Cleanup(func() { t.Log(cleanupMarker) })
		sourceBatchWithSetupTimeout(t, 0)
		return // A missing setup deadline must make this child succeed, not fail.
	}
	t.Run("diagnostic-format", func(t *testing.T) {
		for _, tc := range []struct {
			line string
			want bool
		}{
			{"phase=initialize elapsed=0s context_budget=0s", true},
			{"phase=acquire elapsed=586.394µs context_budget=0s", true},
			{"", false},
			{"phase=initialize context_budget=0s", false},
			{"phase=initialize elapsed=1ms", false},
			{"phase=initialize elapsed=1ms context_budget=30s", false},
			{"phase=initialize elapsed=-1ns context_budget=0s", false},
			{"phase=initialize elapsed=invalid context_budget=0s", false},
			{"phase=initialize duration=1ms context_budget=0s", false},
			{"phase=initialize elapsed=1ms context_budget=0s extra", false},
		} {
			if got := validSourceBatchDeadlineDiagnostic(tc.line); got != tc.want {
				t.Errorf("diagnostic %q: valid=%v, want %v", tc.line, got, tc.want)
			}
		}
		for _, phase := range []string{"workspace", "shutdown", "record", "publication-root", "source-store", "encode-record", "ReferenceBatch", "remove-workspace", "unknown", ""} {
			line := "phase=" + phase + " elapsed=1ms context_budget=0s"
			if validSourceBatchDeadlineDiagnostic(line) {
				t.Errorf("accepted unsupported setup deadline phase: %q", phase)
			}
		}
	})
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// Independent process watchdogs also bound synchronous work and cleanup.
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, executable,
		"-test.run=^TestGroupedPreparationFailureAndCancellation$/^setup-deadline$",
		"-test.v", "-test.count=1", "-test.timeout=10s")
	cmd.Env = append(os.Environ(), childEnv+"=1")
	raw, err := cmd.CombinedOutput()
	output := string(raw)
	var exit *exec.ExitError
	if ctx.Err() != nil || !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("expected fixture failure, not success or watchdog termination: err=%v context=%v\n%s", err, ctx.Err(), output)
	}
	if strings.Contains(output, "panic:") || strings.Contains(output, "DATA RACE") {
		t.Fatalf("unexpected child failure:\n%s", output)
	}
	for _, want := range []string{"context deadline exceeded", cleanupMarker} {
		if !strings.Contains(output, want) {
			t.Fatalf("missing %q in child output:\n%s", want, output)
		}
	}
	const diagnostic = "sourceBatch setup failed: "
	if strings.Count(output, diagnostic) != 1 {
		t.Fatalf("expected one setup diagnostic:\n%s", output)
	}
	_, suffix, _ := strings.Cut(output, diagnostic)
	line, _, _ := strings.Cut(suffix, "\n")
	if !validSourceBatchDeadlineDiagnostic(line) {
		t.Fatalf("unexpected setup diagnostic: %q", line)
	}
}

func TestGroupedPreparationFailureAndCancellation(t *testing.T) {
	if !t.Run("setup-deadline", checkSourceBatchSetupDeadline) {
		return
	}
	b, deps, _ := sourceBatch(t)
	bad := deps
	bad.Objects = unavailableGroupObjects{deps.Objects}
	path := filepath.Join(t.TempDir(), "inventory.json")
	if o, _, err := StartRetained(context.Background(), path, b.Reference.Acquisition, nil, bad); err == nil || o != nil {
		t.Fatal("failed preparation exposed fallback owner")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("failed preparation published state", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if o, _, err := StartRetained(ctx, path, b.Reference.Acquisition, nil, deps); !errors.Is(err, context.Canceled) || o != nil {
		t.Fatal("canceled preparation published owner", err)
	}
}

func inSubset(raw []byte, i int) []string {
	var d sg.Document
	_ = json.Unmarshal(raw, &d)
	return d.Math.Partition.Communities[i].Members
}
