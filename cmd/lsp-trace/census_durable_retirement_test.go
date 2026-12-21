package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCensusDurableRetiredBeforeEffects(t *testing.T) {
	for _, op := range []string{"start-retained", "task", "read", "submit", "result", "local-result", "work", "prepare", "packet", "answer", "record-packet", "record-answer", "record-read", "record-view", "consumer-view", "packet-view", "aggregate-view", "review", "review-decision", "propose", "proposal", "recovery-binding", "recover-review"} {
		for _, leading := range []bool{false, true} {
			t.Run(op+map[bool]string{false: "/trailing", true: "/leading"}[leading], func(t *testing.T) {
				parent := t.TempDir()
				store := filepath.Join(parent, "must-not-create")
				t.Setenv("LSP_TRACE_CENSUS_STORE", store)
				input, writer, err := os.Pipe()
				if err != nil {
					t.Fatal(err)
				}
				defer input.Close()
				defer writer.Close()
				old := os.Stdin
				os.Stdin = input
				defer func() { os.Stdin = old }()
				args := []string{"durable", op, "run", "task", "--store", store}
				if leading {
					args = []string{"durable", "--store", store, op, "run", "task"}
				}
				var out, diag bytes.Buffer
				done := make(chan int, 1)
				// Empty dependencies deliberately panic if dispatch reaches a provider path.
				go func() { done <- runCensusWithDependencies(args, &out, &diag, censusRunnerDependencies{}) }()
				select {
				case code := <-done:
					var d censusCLIDiagnostic
					if code != 1 || out.Len() != 0 || json.Unmarshal(diag.Bytes(), &d) != nil || d.Stage != censusStageSyntax {
						t.Fatalf("durable retirement must be syntax-only: code=%d stdout=%s stderr=%s", code, out.String(), diag.String())
					}
				case <-time.After(time.Second):
					writer.Close()
					<-done
					t.Fatal("retired durable command consumed held-open stdin")
				}
				entries, err := os.ReadDir(parent)
				if err != nil || len(entries) != 0 {
					t.Fatalf("retired durable command changed store: %v %v", entries, err)
				}
			})
		}
	}
	// No explicit store must not activate the environment-selected Describe fallback.
	t.Setenv("LSP_TRACE_CENSUS_STORE", t.TempDir())
	var out, diag bytes.Buffer
	if code := runCensusWithDependencies([]string{"durable", "task", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "task"}, &out, &diag, censusRunnerDependencies{}); code != 1 {
		t.Fatal(code)
	}
	var d censusCLIDiagnostic
	if json.Unmarshal(diag.Bytes(), &d) != nil || d.Stage != censusStageSyntax || out.Len() != 0 {
		t.Fatal("environment fallback remains", out.String(), diag.String())
	}
}
