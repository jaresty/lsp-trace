package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/publication"
	fixture "lsp-trace/internal/retainedprojectiontestfixture"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"lsp-trace/internal/mcpcontract"
	pp "lsp-trace/internal/programcpresentation"
)

func TestPresentationBoundaryExecutables(t *testing.T) {
	if testing.Short() {
		t.Skip("offline executable qualification")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	build := func(name, pkg string) string {
		t.Helper()
		path := filepath.Join(t.TempDir(), name)
		cmd := exec.CommandContext(ctx, "env", "-u", "GORACE", "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local", "GOWORK=off", "GOTELEMETRY=off", "go", "build", "-o", path, pkg)
		cmd.Dir = "../.."
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("offline build: %v %s", err, out)
		}
		return path
	}
	cli := build("lsp-trace", "./cmd/lsp-trace")
	mcp := build("lsp-trace-mcp", "./cmd/lsp-trace-mcp")
	storePath := t.TempDir()
	if err := os.Chmod(storePath, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := publication.OpenRoot(storePath)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	evidence, _ := fixture.MixedReferenceParentOptions(t, fixture.MixedReferenceOptions{Notification: true, Generation: 9007199254740993}, root)
	evidence = append(append([]byte(" \n"), evidence...), '\n')
	retainBoundarySpelling(t, root, evidence)
	for _, seed := range []uint64{9007199254740993, ^uint64(0)} {
		seedText := fmt.Sprint(seed)
		cmd := exec.CommandContext(ctx, cli, "program-c", "leiden", "--artifact-store", storePath, "--seed", seedText, "--pagerank-top-k", "2", "--hub-top-k", "2", "--format", "json", "-")
		cmd.Stdin = bytes.NewReader(evidence)
		var cliErr bytes.Buffer
		cmd.Stderr = &cliErr
		cliOutput, err := cmd.Output()
		if err != nil {
			t.Fatalf("CLI: %v %s", err, cliErr.String())
		}
		for _, wrapped := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/execute=%t", seedText, wrapped), func(t *testing.T) {
				args := boundaryArguments(t, evidence, json.Number(seedText), false)
				name := mcpcontract.ProgramCLeidenTool
				if wrapped {
					args = map[string]any{"request": map[string]any{"operation": name, "arguments": args}}
					name = "lsp_trace_v1_execute"
				}
				command := exec.CommandContext(ctx, mcp, "--artifact-store", storePath)
				command.Stdin = bytes.NewBufferString(callMessage(name, args))
				var stderr bytes.Buffer
				command.Stderr = &stderr
				output, err := command.Output()
				if err != nil {
					t.Fatalf("MCP: %v %s", err, stderr.String())
				}
				var wire struct {
					Error  *rpcError
					Result struct{ StructuredContent envelope }
				}
				if err := json.Unmarshal(output, &wire); err != nil {
					t.Fatal(err)
				}
				if wire.Error != nil {
					t.Fatal(wire.Error)
				}
				env := wire.Result.StructuredContent
				if wrapped {
					var inner envelope
					if err := json.Unmarshal([]byte(env.DelegatedEnvelope), &inner); err != nil {
						t.Fatal(err)
					}
					env = inner
				}
				if env.IsError || env.Content == nil {
					t.Fatal("MCP delivery failed", env.Code)
				}
				var view pp.MixedArtifact
				if err := json.Unmarshal([]byte(*env.Content), &view); err != nil {
					t.Fatal(err)
				}
				if view.Result.Parameters.Seed != seed || view.Result.Math.Partition.Seed != seed {
					t.Fatalf("P1 executable rounded seed: %d want %d", view.Result.Parameters.Seed, seed)
				}
				if !bytes.Equal(view.Result.Evidence, evidence) {
					t.Fatal("P2 executable rewrote retained evidence")
				}
				if !bytes.Equal([]byte(*env.Content), cliOutput) {
					t.Fatal("P6 CLI/MCP exact output mismatch")
				}
			})
		}
	}
	for _, wrapped := range []bool{false, true} {
		t.Run(fmt.Sprintf("overflow/execute=%t", wrapped), func(t *testing.T) {
			args := boundaryArguments(t, evidence, json.Number("18446744073709551616"), false)
			name := mcpcontract.ProgramCLeidenTool
			if wrapped {
				args = map[string]any{"request": map[string]any{"operation": name, "arguments": args}}
				name = "lsp_trace_v1_execute"
			}
			cmd := exec.CommandContext(ctx, mcp, "--artifact-store", storePath)
			cmd.Stdin = bytes.NewBufferString(callMessage(name, args))
			out, err := cmd.Output()
			if err != nil {
				t.Fatal(err)
			}
			var wire struct{ Error *rpcError }
			if err := json.Unmarshal(out, &wire); err != nil {
				t.Fatal(err)
			}
			if wire.Error == nil || wire.Error.Code != -32602 {
				t.Fatal("overflow not rejected as invalid input")
			}
		})
	}
}
