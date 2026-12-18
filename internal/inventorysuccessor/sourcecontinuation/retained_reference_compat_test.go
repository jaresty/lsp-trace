package sourcecontinuation

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	census "lsp-trace/internal/censusacquisition"
	dw "lsp-trace/internal/describeworker"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
)

func TestRetainedReferenceHistoricalBytes(t *testing.T) {
	base := os.Getenv("LSP_TRACE_RETAINED_REFERENCE_CASE")
	if base == "" {
		t.Skip("retained synthetic fixture not supplied")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	raw, err := os.ReadFile(filepath.Join(base, "mixed-group-prep-evidence/controlled-delivery/mixed-collection.json"))
	if err != nil {
		t.Fatal(err)
	}
	seal, err := census.OpenMixedSeal(ctx, raw, "sha256:3303bf0cd39f34b9eaf6ab8066cd4064c4dc65b653a5accf6e1f81a38f9948f3")
	if err != nil {
		t.Fatal(err)
	}
	group, err := census.GroupRetainedWorkspaceMixedForVersion(ctx, seal, census.RetainedWorkspaceGroupingVersionV2)
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Pins   dw.HostPinsV2
		Limits dw.SuppliedResponseLimits
	}
	raw, err = os.ReadFile(filepath.Join(base, "offline-complete-pins.aFYK97/fixture-config.json"))
	if err != nil || json.Unmarshal(raw, &config) != nil {
		t.Fatal("config")
	}
	root, err := publication.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	run := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	output := map[string][]publication.StoredObject{}
	for _, version := range []string{RetainedWorkspaceStageVersion, RetainedWorkspaceStageVersionV2, "default"} {
		var stages []RetainedWorkspaceStage
		if version == "default" {
			stages, err = StageRetainedWorkspaceInputs(ctx, root, run, seal, group, 1000)
		} else {
			stages, err = StageRetainedWorkspaceInputsForVersion(ctx, root, run, seal, group, 1000, version)
		}
		if err != nil {
			t.Fatal(err)
		}
		budget, _ := cat.NewObservationalCallerBudgetV3(time.Now().Add(time.Minute), 0)
		for _, stage := range stages {
			evidence, _, err := PrepareRetainedWorkspaceInput(ctx, root, stage.Source, run, stage.Lead, "i", config.Pins, config.Limits, budget)
			if err != nil {
				t.Fatal(err)
			}
			output[version] = append(output[version], stage.Source, evidence)
		}
	}
	raw, err = json.MarshalIndent(output, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if expected := os.Getenv("LSP_TRACE_REFERENCE_COMPAT_EXPECTED"); expected != "" {
		old, err := os.ReadFile(expected)
		if err != nil || !bytes.Equal(old, raw) {
			t.Fatalf("V1/V2 historical stage/evidence bytes changed: %v", err)
		}
	}
	if path := os.Getenv("LSP_TRACE_REFERENCE_COMPAT_OUTPUT"); path != "" {
		if err = os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	a, _ := json.Marshal(output["default"])
	b, _ := json.Marshal(output[RetainedWorkspaceStageVersionV2])
	if !bytes.Equal(a, b) {
		t.Fatal("default is no longer V2")
	}
	t.Log("V1/V2 stage and evidence content-addressed bytes; unchanged V2 default")
}
