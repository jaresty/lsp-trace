package main

import (
	"bytes"
	"encoding/json"
	"lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/mcpcontract"
	"lsp-trace/internal/programcpresentation"
	"lsp-trace/internal/publication"
	ri "lsp-trace/internal/retainedinspection"
	rm "lsp-trace/internal/retainedmanifest"
	rp "lsp-trace/internal/retainedprojection"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestMixedReferenceBuiltCLIAndMCPDirectExecute(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("managed CLI supervisor requires Darwin")
	}
	cli := buildBinary(t, "lsp-trace", "./cmd/lsp-trace")
	mcp := buildMCPBinary(t)
	fake := buildBinary(t, "fake-lsp", "./cmd/fake-lsp")
	workspace := t.TempDir()
	source := filepath.Join(workspace, "main.go")
	if err := os.WriteFile(source, []byte("leaf\n\ncaller\n\n\n"), 0600); err != nil {
		t.Fatal(err)
	}
	uri := (&url.URL{Scheme: "file", Path: source}).String()
	seed := map[string]any{"schema_version": "lsp-trace.seed-manifest.v2", "coordinate_convention": "zero-based-session", "root": map[string]any{"id": "root", "locator": map[string]any{"uri": uri, "line": 0, "character": 0}, "down_depth": 0, "up_depth": 0}, "required_targets": []any{}, "expansion": map[string]any{"topmost_siblings": true}}
	seedBytes, _ := json.Marshal(seed)
	seedPath := filepath.Join(t.TempDir(), "seed.json")
	if err := os.WriteFile(seedPath, seedBytes, 0600); err != nil {
		t.Fatal(err)
	}
	storePath := t.TempDir()
	pubPath := t.TempDir()
	for _, p := range []string{storePath, pubPath} {
		if err := os.Chmod(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	cliManifest := runCLIProcess(t, cli, "slice", "--acquisition-version", "v3", "--output-version", rm.VersionV2, "--artifact-store", storePath, "--workspace", workspace, "--server", fake, "--seed-manifest", seedPath, "--language-id", "go")
	selectedPath := filepath.Join(t.TempDir(), "reference-selector.json")
	runCLIProcess(t, cli, "slice", "--acquisition-version", "v3", "--output-version", rm.VersionV2, "--artifact-store", storePath, "--workspace", workspace, "--server", fake, "--seed-manifest", seedPath, "--language-id", "go", "--output", selectedPath)
	if _, err := os.Stat(selectedPath); err != nil {
		t.Fatal("CLI reference publication", err)
	}
	root, err := publication.OpenRoot(storePath)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	metadata, _, err := rm.AdmitNativeReference(t.Context(), root, cliManifest, graphprovenance.NativeRetentionLimits{}, nil)
	if err != nil {
		t.Fatal("CLI exact-parent export", err)
	}
	config := map[string]any{"version": 1, "processes": []any{map[string]any{"alias": "fixture", "language_id": "go", "profile": map[string]any{"trust_domain": "public-acquisition", "workspace": workspace, "profile": "cli", "environment_reference": "cli"}, "execution": map[string]any{"path": fake, "directory": workspace, "environment": os.Environ()}}}}
	hostArgs := []string{"--bootstrap-config", writeBootstrapJSON(t, config), "--artifact-store", storePath, "--publication-root", pubPath, "--tool-profile", "advanced"}
	export := map[string]any{"session_id": "fixture", "generation": 1, "seed_manifest": seed, "output_version": rm.VersionV2}
	exports := runMCPProcess(t, mcp, hostArgs, []map[string]any{callRequest(1, "lsp_trace_v3_slice", export), callRequest(2, "lsp_trace_v1_execute", map[string]any{"request": map[string]any{"operation": "lsp_trace_v3_slice", "arguments": export}})})
	unwrap := func(response map[string]any, gateway bool) map[string]any {
		env := decodeProcessCall(t, response).env
		if gateway {
			var child map[string]any
			s, ok := env["delegated_envelope"].(string)
			if !ok {
				t.Fatalf("gateway: %v", env)
			}
			if err := json.Unmarshal([]byte(s), &child); err != nil {
				t.Fatal(err)
			}
			env = child
		}
		if env["operation_status"] != "SUCCEEDED" {
			t.Fatalf("public mixed operation failed: %v", env)
		}
		return env
	}
	var nativeSession string
	for i, response := range exports {
		env := unwrap(response, i == 1)
		if env["artifact_schema_id"] != rm.SchemaIDV2 {
			t.Fatal("wrong reference identity", env)
		}
		raw := inlineArtifactBytes(t, env)
		_, opened, err := rm.AdmitNativeReference(t.Context(), root, raw, graphprovenance.NativeRetentionLimits{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		nativeSession = opened.Record.Intent.Request.Context.SessionID
	}
	// Publication must expose the reference artifact, not an embedded snapshot.
	export["output_selector"] = "mixed-reference.json"
	gatewayExport := map[string]any{}
	for k, v := range export {
		gatewayExport[k] = v
	}
	gatewayExport["output_selector"] = "mixed-reference-gateway.json"
	published := runMCPProcess(t, mcp, hostArgs, []map[string]any{callRequest(3, "lsp_trace_v3_slice", export), callRequest(4, "lsp_trace_v1_execute", map[string]any{"request": map[string]any{"operation": "lsp_trace_v3_slice", "arguments": gatewayExport}})})
	for i, response := range published {
		env := unwrap(response, i == 1)
		if env["publication_receipt"] == nil || env["artifact_schema_id"] != rm.SchemaIDV2 {
			t.Fatal("reference publication", env)
		}
	}
	cliGrouped := filepath.Join(t.TempDir(), "native-group-input.json")
	runCLIProcess(t, cli, "slice", "--acquisition-version", "v3", "--output-version", graphprovenance.NativeRecordFormat, "--artifact-store", storePath, "--workspace", workspace, "--server", fake, "--seed-manifest", seedPath, "--language-id", "go", "--group-by", "leiden", "--community-seed", "19", "--pagerank-top-k", "2", "--hub-top-k", "2", "--output", cliGrouped)
	groupedArgs := map[string]any{"session_id": nativeSession, "generation": 1, "seed_manifest": seed, "output_version": graphprovenance.NativeRecordFormat, "group_by": "leiden", "group_options": map[string]any{"seed": 19, "pagerank_top_k": 2, "hub_top_k": 2}, "output_selector": "native-group-input.json"}
	groupedGateway := map[string]any{}
	for k, v := range groupedArgs {
		groupedGateway[k] = v
	}
	groupedGateway["output_selector"] = "native-group-gateway-input.json"
	aliasArgs := map[string]any{}
	for k, v := range groupedArgs {
		aliasArgs[k] = v
	}
	aliasArgs["session_id"] = "fixture"
	aliasArgs["output_selector"] = "native-group-alias.json"
	aliasGateway := map[string]any{}
	for k, v := range aliasArgs {
		aliasGateway[k] = v
	}
	aliasGateway["output_selector"] = "native-group-alias-gateway.json"
	groupedResponses := runMCPProcess(t, mcp, hostArgs, []map[string]any{callRequest(20, "lsp_trace_v3_slice", groupedArgs), callRequest(21, "lsp_trace_v1_execute", map[string]any{"request": map[string]any{"operation": "lsp_trace_v3_slice", "arguments": groupedGateway}}), callRequest(24, "lsp_trace_v3_slice", aliasArgs), callRequest(25, "lsp_trace_v1_execute", map[string]any{"request": map[string]any{"operation": "lsp_trace_v3_slice", "arguments": aliasGateway}})})
	for i, response := range groupedResponses {
		env := unwrap(response, i%2 == 1)
		if err := programcpresentation.ValidateJSONContext(t.Context(), inlineArtifactBytes(t, env), root); err != nil {
			t.Fatal("native grouped delivery", err)
		}
		var view programcpresentation.MixedArtifact
		if err := json.Unmarshal(inlineArtifactBytes(t, env), &view); err != nil {
			t.Fatal(err)
		}
		opened, err := graphprovenance.OpenNativeRecordBytes(t.Context(), root, view.Result.Evidence, graphprovenance.NativeRetentionLimits{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if opened.Record.Intent.Request.Context.SessionID != nativeSession || opened.Record.Intent.Request.Context.Generation != 1 {
			t.Fatal("alias/canonical grouped evidence diverged from frozen host identity")
		}

	}
	if err := os.RemoveAll(workspace); err != nil {
		t.Fatal(err)
	}
	// Inspection uses only retained objects after workspace deletion, in all transports.
	request := ri.MixedRequest{Mode: ri.MixedMode, Manifest: string(cliManifest), Validation: "SEMANTIC", Body: "INCLUDE", Selections: []ri.MixedSelection{}}
	nativeParent, err := publication.ReadObjectExactContext(t.Context(), root, graphprovenance.NativeRecordPrefix, metadata.Parent.Object)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range metadata.Bindings {
		if b.Range != nil && len(b.Candidates) > 0 {
			request.Selections = append(request.Selections, ri.MixedSelection{BindingID: b.ID, ObservationID: b.Candidates[0]})
			break
		}
	}
	if len(request.Selections) == 0 {
		t.Fatal("fixture has no source-bearing binding")
	}
	requestBytes, _ := json.Marshal(request)
	requestPath := filepath.Join(t.TempDir(), "inspect.json")
	if err := os.WriteFile(requestPath, requestBytes, 0600); err != nil {
		t.Fatal(err)
	}
	cliProjection := runCLIProcess(t, cli, "inspect", requestPath, "--hydrated", "--mixed-reference-projection", "--artifact-store", storePath, "--json")
	projectionSelector := filepath.Join(t.TempDir(), "mixed-projection-selector.json")
	runCLIProcess(t, cli, "inspect", requestPath, "--hydrated", "--mixed-reference-projection", "--artifact-store", storePath, "--json", "--output", projectionSelector)
	if _, err := os.Stat(projectionSelector); err != nil {
		t.Fatal("CLI projection publication", err)
	}
	var projected rp.MixedResult
	if err := json.Unmarshal(cliProjection, &projected); err != nil || len(projected.Rows) != 1 || projected.Rows[0].Projection == nil {
		t.Fatalf("CLI projection: %v %s", err, cliProjection)
	}
	var input map[string]any
	if err := json.Unmarshal(requestBytes, &input); err != nil {
		t.Fatal(err)
	}
	inspectHost := []string{"--artifact-store", storePath, "--publication-root", pubPath, "--tool-profile", "advanced"}
	standalone := map[string]any{"input": string(nativeParent), "seed": 19, "pagerank_top_k": 2, "hub_top_k": 2}
	groupedReopen := runMCPProcess(t, mcp, inspectHost, []map[string]any{callRequest(22, mcpcontract.ProgramCLeidenTool, standalone), callRequest(23, "lsp_trace_v1_execute", map[string]any{"request": map[string]any{"operation": mcpcontract.ProgramCLeidenTool, "arguments": standalone}})})
	for i, response := range groupedReopen {
		env := unwrap(response, i == 1)
		if err := programcpresentation.ValidateJSONContext(t.Context(), inlineArtifactBytes(t, env), root); err != nil {
			t.Fatal("native grouping after workspace removal", err)
		}
	}
	inspections := runMCPProcess(t, mcp, inspectHost, []map[string]any{callRequest(5, mcpcontract.HydratedTool, input), callRequest(6, "lsp_trace_v1_execute", map[string]any{"request": map[string]any{"operation": mcpcontract.HydratedTool, "arguments": input}})})
	for i, response := range inspections {
		env := unwrap(response, i == 1)
		if !bytes.Equal(cliProjection, inlineArtifactBytes(t, env)) {
			t.Fatal("CLI/MCP direct/execute projection differs")
		}
	}
	input["output_selector"] = "mixed-projection.json"
	gatewayInput := map[string]any{}
	for k, v := range input {
		gatewayInput[k] = v
	}
	gatewayInput["output_selector"] = "mixed-projection-gateway.json"
	inspections = runMCPProcess(t, mcp, inspectHost, []map[string]any{callRequest(7, mcpcontract.HydratedTool, input), callRequest(8, "lsp_trace_v1_execute", map[string]any{"request": map[string]any{"operation": mcpcontract.HydratedTool, "arguments": gatewayInput}})})
	for i, response := range inspections {
		env := unwrap(response, i == 1)
		if env["publication_receipt"] == nil || env["artifact_schema_id"] != ri.MixedProjectionSchemaID {
			t.Fatal("projection publication", env)
		}
	}
	metadataCalls := runMCPProcess(t, mcp, []string{"--tool-profile", "advanced"}, []map[string]any{
		callRequest(9, "lsp_trace_v1_schema_get", map[string]any{"schema": map[string]any{"family": "native-retained-manifest", "version": "v1"}}),
		callRequest(10, "lsp_trace_v1_schema_get", map[string]any{"schema": map[string]any{"family": "mixed-source-projection", "version": "v1"}}),
		callRequest(11, "lsp_trace_v1_validate", map[string]any{"input": string(cliManifest), "schema": map[string]any{"family": "native-retained-manifest", "version": "v1"}}),
	})
	for _, response := range metadataCalls {
		unwrap(response, false)
	}
	validation := decodeProcessCall(t, metadataCalls[2]).env["result"].(map[string]any)
	if validation["qualification"] != rm.MetadataOnlyV2 {
		t.Fatal("metadata validation overclaims", validation)
	}
	if err := os.Remove(filepath.Join(storePath, rm.MixedParentPrefix+metadata.Parent.Object.ID+".json")); err != nil {
		t.Fatal(err)
	}
	delete(input, "output_selector")
	failed := runMCPProcess(t, mcp, inspectHost, []map[string]any{callRequest(12, mcpcontract.HydratedTool, input)})
	failure := decodeProcessCall(t, failed[0]).env
	if failure["state"] != "PARENT_MISSING" || failure["envelope_schema_id"] != ri.MixedDomainErrorEnvelopeSchemaID {
		t.Fatal("typed missing parent", failure)
	}
}
