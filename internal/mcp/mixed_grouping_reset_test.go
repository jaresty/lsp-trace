package mcp

import (
	"bytes"
	"encoding/json"
	"lsp-trace/internal/mcpcontract"
	"lsp-trace/internal/operation"
	pp "lsp-trace/internal/programcpresentation"
	"lsp-trace/internal/publication"
	"os"
	"testing"
)

func TestProgramCLeidenMixedMCPDelivery(t *testing.T) {
	raw, err := os.ReadFile("../groupingv5/testdata/mixed-v5.json")
	if err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"input": string(raw), "seed": float64(19), "pagerank_top_k": float64(2), "hub_top_k": float64(2)}
	direct := directMatrixCall(leidenServer(t, ToolProfileFull), mcpcontract.ProgramCLeidenTool, args)
	if direct.Error != nil {
		t.Fatal(direct.Error)
	}
	e := direct.Result.(callResult).StructuredContent
	if e.IsError || e.Content == nil || e.ArtifactSchemaID != mcpcontract.ProgramCMixedArtifactID || e.EnvelopeSchemaID != mcpcontract.ProgramCMixedArtifactEnvelopeID {
		t.Fatalf("mixed MCP dispatch: %+v", e)
	}
	if err := pp.ValidateJSON([]byte(*e.Content)); err != nil {
		t.Fatal(err)
	}
	var view pp.MixedArtifact
	if err := json.Unmarshal([]byte(*e.Content), &view); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(view.Result.Evidence, raw) || view.Result.Parameters.Seed != 19 || view.Result.Accepted || view.Result.Authority != 0 {
		t.Fatal("MCP changed evidence, seed or ceiling")
	}
	directRaw, _ := json.Marshal(e)
	wrapped := runServerMessages(t, leidenServer(t, ToolProfileCompact), callMessage("lsp_trace_v1_execute", map[string]any{"request": map[string]any{"operation": mcpcontract.ProgramCLeidenTool, "arguments": args}}))[0]
	outer := decodeEnvelopeForAssertion(t, "mixed MCP direct/execute", wrapped)
	if outer["delegated_envelope"] != string(directRaw) {
		t.Fatal("mixed MCP direct/execute differ")
	}
}

func TestGroupedSliceMixedMCPDelivery(t *testing.T) {
	raw, err := os.ReadFile("../groupingv5/testdata/mixed-v5.json")
	if err != nil {
		t.Fatal(err)
	}
	a, err := pp.Handle(pp.Request{Input: raw, Seed: 19, PageRankTopK: 2, HubTopK: 2})
	if err != nil {
		t.Fatal(err)
	}
	artifact, err := pp.JSON(a)
	if err != nil {
		t.Fatal(err)
	}
	args := boundaryArguments(t, raw, json.Number("19"), true)
	call := func(wrapped bool) string {
		t.Helper()
		root, err := publication.OpenRoot(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { root.Close() })
		executor := &gatewayMatrixExecutor{artifacts: map[operation.Name][]byte{operationName("lsp_trace_v3_slice"): artifact}}
		server := matrixServer(NewRegistry(false), executor)
		server.PublicationRoot = root
		var encoded string
		if wrapped {
			response := runServerMessages(t, server, callMessage("lsp_trace_v1_execute", map[string]any{"request": map[string]any{"operation": "lsp_trace_v3_slice", "arguments": args}}))[0]
			encoded = decodeEnvelopeForAssertion(t, "mixed grouped slice", response)["delegated_envelope"].(string)
		} else {
			response := directMatrixCall(server, "lsp_trace_v3_slice", args)
			if response.Error != nil {
				t.Fatal(response.Error)
			}
			e := response.Result.(callResult).StructuredContent
			if e.IsError || e.Content == nil || e.ArtifactSchemaID != mcpcontract.ProgramCMixedArtifactID || *e.Content != string(artifact) {
				t.Fatalf("mixed grouped payload rejected: %+v", e)
			}
			b, _ := json.Marshal(e)
			encoded = string(b)
		}
		if len(executor.calls) != 1 || !bytes.Contains(executor.calls[0].Input, []byte(`"output_selector":"graph.json"`)) || !bytes.Contains(executor.calls[0].Input, []byte(`"seed":19`)) {
			t.Fatal("transport lost grouped publication request/seed")
		}
		return encoded
	}
	if call(false) != call(true) {
		t.Fatal("mixed grouped direct/execute differ")
	}
}
