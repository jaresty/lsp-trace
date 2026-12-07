//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/acquisition"
	mr "lsp-trace/internal/adr0011methodresult"
	"lsp-trace/internal/censusacquisition"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/managedprocess"
	"lsp-trace/internal/programc"
	"lsp-trace/internal/runtimeprofile"
	"lsp-trace/sessionruntime"
	"testing"
	"time"
)

// Verify the seam before attempting any durable task: the selected definition
// has its actual source and both returned rows, but not a legacy CALLS triplet.
func checkMixedDescribeSource(t *testing.T, owned sessionruntime.PrivateDiscoveryOwnedMethods, r acquisition.Result, id string) {
	t.Helper()
	var req acquisition.RequestRecord
	for _, q := range r.Requests {
		if q.ID == id {
			req = q
		}
	}
	root := r.Targets[0]
	if root.Resolution.Identity == nil || req.TargetID != root.Requested.ID || req.NodeID != root.Resolution.Identity.ID || req.Method != "textDocument/definition" {
		t.Fatal("selected request/root mismatch")
	}
	var observed acquisition.DefinitionObservation
	if err := json.Unmarshal(req.Response, &observed); err != nil {
		t.Fatal(err)
	}
	matches := 0
	for i := 0; i < owned.GroupingQueryCount(); i++ {
		q, _ := owned.GroupingQuery(i)
		if q.Method != req.Method || q.URI != root.Requested.Locator.URI || q.Line != root.Resolution.Position.Line || q.Character != root.Resolution.Position.Character {
			continue
		}
		matches++
		if owned.NativeCallCount() != 0 || owned.NativeCallsAvailable() {
			t.Fatal("fixture unexpectedly produced legacy triplets")
		}
		if _, n := folderNativeAssociation(q, nil); n != 0 {
			t.Fatal("legacy preparer associated a nonexistent native")
		}
		e := owned.ConsumeRetainedMethodV1(context.Background(), i, func(raw []byte, p sessionruntime.OwnedMethodPair) error {
			canon, e := mr.BuildOwnerPairCanonical(p)
			if e != nil || !bytes.Equal(canon, observed.Pair) {
				return fmt.Errorf("selected original differs from mixed request %s", id)
			}
			var orig struct{ Supply sessionruntime.DocumentSupply }
			if e = json.Unmarshal(raw, &orig); e != nil {
				return e
			}
			s := orig.Supply
			if p.Source == nil || s.SessionID != req.Context.SessionID || s.Generation != req.Context.Generation || s.URI != q.URI || s.DocumentVersion != p.Source.Version || fmt.Sprintf("sha256:%x", sha256.Sum256(s.Content)) != p.Source.SHA256 {
				return fmt.Errorf("selected original supply mismatch")
			}
			for _, supply := range r.Supplies {
				var d sessionruntime.DocumentSupply
				if supply.URI == s.URI && json.Unmarshal(supply.Observation, &d) == nil && d.SessionID == s.SessionID && d.Generation == s.Generation && d.DocumentVersion == s.DocumentVersion && bytes.Equal(d.Content, s.Content) {
					return nil
				}
			}
			return fmt.Errorf("no matching retained supply")
		})
		if e != nil {
			t.Fatal(e)
		}
	}
	if matches != 1 {
		t.Fatalf("queried original count=%d", matches)
	}
}

func TestFolderMixedSelectedRelease(t *testing.T) {
	for _, tc := range []struct {
		name     string
		args     []string
		up, down int
	}{{"single-depth1", []string{"--down-depth", "1", "--up-depth", "0"}, 0, 1}, {"single-depth2", []string{"--up-depth", "0"}, 0, 2}, {"bare", nil, 2, 2}, {"upzero", []string{"--up-depth", "0"}, 0, 2}, {"downzero", []string{"--down-depth", "0"}, 2, 0}, {"one", []string{"--up-depth", "1", "--down-depth", "1"}, 1, 1}} {
		t.Run(tc.name, func(t *testing.T) {
			single := tc.name == "single-depth1" || tc.name == "single-depth2"
			if single {
				t.Setenv("DURABLE_INVENTORY_MODE", "single-mixed-root")
			}
			w := provenanceSource(t)
			wire := newFolderInventoryWire(t, w)
			defer wire.Close()
			o, e := parseCensusCLIOptions(append([]string{"census", w}, tc.args...))
			if e != nil {
				t.Fatal(e)
			}
			rp, e := runtimeprofile.Validate(runtimeprofile.Selector{TrustDomain: "public-acquisition", Workspace: w, Profile: "gopls", EnvironmentReference: "cli"})
			if e != nil {
				t.Fatal(e)
			}
			end := time.Now().Add(5 * time.Second)
			starts := 0
			c := sessionruntime.PrivateDiscoveryConstruction{CaptureOwnedMethods: true, FolderDepths: sessionruntime.FolderMixedDepths{Enabled: true, Down: o.DownDepth, Up: o.UpDepth}, CaptureCallDirections: sessionruntime.PrivateCallsIncoming | sessionruntime.PrivateCallsOutgoing, Limits: is.NewInventoryNativeProfileV1().Limits, Deadline: end, Start: sessionruntime.StartRequest{Profile: runtimeprofile.Resolve(rp), LanguageID: "go", Deadline: end, Process: managedprocess.Spec{Path: "/never-executed/provider", Dir: w}}, NewStarter: func() (sessionruntime.Starter, error) { starts++; return terminalStarter{child: wire}, nil }}
			var files []censusacquisition.SourceFile
			for i, name := range []string{"checkout.go", "price.go"} {
				uri := []string{wire.checkout, wire.price}[i]
				files = append(files, censusacquisition.SourceFile{Path: name, URI: uri, LanguageID: "go"})
				c.Members = append(c.Members, sessionruntime.PrivateDiscoveryMember{Path: name, URI: uri, LanguageID: "go"})
			}
			obs, e := sessionruntime.RunPrivateDiscovery(context.Background(), c, censusMixedFolderDiscovery(o, files))
			if e != nil || obs.Failed || starts != 1 {
				t.Fatalf("discovery release err=%v failed=%v starts=%d", e, obs.Failed, starts)
			}
			witness, grpErr := programc.PartitionFolderMixed(obs.OwnedMethods, 1)
			if grpErr != nil {
				t.Fatal(grpErr)
			}
			r := witness.Source
			if e != nil || obs.Failed || starts != 1 {
				t.Fatalf("release %v failed=%v starts=%d", e, obs.Failed, starts)
			}
			if e := acquisition.ValidateResult(r); e != nil {
				t.Fatal(e)
			}
			count := 2
			if single {
				count = 1
				if r.Request.Root.Locator.URI != wire.checkout || len(r.Definitions) != 2 {
					t.Fatalf("single root=%+v definitions=%+v", r.Request.Root, r.Definitions)
				}
				a, b := r.Definitions[0], r.Definitions[1]
				checkMixedDescribeSource(t, obs.OwnedMethods, r, a.RequestID)
				if a.Ordinal != 0 || b.Ordinal != 1 || a.RequestID != b.RequestID || a.SourceNodeID != r.Targets[0].Resolution.Identity.ID || a.TargetNodeID != b.TargetNodeID || a.SelectionRange != b.SelectionRange || len(a.BindingRequests) == 0 || len(b.BindingRequests) == 0 {
					t.Fatal("lost definition occurrence or binding", r.Definitions)
				}
				if len(witness.Predecessors) != len(witness.Contributions) {
					t.Fatal("grouping input lost predecessor")
				}
				queried := map[string]acquisition.Expansion{}
				for _, exp := range r.Targets[0].Outgoing.Expansions {
					for _, method := range exp.Methods {
						queried[method.RequestID] = exp
					}
				}
				defs := 0
				for i, row := range witness.Contributions {
					p := witness.Predecessors[i]
					for _, id := range p.RequestIDs {
						exp, ok := queried[id]
						if !ok || exp.NodeID != row.From {
							t.Fatalf("row %v predecessor %q has no matching outgoing expansion", row, id)
						}
						if row.Kind == "RESOLVES_TO_DEFINITION" {
							if id != a.RequestID || p.Range != a.SelectionRange || len(p.BindingRequests) == 0 || exp.Depth != 0 {
								t.Fatal("wrong first hop", p, exp)
							}
							defs++
						}
						if row.From == a.TargetNodeID && (row.Kind != "CALLS" || exp.Depth != 1 || p.Range != a.SelectionRange) {
							t.Fatal("wrong second hop", row, p, exp)
						}
					}
				}
				if defs != 2 {
					t.Fatal("grouping inputs collapsed duplicates")
				}
				weights := map[[2]string]float64{}
				for _, arc := range witness.Graph {
					weights[[2]string{arc.From, arc.To}] = arc.Weight
				}
				wantReverse := float64(0)
				if tc.down == 2 {
					wantReverse = 1
				}
				if weights[[2]string{a.SourceNodeID, a.TargetNodeID}] != 3 || weights[[2]string{a.TargetNodeID, a.SourceNodeID}] != wantReverse || len(weights) != 1+int(wantReverse) {
					t.Fatalf("Gonum graph weights=%v", weights)
				}
				var reached, stopped bool
				for _, x := range r.Targets[0].Outgoing.Expansions {
					if x.NodeID == a.TargetNodeID && x.Depth == 1 {
						reached = true
						stopped = x.Status == acquisition.Frontier && x.Depth == r.Request.Root.DownDepth && x.RequestID == ""
					}
				}
				if !reached || stopped != (tc.down == 1) {
					t.Fatal("wrong reached-node disposition", r.Targets[0].Outgoing.Expansions)
				}
				var queries, matchedSites int
				for _, q := range r.Requests {
					if q.Method == "callHierarchy/outgoingCalls" && q.NodeID == a.TargetNodeID {
						queries++
						for _, obs := range r.EdgeObservations {
							if obs.RequestID == q.ID && len(obs.CallSites) == 1 && obs.CallSites[0] == a.SelectionRange {
								matchedSites++
							}
						}
					}
				}
				if (tc.down == 2 && (queries != 1 || matchedSites != 1)) || (tc.down == 1 && (queries != 0 || matchedSites != 0)) {
					t.Fatal("missing or repeated B CALLS query/site", queries)
				}
			}
			if len(r.Targets) != count || len(r.Request.RequiredTargets) != count-1 {
				t.Fatal("frozen selection size")
			}
			for _, root := range append([]acquisition.Target{r.Request.Root}, r.Request.RequiredTargets...) {
				if root.UpDepth != tc.up || root.DownDepth != tc.down {
					t.Fatalf("wrong frozen depths: %+v", root)
				}
			}
			methods := map[string]int{}
			for _, q := range r.Requests {
				methods[q.Method]++
			}
			if (methods["textDocument/definition"] > 0) != (tc.down > 0) || (methods["textDocument/references"] > 0) != (tc.up > 0) {
				t.Fatal(methods)
			}
			if tc.up > 0 && (len(r.References) != 1 || r.References[0].Gap != "DOCUMENT_SYMBOL_ABSENT" || r.References[0].BoundSourceNodeID != "") {
				t.Fatalf("reference gap=%+v", r.References)
			}
			wire.mu.Lock()
			defer wire.mu.Unlock()
			peer := map[string]int{}
			for _, x := range wire.replies {
				peer[x.method]++
			}
			for _, method := range []string{"textDocument/definition", "textDocument/references", "callHierarchy/outgoingCalls", "callHierarchy/incomingCalls"} {
				if methods[method] != peer[method] {
					t.Errorf("%s: retained=%d peer=%d", method, methods[method], peer[method])
				}
			}
		})
	}
}
