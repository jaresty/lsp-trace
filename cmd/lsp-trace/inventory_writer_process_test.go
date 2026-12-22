package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	inv "lsp-trace/inventory"
)

// Test-only loopback barriers exercise the actual CLI dispatcher in independent
// OS processes. Deadlines bound failures, not ordering: entry/release bytes alone
// order the operations. Each child has its own listener and random binding token.
const inventoryProcessTimeout = 2 * time.Minute

type inventoryProcessGate struct {
	conn net.Conn
	used bool
}

func (g *inventoryProcessGate) wait() {
	if g.used {
		return
	}
	g.used = true
	if _, err := g.conn.Write([]byte{1}); err != nil {
		panic(err)
	}
	var b [1]byte
	if _, err := io.ReadFull(g.conn, b[:]); err != nil || b[0] != 2 {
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
		conn, err := net.DialTimeout("tcp4", os.Getenv("INVENTORY_CLI_GATE_ADDR"), inventoryProcessTimeout)
		if err != nil {
			panic(err)
		}
		if err = conn.SetDeadline(time.Now().Add(inventoryProcessTimeout)); err != nil {
			panic(err)
		}
		if _, err = io.WriteString(conn, os.Getenv("INVENTORY_CLI_GATE_TOKEN")); err != nil {
			panic(err)
		}
		g := &inventoryProcessGate{conn: conn}
		if mode == "input" {
			in = inventoryGatedReader{g, in}
		} else {
			out = inventoryGatedWriter{g, out}
		}
	}
	os.Exit(runInventory(context.Background(), args, in, out, os.Stderr))
}

type inventoryCLIProcess struct {
	cmd            *exec.Cmd
	stdout, stderr bytes.Buffer
	gate           net.Conn
	waited         bool
}

func inventoryStartProcess(t *testing.T, mode string, a any, args ...string) *inventoryCLIProcess {
	t.Helper()
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(t.Context(), inventoryProcessTimeout)
	p := &inventoryCLIProcess{cmd: exec.CommandContext(ctx, exe, "-test.run=^TestInventoryCLIProcessHelper$")}
	p.cmd.WaitDelay = inventoryProcessTimeout
	t.Cleanup(func() {
		cancel()
		if p.gate != nil {
			_ = p.gate.Close()
		}
		if p.cmd.Process != nil && !p.waited {
			_ = p.cmd.Process.Kill()
			_ = p.cmd.Wait()
		}
	})
	argv, _ := json.Marshal(args)
	p.cmd.Env = append(os.Environ(), "INVENTORY_CLI_PROCESS=1", "INVENTORY_CLI_ARGS="+string(argv), "INVENTORY_CLI_GATE="+mode)
	var input []byte
	if a != nil {
		input, e = json.Marshal(a)
		if e != nil {
			t.Fatal(e)
		}
	}
	p.cmd.Stdin = bytes.NewReader(input)
	p.cmd.Stdout = &p.stdout
	p.cmd.Stderr = &p.stderr
	var listener *net.TCPListener
	token := ""
	if mode != "" {
		listener, e = net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if e != nil {
			t.Fatal(e)
		}
		defer listener.Close()
		if e = listener.SetDeadline(time.Now().Add(inventoryProcessTimeout)); e != nil {
			t.Fatal(e)
		}
		token = rand.Text()
		p.cmd.Env = append(p.cmd.Env, "INVENTORY_CLI_GATE_ADDR="+listener.Addr().String(), "INVENTORY_CLI_GATE_TOKEN="+token)
	}
	if e = p.cmd.Start(); e != nil {
		t.Fatal(e)
	}
	if listener != nil {
		p.gate, e = listener.Accept()
		if e != nil {
			t.Fatal("gate connect", e)
		}
		if e = p.gate.SetDeadline(time.Now().Add(inventoryProcessTimeout)); e != nil {
			t.Fatal(e)
		}
		binding := make([]byte, len(token))
		if _, e = io.ReadFull(p.gate, binding); e != nil || string(binding) != token {
			t.Fatalf("gate child binding mismatch: %v", e)
		}
	}
	return p
}
func (p *inventoryCLIProcess) barrier(t *testing.T) {
	t.Helper()
	var b [1]byte
	if _, e := io.ReadFull(p.gate, b[:]); e != nil || b[0] != 1 {
		t.Fatal("process did not reach barrier", e)
	}
}
func (p *inventoryCLIProcess) resume(t *testing.T) {
	t.Helper()
	if _, e := p.gate.Write([]byte{2}); e != nil {
		t.Fatal(e)
	}
}
func (p *inventoryCLIProcess) finish() (int, string, string) {
	e := p.cmd.Wait()
	p.waited = true
	code := 0
	if e != nil {
		code = p.cmd.ProcessState.ExitCode()
	}
	return code, p.stdout.String(), p.stderr.String()
}

func inventoryProcessFixture(t *testing.T) (string, inv.RunID, inv.Task) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "run.json")
	p := inventoryStartProcess(t, "", nil, "source-start", path, inventorySourceFixtureConfig(t))
	code, raw, err := p.finish()
	if code != 0 {
		t.Fatal(err)
	}
	var v inv.View
	if e := json.Unmarshal([]byte(raw), &v); e != nil {
		t.Fatal(e)
	}
	o, e := inv.Reopen(path)
	if e != nil {
		t.Fatal(e)
	}
	index, e := o.Read(v.Run, inv.Selection{})
	if e != nil {
		t.Fatal(e)
	}
	return path, v.Run, index.Index[0].Task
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
	inventoryExpectReleased(t, path)
	second := inventoryStartProcess(t, "input", secondAnswer, args...)
	second.barrier(t)
	inventoryExpectReleased(t, path)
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
	o, e := inv.Reopen(path)
	if e != nil {
		t.Fatal(e)
	}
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
