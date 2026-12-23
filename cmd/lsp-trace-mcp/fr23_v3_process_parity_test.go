package main

import (
	"bytes"
	"context"
	"encoding/json"
	"lsp-trace/internal/publication"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/mcpcontract"
)

func TestFR23V3RealProcessCLIAndMCPByteParityGenerationOne(t *testing.T) {
	const assertion = "ASSERT_FR23_V3_REAL_PROCESS_CLI_MCP_BYTE_PARITY_GENERATION_ONE"
	cli := buildBinary(t, "lsp-trace", "./cmd/lsp-trace")
	mcp := buildMCPBinary(t)
	fake := buildBinary(t, "fake-lsp", "./cmd/fake-lsp")
	workspace := t.TempDir()
	storePath := privateTraceStore(t)
	store, err := publication.OpenRoot(storePath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := os.WriteFile(filepath.Join(workspace, "main.go"), []byte("leaf\n\ncaller\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	uri := (&url.URL{Scheme: "file", Path: filepath.Join(workspace, "main.go")}).String()
	target := map[string]any{"id": "root", "locator": map[string]any{"uri": uri, "line": 0, "character": 0}, "down_depth": 0, "up_depth": 0}
	manifest := map[string]any{
		"schema_version": "lsp-trace.seed-manifest.v2", "coordinate_convention": "zero-based-session",
		"root": target, "required_targets": []any{}, "limits": map[string]any{"max_nodes": 1, "max_requests": 4},
	}
	manifestBytes, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(t.TempDir(), "seeds.json")
	if err := os.WriteFile(manifestPath, manifestBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	config := map[string]any{"version": 1, "processes": []any{map[string]any{
		"alias": "fixture", "language_id": "go",
		"profile":   map[string]any{"trust_domain": "public-acquisition", "workspace": workspace, "profile": "cli", "environment_reference": "cli"},
		"execution": map[string]any{"path": fake, "directory": workspace, "environment": os.Environ()},
	}}}

	cliCommand := exec.Command(cli, "slice", "--artifact-store", storePath, "--acquisition-version", "v3", "--workspace", workspace, "--server", fake, "--seed-manifest", manifestPath, "--language-id", "go")
	var cliStdout, cliStderr bytes.Buffer
	cliCommand.Stdout, cliCommand.Stderr = &cliStdout, &cliStderr
	if err := cliCommand.Run(); err != nil {
		t.Fatalf("%s: CLI: %v stderr=%s", assertion, err, cliStderr.String())
	}
	responses := runMCPProcess(t, mcp, []string{"--artifact-store", storePath, "--bootstrap-config", writeBootstrapJSON(t, config)}, []map[string]any{
		callRequest(1, "lsp_trace_v3_slice", map[string]any{"session_id": "fixture", "generation": 1, "seed_manifest": manifest}),
	})
	call := decodeProcessCall(t, responses[0])
	// Successful root-only acquisition completes the request; neither direction was requested.
	if call.env["operation_status"] != "SUCCEEDED" || call.env["outcome"] != "COMPLETE" || call.env["isError"] != false || call.env["artifact_schema_id"] != mcpcontract.NativeAcquisitionArtifactID {
		t.Fatalf("%s: MCP envelope=%v", assertion, call.env)
	}
	mcpArtifact := inlineArtifactBytes(t, call.env)
	if !bytes.Equal(cliStdout.Bytes(), mcpArtifact) {
		at := 0
		for ; at < cliStdout.Len() && at < len(mcpArtifact) && cliStdout.Bytes()[at] == mcpArtifact[at]; at++ {
		}
		start, end := at-80, at+160
		if start < 0 {
			start = 0
		}
		if end > cliStdout.Len() {
			end = cliStdout.Len()
		}
		if end > len(mcpArtifact) {
			end = len(mcpArtifact)
		}
		t.Fatalf("%s: CLI bytes=%d MCP bytes=%d first_diff=%d CLI=%q MCP=%q", assertion, cliStdout.Len(), len(mcpArtifact), at, cliStdout.Bytes()[start:end], mcpArtifact[start:end])
	}
	opened, err := graphprovenance.OpenNativeRecordBytes(context.Background(), store, mcpArtifact, graphprovenance.NativeRetentionLimits{}, nil)
	if err != nil || opened.Record.Intent.Request.Context.Generation != 1 || opened.Views.RequestCompletion == nil || opened.Views.RequestCompletion.Status != "COMPLETE" || opened.Views.RequestCompletion.Targets[0].Outgoing.Status != "NOT_REQUESTED" || opened.Views.RequestCompletion.Targets[0].Incoming.Status != "NOT_REQUESTED" {
		t.Fatalf("%s: admission: %v", assertion, err)
	}
	if bytes.Contains(bytes.ToLower(mcpArtifact), []byte("secret")) {
		t.Fatalf("%s: secret marker present", assertion)
	}
	t.Logf("PASS %s: cli_bytes=%d mcp_bytes=%d generation=1", assertion, cliStdout.Len(), len(mcpArtifact))

	manifest["expansion"] = map[string]any{"topmost_siblings": true}
	manifest["limits"] = map[string]any{"max_nodes": 4, "max_requests": 8}
	manifestBytes, err = json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifestPath, manifestBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	hierarchicalEnv := append(os.Environ(), "LSP_TRACE_FAKE_LSP_DOCUMENT_SYMBOL=hierarchical")
	config["processes"].([]any)[0].(map[string]any)["execution"].(map[string]any)["environment"] = hierarchicalEnv
	cliCommand = exec.Command(cli, "slice", "--artifact-store", storePath, "--acquisition-version", "v3", "--workspace", workspace, "--server", fake, "--server-env", "LSP_TRACE_FAKE_LSP_DOCUMENT_SYMBOL=hierarchical", "--seed-manifest", manifestPath, "--language-id", "go")
	cliCommand.Env = hierarchicalEnv
	cliStdout.Reset()
	cliStderr.Reset()
	cliCommand.Stdout, cliCommand.Stderr = &cliStdout, &cliStderr
	if err := cliCommand.Run(); err != nil {
		t.Fatalf("ASSERT_MANAGED_V5_REAL_PROCESS_CLI_MCP_EXACT_BYTES: CLI: %v stderr=%s", err, cliStderr.String())
	}
	responses = runMCPProcess(t, mcp, []string{"--artifact-store", storePath, "--bootstrap-config", writeBootstrapJSON(t, config)}, []map[string]any{
		callRequest(1, "lsp_trace_v3_slice", map[string]any{"session_id": "fixture", "generation": 1, "seed_manifest": manifest}),
	})
	call = decodeProcessCall(t, responses[0])
	mcpArtifact = inlineArtifactBytes(t, call.env)
	if call.env["operation_status"] != "PARTIAL" || call.env["outcome"] != "PARTIAL" || call.env["isError"] != false || call.env["artifact_schema_id"] != mcpcontract.NativeAcquisitionArtifactID || !bytes.Equal(cliStdout.Bytes(), mcpArtifact) {
		t.Fatalf("ASSERT_FR23_OMITTED_V4_REAL_PROCESS_CLI_MCP_EXACT_BYTES: envelope=%v equal=%v stderr=%s", call.env, bytes.Equal(cliStdout.Bytes(), mcpArtifact), cliStderr.String())
	}
	opened, err = graphprovenance.OpenNativeRecordBytes(context.Background(), store, mcpArtifact, graphprovenance.NativeRetentionLimits{}, nil)
	if err != nil || len(opened.Views.Omissions) == 0 {
		t.Fatalf("ASSERT_NATIVE_VISIBLE_OMISSIONS: err=%v omissions=%+v", err, opened.Views.Omissions)
	}
	requests := map[string]bool{}
	for _, op := range opened.Record.Operations {
		requests[op.Observation.ID] = true
	}
	for _, omission := range opened.Views.Omissions {
		if !requests[omission.RequestID] {
			t.Fatalf("omission missing request: %+v", omission)
		}
	}
	if bytes.Contains(bytes.ToLower(mcpArtifact), []byte("secret")) {
		t.Fatal("secret marker present")
	}

	legacyCLI := exec.Command(cli, "slice", "--acquisition-version", "v3", "--output-version", graphprovenance.VersionV3, "--workspace", workspace, "--server", fake, "--server-env", "LSP_TRACE_FAKE_LSP_DOCUMENT_SYMBOL=hierarchical", "--seed-manifest", manifestPath, "--language-id", "go")
	legacyCLI.Env = hierarchicalEnv
	var legacyOut, legacyErr bytes.Buffer
	legacyCLI.Stdout, legacyCLI.Stderr = &legacyOut, &legacyErr
	if err := legacyCLI.Run(); err == nil || legacyOut.Len() != 0 || !bytes.Contains(legacyErr.Bytes(), []byte("embedded mixed output retired")) {
		t.Fatalf("ASSERT_FR23_EXPLICIT_V3_OMISSION_PRERUNTIME_REFUSAL_CLI: err=%v stdout=%s stderr=%s", err, legacyOut.Bytes(), legacyErr.Bytes())
	}
	responses = runMCPProcess(t, mcp, []string{"--artifact-store", storePath, "--bootstrap-config", writeBootstrapJSON(t, config)}, []map[string]any{
		callRequest(1, "lsp_trace_v3_slice", map[string]any{"session_id": "fixture", "generation": 1, "seed_manifest": manifest, "output_version": graphprovenance.VersionV3}),
	})
	rpcError, _ := responses[0]["error"].(map[string]any)
	message, _ := rpcError["message"].(string)
	if rpcError["code"] != float64(-32602) || !bytes.Contains([]byte(message), []byte("schema validation")) {
		t.Fatalf("ASSERT_FR23_EXPLICIT_V3_OMISSION_SCHEMA_REJECTION_MCP: %v", responses[0])
	}
}
