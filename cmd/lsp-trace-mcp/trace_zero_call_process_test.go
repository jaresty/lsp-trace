package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/mcpcontract"
	"lsp-trace/internal/presentation"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceobject"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

// This exercises the built public adapters and the existing executable LSP
// fixture. No executor or completed acquisition artifact is injected.
func TestPublicExactSymbolZeroCallTrace(t *testing.T) {
	cli := buildBinary(t, "lsp-trace", "./cmd/lsp-trace")
	mcp := buildMCPBinary(t)
	fake := buildBinary(t, "fake-lsp", "./cmd/fake-lsp")
	workspace := t.TempDir()
	path := filepath.Join(workspace, "peer.go")
	fixtureSource := "package fixture\n\nfunc Peer() {}\n\n"
	for i := 0; i < 31; i++ {
		fixtureSource += fmt.Sprintf("func Callee%02d() {}\n", i)
	}
	if err := os.WriteFile(path, []byte(fixtureSource), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name           string
		locations      bool
		unavailable    string
		incoming       bool
		down           int
		fixture        string
		endpoints, cap int
	}{
		{name: "observed-empty-both", locations: true, incoming: true, down: 1},
		{name: "definition-unavailable", incoming: true, down: 1},
		{name: "incoming-unavailable", locations: true, unavailable: "incoming", incoming: true, down: 1},
		{name: "outgoing-unavailable", locations: true, unavailable: "outgoing", incoming: true, down: 1},
		{name: "incoming-only-depth-zero", incoming: true},
		{name: "root-zero", locations: true},
		{name: "depth-boundary", locations: true, down: 1, fixture: "boundary", endpoints: 1, cap: 16},
		{name: "node-cap", locations: true, down: 1, fixture: "cap", endpoints: 31, cap: 16},
	} {
		t.Run(tc.name, func(t *testing.T) {
			direct := map[bool][]byte{}
			up := 0
			if tc.incoming {
				up = 1
			}
			omitted := 0
			if tc.cap > 0 && tc.endpoints+1 > tc.cap {
				omitted = tc.endpoints + 1 - tc.cap
			}
			complete := tc.locations && tc.unavailable == "" && omitted == 0
			for _, route := range []string{"cli-json", "cli-tree", "mcp-direct", "mcp-gateway", "cli-slice", "mcp-slice-direct", "mcp-slice-gateway"} {
				t.Run(route, func(t *testing.T) {
					isSlice := strings.Contains(route, "slice")
					manifest := map[string]any{"schema_version": "lsp-trace.seed-manifest.v2", "coordinate_convention": "zero-based-session", "root": map[string]any{"id": "root", "locator": map[string]any{"uri": fileuri.FromPath(path), "symbol": "Peer", "language_id": "go"}, "down_depth": tc.down, "up_depth": up}, "required_targets": []any{}}
					if tc.cap > 0 {
						manifest["limits"] = map[string]any{"max_nodes": tc.cap}
					}
					storePath := privateTraceStore(t)
					logPath := filepath.Join(t.TempDir(), "methods.log")
					locations := "0"
					if tc.locations {
						locations = "1"
					}
					fixtureEnv := []string{"LSP_TRACE_FAKE_LSP_DOCUMENT_SYMBOL=process-target", "LSP_TRACE_FAKE_LSP_EMPTY_LOCATIONS=" + locations, "LSP_TRACE_FAKE_LSP_UNAVAILABLE_CALLS=" + tc.unavailable, "LSP_TRACE_FAKE_LSP_TRACE=" + logPath, "LSP_TRACE_FAKE_LSP_COMPLETION=" + tc.fixture}
					var raw, tree []byte
					if strings.HasPrefix(route, "cli-") {
						args := []string{"trace", "--workspace", workspace, "--artifact-store", storePath, "--server", fake, "--file", "peer.go", "--symbol", "Peer", "--down-depth", strconv.Itoa(tc.down), "--up-depth", strconv.Itoa(up), "--language-id", "go"}
						if tc.cap > 0 {
							args = append(args, "--max-nodes", strconv.Itoa(tc.cap))
						}
						if isSlice {
							manifestRaw, _ := json.Marshal(manifest)
							manifestPath := filepath.Join(t.TempDir(), "seeds.json")
							if err := os.WriteFile(manifestPath, manifestRaw, 0600); err != nil {
								t.Fatal(err)
							}
							args = []string{"slice", "--acquisition-version", "v3", "--workspace", workspace, "--artifact-store", storePath, "--server", fake, "--seed-manifest", manifestPath, "--language-id", "go"}
						}
						for _, e := range fixtureEnv {
							args = append(args, "--server-env", e)
						}
						if route == "cli-tree" {
							args = append(args, "--format", "tree")
						}
						ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
						defer cancel()
						cmd := exec.CommandContext(ctx, cli, args...)
						var out, stderr bytes.Buffer
						cmd.Stdout = &out
						cmd.Stderr = &stderr
						if err := cmd.Run(); err != nil {
							t.Fatalf("public CLI: %v stderr=%s", err, stderr.Bytes())
						}
						if route != "cli-tree" {
							raw = out.Bytes()
						} else {
							tree = out.Bytes()
						}
					} else {
						config := map[string]any{"version": 1, "processes": []any{map[string]any{"alias": "fixture", "language_id": "go", "profile": map[string]any{"trust_domain": "public-acquisition", "workspace": workspace, "profile": "cli", "environment_reference": "cli"}, "execution": map[string]any{"path": fake, "directory": workspace, "environment": append(os.Environ(), fixtureEnv...)}}}}
						args := map[string]any{"session_id": "fixture", "generation": 1, "uri": fileuri.FromPath(path), "symbol": "Peer", "down_depth": tc.down, "up_depth": up, "language_id": "go"}
						if tc.cap > 0 {
							args["max_nodes"] = tc.cap
						}
						tool := mcpcontract.TraceTool
						if isSlice {
							tool = "lsp_trace_v3_slice"
							args = map[string]any{"session_id": "fixture", "generation": 1, "seed_manifest": manifest}
						}
						if strings.HasSuffix(route, "gateway") {
							args = map[string]any{"request": map[string]any{"operation": tool, "arguments": args}}
							tool = "lsp_trace_v1_execute"
						}
						responses := runMCPProcess(t, mcp, []string{"--artifact-store", storePath, "--bootstrap-config", writeBootstrapJSON(t, config)}, []map[string]any{callRequest(1, tool, args)})
						env := decodeProcessCall(t, responses[0]).env
						if strings.HasSuffix(route, "gateway") {
							text, ok := env["delegated_envelope"].(string)
							if !ok {
								t.Fatalf("gateway envelope: %v", env)
							}
							if err := json.Unmarshal([]byte(text), &env); err != nil {
								t.Fatal(err)
							}
						}
						want := "PARTIAL"
						if complete {
							want = "COMPLETE"
						}
						if env["outcome"] != want || env["artifact_schema_id"] != mcpcontract.NativeAcquisitionArtifactID {
							t.Fatalf("native envelope: %v", env)
						}
						raw = inlineArtifactBytes(t, env)
						if strings.HasSuffix(route, "direct") {
							direct[isSlice] = bytes.Clone(raw)
						} else if !bytes.Equal(direct[isSlice], raw) {
							t.Fatal("direct/gateway native bytes differ")
						}
					}
					// Exactly one native parent is published even for tree delivery.
					entries, err := os.ReadDir(storePath)
					if err != nil {
						t.Fatal(err)
					}
					parents := []string{}
					for _, entry := range entries {
						if strings.HasPrefix(entry.Name(), graphprovenance.NativeRecordPrefix) {
							parents = append(parents, entry.Name())
						}
					}
					if len(parents) != 1 {
						t.Fatalf("single acquisition parent: %v", parents)
					}
					retained, err := os.ReadFile(filepath.Join(storePath, parents[0]))
					if err != nil {
						t.Fatal(err)
					}
					if raw == nil {
						raw = retained
					} else if !bytes.Equal(raw, retained) {
						t.Fatal("delivery changed native parent bytes")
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
					if opened.Record.Intent.Request.Context.Generation != 1 || len(opened.Views.Targets) != 1 || len(opened.Views.Graph.Nodes) != 1+tc.endpoints-omitted || len(opened.Views.Graph.Edges) != tc.endpoints-omitted || opened.Views.Targets[0].Admission != acquisition.Admitted {
						t.Fatalf("retained isolated root: %+v", opened.Views)
					}
					if opened.Record.Intent.Request.RootTraversalPolicy != acquisition.IndependentRootsV1 || opened.Record.Intent.Request.CompletionPolicy != acquisition.RequestScopeV1 {
						t.Fatal("shared independent-root intent missing")
					}
					identityRequest := opened.Record.Intent.Request
					actualIdentity := identityRequest.Context.ID
					identityRequest.Context.ID = ""
					identityBytes, err := json.Marshal(identityRequest)
					if err != nil {
						t.Fatal(err)
					}
					if actualIdentity != fmt.Sprintf("public-acquisition-v2:%x", sha256.Sum256(identityBytes)) {
						t.Fatal("completion policy was not selected before context identity")
					}
					if opened.Record.Intent.Request.Root.DownDepth != tc.down || opened.Record.Intent.Request.Root.UpDepth != up {
						t.Fatal("explicit depth changed")
					}
					facets := map[string]acquisition.MethodOutcome{}
					for _, direction := range []acquisition.DirectionResult{opened.Views.Targets[0].Outgoing, opened.Views.Targets[0].Incoming} {
						for _, exp := range direction.Expansions {
							for _, method := range exp.Methods {
								facets[method.Method] = method
							}
						}
					}
					for _, direction := range []string{"outgoing", "incoming"} {
						method := "callHierarchy/" + direction + "Calls"
						facet, seen := facets[method]
						requested := (direction == "outgoing" && tc.down > 0) || (direction == "incoming" && tc.incoming)
						if seen != requested {
							t.Fatalf("facet observation %s: %+v", method, facets)
						}
						if requested {
							if tc.unavailable == direction {
								if facet.Status != acquisition.Unsupported {
									t.Fatalf("unavailable facet promoted: %+v", facet)
								}
							} else {
								wantFacet := acquisition.SuccessEmpty
								if direction == "outgoing" && tc.endpoints > 0 {
									wantFacet = acquisition.SuccessNonempty
									if omitted > 0 {
										wantFacet = acquisition.Partial
									}
								}
								if facet.Status != wantFacet {
									t.Fatalf("observed facet: %+v want=%s", facet, wantFacet)
								}
							}
						}
					}
					if !tc.locations && tc.down > 0 && facets["textDocument/definition"].Reason != "LOCATION_CAPABILITY_UNAVAILABLE" {
						t.Fatalf("definition evidence: %+v", facets)
					}
					objectStore, err := sourceobject.NewUnbounded(root)
					if err != nil {
						t.Fatal(err)
					}
					supplies := 0
					for _, op := range opened.Record.Operations {
						obs := op.Observation
						if obs.Method == "source/prepareDocument" {
							supplies++
						}
						if strings.HasPrefix(obs.Method, "callHierarchy/") && obs.Outcome == "SUCCESS" && tc.endpoints == 0 {
							if !obs.Attempted || !obs.CaptureComplete || op.Protocol == nil {
								t.Fatalf("empty call lacks complete attempted observation: %+v", obs)
							}
							object, err := objectStore.Get(op.Protocol.Identity)
							if err != nil || !bytes.Equal(object.Bytes, []byte("[]")) {
								t.Fatalf("retained empty protocol: %q %v", object.Bytes, err)
							}
						}
					}
					if supplies != 1 {
						t.Fatalf("duplicate source supply: %d", supplies)
					}
					report := opened.Views.RequestCompletion
					if report == nil || (report.Status == acquisition.CompletionComplete) != complete {
						t.Fatalf("request completion: %+v", report)
					}
					if tc.down == 0 && report.Targets[0].Outgoing.Status != acquisition.CompletionNotRequested {
						t.Fatal("zero outgoing was requested")
					}
					if up == 0 && report.Targets[0].Incoming.Status != acquisition.CompletionNotRequested {
						t.Fatal("zero incoming was requested")
					}
					if tc.endpoints > 0 {
						counts := report.Targets[0].Outgoing.Observations[0].Candidates
						if report.Targets[0].Outgoing.Observations[0].CallsEvidence != acquisition.SuccessNonempty {
							t.Fatal("complete CALLS observation conflated with endpoint admission")
						}
						if counts == nil || counts.Observed != tc.endpoints || counts.Admitted != tc.endpoints-omitted || counts.OmittedMaxNodes != omitted {
							t.Fatalf("actual distinct candidate losses: %+v", counts)
						}
						if len(report.Targets[0].Outgoing.Boundaries) != tc.endpoints-omitted {
							t.Fatal("depth boundary attribution lost")
						}
					}
					if tc.endpoints == 0 && opened.Views.AcquisitionComplete != complete {
						t.Fatalf("acquisition completeness=%v want=%v", opened.Views.AcquisitionComplete, complete)
					}
					methodsRaw, err := os.ReadFile(logPath)
					if err != nil {
						t.Fatal(err)
					}
					methods := strings.Fields(string(methodsRaw))
					counts := map[string]int{}
					for _, m := range methods {
						counts[m]++
					}
					symbols := 1
					if strings.HasPrefix(route, "cli-") && !isSlice {
						symbols = 2
					}
					for method, want := range map[string]int{"spawn": 1, "initialize": 1, "textDocument/didOpen": 1, "textDocument/documentSymbol": symbols, "textDocument/prepareCallHierarchy": 1, "callHierarchy/outgoingCalls": tc.down} {
						if counts[method] != want {
							t.Fatalf("method count %s=%d want=%d sequence=%v", method, counts[method], want, methods)
						}
					}
					incoming := 0
					if tc.incoming {
						incoming = 1
					}
					if counts["callHierarchy/incomingCalls"] != incoming {
						t.Fatalf("incoming sequence: %v", methods)
					}
					if (counts["textDocument/definition"] == 1) != (tc.locations && tc.down > 0) || (counts["textDocument/references"] == 1) != (tc.locations && tc.incoming) {
						t.Fatalf("location methods: %v", methods)
					}
					expectedMethods := []string{"spawn", "initialize", "initialized", "textDocument/didOpen"}
					for i := 0; i < symbols; i++ {
						expectedMethods = append(expectedMethods, "textDocument/documentSymbol")
					}
					expectedMethods = append(expectedMethods, "textDocument/prepareCallHierarchy")
					if tc.down > 0 {
						if tc.locations {
							expectedMethods = append(expectedMethods, "textDocument/definition")
						}
						expectedMethods = append(expectedMethods, "callHierarchy/outgoingCalls")
					}
					if tc.incoming {
						if tc.locations {
							expectedMethods = append(expectedMethods, "textDocument/references")
						}
						expectedMethods = append(expectedMethods, "callHierarchy/incomingCalls")
					}
					expectedMethods = append(expectedMethods, "shutdown", "exit")
					if strings.Join(methods, "\n") != strings.Join(expectedMethods, "\n") {
						t.Fatalf("method sequence=%v want=%v", methods, expectedMethods)
					}
					rendered, err := presentation.RenderTraceNative(context.Background(), root, raw, presentation.TraceV5Options{})
					if err != nil {
						t.Fatal(err)
					}
					publicCompletion, err := json.Marshal(opened.Views.RequestCompletion)
					if err != nil {
						t.Fatal(err)
					}
					if strings.Contains(rendered, "HARMLESS_PROVIDER_DETAIL_4634") || bytes.Contains(publicCompletion, []byte("HARMLESS_PROVIDER_DETAIL_4634")) {
						t.Fatal("provider detail relayed by public derived presentation")
					}
					if tree != nil && !bytes.Equal(tree, []byte(rendered)) {
						t.Fatal("public tree is not exact native-derived presentation")
					}
					status := "PARTIAL"
					if complete {
						status = "COMPLETE"
					}
					if !strings.Contains(rendered, "status: "+status+" within requested scope\n") {
						t.Fatalf("tree completeness: %s", rendered)
					}
					if strings.Contains(rendered, "MULTI_TARGET_ACQUISITION_PARTIAL") {
						t.Fatal("historical partiality contradicts current view")
					}
					if !strings.Contains(rendered, "outgoing depth"+strconv.Itoa(tc.down)) || !strings.Contains(rendered, "incoming depth"+strconv.Itoa(up)) {
						t.Fatal("requested scope missing beside status")
					}
					if !strings.Contains(rendered, "TARGET Peer") {
						t.Fatal("tree lost isolated root")
					}
					for _, direction := range []string{"incoming", "outgoing"} {
						status := "OBSERVED_EMPTY"
						if (direction == "incoming" && !tc.incoming) || (direction == "outgoing" && tc.down == 0) {
							status = "NOT_REQUESTED"
						} else if tc.unavailable == direction {
							status = "UNAVAILABLE"
						}
						if direction == "outgoing" && tc.endpoints > 0 {
							continue
						}
						if !strings.Contains(rendered, "direct "+direction+": "+status) {
							t.Fatalf("facet presentation %s=%s: %s", direction, status, rendered)
						}
					}
					if !tc.locations && tc.down > 0 && !strings.Contains(rendered, "definition: UNAVAILABLE") {
						t.Fatalf("definition presentation: %s", rendered)
					}
					if strings.Contains(rendered, "    none\n") {
						t.Fatal("unqualified absence in native tree")
					}
					// Reopen the exact persisted intent with both workspace source and
					// source-only store objects unavailable. Protocol objects remain retained.
					protocols := map[string]bool{}
					for _, op := range opened.Record.Operations {
						if op.Protocol != nil {
							protocols[op.Protocol.Identity.Digest] = true
						}
					}
					removed := 0
					for _, op := range opened.Record.Operations {
						if source := op.Observation.Source; source != nil && source.Content != nil && !protocols[source.Content.Digest] {
							if err := os.Remove(filepath.Join(storePath, strings.TrimPrefix(source.Content.Digest, "sha256:"))); err != nil {
								t.Fatal(err)
							}
							removed++
						}
					}
					if removed != 1 {
						t.Fatalf("source-only removal=%d", removed)
					}
					func() {
						if err := os.Remove(path); err != nil {
							t.Fatal(err)
						}
						defer func() {
							if err := os.WriteFile(path, []byte(fixtureSource), 0600); err != nil {
								t.Error(err)
							}
						}()
						fresh, err := publication.OpenRoot(storePath)
						if err != nil {
							t.Fatal(err)
						}
						defer fresh.Close()
						replayed, err := graphprovenance.OpenNativeRecordBytes(context.Background(), fresh, raw, graphprovenance.NativeRetentionLimits{}, func(role graphprovenance.NativeObjectRole, _ sourceobject.Identity) {
							if role == graphprovenance.NativeSourceBody {
								t.Fatal("source-body Get during replay")
							}
						})
						if err != nil || !reflect.DeepEqual(opened.Views, replayed.Views) {
							t.Fatalf("source-free independent reopen: %v", err)
						}
						if got, err := presentation.RenderTraceNative(context.Background(), fresh, raw, presentation.TraceV5Options{}); err != nil || got != rendered {
							t.Fatalf("source-free presentation: %v", err)
						}
					}()
					if route == "cli-json" && (tc.name == "depth-boundary" || tc.name == "observed-empty-both") {
						assertStoredCompletionPolicy(t, root, raw, opened)
					}
					if route == "cli-json" && (tc.name == "definition-unavailable" || tc.name == "observed-empty-both") {
						assertStoredNativePolicyMutations(t, root, raw, opened, tc.name == "definition-unavailable")
					}
					if route == "cli-json" && tc.name == "depth-boundary" {
						for _, op := range opened.Record.Operations {
							if op.Protocol == nil {
								continue
							}
							if err := os.Remove(filepath.Join(storePath, strings.TrimPrefix(op.Protocol.Identity.Digest, "sha256:"))); err != nil {
								t.Fatal(err)
							}
							if _, err := graphprovenance.OpenNativeRecordBytes(context.Background(), root, raw, graphprovenance.NativeRetentionLimits{}, nil); err == nil {
								t.Fatal("missing required protocol admitted a fabricated report")
							}
							break
						}
					}
					t.Logf("root=Peer generation=1 nodes=%d edges=%d policy=%s completion=%s source-free-replay=PASS facets=%+v methods=%v", len(opened.Views.Graph.Nodes), len(opened.Views.Graph.Edges), opened.Record.Intent.Request.RootTraversalPolicy, report.Status, facets, methods)
				})
			}
		})
	}
}
