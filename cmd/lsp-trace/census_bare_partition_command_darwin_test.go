//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"golang.org/x/sys/unix"
	"io"
	ai "lsp-trace/internal/applicationinventory"
	"lsp-trace/internal/censusresult"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Real command and starter, with PATH containing only the synthetic wire peer.
func TestExplicit64PacketBareCommand(t *testing.T) {
	runMixedRelationshipFixture(t, "process-packets-capped")
}
func TestCorruptProposalView(t *testing.T) { runMixedRelationshipFixture(t, "process-corrupt-view") }
func TestPreparationPacketRefusal(t *testing.T) {
	t.Setenv("PINNED_PREP_CONTROL", "packets")
	runMixedRelationshipFixture(t, "process-prep35")
}
func TestPreparationBytesRefusal(t *testing.T) {
	t.Setenv("PINNED_PREP_CONTROL", "bytes")
	runMixedRelationshipFixture(t, "process-prep35")
}
func TestPreparationSpentHandoff(t *testing.T) {
	t.Setenv("PINNED_PREP_CONTROL", "handoff")
	runMixedRelationshipFixture(t, "process-prep35")
}
func TestPreparationSpentInput(t *testing.T) {
	t.Setenv("PINNED_PREP_CONTROL", "spent")
	runMixedRelationshipFixture(t, "process-prep35")
}
func TestPinnedFirstDelivery35(t *testing.T) {
	t.Setenv("PINNED_PREP_PATH", "first-delivery")
	runMixedRelationshipFixture(t, "process-prep35")
}
func TestPinnedPreparation35(t *testing.T)        { runMixedRelationshipFixture(t, "process-prep35") }
func TestAggregateBareCommand(t *testing.T)       { runMixedRelationshipFixture(t, "process-aggregate") }
func TestAbove64PacketBareCommand(t *testing.T)   { runMixedRelationshipFixture(t, "process-packets") }
func TestFifteenBareCommand(t *testing.T)         { runMixedRelationshipFixture(t, "process-fifteen") }
func TestBarePartitionCommand(t *testing.T)       { runMixedRelationshipFixture(t, "process") }
func TestFourRootIncrementalCommand(t *testing.T) { runMixedRelationshipFixture(t, "process-four") }
func TestFourRootLimitDuringCompletion(t *testing.T) {
	runMixedRelationshipFixture(t, "process-limit-progress")
}
func TestFourRootCumulativeCommand(t *testing.T) { runMixedRelationshipFixture(t, "process-heavy") }
func TestFourRootSpentCommand(t *testing.T)      { runMixedRelationshipFixture(t, "process-spent") }
func TestFourRootCappedCommand(t *testing.T)     { runMixedRelationshipFixture(t, "process-capped") }

type peerRequest struct {
	Method, ID string
	Params     json.RawMessage
}

func TestPartitionCommandPeer(t *testing.T) {
	dir := os.Getenv("PARTITION_COMMAND_PEER_LOG")
	if dir == "" {
		t.Skip()
	}
	ws, e := os.Getwd()
	if e != nil {
		t.Fatal(e)
	}
	var issued []folderInventoryReply
	wire := mixedRangeWire(t, ws, &issued, os.Getenv("PARTITION_PEER_DATA"))
	go func() { _, _ = io.Copy(wire.Stdin(), os.Stdin); wire.Stdin().Close() }()
	finished := make(chan struct{})
	go func() { io.Copy(os.Stdout, wire.Stdout()); close(finished) }()
	<-wire.done
	wire.output.Close()
	<-finished
	rows := make([]peerRequest, 0, len(issued))
	for _, q := range issued {
		rows = append(rows, peerRequest{q.method, q.id, q.params})
	}
	raw, e := json.Marshal(rows)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(dir, fmt.Sprint(os.Getpid())), raw, 0600); e != nil {
		t.Fatal(e)
	}
	os.Exit(0)
}
func verifyBareCommand(t *testing.T, ws, home, bin string, files map[string]string, mode string) {
	t.Helper()
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	logDir := t.TempDir()
	peer := filepath.Join(bin, "gopls")
	script := "#!/bin/sh\nexec '" + strings.ReplaceAll(exe, "'", "'\\''") + "' -test.run='^TestPartitionCommandPeer$'\n"
	if e = os.WriteFile(peer, []byte(script), 0700); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	args := []string{"-test.run=^TestFirstDescribeProcess$", "--", "census"}
	if mode == "process-capped" {
		args = append(args, "--completion-byte-limit", "10000000")
	}
	if mode == "process-limit-progress" {
		args = append(args, "--completion-byte-limit", "67108864")
	}
	if mode == "process-packets-capped" {
		args = append(args, "--completion-packet-limit", "64")
	}
	if mode == "process-prep35" {
		switch os.Getenv("PINNED_PREP_CONTROL") {
		case "handoff":
			args = append(args, "--completion-packet-limit", "36")
		case "packets":
			args = append(args, "--completion-packet-limit", "1")
		case "bytes":
			args = append(args, "--completion-byte-limit", "70000000")
		}
	}
	cmd := exec.CommandContext(ctx, exe, append(args, ws)...)
	variant := "scoped"
	if mode != "process" {
		variant = ""
	}
	sources, _ := numberedFolder(mode)
	if sources > 0 {
		variant = strings.TrimPrefix(mode, "process-")
	}
	cmd.Env = append(os.Environ(), "PARTITION_COMMAND_PEER_LOG="+logDir, "PARTITION_PEER_DATA="+variant, "CENSUS_FIRST_DESCRIBE_CHILD=consumer")
	var diag strings.Builder
	cmd.Stderr = &diag
	raw, e := cmd.Output()
	if mode == "process-capped" {
		var owner struct{ RunID, Store string }
		var payload json.RawMessage
		dec := json.NewDecoder(strings.NewReader(diag.String()))
		if e == nil || len(raw) != 0 || dec.Decode(&owner) != nil || owner.RunID == "" || dec.Decode(&payload) != nil {
			t.Fatal("expected pre-task capacity refusal", e, string(raw), diag.String())
		}
		d, err := censusresult.DecodeCapacityDiagnostic(bytes.TrimSpace(payload))
		if err != nil || d.Reason != "CAPACITY_BYTES" || d.Metrics == nil || d.Metrics.Limit != 10000000 || d.Metrics.Protected <= d.Metrics.Available || d.Metrics.Spent == 0 || d.Action != "STOP" {
			t.Fatal("not an explicit byte deficit", string(payload), err)
		}
		for _, pattern := range []string{"inventory-run-*", "inventory-accepted-*", "inventory-output-*"} {
			matches, err := filepath.Glob(filepath.Join(owner.Store, "durable", pattern))
			if err != nil || len(matches) != 0 {
				t.Fatal("refused completion published state", matches, err)
			}
		}
		peers, err := os.ReadDir(logDir)
		if err != nil || len(peers) != 2 {
			t.Fatal("wrong provider starts", err, len(peers))
		}
		t.Logf("before first task: spent=%d available=%d protected=%d deficit=%d", d.Metrics.Spent, d.Metrics.Available, d.Metrics.Protected, d.Metrics.Deficit)
		return
	}
	if e != nil && mode == "process-prep35" {
		for _, m := range []string{"partition-*/observation.json", "durable/inventory-preparation-source-*.json", "durable/inventory-evidence-*.json", "durable/inventory-state-*.json", "durable/inventory-run-*"} {
			paths, _ := filepath.Glob(filepath.Join(home, "Library/Application Support/lsp-trace/census/durable-quota-v1", m))
			t.Log(m, len(paths))
		}
	}
	if e != nil {
		t.Fatal(e, diag.String())
	}
	ranges := 2
	if sources > 0 {
		ranges = (sources + 16) / 16
	}
	entries, e := os.ReadDir(logDir)
	if e != nil || len(entries) != ranges {
		t.Fatal("wrong synthetic peer count", ranges, entries, e)
	}
	issued := make([][]folderInventoryReply, ranges)
	for _, entry := range entries {
		b, e := os.ReadFile(filepath.Join(logDir, entry.Name()))
		var rows []peerRequest
		if e != nil || json.Unmarshal(b, &rows) != nil {
			t.Fatal("peer log", e)
		}
		seenDocs := map[string]bool{}
		docs := 0
		for _, q := range rows {
			if q.Method == "textDocument/documentSymbol" {
				var params struct{ TextDocument struct{ URI string } }
				if json.Unmarshal(q.Params, &params) != nil || params.TextDocument.URI == "" || seenDocs[params.TextDocument.URI] {
					t.Fatal("duplicate or missing document supply", q)
				}
				seenDocs[params.TextDocument.URI] = true
				docs++
			}
		}
		i := 0
		if sources > 0 {
			i = -1
			for _, q := range rows {
				if q.Method != "textDocument/documentSymbol" {
					continue
				}
				var p struct{ TextDocument struct{ URI string } }
				json.Unmarshal(q.Params, &p)
				file := filepath.Base(p.TextDocument.URI)
				var k int
				r := 0
				if file != "go.mod" {
					if _, e := fmt.Sscanf(file, "s%03d.go", &k); e != nil {
						t.Fatal(file)
					}
					r = (k + 1) / 16
				}
				if i >= 0 && i != r {
					t.Fatal("foreign document", file)
				}
				i = r
			}
			if i < 0 || docs != min(16, sources+1-i*16) {
				t.Fatal("wrong document requests", i, docs)
			}
		} else if docs == 1 {
			i = 1
		} else if docs != 16 {
			t.Fatal("unexpected serviced range", docs)
		}
		if issued[i] != nil {
			t.Fatal("duplicate provider for range", i)
		}
		for _, q := range rows {
			issued[i] = append(issued[i], folderInventoryReply{method: q.Method, id: q.ID, params: q.Params})
		}
	}
	if mode == "process-spent" {
		verifySpentFolder(t, exe, raw)
		return
	}
	if mode == "process-limit-progress" {
		variant = "heavy-capped"
	}
	if mode == "process-corrupt-view" {
		variant = "corrupt-view"
	}
	if mode == "process-heavy" {
		variant = "heavy"
	}
	if e := os.Remove(peer); e != nil {
		t.Fatal(e)
	}
	if mode == "process-prep35" {
		if e := os.RemoveAll(ws); e != nil {
			t.Fatal(e)
		}
	}
	verifyScopedRanges(t, ws, home, files, issued, raw, variant)
}

// An accepted claim whose semantic body fails must not be repaired by replay.
func verifySpentFolder(t *testing.T, exe string, first []byte) {
	t.Helper()
	var task ai.DurableTask
	if json.Unmarshal(first, &task) != nil || task.Phase != "Describe" {
		t.Fatal("missing task")
	}
	invoke := func(op string, body []byte, success bool) []byte {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		args := task.Contract.Operations[op]
		cmd := exec.CommandContext(ctx, exe, append([]string{"-test.run=^TestFirstDescribeProcess$", "--"}, args[1:]...)...)
		cmd.Env = append(os.Environ(), "CENSUS_FIRST_DESCRIBE_CHILD=consumer")
		cmd.Stdin = bytes.NewReader(body)
		out, e := cmd.Output()
		if (e == nil) != success || (!success && len(out) != 0) {
			t.Fatal(op, e, string(out))
		}
		return out
	}
	invoke("submit", []byte("{}\n"), false)
	spent := invoke("current_task", nil, true)
	var v ai.DurableTask
	if json.Unmarshal(spent, &v) != nil || v.TaskID != task.TaskID || v.Status != "UNCERTAIN_SPENT" || v.Used <= task.Used || v.Work != v.Used*32 {
		t.Fatal("claim not preserved", v.Status, v.Used)
	}
	invoke("submit", []byte(task.Contract.Example), false)
	invoke("result", nil, false)
	if !bytes.Equal(spent, invoke("current_task", nil, true)) {
		t.Fatal("replayed interrupted claim")
	}
}

// Keep the writer open. The read end becomes non-readable only after the child
// consumed the prefix; EOF and hence an admissible submission cannot occur.
func interruptPartialSubmit(t *testing.T, exe string, argv []string) {
	t.Helper()
	r, w, e := os.Pipe()
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	defer w.Close()
	if _, e = w.Write([]byte("{")); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, append([]string{"-test.run=^TestFirstDescribeProcess$", "--"}, argv[1:]...)...)
	cmd.Stdin = r
	cmd.Env = append(os.Environ(), "CENSUS_FIRST_DESCRIBE_CHILD=consumer")
	if e = cmd.Start(); e != nil {
		t.Fatal(e)
	}
	defer func() {
		if cmd.ProcessState == nil {
			cmd.Process.Kill()
			cmd.Wait()
		}
	}()
	fds := []unix.PollFd{{Fd: int32(r.Fd()), Events: unix.POLLIN}}
	for {
		ready, e := unix.Poll(fds, 0)
		if e != nil || ctx.Err() != nil {
			t.Fatal("partial input not consumed", e, ctx.Err())
		}
		if ready == 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if e := cmd.Process.Kill(); e != nil {
		t.Fatal(e)
	}
	if e := cmd.Wait(); e == nil {
		t.Fatal("expected interrupted process")
	}
}

// Kill only in this subprocess test after the production handler has closed
// the store and is writing its successful response. No production failpoint.
type lostPrepareReply struct{}

func (lostPrepareReply) Write([]byte) (int, error) {
	return 0, syscall.Kill(os.Getpid(), syscall.SIGKILL)
}
func TestLostPreparationReplyProcess(t *testing.T) {
	if os.Getenv("PREP_LOST_REPLY_CHILD") == "" {
		t.Skip()
	}
	at := slices.Index(os.Args, "--")
	if at < 0 {
		t.Fatal("missing operation")
	}
	rc := runCensusDurable(os.Args[at+1:], os.Stdin, lostPrepareReply{}, os.Stderr)
	t.Fatal("expected kill during committed reply", rc)
}
func killPreparationBeforeReply(t *testing.T, exe string, argv []string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, append([]string{"-test.run=^TestLostPreparationReplyProcess$", "--"}, argv[3:]...)...)
	cmd.Env = append(os.Environ(), "PREP_LOST_REPLY_CHILD=1")
	out, e := cmd.Output()
	x, ok := e.(*exec.ExitError)
	if !ok || ctx.Err() != nil || x.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL || len(out) != 0 {
		t.Fatal("not a killed reply", e, string(out))
	}
}
