package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	ac "lsp-trace/internal/acquisition"
	am "lsp-trace/internal/acquisitionmanifest"
	gp "lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/mcpcontract"
	"lsp-trace/internal/operation"
	pp "lsp-trace/internal/programcpresentation"
	"lsp-trace/internal/programctestfixture"
	"lsp-trace/internal/publication"
	fixture "lsp-trace/internal/retainedprojectiontestfixture"
	"lsp-trace/internal/schema"
)

type presentationBoundaryExecutor struct {
	calls    []operation.Request
	artifact []byte
	source   []byte
}

func (e *presentationBoundaryExecutor) Execute(ctx context.Context, r operation.Request) (operation.Result, *operation.Failure) {
	e.calls = append(e.calls, r)
	if e.artifact != nil {
		return operation.Result{Artifact: e.artifact, PresentationInput: e.source}, nil
	}
	return operation.ProgramCLeidenHandler(ctx, r)
}
func boundarySource(t *testing.T) ([]byte, *publication.Root) {
	return fixture.NativeFixture(t, fixture.MixedReferenceOptions{Notification: true, Generation: 9007199254740993})
}
func retainBoundarySpelling(t *testing.T, root *publication.Root, b []byte) {
	t.Helper()
	if _, err := publication.StoreObjectContext(t.Context(), root, gp.NativeRecordPrefix, b); err != nil {
		t.Fatal(err)
	}
}
func boundaryArtifact(t *testing.T, b []byte, seed uint64, roots ...*publication.Root) []byte {
	t.Helper()
	var root *publication.Root
	if len(roots) == 1 {
		root = roots[0]
	}
	a, e := pp.Handle(pp.Request{Input: b, Seed: seed, PageRankTopK: 2, HubTopK: 2, ArtifactStore: root})
	if e != nil {
		t.Fatal(e)
	}
	r, e := pp.JSON(a)
	if e != nil {
		t.Fatal(e)
	}
	return r
}
func boundaryArguments(t *testing.T, b []byte, seed json.Number, grouped bool) map[string]any {
	t.Helper()
	if !grouped {
		return map[string]any{"input": string(b), "seed": seed, "pagerank_top_k": 2, "hub_top_k": 2}
	}
	var v gp.NativeRecord
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	q := v.Intent.Request
	ptr := func(n int) *int { return &n }
	limits := am.Limits{MaxNodes: ptr(q.Limits.MaxNodes), MaxRequests: q.Limits.MaxRequests, MaxEvidenceBytes: ptr(q.Limits.MaxEvidenceBytes), MaxPathWork: ptr(q.Limits.MaxPathWork), TimeoutMS: ptr(int(q.Limits.Timeout / time.Millisecond)), RequestTimeoutMS: ptr(int(q.Limits.RequestTimeout / time.Millisecond)), MaxResponseBytes: ptr(q.Limits.MaxResponseBytes), MaxMessages: ptr(q.Limits.MaxMessages)}
	target := func(x ac.Target) am.Target {
		return am.Target{ID: x.ID, Locator: x.Locator, DownDepth: &x.DownDepth, UpDepth: &x.UpDepth}
	}
	targets := []am.Target{}
	for _, x := range q.RequiredTargets {
		targets = append(targets, target(x))
	}
	return map[string]any{"session_id": q.Context.SessionID, "generation": q.Context.Generation, "seed_manifest": am.Manifest{SchemaVersion: am.ManifestVersion, CoordinateConvention: "zero-based-session", Root: target(q.Root), RequiredTargets: targets, Limits: limits, Expansion: am.Expansion{TopmostSiblings: q.TopmostSiblings}}, "output_version": gp.NativeRecordFormat, "group_by": "leiden", "group_options": map[string]any{"seed": seed, "pagerank_top_k": 2, "hub_top_k": 2}, "output_selector": "graph.json"}
}
func boundaryCall(t *testing.T, args map[string]any, grouped, wrapped bool, e *presentationBoundaryExecutor, roots ...*publication.Root) (envelope, *rpcError) {
	t.Helper()
	name := mcpcontract.ProgramCLeidenTool
	if grouped {
		name = "lsp_trace_v3_slice"
	}
	s := &Server{Registry: NewRegistry(false), Executor: e}
	if len(roots) == 1 {
		s.ArtifactStore = roots[0]
	}
	if grouped {
		root, err := publication.OpenRoot(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()
		s.PublicationRoot = root
	}
	if wrapped {
		args = map[string]any{"request": map[string]any{"operation": name, "arguments": args}}
		name = "lsp_trace_v1_execute"
	}
	raw, err := json.Marshal(callParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	wire := append([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":`), raw...)
	wire = append(wire, '}', '\n')
	if err := s.Serve(bytes.NewReader(wire), &out); err != nil {
		t.Fatal(err)
	}
	var r struct {
		Error  *rpcError `json:"error"`
		Result struct {
			StructuredContent envelope `json:"structuredContent"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	if r.Error != nil {
		return envelope{}, r.Error
	}
	env := r.Result.StructuredContent
	if wrapped {
		if err := json.Unmarshal([]byte(env.DelegatedEnvelope), &env); err != nil {
			t.Fatal(err)
		}
	}
	return env, nil
}
func TestPresentationBoundaryExactNumbers(t *testing.T) {
	b, root := boundarySource(t)
	b = append(append([]byte(" \n"), b...), '\n')
	retainBoundarySpelling(t, root, b)
	for _, seed := range []uint64{9007199254740993, ^uint64(0)} {
		for _, grouped := range []bool{false, true} {
			for _, wrapped := range []bool{false, true} {
				t.Run(fmt.Sprintf("%d/grouped=%t/execute=%t", seed, grouped, wrapped), func(t *testing.T) {
					want := boundaryArtifact(t, b, seed, root)
					args := boundaryArguments(t, b, json.Number(fmt.Sprint(seed)), grouped)
					e := &presentationBoundaryExecutor{}
					if grouped {
						e.artifact = want
					}
					env, rpc := boundaryCall(t, args, grouped, wrapped, e, root)
					if rpc != nil || env.IsError || env.Content == nil {
						t.Fatalf("legitimate delivery rejected: %+v %+v", rpc, env)
					}
					if len(e.calls) != 1 {
						t.Fatal("invocation count", len(e.calls))
					}
					var sent struct {
						Seed         uint64
						Input        string
						GroupOptions struct{ Seed uint64 } `json:"group_options"`
					}
					if err := json.Unmarshal(e.calls[0].Input, &sent); err != nil {
						t.Fatal(err)
					}
					actual := sent.Seed
					if grouped {
						actual = sent.GroupOptions.Seed
					}
					if actual != seed {
						t.Fatalf("P1 exact seed: got %d want %d", actual, seed)
					}
					if !grouped && sent.Input != string(b) {
						t.Fatal("P2 original evidence normalized")
					}
					if *env.Content != string(want) {
						t.Fatal("P6 exact legitimate content changed")
					}
					var view pp.MixedArtifact
					json.Unmarshal([]byte(*env.Content), &view)
					if !bytes.Equal(view.Result.Evidence, b) || view.Result.Parameters.Seed != seed {
						t.Fatal("P2 evidence or result seed changed")
					}
				})
			}
		}
	}
}
func TestPresentationBoundaryForgery(t *testing.T) {
	b, root := boundarySource(t)
	valid := boundaryArtifact(t, b, 19, root)
	var v pp.MixedArtifact
	json.Unmarshal(valid, &v)
	v.Result.Math.Pairs[0].Numerator = "999"
	tampered, _ := json.Marshal(v)
	if _, err := schema.ValidateFor(tampered, schema.FamilyNativeCommunity, "v1"); err != nil {
		t.Fatal("tamper must remain schema-valid", err)
	}
	if pp.ValidateJSONContext(t.Context(), tampered, root) == nil {
		t.Fatal("tamper must fail semantic replay")
	}
	other := append([]byte("\n"), b...)
	retainBoundarySpelling(t, root, other)
	otherValid := boundaryArtifact(t, other, 19, root)
	classic := programctestfixture.ValidV5(t)
	classicValid := boundaryArtifact(t, classic, 19)
	cases := []struct {
		name           string
		artifact       []byte
		source         []byte
		change         func(map[string]any)
		onlyStandalone bool
	}{
		{name: "v2-no-result", artifact: []byte(`{"schema_version":"lsp-trace.community-presentation.v2"}`)},
		{name: "v2-tampered", artifact: tampered},
		{name: "v2-unknown", artifact: append([]byte(`{"unknown":true,`), valid[1:]...)},
		{name: "classic-duplicate", artifact: append([]byte(`{"seed":19,`), classicValid[1:]...), source: classic, onlyStandalone: true},
		{name: "v1-incomplete", artifact: []byte(`{"schema_version":"lsp-trace.community-presentation.v1","communities":[]}`)},
		{name: "other-evidence", artifact: otherValid, onlyStandalone: true},
		{name: "wrong-seed", artifact: boundaryArtifact(t, b, 20, root)},
		{name: "wrong-topk", artifact: valid, change: func(a map[string]any) { a["hub_top_k"] = 1 }},
		{name: "wrong-pagerank", artifact: valid, change: func(a map[string]any) { a["pagerank_top_k"] = 1 }},
		{name: "classic-other-evidence", artifact: boundaryArtifact(t, programctestfixture.DifferentCallsV5(t), 19), source: classic, onlyStandalone: true},
		{name: "classic-wrong-seed", artifact: boundaryArtifact(t, classic, 20), source: classic, onlyStandalone: true},
		{name: "classic-valid", artifact: classicValid, source: classic, onlyStandalone: true},
	}
	for _, tc := range cases {
		for _, grouped := range []bool{false, true} {
			if grouped && tc.onlyStandalone {
				continue
			}
			for _, wrapped := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/grouped=%t/execute=%t", tc.name, grouped, wrapped), func(t *testing.T) {
					source := b
					if tc.source != nil {
						source = tc.source
					}
					args := boundaryArguments(t, source, json.Number("19"), grouped)
					if tc.change != nil {
						if grouped {
							tc.change(args["group_options"].(map[string]any))
						} else {
							tc.change(args)
						}
					}
					e := &presentationBoundaryExecutor{artifact: tc.artifact}
					env, rpc := boundaryCall(t, args, grouped, wrapped, e, root)
					if len(e.calls) != 1 {
						t.Fatal("invocation count")
					}
					if tc.name == "classic-valid" {
						if rpc != nil || env.IsError || env.Content == nil || *env.Content != string(tc.artifact) {
							t.Fatal("classic legitimate delivery failed")
						}
						return
					}
					if rpc != nil {
						t.Fatalf("output failure escaped typed envelope: %+v", rpc)
					}
					if !env.IsError || env.Code != "OUTPUT_VALIDATION_FAILED" || env.Content != nil || env.PublicationReceipt != nil {
						t.Fatalf("P3/P4 unvalidated success: outcome=%s code=%s has-content=%t", env.Outcome, env.Code, env.Content != nil)
					}
				})
			}
		}
	}
	for _, field := range []string{"session_id", "generation", "manifest", "locator", "depth", "required-target", "limits", "expansion"} {
		for _, wrapped := range []bool{false, true} {
			t.Run(fmt.Sprintf("context-%s/execute=%t", field, wrapped), func(t *testing.T) {
				args := boundaryArguments(t, b, json.Number("19"), true)
				switch field {
				case "session_id":
					args[field] = "other"
				case "generation":
					args[field] = 4
				case "manifest", "locator", "depth", "required-target", "limits", "expansion":
					m := args["seed_manifest"].(am.Manifest)
					switch field {
					case "manifest":
						m.Root.ID = "other"
					case "locator":
						m.Root.Locator.Line = new(uint32(1))
					case "depth":
						m.Root.DownDepth = new(*m.Root.DownDepth + 1)
					case "required-target":
						m.RequiredTargets[0].ID = "other-target"
					case "limits":
						m.Limits.MaxNodes = new(*m.Limits.MaxNodes + 1)
					case "expansion":
						m.Expansion.TopmostSiblings = !m.Expansion.TopmostSiblings
					}
					args["seed_manifest"] = m
				}
				env, rpc := boundaryCall(t, args, true, wrapped, &presentationBoundaryExecutor{artifact: valid}, root)
				if rpc != nil || !env.IsError || env.Code != "OUTPUT_VALIDATION_FAILED" || env.Content != nil {
					t.Fatal("P5 mismatched grouped context delivered", rpc, env.Code)
				}
			})
		}
	}
}
func TestPresentationBoundaryRejectsClassicForNativeGrouped(t *testing.T) {
	source := programctestfixture.ValidV5(t)
	native, root := boundarySource(t)
	artifact := boundaryArtifact(t, source, 19)
	var evidence gp.EvidenceV5
	if err := json.Unmarshal(source, &evidence); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"valid", "missing-source", "other-source", "other-session"} {
		for _, wrapped := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/execute=%t", mode, wrapped), func(t *testing.T) {
				args := boundaryArguments(t, native, json.Number("19"), true)
				args["session_id"], args["generation"] = evidence.SessionID, evidence.Generation
				e := &presentationBoundaryExecutor{artifact: artifact, source: source}
				switch mode {
				case "missing-source":
					e.source = nil
				case "other-source":
					e.source = programctestfixture.DifferentCallsV5(t)
				case "other-session":
					args["session_id"] = "other"
				}
				env, rpc := boundaryCall(t, args, true, wrapped, e, root)
				if rpc != nil || len(e.calls) != 1 {
					t.Fatal("classic delivery invocation changed", rpc)
				}
				if !env.IsError || env.Code != "OUTPUT_VALIDATION_FAILED" || env.Content != nil {
					t.Fatal("classic result substituted for native grouped request", mode, env.Code)
				}

			})
		}
	}
}

func TestPresentationBoundaryInvalidNumbers(t *testing.T) {
	b, root := boundarySource(t)
	for _, value := range []any{json.Number("18446744073709551616"), json.Number("-1"), json.Number("1.5"), "19"} {
		for _, grouped := range []bool{false, true} {
			for _, wrapped := range []bool{false, true} {
				t.Run(fmt.Sprintf("%v/grouped=%t/execute=%t", value, grouped, wrapped), func(t *testing.T) {
					args := boundaryArguments(t, b, json.Number("19"), grouped)
					if grouped {
						args["group_options"].(map[string]any)["seed"] = value
					} else {
						args["seed"] = value
					}
					e := &presentationBoundaryExecutor{}
					env, rpc := boundaryCall(t, args, grouped, wrapped, e, root)
					if rpc == nil || rpc.Code != -32602 || len(e.calls) != 0 || env.Content != nil {
						t.Fatalf("P1 invalid input/no-effect violated: %+v calls=%d", rpc, len(e.calls))
					}
				})
			}
		}
	}
}
