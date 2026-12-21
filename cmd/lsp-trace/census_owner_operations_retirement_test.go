package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestRetiredCensusOwnerOperationsBeforeEffects(t *testing.T) {
	for _, op := range []string{"status", "acquire", "seal", "inspect-retained", "next-range", "prepared-range", "verify-prepared", "terminal-prepared", "prepare-describe", "prepare-source-page", "verify-ranges"} {
		for _, leading := range []bool{false, true} {
			t.Run(op+map[bool]string{true: "/leading-store", false: "/trailing-store"}[leading], func(t *testing.T) {
				parent := t.TempDir()
				store := filepath.Join(parent, "must-not-create")
				args := []string{"durable", op, "run", "head", "--store", store}
				if leading {
					args = []string{"durable", "--store", store, op, "run", "head"}
				}
				var out, diag bytes.Buffer
				code := runCensusWithDependencies(args, &out, &diag, censusRunnerDependencies{})
				var d censusCLIDiagnostic
				if code != 1 || out.Len() != 0 || json.Unmarshal(diag.Bytes(), &d) != nil || d.Stage != censusStageSyntax {
					t.Errorf("retired operation must reject at syntax: code=%d out=%s diagnostic=%s", code, out.String(), diag.String())
				}
				entries, err := os.ReadDir(parent)
				if err != nil || len(entries) != 0 {
					t.Fatalf("retired operation changed store parent: %v %v", entries, err)
				}
			})
		}
	}
}

func TestRetiredCensusOwnerOperationDoesNotMatchOperands(t *testing.T) {
	for _, op := range []string{"task", "read", "submit", "start-retained", "prepare", "result", "record-read"} {
		for _, args := range [][]string{{op, "acquire", "seal"}, {"--store", "acquire", op, "status"}, {"--publication-root=seal", op, "status"}} {
			if retiredCensusOwnerOperation(args) {
				t.Errorf("retained operation/operand misclassified: %q", args)
			}
		}
	}
}
