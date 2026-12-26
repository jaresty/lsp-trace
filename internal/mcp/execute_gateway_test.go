package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"lsp-trace/internal/mcpcontract"
	"lsp-trace/internal/operation"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/retainedinspection"
	rm "lsp-trace/internal/retainedmanifest"
	"lsp-trace/internal/retainedoperation"
	"lsp-trace/internal/retainedprojection"
	nativefixture "lsp-trace/internal/retainedprojectiontestfixture"
	"lsp-trace/internal/sourceobject"
)

type gatewayMatrixExecutor struct {
	calls     []operation.Request
	artifacts map[operation.Name][]byte
	failure   *operation.Failure
	value     any
}

func (e *gatewayMatrixExecutor) Execute(_ context.Context, request operation.Request) (operation.Result, *operation.Failure) {
	e.calls = append(e.calls, request)
	if e.failure != nil {
		return operation.Result{}, e.failure
	}
	if strings.HasPrefix(string(request.Name), "session_") || request.Name == operation.Capabilities {
		return operation.Result{Value: e.value}, nil
	}
	result := operation.Result{Artifact: e.artifacts[request.Name]}
	switch request.Name {
	case operation.BoundedRetainedAnalysisV2, operation.BoundedRetainedMetricsV2, operation.BoundedRetainedRankingV2:
		result.LogicalDigest = "sha256:0000000000000000000000000000000000000000000000000000000000000000"
	}
	return result, nil
}

type gatewayMatrixCase struct {
	name string
	tool string
	args map[string]any
}

func gatewayMatrixCases() []gatewayMatrixCase {
	manifest := map[string]any{
		"schema_version": "lsp-trace.seed-manifest.v2", "coordinate_convention": "zero-based-session",
		"root":             map[string]any{"id": "root", "locator": map[string]any{"uri": "file:///workspace/main.go", "symbol": "Root"}},
		"required_targets": []any{map[string]any{"id": "target", "locator": map[string]any{"uri": "file:///workspace/main.go", "symbol": "Target"}}},
	}
	return []gatewayMatrixCase{
		{"v1-analysis", "lsp_trace_v1_bounded_retained_analysis", map[string]any{"input": `{}`, "operation": "PROJECT"}},
		{"v1-metrics", "lsp_trace_v1_bounded_retained_metrics", map[string]any{"input": `{}`}},
		{"v1-ranking", "lsp_trace_v1_bounded_retained_ranking", map[string]any{"input": `{}`, "algorithm": "PAGERANK"}},
		{"v1-export", "lsp_trace_v1_export_retained_calls", map[string]any{"input": `{}`}},
		{"v1-filter", "lsp_trace_v1_filter", map[string]any{"input": `{}`, "filter": map[string]any{"compare_seeds": []any{"a", "b"}}}},
		{"v1-inspect", "lsp_trace_v1_inspect", map[string]any{"input": `{}`, "selector": map[string]any{"all_seeds": true}}},
		{"v1-validate", "lsp_trace_v1_validate", map[string]any{"input": `{}`, "schema": map[string]any{"family": "graph", "version": "v3"}}},
		{"v1-verify", "lsp_trace_v1_verify", map[string]any{"input": `{}`}},
		{"v2-analysis", "lsp_trace_v2_bounded_retained_analysis", map[string]any{"input": `{}`, "operation": "ANALYSIS", "filter": []any{"CALLS"}, "max_work": 1}},
		{"v2-metrics", "lsp_trace_v2_bounded_retained_metrics", map[string]any{"input": `{}`, "operation": "METRICS", "filter": []any{"CALLS"}, "max_work": 1}},
		{"v2-ranking", "lsp_trace_v2_bounded_retained_ranking", map[string]any{"input": `{}`, "operation": "RANKING", "filter": []any{"CALLS"}, "max_work": 1}},
		{"v2-export", "lsp_trace_v2_export_retained_calls", map[string]any{"input": `{}`}},
		{"v2-verify", "lsp_trace_v2_verify", map[string]any{"input": `{}`, "schema": map[string]any{"family": "graph-provenance", "version": "v2"}}},
		{"v2-verify-retained", "lsp_trace_v2_verify_retained_calls", map[string]any{"input": `{}`, "schema": map[string]any{"family": "retained-calls", "version": "v2"}}},
		{"v3-slice", "lsp_trace_v3_slice", map[string]any{"session_id": "s", "generation": 1, "seed_manifest": manifest}},
		{"derive-workspace", "lsp_session_v1_derive_workspace", map[string]any{"session_id": "parent", "generation": 1, "workspace_uri": "file:///workspace-child"}},
		{"lifecycle", "lsp_session_v1_list", map[string]any{}},
		{"traversal", "lsp_trace_v1_incoming", map[string]any{"session_id": "s", "uri": "file:///workspace/main.go", "symbol": "Root"}},
		{"v2-structural-context-regex", mcpcontract.StructuralContextV2Tool, map[string]any{
			"session_id": "s", "generation": 1, "down_depth": 1, "up_depth": 0, "max_nodes": 8,
			"timeout_ms": 1000, "request_timeout_ms": 500, "analysis": map[string]any{"kind": "NEIGHBORHOOD"},
			"regex_locator": map[string]any{
				"uri": "file:///workspace/main.go", "pattern": `func\s+Root`, "match_index": 0,
				"limits": map[string]any{"max_document_bytes": 4096, "max_matches": 8, "max_pattern_bytes": 128, "max_work": 4096},
			},
		}},
		{"v1-slice", "lsp_trace_v1_slice", map[string]any{"session_id": "s", "start_mode": "at", "uri": "file:///workspace/main.go", "symbol": "Root"}},
		{"hydrated", "lsp_trace_v1_inspect_hydrated", map[string]any{"mode": "MIXED_REFERENCE_PROJECTION", "manifest": `{}`, "validation": "METADATA", "body": "OMIT", "selections": []any{}}},
	}
}

func matrixServer(registry *Registry, executor *gatewayMatrixExecutor) *Server {
	families := map[ExecutorFamily]Executor{}
	for _, family := range []ExecutorFamily{OfflineExecutorFamily, LifecycleExecutorFamily, IncomingExecutorFamily, SliceExecutorFamily, AcquisitionV2ExecutorFamily, StructuralContextV2ExecutorFamily} {
		families[family] = executor
	}
	return &Server{Registry: registry, Executor: executor, Executors: families}
}

func matrixExecutor(registry *Registry) *gatewayMatrixExecutor {
	e := &gatewayMatrixExecutor{artifacts: map[operation.Name][]byte{}, value: map[string]any{"matrix": true}}
	for _, tc := range gatewayMatrixCases() {
		tool, ok := registry.ResolveCanonical(tc.tool)
		if ok && len(tool.ArtifactSchemaIDs) > 0 {
			e.artifacts[operationName(tool.Name)] = []byte(`{"$id":"` + tool.ArtifactSchemaIDs[0] + `"}`)
		}
	}
	return e
}

func callMessage(name string, args map[string]any) string {
	params, _ := json.Marshal(map[string]any{"name": name, "arguments": args})
	return `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":` + string(params) + `}` + "\n"
}

func directMatrixCall(server *Server, name string, args map[string]any) response {
	raw, _ := json.Marshal(callParams{Name: name, Arguments: args})
	return server.callContext(context.Background(), response{JSONRPC: "2.0", ID: float64(1)}, raw)
}

func TestExecuteGatewayNestedDirectMatrix(t *testing.T) {
	const assertion = "ASSERT_MCP_EXECUTE_GATEWAY_MATRIX_DIRECT_EQUIVALENCE"
	t.Log("ASSERTION: " + assertion)
	for _, profile := range []ToolProfile{ToolProfileFull, ToolProfileCompact} {
		for _, tc := range gatewayMatrixCases() {
			t.Run(string(profile)+"/"+tc.name, func(t *testing.T) {
				registry := NewRegistryWithPublicationAndProfile(false, false, profile)
				directExecutor := matrixExecutor(registry)
				direct := directMatrixCall(matrixServer(registry, directExecutor), tc.tool, tc.args)
				if direct.Error != nil {
					t.Fatalf("%s direct target validation: %v", assertion, direct.Error)
				}

				gatewayExecutor := matrixExecutor(registry)
				nested := map[string]any{"request": map[string]any{"operation": tc.tool, "arguments": tc.args}}
				wrapped := runServerMessages(t, matrixServer(registry, gatewayExecutor), callMessage("lsp_trace_v1_execute", nested))[0]
				env := decodeEnvelopeForAssertion(t, assertion, wrapped)
				delegated, ok := env["delegated_envelope"].(string)
				if !ok {
					t.Fatalf("%s missing delegated envelope: %v", assertion, env)
				}
				directEnv := direct.Result.(callResult).StructuredContent
				directBytes, _ := json.Marshal(directEnv)
				sum := sha256.Sum256([]byte(delegated))
				digestMatches := env["delegated_digest"] == "sha256:"+hex.EncodeToString(sum[:])
				responsesMatch := delegated == string(directBytes)
				if tc.tool == mcpcontract.StructuralContextV2Tool {
					var delegatedValue, directValue map[string]any
					if json.Unmarshal([]byte(delegated), &delegatedValue) != nil || json.Unmarshal(directBytes, &directValue) != nil {
						t.Fatalf("%s structural response decode: delegated=%s direct=%s", assertion, delegated, directBytes)
					}
					delete(delegatedValue, "request_id")
					delete(directValue, "request_id")
					responsesMatch = reflect.DeepEqual(delegatedValue, directValue)
				}
				if !responsesMatch || !digestMatches {
					t.Fatalf("%s exact semantic response/delegated digest: delegated=%s direct=%s env=%v", assertion, delegated, directBytes, env)
				}
				if env["requested_tool"] != tc.tool || env["delegated_outcome"] != directEnv.Outcome || env["delegated_is_error"] != directEnv.IsError {
					t.Fatalf("%s outcome/isError: %v delegated=%v", assertion, env, directEnv)
				}
				if len(directExecutor.calls) != 1 || len(gatewayExecutor.calls) != 1 {
					t.Fatalf("%s executor count: direct=%d gateway=%d", assertion, len(directExecutor.calls), len(gatewayExecutor.calls))
				}
				if directExecutor.calls[0].Name != operationName(tc.tool) || gatewayExecutor.calls[0].Name != operationName(tc.tool) || !reflect.DeepEqual(directExecutor.calls[0].Input, gatewayExecutor.calls[0].Input) {
					t.Fatalf("%s selected operation/input: direct=%#v gateway=%#v", assertion, directExecutor.calls[0], gatewayExecutor.calls[0])
				}
			})
		}
		for _, retired := range []string{"lsp_trace_v2_incoming", "lsp_trace_v2_slice", "lsp_trace_v3_incoming"} {
			t.Run(string(profile)+"/retired/"+retired, func(t *testing.T) {
				registry := NewRegistryWithPublicationAndProfile(false, false, profile)
				if _, registered := registry.ResolveCanonical(retired); registered {
					t.Fatal("retired producer remains registered", retired)
				}
				args := map[string]any{"session_id": "s", "generation": 1, "seed_manifest": map[string]any{
					"schema_version": "lsp-trace.seed-manifest.v2", "coordinate_convention": "zero-based-session",
					"root": map[string]any{"id": "root", "locator": map[string]any{"uri": "file:///workspace/main.go", "symbol": "Root"}}, "required_targets": []any{},
				}}
				directExecutor := matrixExecutor(registry)
				direct := directMatrixCall(matrixServer(registry, directExecutor), retired, args)
				if direct.Error == nil || direct.Error.Code != -32602 || !strings.Contains(direct.Error.Message, "Unknown tool") || len(directExecutor.calls) != 0 {
					t.Fatalf("retired direct producer must refuse before execution: error=%v calls=%d", direct.Error, len(directExecutor.calls))
				}
				gatewayExecutor := matrixExecutor(registry)
				nested := map[string]any{"request": map[string]any{"operation": retired, "arguments": args}}
				wrapped := runServerMessages(t, matrixServer(registry, gatewayExecutor), callMessage("lsp_trace_v1_execute", nested))[0]
				failure, ok := wrapped["error"].(map[string]any)
				message, _ := failure["message"].(string)
				if !ok || failure["code"] != float64(-32602) || !strings.Contains(message, "known canonical tool") || len(gatewayExecutor.calls) != 0 {
					t.Fatalf("retired gateway producer must refuse before execution: response=%v calls=%d", wrapped, len(gatewayExecutor.calls))
				}
			})
		}
	}
}

func TestInspectHydratedRetiredDirectGatewayRefusal(t *testing.T) {
	registry := NewRegistry(false)
	for _, input := range []map[string]any{
		{"input": "{}"},
		{"mode": "RETAINED_SOURCE_PROJECTION", "retained_source_evidence": map[string]any{"inline_snapshot_v2": "{}"}},
	} {
		for _, gateway := range []bool{false, true} {
			executor := matrixExecutor(registry)
			server := matrixServer(registry, executor)
			var result response
			if gateway {
				args := map[string]any{"request": map[string]any{"operation": mcpcontract.HydratedTool, "arguments": input}}
				result = server.callContext(context.Background(), response{JSONRPC: "2.0", ID: float64(1)}, mustCallParams(t, "lsp_trace_v1_execute", args))
			} else {
				result = directMatrixCall(server, mcpcontract.HydratedTool, input)
			}
			if result.Error == nil || len(executor.calls) != 0 {
				t.Fatalf("retired input reached executor: gateway=%v result=%+v calls=%d", gateway, result, len(executor.calls))
			}
		}
	}
}

type op41ConformanceLookup struct {
	id    sourceobject.Identity
	raw   []byte
	calls int
}

func (l *op41ConformanceLookup) Get(id sourceobject.Identity) (sourceobject.Object, error) {
	l.calls++
	return sourceobject.Object{Identity: l.id, Bytes: append([]byte(nil), l.raw...)}, nil
}

type op41ConformanceExecutor struct{ handler operation.Handler }

func (e op41ConformanceExecutor) Execute(ctx context.Context, request operation.Request) (operation.Result, *operation.Failure) {
	return e.handler(ctx, request)
}

func TestNativeInspectionDirectGatewayExactParity(t *testing.T) {
	root, err := publication.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	_, parent := nativefixture.MixedReferenceParent(t, true, root)
	manifest, err := retainedoperation.ExportNativeReference(t.Context(), root, parent, retainedoperation.MixedRetentionLimits{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := rm.CheckMetadataV2(manifest)
	if err != nil {
		t.Fatal(err)
	}
	request := retainedinspection.MixedRequest{Mode: retainedinspection.MixedMode, Manifest: string(manifest), Validation: "SEMANTIC", Body: "INCLUDE", Selections: []retainedinspection.MixedSelection{}}
	var selected sourceobject.Identity
	for _, o := range m.Observations {
		if o.Source == nil {
			continue
		}
		for _, b := range m.Bindings {
			if b.Range == nil {
				continue
			}
			for _, id := range b.Candidates {
				if id == o.ID {
					request.Selections = append(request.Selections, retainedinspection.MixedSelection{BindingID: b.ID, ObservationID: id})
				}
			}
		}
		if len(request.Selections) != 0 {
			selected = *o.Source
			break
		}
	}
	if len(request.Selections) == 0 {
		t.Fatal("no selected source")
	}
	store, err := sourceobject.NewUnbounded(root)
	if err != nil {
		t.Fatal(err)
	}
	object, err := store.Get(selected)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	var args map[string]any
	if err := json.Unmarshal(raw, &args); err != nil {
		t.Fatal(err)
	}
	expectedResult, failure := retainedoperation.NewInspectHydratedHandler(store)(t.Context(), operation.Request{Input: raw, ArtifactStore: root})
	if failure != nil {
		t.Fatal(failure)
	}
	server := func() (*Server, *op41ConformanceLookup) {
		lookup := &op41ConformanceLookup{id: object.Identity, raw: object.Bytes}
		executor := op41ConformanceExecutor{handler: retainedoperation.NewInspectHydratedHandler(retainedprojection.Lookup(lookup))}
		s := matrixServer(NewRegistry(false), nil)
		s.ArtifactStore = root
		s.Executor = executor
		s.Executors[OfflineExecutorFamily] = executor
		return s, lookup
	}
	directServer, directLookup := server()
	direct := directMatrixCall(directServer, mcpcontract.HydratedTool, args)
	if direct.Error != nil {
		t.Fatal(direct.Error)
	}
	directEnvelope := direct.Result.(callResult).StructuredContent
	expected := string(expectedResult.Artifact)
	if directEnvelope.Content == nil || *directEnvelope.Content != expected || directEnvelope.ArtifactSchemaID != retainedinspection.MixedProjectionSchemaID {
		t.Fatalf("ASSERT_OP41_DIRECT_EXACT_CONTENT: %+v", directEnvelope)
	}
	gatewayServer, gatewayLookup := server()
	wrapped := gatewayServer.callContext(context.Background(), response{JSONRPC: "2.0", ID: float64(2)}, mustCallParams(t, "lsp_trace_v1_execute", map[string]any{"request": map[string]any{"operation": mcpcontract.HydratedTool, "arguments": args}}))
	if wrapped.Error != nil {
		t.Fatal(wrapped.Error)
	}
	outer := wrapped.Result.(callResult).StructuredContent
	directBytes, _ := json.Marshal(directEnvelope)
	if outer.DelegatedEnvelope != string(directBytes) || outer.DelegatedOutcome != "COMPLETE" || outer.DelegatedIsError == nil || *outer.DelegatedIsError {
		t.Fatalf("ASSERT_OP41_GATEWAY_EXACT_DELEGATION: %+v", outer)
	}
	if directLookup.calls != 1 || gatewayLookup.calls != 1 {
		t.Fatalf("ASSERT_OP41_DIRECT_GATEWAY_ONE_LOOKUP_EACH: direct=%d gateway=%d", directLookup.calls, gatewayLookup.calls)
	}
}

func TestExecuteGatewayPublicationSelectorParity(t *testing.T) {
	const assertion = "ASSERT_MCP_EXECUTE_GATEWAY_PUBLICATION_SELECTOR_PARITY"
	t.Log("ASSERTION: " + assertion)
	for _, existing := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "publication-error"}[existing], func(t *testing.T) {
			call := func(gateway bool) (response, []operation.Request) {
				registry := NewRegistryWithPublication(false, true)
				executor := matrixExecutor(registry)
				rootPath := t.TempDir()
				if existing {
					if err := os.WriteFile(filepath.Join(rootPath, "matrix.json"), []byte("occupied"), 0600); err != nil {
						t.Fatal(err)
					}
				}
				root, err := publication.OpenRoot(rootPath)
				if err != nil {
					t.Fatal(err)
				}
				defer root.Close()
				server := matrixServer(registry, executor)
				server.PublicationRoot = root
				args := map[string]any{"input": `{}`, "output_selector": "matrix.json"}
				if gateway {
					args = map[string]any{"request": map[string]any{"operation": "lsp_trace_v1_export_retained_calls", "arguments": args}}
					return server.callContext(context.Background(), response{JSONRPC: "2.0", ID: float64(1)}, mustCallParams(t, "lsp_trace_v1_execute", args)), executor.calls
				}
				return server.callContext(context.Background(), response{JSONRPC: "2.0", ID: float64(1)}, mustCallParams(t, "lsp_trace_v1_export_retained_calls", args)), executor.calls
			}
			direct, directCalls := call(false)
			wrapped, gatewayCalls := call(true)
			if direct.Error != nil || wrapped.Error != nil || len(directCalls) != 1 || len(gatewayCalls) != 1 {
				t.Fatalf("%s calls/errors: direct=%v nested=%v", assertion, direct, wrapped)
			}
			directBytes, _ := json.Marshal(direct.Result.(callResult).StructuredContent)
			env := wrapped.Result.(callResult).StructuredContent
			if env.DelegatedEnvelope != string(directBytes) || env.DelegatedDigest == "" || (existing && env.DelegatedOutcome != "PUBLICATION_ERROR") || (!existing && env.DelegatedOutcome != "COMPLETE") {
				t.Fatalf("%s existing=%v envelope=%+v direct=%s", assertion, existing, env, directBytes)
			}
		})
	}
}

func mustCallParams(t *testing.T, name string, args map[string]any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(callParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestExecuteGatewayValidationAndErrorParity(t *testing.T) {
	const assertion = "ASSERT_MCP_EXECUTE_GATEWAY_MATRIX_HERMETIC"
	t.Log("ASSERTION: " + assertion)
	registry := NewRegistry(false)
	invalid := map[string]any{"input": `{}`, "algorithm": "UNKNOWN"}
	direct := directMatrixCall(matrixServer(registry, matrixExecutor(registry)), "lsp_trace_v1_bounded_retained_ranking", invalid)
	nested := map[string]any{"request": map[string]any{"operation": "lsp_trace_v1_bounded_retained_ranking", "arguments": invalid}}
	wrapped := runServerMessages(t, matrixServer(registry, matrixExecutor(registry)), callMessage("lsp_trace_v1_execute", nested))[0]
	if wrapped["error"] == nil || direct.Error == nil || wrapped["error"].(map[string]any)["message"] != direct.Error.Message {
		t.Fatalf("%s target validation differs: direct=%v nested=%v", assertion, direct.Error, wrapped)
	}
	// Error parity belongs to a supported route, not a retired producer fixture.
	const target = "lsp_trace_v1_incoming"
	arguments := map[string]any{"session_id": "s", "uri": "file:///workspace/main.go", "symbol": "Root"}
	for _, failure := range []*operation.Failure{
		{Code: operation.FailureInvalidInput, Diagnostics: []string{"domain"}},
		{Code: "CANCELLED", Diagnostics: []string{"cancel"}},
	} {
		directExecutor := matrixExecutor(registry)
		directExecutor.failure = failure
		direct = directMatrixCall(matrixServer(registry, directExecutor), target, arguments)
		gatewayExecutor := matrixExecutor(registry)
		gatewayExecutor.failure = failure
		nested = map[string]any{"request": map[string]any{"operation": target, "arguments": arguments}}
		wrapped = runServerMessages(t, matrixServer(registry, gatewayExecutor), callMessage("lsp_trace_v1_execute", nested))[0]
		if direct.Error != nil || len(directExecutor.calls) != 1 || len(gatewayExecutor.calls) != 1 {
			t.Fatalf("%s supported route execution: direct=%v directCalls=%d gatewayCalls=%d", assertion, direct.Error, len(directExecutor.calls), len(gatewayExecutor.calls))
		}
		if directExecutor.calls[0].Name != operationName(target) || gatewayExecutor.calls[0].Name != operationName(target) || !reflect.DeepEqual(directExecutor.calls[0].Input, gatewayExecutor.calls[0].Input) {
			t.Fatalf("%s supported route input parity", assertion)
		}
		env := decodeEnvelopeForAssertion(t, assertion, wrapped)
		directBytes, _ := json.Marshal(direct.Result.(callResult).StructuredContent)
		if env["delegated_envelope"] != string(directBytes) || env["delegated_outcome"] != "DOMAIN_ERROR" || env["delegated_is_error"] != true {
			t.Fatalf("%s domain/cancel parity: %v", assertion, env)
		}
	}
}

func TestExecuteGatewayRejectsAliasUnknownRecursiveAndMalformed(t *testing.T) {
	const assertion = "ASSERT_MCP_EXECUTE_GATEWAY_REJECTS_NONCANONICAL_TARGETS"
	server := &Server{Registry: NewRegistry(false), Executor: &fakeExecutor{}}
	inputs := []string{
		`{"tool":"lsp_trace_capabilities","arguments":{}}`,
		`{"tool":"lsp_trace_v9_missing","arguments":{}}`,
		`{"tool":"lsp_trace_v1_execute","arguments":{"request":{}}}`,
		`{"tool":"lsp_trace_v1_capabilities"}`,
	}
	for i, input := range inputs {
		response := runServerMessages(t, server, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"lsp_trace_v1_execute","arguments":{"request":`+input+`}}}`+"\n")[0]
		if response["error"] == nil || !strings.Contains(response["error"].(map[string]any)["message"].(string), "Invalid tool arguments") {
			t.Fatalf("%s[%d]: %v", assertion, i, response)
		}
	}
}

func TestExecuteGatewayNoDepthBypass(t *testing.T) {
	const assertion = "ASSERT_MCP_EXECUTE_GATEWAY_NO_DEPTH_BYPASS"
	server := matrixServer(NewRegistry(false), &gatewayMatrixExecutor{artifacts: map[operation.Name][]byte{}})
	request := map[string]any{"operation": "lsp_trace_v1_execute", "arguments": map[string]any{"request": map[string]any{"operation": "lsp_trace_v1_capabilities", "arguments": map[string]any{}}}}
	response := runServerMessages(t, server, callMessage("lsp_trace_v1_execute", map[string]any{"request": request}))[0]
	if response["error"] == nil || !strings.Contains(response["error"].(map[string]any)["message"].(string), "recursive execute gateway is forbidden") {
		t.Fatalf("%s: %v", assertion, response)
	}
}
