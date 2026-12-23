package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/publication"
)

// Trace's MCP contract selects one root; requested multi-target connections
// belong to native slice. Exercise all three public slice transports here.
func TestPublicCompletionConnectionBudget(t *testing.T) {
	cli := buildBinary(t, "lsp-trace", "./cmd/lsp-trace")
	mcp := buildMCPBinary(t)
	fake := buildBinary(t, "fake-lsp", "./cmd/fake-lsp")
	workspace := t.TempDir()
	path := filepath.Join(workspace, "peer.go")
	if err := os.WriteFile(path, []byte("package fixture\n\nfunc Peer() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	target := func(id string) map[string]any {
		return map[string]any{"id": id, "locator": map[string]any{"uri": fileuri.FromPath(path), "symbol": "Peer", "language_id": "go"}, "down_depth": 1, "up_depth": 0}
	}
	manifest := map[string]any{"schema_version": "lsp-trace.seed-manifest.v2", "coordinate_convention": "zero-based-session", "root": target("root"), "required_targets": []any{target("alias")}, "limits": map[string]any{"max_path_work": 0}}
	environment := []string{"LSP_TRACE_FAKE_LSP_DOCUMENT_SYMBOL=process-target", "LSP_TRACE_FAKE_LSP_EMPTY_LOCATIONS=1"}
	for _, route := range []string{"cli", "direct", "gateway"} {
		t.Run(route, func(t *testing.T) {
			storePath := privateTraceStore(t)
			var raw []byte
			if route == "cli" {
				manifestBytes, _ := json.Marshal(manifest)
				manifestPath := filepath.Join(t.TempDir(), "seed.json")
				if err := os.WriteFile(manifestPath, manifestBytes, 0600); err != nil {
					t.Fatal(err)
				}
				args := []string{"slice", "--acquisition-version", "v3", "--workspace", workspace, "--artifact-store", storePath, "--server", fake, "--seed-manifest", manifestPath, "--language-id", "go"}
				for _, entry := range environment {
					args = append(args, "--server-env", entry)
				}
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				defer cancel()
				cmd := exec.CommandContext(ctx, cli, args...)
				var stderr bytes.Buffer
				cmd.Stderr = &stderr
				var err error
				raw, err = cmd.Output()
				if err != nil {
					t.Fatalf("CLI connection: %v %s", err, stderr.String())
				}
			} else {
				config := map[string]any{"version": 1, "processes": []any{map[string]any{"alias": "fixture", "language_id": "go", "profile": map[string]any{"trust_domain": "public-acquisition", "workspace": workspace, "profile": "cli", "environment_reference": "cli"}, "execution": map[string]any{"path": fake, "directory": workspace, "environment": append(os.Environ(), environment...)}}}}
				tool := "lsp_trace_v3_slice"
				args := map[string]any{"session_id": "fixture", "generation": 1, "seed_manifest": manifest}
				if route == "gateway" {
					args = map[string]any{"request": map[string]any{"operation": tool, "arguments": args}}
					tool = "lsp_trace_v1_execute"
				}
				responses := runMCPProcess(t, mcp, []string{"--artifact-store", storePath, "--bootstrap-config", writeBootstrapJSON(t, config)}, []map[string]any{callRequest(1, tool, args)})
				env := decodeProcessCall(t, responses[0]).env
				if route == "gateway" {
					if err := json.Unmarshal([]byte(env["delegated_envelope"].(string)), &env); err != nil {
						t.Fatal(err)
					}
				}
				if env["outcome"] != "PARTIAL" || env["operation_status"] != "PARTIAL" {
					t.Fatalf("connection completion envelope: %v", env)
				}
				raw = inlineArtifactBytes(t, env)
			}
			root, err := publication.OpenRoot(storePath)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			opened, err := graphprovenance.OpenNativeRecordBytes(context.Background(), root, raw, graphprovenance.NativeRetentionLimits{}, nil)
			if err != nil {
				t.Fatal(err)
			}
			c := opened.Views.RequestCompletion
			if c == nil || c.Status != "PARTIAL" || len(c.Targets) != 2 || c.Targets[1].Connection != "PARTIAL" || opened.Views.Targets[1].Connection.Status != "INCOMPLETE" {
				t.Fatalf("post-path completion: %+v", c)
			}
			for _, target := range c.Targets {
				if target.Outgoing.Status != "COMPLETE" || target.Incoming.Status != "NOT_REQUESTED" {
					t.Fatal("path budget altered direction completion")
				}
			}
		})
	}
}
