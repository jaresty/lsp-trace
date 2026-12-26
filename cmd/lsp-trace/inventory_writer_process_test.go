package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	inv "lsp-trace/inventory"
)

// Test-only barriers exercise the actual CLI handlers in independent processes.
// The existing controlled marker waiter observes entry; a dedicated stdin pipe
// carries explicit release. Watchdogs bound failures, never order operations.
// Each child has its own temporary marker and pipe; no network is involved.
const inventoryProcessTimeout = 2 * time.Minute

type inventoryProcessGate struct {
	marker string
	used   bool
}

func (g *inventoryProcessGate) wait() {
	if g.used {
		return
	}
	g.used = true
	if err := os.WriteFile(g.marker, []byte("entered"), 0600); err != nil {
		panic(err)
	}
	var b [1]byte
	if _, err := io.ReadFull(os.Stdin, b[:]); err != nil || b[0] != 2 {
		panic(fmt.Sprintf("invalid gate release: %v", err))
	}
}

type inventoryGatedReader struct {
	gate   *inventoryProcessGate
	reader io.Reader
}

func (r inventoryGatedReader) Read(p []byte) (int, error) { r.gate.wait(); return r.reader.Read(p) }

type inventoryGatedWriter struct {
	gate   *inventoryProcessGate
	writer io.Writer
}

func (w inventoryGatedWriter) Write(p []byte) (int, error) { w.gate.wait(); return w.writer.Write(p) }

func TestInventoryCLIProcessHelper(t *testing.T) {
	if os.Getenv("INVENTORY_CLI_PROCESS") != "1" {
		return
	}
	var args []string
	if json.Unmarshal([]byte(os.Getenv("INVENTORY_CLI_ARGS")), &args) != nil {
		os.Exit(90)
	}
	var in io.Reader = os.Stdin
	var out io.Writer = os.Stdout
	if mode := os.Getenv("INVENTORY_CLI_GATE"); mode != "" {
		// Only the bounded test answer travels through this environment value.
		// Stdin is reserved for release, so output gating cannot deadlock while
		// the production handler reads its complete answer before writing.
		in = strings.NewReader(os.Getenv("INVENTORY_CLI_INPUT"))
		g := &inventoryProcessGate{marker: os.Getenv("INVENTORY_CLI_GATE_MARKER")}
		if mode == "input" {
			in = inventoryGatedReader{g, in}
		} else {
			out = inventoryGatedWriter{g, out}
		}
	}
	if len(args) > 0 && args[0] == "census" {
		os.Exit(runCensusWithDependencies(args[1:], out, os.Stderr, censusRunnerDependencies{}))
	}
	os.Exit(runInventory(context.Background(), args, in, out, os.Stderr))
}

type inventoryCLIProcess struct {
	cmd            *exec.Cmd
	stdout, stderr bytes.Buffer
	gate           io.WriteCloser
	marker         string
	done           chan struct{}
	completion     chan inventoryReferenceRunResult
	result         inventoryReferenceRunResult // read only after done closes
}

func inventoryStartProcess(t *testing.T, mode string, a any, args ...string) *inventoryCLIProcess {
	t.Helper()
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(t.Context(), inventoryProcessTimeout)
	p := &inventoryCLIProcess{
		cmd:  exec.CommandContext(ctx, exe, "-test.run=^TestInventoryCLIProcessHelper$"),
		done: make(chan struct{}), completion: make(chan inventoryReferenceRunResult, 1),
	}
	p.cmd.WaitDelay = inventoryProcessTimeout
	argv, _ := json.Marshal(args)
	p.cmd.Env = append(os.Environ(), "INVENTORY_CLI_PROCESS=1", "INVENTORY_CLI_ARGS="+string(argv), "INVENTORY_CLI_GATE="+mode)
	var input []byte
	if a != nil {
		input, e = json.Marshal(a)
		if e != nil {
			cancel()
			t.Fatal(e)
		}
	}
	p.cmd.Stdout = &p.stdout
	p.cmd.Stderr = &p.stderr
	if mode == "" {
		p.cmd.Stdin = bytes.NewReader(input)
	} else {
		p.marker = filepath.Join(t.TempDir(), "entered")
		p.cmd.Env = append(p.cmd.Env, "INVENTORY_CLI_GATE_MARKER="+p.marker, "INVENTORY_CLI_INPUT="+string(input))
		p.gate, e = p.cmd.StdinPipe()
		if e != nil {
			cancel()
			t.Fatal(e)
		}
	}
	if e = p.cmd.Start(); e != nil {
		cancel()
		if p.gate != nil {
			_ = p.gate.Close()
		}
		t.Fatal(e)
	}
	// Exactly one waiter owns process and output-copy joins. An early exit is
	// visible to the marker waiter rather than hidden behind its deadline.
	go func() {
		err := p.cmd.Wait()
		code := 0
		if err != nil {
			// Preserve failure for Wait/copy/deadline errors even if the child
			// itself reported exit zero.
			code = 1
		}
		p.result = inventoryReferenceRunResult{code: code, stdout: p.stdout.String(), stderr: p.stderr.String()}
		p.completion <- p.result
		close(p.done)
	}()
	t.Cleanup(func() {
		cancel()
		if p.gate != nil {
			_ = p.gate.Close()
		}
		<-p.done
	})
	return p
}

func (p *inventoryCLIProcess) barrier(t *testing.T) {
	t.Helper()
	deadline := time.NewTimer(inventoryProcessTimeout)
	defer deadline.Stop()
	ticks := time.NewTicker(time.Millisecond)
	defer ticks.Stop()
	if err := waitInventoryReferencePeer(p.marker, p.completion, deadline.C, ticks.C); err != nil {
		t.Fatal("CLI process barrier:", err)
	}
}

func (p *inventoryCLIProcess) resume(t *testing.T) {
	t.Helper()
	if _, err := p.gate.Write([]byte{2}); err != nil {
		t.Fatal("gate release:", err)
	}
	if err := p.gate.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
		t.Fatal("gate release close:", err)
	}
}

func (p *inventoryCLIProcess) finish() (int, string, string) {
	<-p.done
	return p.result.code, p.result.stdout, p.result.stderr
}

func inventoryProcessFixture(t *testing.T) (string, inv.RunID, inv.Task) {
	t.Helper()
	directory, v := inventoryCanonicalFixture(t)
	if v.Status != "ready" || len(v.Index) == 0 {
		t.Fatal("canonical fixture not ready", v)
	}
	return directory, v.Run, v.Index[0].Task
}
func inventoryProcessAnswer(role string) inv.Answer {
	return inv.Answer{Description: []byte(fmt.Sprintf(`{"verdict":"COMPLETE","target_role":%q,"consumer_need":{"status":"UNRESOLVED","value":""},"provided_behavior":{"value":"declares a synthetic function","consumer_relative":false},"boundary_contribution":"controlled fixture","limitations":["not runtime evidence"]}`, role))}
}
func inventorySubmitArgs(path string, run inv.RunID, task inv.Task) []string {
	return []string{"submit", path, string(run), string(task.ID), strconv.FormatUint(uint64(task.Revision), 10), "controlled-author"}
}
func inventoryAccepted(t *testing.T, p *inventoryCLIProcess) inv.Receipt {
	t.Helper()
	code, raw, diagnostic := p.finish()
	if code != 0 {
		t.Fatalf("expected accepted submission: %s", diagnostic)
	}
	var result struct{ Receipt *inv.Receipt }
	if e := json.Unmarshal([]byte(raw), &result); e != nil || result.Receipt == nil || result.Receipt.Duplicate {
		t.Fatalf("invalid acceptance %s: %v", raw, e)
	}
	return *result.Receipt
}

func TestInventoryCLIConflictingProcessesReload(t *testing.T) {
	path, run, task := inventoryProcessFixture(t)
	args := inventorySubmitArgs(path, run, task)
	firstAnswer, secondAnswer := inventoryProcessAnswer("first"), inventoryProcessAnswer("second")
	first := inventoryStartProcess(t, "input", firstAnswer, args...)
	first.barrier(t)
	inventoryExpectReleased(t, filepath.Join(path, "inventory.json"))
	second := inventoryStartProcess(t, "input", secondAnswer, args...)
	second.barrier(t)
	inventoryExpectReleased(t, filepath.Join(path, "inventory.json"))
	// Before the repair both processes have already reopened the same revision.
	// After repair both are only parsing; neither may yet own/load the snapshot.
	first.resume(t)
	receipt := inventoryAccepted(t, first)
	second.resume(t)
	code, _, diagnostic := second.finish()
	if code == 0 {
		t.Error("conflicting processes BOTH accepted the same task/revision")
	}
	if code != 0 && !strings.Contains(diagnostic, "stale") && !strings.Contains(diagnostic, "busy") {
		t.Errorf("unexpected conflict: %s", diagnostic)
	}
	o := inventoryCanonicalOwner(t, path)
	v, e := o.Read(run, inv.Selection{Evidence: []inv.EvidenceRef{task.Evidence}})
	if e != nil {
		t.Fatal(e)
	}
	if v.Items[0].Candidate == nil || !bytes.Equal(v.Items[0].Candidate.Description, firstAnswer.Description) {
		t.Error("first accepted update was overwritten")
	}
	firstAnswer.Actor = "controlled-author"
	retry, e := o.Submit(t.Context(), run, receipt.Task, receipt.Revision, firstAnswer)
	if e != nil || !retry.Duplicate {
		t.Errorf("accepted receipt lost after reopen: %v", e)
	}
}

func TestInventoryCLIWriterCollision(t *testing.T) {
	path, run, task := inventoryProcessFixture(t)
	args := inventorySubmitArgs(path, run, task)
	first := inventoryStartProcess(t, "output", inventoryProcessAnswer("first"), args...)
	first.barrier(t)
	// Receipt output is still inside the admitted CLI transaction. A second actual
	// process must observe busy, not an unlocked stale snapshot or another commit.
	second := inventoryStartProcess(t, "", inventoryProcessAnswer("second"), args...)
	code, _, diagnostic := second.finish()
	if code == 0 || !strings.Contains(diagnostic, "busy") {
		t.Errorf("transaction not exclusively admitted: exit=%d diagnostic=%s", code, diagnostic)
	}
	first.resume(t)
	inventoryAccepted(t, first)
}
