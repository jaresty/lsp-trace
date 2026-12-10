//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	ai "lsp-trace/internal/applicationinventory"
	"lsp-trace/internal/publication"
)

func verifyIssuedSubmit(t *testing.T, issued ai.DurableTask, run func([]string) ([]byte, error), store string, ref publication.StoredObject, expired bool) {
	t.Helper()
	ops := issued.Contract.Operations
	if len(ops["submit"]) < 2 || len(ops["read"]) < 2 || len(issued.Artifacts) == 0 || issued.Contract.Example == "" {
		t.Fatal("missing issued contract")
	}
	deadline, runEnd := time.Unix(0, issued.DeadlineUnixNano), time.Unix(0, issued.RunDeadlineUnixNano)
	t.Logf("issued run=%s task=%s role=%s lease=%s run cutoff=%s", issued.RunID, issued.TaskID, issued.Role, deadline.Format(time.RFC3339Nano), runEnd.Format(time.RFC3339Nano))
	current := issued
	for current.RequiredInputNextOffset < issued.Artifacts[0].Bytes {
		out, err := run(current.Contract.Operations["read"])
		if err != nil {
			t.Fatalf("input: %v %s", err, out)
		}
		out, err = run(ops["exact_task"])
		var next ai.DurableTask
		if err != nil || json.Unmarshal(out, &next) != nil || next.Status != "PENDING" || next.RequiredInputNextOffset <= current.RequiredInputNextOffset {
			t.Fatalf("input progress: %v %.300s", err, out)
		}
		current = next
	}
	path := filepath.Join(store, "durable", "inventory-run-"+issued.RunID+".json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if expired {
		wait := time.Until(deadline.Add(30 * time.Millisecond))
		if wait > 4*time.Minute {
			t.Fatalf("unexpected lease wait %s", wait)
		}
		time.Sleep(wait)
		out, e := run(ops["exact_task"])
		var status ai.DurableTask
		decodeErr := json.Unmarshal(out, &status)
		t.Logf("post-lease task status=%s same lease=%t err=%v", status.Status, status.DeadlineUnixNano == issued.DeadlineUnixNano, e)
		if e != nil || decodeErr != nil || status.TaskID != issued.TaskID || status.Status != "EXPIRED" || status.DeadlineUnixNano != issued.DeadlineUnixNano {
			t.Errorf("task expiry not established: %v %v %.300s", e, decodeErr, out)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, exe, append([]string{"-test.run=^TestFirstDescribeProcess$", "--"}, ops["submit"][1:]...)...)
	cmd.Env = append(os.Environ(), "CENSUS_FIRST_DESCRIBE_CHILD=consumer")
	cmd.Stdin = bytes.NewBufferString(issued.Contract.Example)
	start := time.Now()
	out, err := cmd.CombinedOutput()
	end := time.Now()
	t.Logf("submit start=%s end=%s err=%v", start.Format(time.RFC3339Nano), end.Format(time.RFC3339Nano), err)
	if !expired {
		var next ai.DurableTask
		if err != nil || json.Unmarshal(out, &next) != nil || next.PreviousTaskID != issued.TaskID || next.TaskID == issued.TaskID || !end.Before(deadline) {
			t.Fatalf("live submission did not advance: %v %.1000s", err, out)
		}
		t.Logf("live contract example advanced to %s/%s", next.Phase, next.TaskID)
		return
	}
	t.Logf("expired submit output: %s", out)
	after, readErr := os.ReadFile(path)
	var exit *exec.ExitError
	if start.Before(deadline) || !errors.As(err, &exit) || exit.ExitCode() != 1 || readErr != nil || !bytes.Equal(before, after) {
		t.Errorf("expired submit did not refuse without child head mutation: %v %v", err, readErr)
	}
	readback := func(phase string) []byte {
		return verifyPreparedObservedProcess(t, store, ref, phase, issued.RunDeadlineUnixNano)
	}
	pre := readback("before")
	if wait := time.Until(runEnd.Add(50 * time.Millisecond)); wait > 0 {
		if wait > 4*time.Minute {
			t.Fatalf("unexpected run cutoff wait %s", wait)
		}
		time.Sleep(wait)
	}
	post := readback("after")
	if len(pre) == 0 || !bytes.Equal(pre, post) {
		t.Errorf("validated identity/charge not retained: before=%q after=%q", pre, post)
	}
}

func verifyPreparedObservedProcess(t *testing.T, store string, ref publication.StoredObject, phase string, runCutoff int64) []byte {
	t.Helper()
	helper := os.Getenv("PREPARED_OBSERVED_HELPER")
	if helper == "" {
		t.Fatal("missing PREPARED_OBSERVED_HELPER")
	}
	raw, err := json.Marshal(ref)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(helper, "-test.run=^TestPreparedObservedReadbackProcess$", "-test.v")
	cmd.Env = append(os.Environ(), "PREPARED_OBSERVED_ROOT="+store, "PREPARED_OBSERVED_REF="+string(raw), "PREPARED_OBSERVED_PHASE="+phase, fmt.Sprintf("PREPARED_OBSERVED_ISSUED_CUTOFF=%d", runCutoff))
	evidence, err := cmd.CombinedOutput()
	t.Logf("%s run cutoff readback: %s", phase, evidence)
	if err != nil {
		t.Errorf("%s readback process: %v", phase, err)
	}
	for _, line := range bytes.Split(evidence, []byte{'\n'}) {
		if _, stable, ok := bytes.Cut(line, []byte("VALIDATED_OBSERVED ")); ok {
			return stable
		}
	}
	return nil
}
