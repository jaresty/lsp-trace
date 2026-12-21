package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRetiredCensusScopeJobSyntax(t *testing.T) {
	store := filepath.Join(t.TempDir(), "must-not-exist")
	input, err := os.CreateTemp(t.TempDir(), "stdin")
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	if _, err = input.WriteString("must not be consumed"); err != nil {
		t.Fatal(err)
	}
	if _, err = input.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	previous := os.Stdin
	os.Stdin = input
	defer func() { os.Stdin = previous }()
	cases := [][]string{{"job-status", "--store", store, "--job", "missing"}}
	for _, flag := range []string{"--scope-job-candidate", "-scope-job-candidate=false", "--scope-job-budget=missing", "-scope-job-budget=missing"} {
		cases = append(cases, []string{".", flag}, []string{"durable", "submit", "--store", store, flag}, []string{"--help", flag}, []string{"--workspace", "/unused", "--server", "never-start", "--publication-root", store, flag})
	}
	for _, args := range cases {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			var out, diag bytes.Buffer
			code := runCensusWithDependencies(args, &out, &diag, censusRunnerDependencies{})
			var diagnostic censusCLIDiagnostic
			if err := json.Unmarshal(diag.Bytes(), &diagnostic); err != nil {
				t.Fatalf("not a syntax diagnostic: %s (%v)", &diag, err)
			}
			if code == 0 || out.Len() != 0 || diagnostic.Stage != censusStageSyntax {
				t.Fatalf("retired route not rejected at syntax: code=%d out=%s diagnostic=%s", code, &out, &diag)
			}
			if offset, err := input.Seek(0, io.SeekCurrent); err != nil || offset != 0 {
				t.Fatalf("stdin consumed: offset=%d err=%v", offset, err)
			}
			if _, err := os.Stat(store); !os.IsNotExist(err) {
				t.Fatalf("store touched: %v", err)
			}
		})
	}
}

func TestRetiredCensusScopeWordsRemainProviderArguments(t *testing.T) {
	for _, value := range []string{"--scope-job-candidate", "--scope-job-budget", "job-status"} {
		o, err := parseCensusCLIOptions([]string{"census", "--workspace", "/unused", "--server", "never-start", "--publication-root", "/unused-store", "--server-arg", value})
		if err != nil || len(o.ServerArgs) != 1 || o.ServerArgs[0] != value {
			t.Fatalf("provider argument changed: %+v %v", o, err)
		}
	}
}

func TestRetiredCensusScopeJobHelp(t *testing.T) {
	if strings.Contains(censusUsage, "--scope-job-") {
		t.Fatal("help still advertises scope-job flags")
	}
}
