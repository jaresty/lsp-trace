package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"lsp-trace/census"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestRepairSubjectExportBrief(t *testing.T) {
	cd, ref, _, manifest := projectionFixture(t, projectionOptions{noPlan: true})
	fixtureConfig(t, "artifact_store = "+strconv.Quote(cd.Artifacts.Path())+"\n")
	projected, e := census.ProjectCaptureReference(context.Background(), ref, cd)
	if e != nil {
		t.Fatal(e)
	}
	token := ""
	for _, s := range projected.Symbols.Occurrences {
		if s.Name == "a" && s.Readable {
			token = s.Occurrence
			break
		}
	}
	dir := filepath.Join(t.TempDir(), "inventory")
	var out, stderr bytes.Buffer
	if code := runContext(context.Background(), []string{"inventory", "start", filepath.Dir(manifest), dir, "--subject", token}, &out, &stderr); code != 0 {
		t.Fatal(code, stderr.String())
	}
	claim := filepath.Join(t.TempDir(), "claim")
	code, raw, diag := invokeWorkCLI(t, []string{"read", dir, "--worker", "author", "--request", "one", "--out", claim}, "")
	var w inventoryWorkResult
	if code != 0 || json.Unmarshal(raw, &w) != nil || w.View == nil {
		t.Fatal(code, diag)
	}
	task := w.Assignment.Task
	assignment := filepath.Join(t.TempDir(), "assignment")
	code, _, diag = invokeWorkCLI(t, []string{"assignment", dir, string(w.View.Run), string(task.ID), fmt.Sprint(task.Revision), string(task.Evidence), task.Kind, "--out", assignment}, "")
	if code != 0 {
		t.Fatal(code, diag)
	}
	for _, bundle := range []string{claim, assignment} {
		t.Run(filepath.Base(bundle), func(t *testing.T) {
			raw, e := os.ReadFile(filepath.Join(bundle, "brief.md"))
			if e != nil {
				t.Fatal(e)
			}
			brief := string(raw)
			if strings.Contains(brief, "Describe the provisional community") || !strings.Contains(brief, "Describe the selected subject(s)") {
				t.Error("P4 subject brief contains contradictory community instruction")
			}
			for _, s := range []string{"packet.json is authoritative", "No checkout, direct source-file access", "native selections"} {
				if !strings.Contains(brief, s) {
					t.Error("source-bound restriction lost", s)
				}
			}
		})
	}
}
