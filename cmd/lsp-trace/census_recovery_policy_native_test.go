//go:build darwin || linux

package main

import (
	"bytes"
	"encoding/json"
	"lsp-trace/internal/censusresult"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// Native witness exceeds the former internal 30-second deadline. The held-open
// input never reaches store selection and contains only an authored request.
func TestCensusRecoveryNativeLeadingFlagsCancellation(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "lsp-trace")
	build := exec.Command("go", "build", "-o", bin, ".")
	build.Env = append(os.Environ(), "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local", "GOWORK=off", "GOTELEMETRY=off")
	if out, e := build.CombinedOutput(); e != nil {
		t.Fatalf("build %v %s", e, out)
	}
	q := cliRecoveryRequest()
	raw, _ := json.Marshal(q)
	cmd := exec.Command(bin, "census", "durable", "--machine", "recover-review", q.Binding.RunID, q.Binding.SpentTaskID, "--store", t.TempDir())
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	pipe, e := cmd.StdinPipe()
	if e != nil {
		t.Fatal(e)
	}
	defer pipe.Close()
	if e = cmd.Start(); e != nil {
		t.Fatal(e)
	}
	defer cmd.Process.Kill()
	if _, e = pipe.Write(raw); e != nil {
		t.Fatal(e)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case e = <-done:
		t.Fatalf("P3 leading flags retained internal deadline: %v %s", e, stderr.Bytes())
	case <-time.After(32 * time.Second):
	}
	if e = cmd.Process.Signal(syscall.SIGTERM); e != nil {
		t.Fatal(e)
	}
	select {
	case e = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("P3 native cancellation did not stop input")
	}
	d, de := censusresult.DecodeReviewerRecoveryDiagnostic(stderr.Bytes())
	if e == nil || de != nil || stdout.Len() != 0 || d.Cause != "CANCELED" {
		t.Fatal("P3 native signal cause", e, de, stderr.String())
	}
}
