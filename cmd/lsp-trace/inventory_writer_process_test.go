package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	inv "lsp-trace/inventory"
)

// Test-only pipe barriers exercise the actual CLI dispatcher in independent OS
// processes. No production hook, delay, sleep or timing assumption is involved.
type inventoryProcessGate struct {
	control, signal *os.File
	used            bool
}

func (g *inventoryProcessGate) wait() {
	if g.used {
		return
	}
	g.used = true
	if _, err := g.signal.Write([]byte{1}); err != nil {
		panic(err)
	}
	var b [1]byte
	if _, err := io.ReadFull(g.control, b[:]); err != nil {
		panic(err)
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
		g := &inventoryProcessGate{control: os.NewFile(3, "release"), signal: os.NewFile(4, "entered")}
		if mode == "input" {
			in = inventoryGatedReader{g, in}
		} else {
			out = inventoryGatedWriter{g, out}
		}
	}
	os.Exit(runInventory(context.Background(), args, in, out, os.Stderr))
}

type inventoryCLIProcess struct {
	cmd              *exec.Cmd
	stdout, stderr   bytes.Buffer
	release, entered *os.File
	waited           bool
}

func inventoryStartProcess(t *testing.T, mode string, a any, args ...string) *inventoryCLIProcess {
	t.Helper()
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	p := &inventoryCLIProcess{cmd: exec.Command(exe, "-test.run=^TestInventoryCLIProcessHelper$")}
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
	var childControl, childSignal *os.File
	if mode != "" {
		childControl, p.release, e = os.Pipe()
		if e != nil {
			t.Fatal(e)
		}
		p.entered, childSignal, e = os.Pipe()
		if e != nil {
			t.Fatal(e)
		}
		p.cmd.ExtraFiles = []*os.File{childControl, childSignal}
	}
	if e = p.cmd.Start(); e != nil {
		t.Fatal(e)
	}
	if mode != "" {
		_ = childControl.Close()
		_ = childSignal.Close()
	}
	t.Cleanup(func() {
		if !p.waited {
			_ = p.cmd.Process.Kill()
			_ = p.cmd.Wait()
		}
		if p.release != nil {
			_ = p.release.Close()
			_ = p.entered.Close()
		}
	})
	return p
}
func (p *inventoryCLIProcess) barrier(t *testing.T) {
	t.Helper()
	var b [1]byte
	if _, e := io.ReadFull(p.entered, b[:]); e != nil {
		t.Fatal("process did not reach barrier", e)
	}
}
func (p *inventoryCLIProcess) resume(t *testing.T) {
	t.Helper()
	if _, e := p.release.Write([]byte{1}); e != nil {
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
	p := inventoryStartProcess(t, "", nil, "start", path, "testdata/inventory-grouped-native.json")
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
