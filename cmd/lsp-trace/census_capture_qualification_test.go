package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"lsp-trace/census"
	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/lsp"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func captureCheck(t *testing.T, id string, predicate func() bool) {
	t.Helper()
	t.Run(id, func(t *testing.T) {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("%s: FAIL missing observation (%v)", id, r)
			}
		}()
		if !predicate() {
			t.Fatalf("%s: FAIL", id)
		}
		t.Log(id + ": PASS")
	})
}

func TestCaptureQualification(t *testing.T) {
	t.Run("query-plan", func(t *testing.T) {
		scope, dest, config := captureCLISetup(t)
		source, err := os.ReadFile(filepath.Join(scope, "x.go"))
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(source)
		position := lsp.Position{Line: 1, Character: 5}
		plan := provider.CapturePlan{Version: provider.CapturePlanVersion, DownDepth: 1, UpDepth: 1, Queries: []provider.CaptureQuery{{Path: "x.go", Digest: fmt.Sprintf("sha256:%x", sum), ByteLength: uint64(len(source)), Encoding: "utf-16", Position: position, Definition: true}}}
		planPath := filepath.Join(t.TempDir(), "plan.json")
		rawPlan, _ := json.Marshal(plan)
		if err := os.WriteFile(planPath, rawPlan, 0600); err != nil {
			t.Fatal(err)
		}
		var out, stderr bytes.Buffer
		code := run([]string{"census", "capture", scope, dest, "--queries", planPath}, &out, &stderr)
		captureCheck(t, "P6-query-capture-exit", func() bool { return code == 0 })
		manifestPath := filepath.Join(dest, "capture.json")
		before, beforeErr := os.ReadFile(manifestPath)
		captureCheck(t, "P4-query-manifest-readable", func() bool { return beforeErr == nil })
		configRaw, err := os.ReadFile(config)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(config, []byte(strings.Split(string(configRaw), "\n")[0]+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(scope); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(planPath); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", t.TempDir())
		out.Reset()
		stderr.Reset()
		inspectCode := run([]string{"census", "inspect", dest}, &out, &stderr)
		captureCheck(t, "P6-query-offline-exit", func() bool { return inspectCode == 0 })
		var view census.CaptureInspection
		decodeErr := json.Unmarshal(out.Bytes(), &view)
		captureCheck(t, "P6-query-inspect-json", func() bool { return decodeErr == nil })
		captureCheck(t, "P1-query-retained-plan", func() bool { return view.Invocation.Plan.Queries[0].Path == "x.go" })
		captureCheck(t, "P1-query-explicit-position", func() bool {
			for _, a := range view.State.Attempts {
				if a.Method == "textDocument/definition" {
					var params lsp.TextDocumentPositionParams
					if json.Unmarshal(a.Params, &params) != nil {
						return false
					}
					return params.Position == position
				}
			}
			return false
		})
		captureCheck(t, "P1-query-attempted", func() bool {
			for _, a := range view.State.Attempts {
				if a.Method == "textDocument/definition" {
					return a.Attempted
				}
			}
			return false
		})
		after, readErr := os.ReadFile(manifestPath)
		captureCheck(t, "P4-query-inspect-readable", func() bool { return readErr == nil })
		captureCheck(t, "P4-query-inspect-immutable", func() bool { return bytes.Equal(before, after) })
	})
}
