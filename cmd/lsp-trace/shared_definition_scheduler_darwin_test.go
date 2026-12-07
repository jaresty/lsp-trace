//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/acquisition"
	ae "lsp-trace/internal/acquisitionengine"
	"lsp-trace/internal/operation"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSliceDefinitionScheduler(t *testing.T) {
	for _, tc := range []struct {
		d   int
		arm string
	}{{0, "definition-call"}, {1, "definition-call"}, {2, "definition-call"}, {2, "definition-missing"}, {2, "definition-ambiguous"}, {0, "reference-siblings"}, {1, "reference-siblings"}, {2, "reference-siblings"}, {2, "reference-gap"}, {2, "reference-short"}, {1, "reference-malformed"}, {1, "reference-self"}, {1, "reference-malformed-sibling"}} {
		d, arm := tc.d, tc.arm
		t.Run(fmt.Sprintf("%s/%d", arm, d), func(t *testing.T) {
			cfg := newInitializedRunnerTestConfig(t, 5*time.Second)
			ws := cfg.start.Process.Dir
			uri := func(n string) string { return (&url.URL{Scheme: "file", Path: filepath.Join(ws, n+".go")}).String() }
			log := filepath.Join(t.TempDir(), "peer")
			for p, b := range map[string]string{log: "", filepath.Join(ws, "A.go"): "package typed\nfunc A(){     }\n", filepath.Join(ws, "B.go"): "package typed\nfunc B(){ D() }\n", filepath.Join(ws, "C.go"): "package typed\nfunc C(){     }\n", filepath.Join(ws, "D.go"): "package typed\nfunc D(){     }\n"} {
				if e := os.WriteFile(p, []byte(b), 0600); e != nil {
					t.Fatal(e)
				}
			}
			cfg.start.Process.Args = []string{"-test.run=^TestSharedDepthStdioPeer$"}
			cfg.start.Process.Env = []string{"SHARED_DEPTH_WS=" + ws, "SHARED_DEPTH_LOG=" + log, "SHARED_DEPTH_ARM=" + arm}
			var artifact []byte
			code := runInitializedAcquisitionSession(cfg, func(ctx context.Context, s initializedAcquisitionSession) int {
				r := s.(*initializedAcquisitionRuntime)
				down, up := d, 0
				if arm == "reference-siblings" || arm == "reference-gap" || arm == "reference-short" || arm == "reference-malformed" || arm == "reference-self" || arm == "reference-malformed-sibling" {
					down, up = 0, d
				}
				manifest := fmt.Sprintf(`{"session_id":%q,"generation":%d,"seed_manifest":{"schema_version":"lsp-trace.seed-manifest.v2","coordinate_convention":"zero-based-session","root":{"id":"root","locator":{"uri":%q,"line":1,"character":5,"language_id":"go"},"down_depth":%d,"up_depth":%d},"required_targets":[]}}`, r.SessionID(), r.Generation(), uri("A"), down, up)
				if arm == "reference-short" {
					manifest = string(bytes.Replace([]byte(manifest), []byte(`"required_targets":[]`), []byte(`"required_targets":[],"limits":{"max_requests":2}`), 1))
				}
				v, f := ae.ExecuteDefinitionQualificationPrivate(ctx, r.privateAcquisitionRuntime, operation.Request{Name: ae.SliceV3, Input: []byte(manifest)})
				if f != nil {
					t.Error(f)
					return 1
				}
				artifact = v.Artifact
				return 0
			})
			if code != 0 {
				t.Fatalf("runner=%d %s", code, cfg.stderr)
			}
			var g acquisition.Result
			if e := json.Unmarshal(artifact, &g); e != nil {
				t.Fatal(e)
			}
			raw, e := os.ReadFile(log)
			if e != nil {
				t.Fatal(e)
			}
			var records, requests, replies, bOutgoing int
			var peerResult []byte
			counts := map[string]int{}
			referenceReplies := map[string]string{}
			for _, line := range bytes.Split(bytes.TrimSpace(raw), []byte("\n")) {
				var row [5]string
				if json.Unmarshal(line, &row) != nil {
					t.Fatal("invalid log")
				}
				if row[0] == "reply" && row[2] == "textDocument/references" {
					referenceReplies[row[1]] = row[4]
				}
				if row[0] == "request" {
					counts[row[2]+":"+row[3]]++
				}
				if row[0] == "request" && row[2] == "callHierarchy/outgoingCalls" && row[3] == "B" {
					bOutgoing++
				}
				if row[2] == "textDocument/definition" && row[3] == "A" {
					if row[0] == "request" {
						requests++
					} else {
						replies++
						peerResult = []byte(row[4])
					}
				}
			}
			if arm == "reference-short" {
				for _, r := range g.Requests {
					if r.Method == "textDocument/references" {
						if r.Attempted || r.Outcome != "BUDGET_BLOCKED" || counts["textDocument/references:A"] != 0 {
							t.Fatalf("short %+v %v", r, counts)
						}
						return
					}
				}
				t.Fatal("reference never considered")
			}
			if arm == "reference-malformed" || arm == "reference-malformed-sibling" {
				x := g.Targets[0].Incoming
				f := x.Expansions[0].Methods
				wantCall := acquisition.SuccessEmpty
				if arm == "reference-malformed-sibling" {
					wantCall = acquisition.SuccessNonempty
					if len(g.Graph.Edges) != 1 {
						t.Fatal("lost CALLS edge")
					}
				}
				if len(x.SuccessfulEmptyIDs) != 0 || x.Expansions[0].Status != acquisition.Partial || len(f) != 2 || f[0].Status != acquisition.Failed || f[1].Status != wantCall || counts["textDocument/references:A"] != 1 || counts["callHierarchy/incomingCalls:A"] != 1 {
					t.Fatalf("false empty: %+v", x)
				}
				return
			}
			if arm == "reference-self" {
				supplies := 0
				for _, r := range g.Requests {
					if r.Method == "source/prepareDocument" && r.Attempted {
						supplies++
					}
				}
				if len(g.References) != 1 || g.References[0].Gap != "" || g.References[0].BoundSourceNodeID != g.References[0].TargetNodeID || supplies != 1 || counts["textDocument/prepareCallHierarchy:A"] != 2 {
					t.Fatalf("self binding %+v supply attempts=%d peer=%v", g.References, supplies, counts)
				}
				return
			}
			if arm == "reference-gap" {
				if len(g.References) != 1 || g.References[0].SourceURI != uri("B") || g.References[0].Gap != "PREPARE_RETURNED_NO_ITEM" || g.References[0].BoundSourceNodeID != "" || counts["textDocument/references:B"] != 0 {
					t.Fatalf("unbound: %+v %v", g.References, counts)
				}
				return
			}
			if arm == "reference-siblings" {
				ids := map[string]string{}
				for _, n := range g.Graph.Nodes {
					ids[n.ID] = n.URI
				}
				want := 0
				if d > 0 {
					want = 2
				}
				for _, rec := range g.Requests {
					if rec.Method != "textDocument/references" {
						continue
					}
					var obs acquisition.DefinitionObservation
					var pair struct {
						KeyID        uint64
						ResultBase64 []byte
						ParamsBase64 []byte
					}
					if rec.Outcome != "SUCCESS" || json.Unmarshal(rec.Response, &obs) != nil || json.Unmarshal(obs.Pair, &pair) != nil || referenceReplies[fmt.Sprint(pair.KeyID)] != string(pair.ResultBase64) || !bytes.Equal(rec.Params, pair.ParamsBase64) {
						t.Fatalf("reference record lacks matching exchange: %s", rec.ID)
					}
				}
				if len(g.References) != want {
					t.Fatalf("depth=%d refs=%+v peer=%v", d, g.References, counts)
				}
				for i, r := range g.References {
					if r.Ordinal != i || r.SourceURI != uri("B") || ids[r.BoundSourceNodeID] != uri("B") || ids[r.TargetNodeID] != uri("A") || r.Gap != "" {
						t.Fatalf("wrong orientation or occurrence: %+v", r)
					}
				}
				for _, n := range []string{"A", "B", "C", "D"} {
					want := 0
					if d > 0 && n == "A" || d == 2 && (n == "B" || n == "C") {
						want = 1
					}
					for _, m := range []string{"textDocument/references", "callHierarchy/incomingCalls"} {
						if counts[m+":"+n] != want {
							t.Errorf("depth %d %s %s=%d want %d", d, m, n, counts[m+":"+n], want)
						}
					}
				}
				call := false
				for _, e := range g.Graph.Edges {
					if ids[e.CallerNodeID] == uri("D") && ids[e.CalleeNodeID] == uri("B") {
						call = true
					}
				}
				if call != (d == 2) {
					t.Errorf("mixed D CALLS B=%v", call)
				}
				return
			}
			for _, r := range g.Requests {
				if r.Method != "textDocument/definition" {
					continue
				}
				var blob acquisition.DefinitionObservation
				var pair struct {
					ResultBase64 []byte `json:"ResultBase64"`
					Source       struct{ URI string }
				}
				if r.Outcome != "SUCCESS" || json.Unmarshal(r.Response, &blob) != nil || json.Unmarshal(blob.Pair, &pair) != nil {
					t.Fatal("invalid definition observation")
				}
				if pair.Source.URI == uri("B") && d == 2 && arm == "definition-call" {
					continue
				}
				records++
				if pair.Source.URI != uri("A") || !bytes.Equal(pair.ResultBase64, peerResult) || !bytes.Contains(peerResult, []byte(uri("B"))) {
					t.Fatalf("invalid definition capture outcome=%s reason=%s", r.Outcome, r.Reason)
				}
			}
			want := 0
			if d > 0 {
				want = 1
			}
			if records != want || requests != want || replies != want {
				t.Fatalf("scheduler records=%d peer=%d/%d want=%d", records, requests, replies, want)
			}
			ids := map[string]string{}
			for _, n := range g.Graph.Nodes {
				ids[n.ID] = n.URI
			}
			bCallsD := false
			for _, edge := range g.Graph.Edges {
				if ids[edge.CallerNodeID] == uri("B") && ids[edge.CalleeNodeID] == uri("D") {
					bCallsD = true
				}
			}
			bSupply := false
			for _, supply := range g.Supplies {
				if supply.URI == uri("B") {
					bSupply = true
				}
			}
			if d > 0 && !bSupply {
				t.Errorf("definition(A) retained; no B supply in artifact")
			}
			wantEdge := d > 0 && arm == "definition-call"
			if len(g.Definitions) != map[bool]int{true: 1}[wantEdge] {
				t.Fatalf("typed occurrences: %+v", g.Definitions)
			}
			if wantEdge {
				o := g.Definitions[0]
				if ids[o.SourceNodeID] != uri("A") || ids[o.TargetNodeID] != uri("B") || o.Ordinal != 0 || len(o.BindingRequests) != 2 {
					t.Fatalf("wrong typed occurrence: %+v", o)
				}
			}
			if !wantEdge && d > 0 {
				wantReason := map[string]string{"definition-ambiguous": "MULTIPLE_PREPARED_IDENTITIES", "definition-missing": "PREPARE_RETURNED_NO_ITEM"}[arm]
				if len(g.DefinitionGaps) != 1 || g.DefinitionGaps[0].Reason != wantReason || len(g.DefinitionGaps[0].BindingRequests) != 2 {
					t.Fatalf("unexpected binding gap: %+v", g.DefinitionGaps)
				}
				for _, u := range ids {
					if u == uri("B") {
						t.Fatal("unbound B admitted")
					}
				}
			}
			expand := d == 2 && wantEdge
			if bOutgoing != map[bool]int{true: 1}[expand] || bCallsD != expand {
				t.Errorf("depth=%d B outgoing requests=%d retained B CALLS D=%t", d, bOutgoing, bCallsD)
			}
			t.Logf("depth=%d definition records=%d peer=%d/%d policy=%s", d, records, requests, replies, g.Policy)
		})
	}
}
