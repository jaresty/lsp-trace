package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"lsp-trace/internal/mcp"
	"lsp-trace/internal/operation"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/seedbinding"
	"lsp-trace/internal/session"
	"lsp-trace/sessionruntime"
)

type boundChainRuntime struct {
	fakeRuntime
	resolves int
	changeAt int
}

func (r *boundChainRuntime) ResolveSessionSelector(string, uint64) (string, uint64, session.Failure) {
	r.resolves++
	if r.changeAt > 0 && r.resolves >= r.changeAt {
		return "different", 1, ""
	}
	return "s", 1, ""
}
func (r *boundChainRuntime) SeedCustodyProvenance(string, uint64) (seedbinding.CustodyMode, bool) {
	return seedbinding.CallerAssertedLocal, true
}
func (r *boundChainRuntime) Metadata(id string, g uint64) (sessionruntime.SessionMetadata, session.Failure) {
	if id != "s" || g != 1 {
		return sessionruntime.SessionMetadata{}, session.SessionNotFound
	}
	return sessionruntime.SessionMetadata{PositionEncoding: "utf-16", CallHierarchySupport: true, DocumentSymbolSupport: true, ServerCommand: "controlled-chain"}, ""
}

func boundChainInput() []byte {
	return []byte(`{"session_id":"alias","generation":1,"seed_manifest":{"schema_version":"lsp-trace.seed-manifest.v2","coordinate_convention":"zero-based-session","root":{"id":"root","locator":{"uri":"file:///w/a.go","line":1,"character":2,"language_id":"go"},"down_depth":0,"up_depth":0},"required_targets":[],"limits":{"max_nodes":10,"max_requests":20,"max_evidence_bytes":1048576,"max_path_work":100,"timeout_ms":10000,"request_timeout_ms":1000,"max_response_bytes":1048576,"max_messages":64}},"output_selector":"graph.json","output_version":"lsp-trace.native-acquisition-record.v1","group_by":"leiden","group_options":{"seed":19,"pagerank_top_k":1,"hub_top_k":1}}`)
}
func TestNativeDescribeSuccessfulOptions(t *testing.T) {
	description, ok := mcp.NewRegistry(false).DescribeOperation("lsp_trace_v3_slice")
	if !ok {
		t.Fatal("missing Describe")
	}
	native, ok := description["native_acquisition"].(map[string]any)
	if !ok {
		t.Fatal("native guidance missing")
	}
	options := append([]string{""}, native["output_versions"].([]string)...)
	for _, output := range options {
		t.Run("output="+output, func(t *testing.T) {
			path := t.TempDir()
			if err := os.Chmod(path, 0700); err != nil {
				t.Fatal(err)
			}
			root, err := publication.OpenRoot(path)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			template := native["request_template"].(map[string]any)["arguments"]
			encoded, _ := json.Marshal(template)
			var values map[string]any
			if err := json.Unmarshal(encoded, &values); err != nil {
				t.Fatal(err)
			}
			values["session_id"] = "alias"
			target := values["seed_manifest"].(map[string]any)["root"].(map[string]any)
			target["down_depth"] = 0
			target["up_depth"] = 0
			target["locator"] = map[string]any{"uri": "file:///w/a.go", "line": 1, "character": 2, "language_id": "go"}
			encoded, _ = json.Marshal(values)
			var in map[string]json.RawMessage
			if err := json.Unmarshal(encoded, &in); err != nil {
				t.Fatal(err)
			}
			delete(in, "output_version")
			if output != "" {
				in["output_version"], _ = json.Marshal(output)
			}
			raw, _ := json.Marshal(in)
			runtime := &boundChainRuntime{changeAt: 2}
			result, failure := (legacyManifestExecutor{runtime: runtime}).Execute(t.Context(), operation.Request{Name: "slice_v3", Input: raw, ArtifactStore: root})
			if failure != nil || len(result.Artifact) == 0 || runtime.resolves != 1 {
				t.Fatalf("ASSERT_DESCRIBED_OPTION_SUCCEEDS: output=%s failure=%v resolutions=%d", output, failure, runtime.resolves)
			}
		})
	}
}

func TestNativeBindingMismatchBeforeProduction(t *testing.T) {
	runtime := &boundChainRuntime{}
	binding, failure := operation.ResolveHostSession(runtime, "alias", 1)
	if failure != nil {
		t.Fatal(failure)
	}
	// The original alias is not the frozen canonical request. A binding cannot
	// authorize changed input, even when passed by trusted in-process code.
	_, failure = (legacyManifestExecutor{runtime: runtime}).Execute(t.Context(), operation.Request{Name: "slice_v3", Input: boundChainInput(), HostSession: binding})
	if failure == nil || runtime.resolves != 1 || len(runtime.preparations) != 0 || len(runtime.methods) != 0 {
		t.Fatal("binding mismatch reached production effects", failure)
	}
	var in map[string]json.RawMessage
	json.Unmarshal(boundChainInput(), &in)
	in["generation"] = json.RawMessage("2")
	raw, _ := json.Marshal(in)
	runtime = &boundChainRuntime{}
	_, failure = (legacyManifestExecutor{runtime: runtime}).Execute(t.Context(), operation.Request{Name: "slice_v3", Input: raw})
	if failure == nil || runtime.resolves != 1 || len(runtime.preparations) != 0 || len(runtime.methods) != 0 {
		t.Fatal("generation drift reached production effects", failure)
	}
}

func TestNativeBoundProductionChain(t *testing.T) {
	for _, changeAt := range []int{0, 2, 3} {
		for _, route := range []string{"direct", "execute", "unbound-wrapper"} {
			t.Run(fmt.Sprintf("%s/change-%d", route, changeAt), func(t *testing.T) {
				path := t.TempDir()
				if err := os.Chmod(path, 0700); err != nil {
					t.Fatal(err)
				}
				root, err := publication.OpenRoot(path)
				if err != nil {
					t.Fatal(err)
				}
				defer root.Close()
				runtime := &boundChainRuntime{changeAt: changeAt}
				executor := legacyManifestExecutor{runtime: runtime}
				input := boundChainInput()
				original := bytes.Clone(input)
				if route == "unbound-wrapper" {
					_, failure := executor.Execute(context.Background(), operation.Request{Name: "slice_v3", Input: input, ArtifactStore: root, PublicationRoot: root})
					if failure != nil {
						t.Errorf("ASSERT_CHAIN_SUCCESS: %v", failure)
					}
				} else {
					var args map[string]any
					if err := json.Unmarshal(input, &args); err != nil {
						t.Fatal(err)
					}
					name := "lsp_trace_v3_slice"
					if route == "execute" {
						args = map[string]any{"request": map[string]any{"operation": name, "arguments": args}}
						name = "lsp_trace_v1_execute"
					}
					wire, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
					server := &mcp.Server{Registry: mcp.NewRegistry(false), ArtifactStore: root, PublicationRoot: root, AcquisitionSessionResolver: runtime, Executors: map[mcp.ExecutorFamily]mcp.Executor{mcp.AcquisitionV2ExecutorFamily: executor}}
					var out bytes.Buffer
					if err := server.Serve(bytes.NewReader(append(wire, '\n')), &out); err != nil {
						t.Fatal(err)
					}
					var response struct {
						Error  json.RawMessage `json:"error"`
						Result struct {
							Structured json.RawMessage `json:"structuredContent"`
						} `json:"result"`
					}
					if err := json.Unmarshal(out.Bytes(), &response); err != nil {
						t.Fatal(err)
					}
					var envelope struct {
						IsError   bool            `json:"isError"`
						Content   json.RawMessage `json:"content"`
						Delegated string          `json:"delegated_envelope"`
					}
					if err := json.Unmarshal(response.Result.Structured, &envelope); err != nil {
						t.Fatal(err)
					}
					if route == "execute" {
						if envelope.IsError || envelope.Delegated == "" {
							t.Fatal("gateway failed", out.String())
						}
						if err := json.Unmarshal([]byte(envelope.Delegated), &envelope); err != nil {
							t.Fatal(err)
						}
					}
					if len(response.Error) != 0 || envelope.IsError || len(envelope.Content) == 0 || bytes.Equal(envelope.Content, []byte("null")) || !bytes.Contains(envelope.Content, []byte("native-community-presentation")) {
						t.Errorf("ASSERT_CHAIN_SUCCESS: %s", out.Bytes())
					}
				}
				if runtime.resolves != 1 {
					t.Errorf("ASSERT_CHAIN_ONE_RESOLUTION: got=%d want=1", runtime.resolves)
				}
				if !bytes.Equal(input, original) {
					t.Fatal("ASSERT_CHAIN_INPUT_IMMUTABLE")
				}
			})
		}
	}
}
