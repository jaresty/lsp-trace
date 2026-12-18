package acquisition

import (
	"context"
	"encoding/json"
	syntax "lsp-trace/internal/adr0011methodsyntax"
	"lsp-trace/internal/lsp"
	"testing"
)

const identityTestPolicy = "IDENTITY_ONLY_SELF_RESOLUTION_V2"

// Decode the explicit wire policy so this guard also runs against the inherited
// implementation, where silently ignoring the new field must not pass.
func identityRequest(t *testing.T, policy string) Request {
	t.Helper()
	r := request(item("b", 1))
	r.Root.DownDepth, r.Root.UpDepth = 3, 1
	raw, _ := json.Marshal(r)
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(raw, &fields)
	fields["self_resolution_policy"], _ = json.Marshal(policy)
	raw, _ = json.Marshal(fields)
	if err := json.Unmarshal(raw, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

type identityBoundary struct {
	*controlledBoundary
	mode string
}
type identityNative struct {
	NativeOperation
	owner *identityBoundary
	op    ScheduledOperation
	key   string
}

func (b *identityBoundary) Reserve(ctx context.Context, op ScheduledOperation) (OperationAdmission, error) {
	a, err := b.controlledBoundary.Reserve(ctx, op)
	if err == nil && a.Native != nil && (op.Method == "textDocument/definition" || b.mode == "interior" && op.Method == "textDocument/references") {
		a.Native = &identityNative{a.Native, b, op, a.Binding.ExecutionID}
	}
	return a, err
}
func (n *identityNative) Execute(ctx context.Context) OperationResult {
	r := n.NativeOperation.Execute(ctx)
	var p lsp.PrepareCallHierarchyParams
	_ = json.Unmarshal(n.op.Params, &p)
	items := []any{}
	if p.Position.Line == 1 {
		b := item("b", 1)
		location := b.SelectionRange
		if n.op.Method == "textDocument/references" && n.owner.mode == "interior" {
			location.Start.Character, location.End.Character = 10, 11
		}
		items = append(items, map[string]any{"uri": b.URI, "range": location})
		if n.owner.mode == "mixed" || n.owner.mode == "same-name" || n.owner.mode == "gap" {
			a := item("a", 0)
			items = append(items, map[string]any{"uri": a.URI, "range": a.SelectionRange})
		}
	}
	raw, _ := json.Marshal(items)
	parsed, err := syntax.ParseRaw(n.op.Method, raw, len(raw)+1)
	if err != nil {
		panic(err)
	}
	r.Value = legacyOperationValue(n.op.Method, DefinitionObservation{Pair: raw, Locations: parsed})
	r.ResponseBytes = len(raw)
	r.EvidenceBytes = len(n.op.Params) + len(raw)
	n.owner.slots[n.key] = &r
	return r
}

func TestIdentityBoundaryTerminalPolicy(t *testing.T) {
	for _, policy := range []string{"", identityTestPolicy} {
		t.Run(policy, func(t *testing.T) {
			o := &identityBoundary{newControlledBoundary(), "self"}
			got, err := AcquireMixedWithBoundary(context.Background(), identityRequest(t, policy), o)
			if err != nil {
				t.Fatal(err)
			}
			out := got.Targets[0].Outgoing
			if len(got.Definitions) != 1 || len(got.Definitions[0].BindingRequests) == 0 || len(out.Expansions) != 1 || out.Expansions[0].Methods[0].Status != SuccessNonempty || len(out.SuccessfulEmptyIDs) != 0 {
				t.Fatalf("ASSERT_SELF_RAW_BOUND: definitions=%+v outgoing=%+v", got.Definitions, out)
			}
			want := 0
			if policy != "" {
				want = 1
			}
			if len(got.Targets[0].Incoming.StartIDs) != want {
				t.Fatalf("ASSERT_IDENTITY_TERMINAL: starts=%v want=%d", got.Targets[0].Incoming.StartIDs, want)
			}
			if policy != "" {
				incoming := got.Targets[0].Incoming.Expansions
				if len(incoming) == 0 || incoming[0].NodeID != node(item("b", 1)).ID || incoming[0].Status == Frontier || len(got.References) != 2 {
					t.Fatalf("incoming allowance not used: %+v", incoming)
				}
			}
			t.Log("ASSERT_SELF_RAW_BOUND: pass")
			t.Log("ASSERT_IDENTITY_TERMINAL: pass")
		})
	}
}

func TestIdentityBoundaryRecursiveAndMixed(t *testing.T) {
	for _, mode := range []string{"recursive", "mixed"} {
		t.Run(mode, func(t *testing.T) {
			o := &identityBoundary{newControlledBoundary(), mode}
			if mode == "recursive" {
				o.fixture.edge(item("b", 1), item("b", 1))
			}
			got, err := AcquireMixedWithBoundary(context.Background(), identityRequest(t, identityTestPolicy), o)
			if err != nil {
				t.Fatal(err)
			}
			out := got.Targets[0].Outgoing
			if mode == "recursive" {
				if len(got.Graph.Edges) != 1 || len(got.Graph.Edges[0].CallSites) != 1 || len(out.Expansions) != 1 || len(got.Targets[0].Incoming.StartIDs) != 0 {
					t.Fatalf("recursive evidence/schedule lost: %+v", got.Targets[0])
				}
			} else if len(out.Expansions) != 2 {
				t.Fatalf("distinct neighbor suppressed: %+v", out)
			}
			seen := map[string]bool{}
			for _, e := range out.Expansions {
				if seen[e.NodeID] {
					t.Fatal("cycle reexpanded")
				}
				seen[e.NodeID] = true
			}
			t.Log("ASSERT_RECURSIVE_MIXED_BOUNDED: pass")
		})
	}
}

func TestIdentityBoundaryUnknownPolicy(t *testing.T) {
	o := &identityBoundary{newControlledBoundary(), "self"}
	_, err := AcquireMixedWithBoundary(context.Background(), identityRequest(t, "UNKNOWN_SELF_POLICY"), o)
	if err == nil || len(o.inputs) != 0 {
		t.Fatal("ASSERT_UNKNOWN_POLICY: policy ignored or executed")
	}
	t.Log("ASSERT_UNKNOWN_POLICY: pass")
}

func TestIdentityBoundarySameNameAndUnbound(t *testing.T) {
	for _, mode := range []string{"same-name", "gap"} {
		t.Run(mode, func(t *testing.T) {
			o := &identityBoundary{newControlledBoundary(), mode}
			o.fixture = fixture()
			o.fixture.add(item("b", 1))
			if mode == "same-name" {
				o.fixture.add(item("b", 0))
			}
			got, err := AcquireMixedWithBoundary(context.Background(), identityRequest(t, identityTestPolicy), o)
			if err != nil {
				t.Fatal(err)
			}
			out := got.Targets[0].Outgoing
			if mode == "same-name" {
				if len(out.Expansions) != 2 || len(got.Graph.Nodes) != 2 || got.Graph.Nodes[0].ID == got.Graph.Nodes[1].ID || got.Graph.Nodes[0].Name != got.Graph.Nodes[1].Name {
					t.Fatalf("ASSERT_SAME_NAME_DISTINCT: %+v", got.Graph.Nodes)
				}
			} else if len(got.DefinitionGaps) != 1 || len(got.Targets[0].Incoming.StartIDs) != 0 {
				t.Fatal("ASSERT_UNBOUND_NOT_TERMINAL: gap treated as identity-only terminal")
			}
			t.Log("ASSERT_EXACT_BOUND_IDENTITY: pass")
		})
	}
}

type identityLocalBoundary struct {
	*identityBoundary
	recorder *localUseBoundary
}

func (o *identityLocalBoundary) RecordLocalUse(ctx context.Context, u LocalOperationUse) (OperationBinding, error) {
	return o.recorder.RecordLocalUse(ctx, u)
}

func TestIdentityBoundaryPerTargetAllowance(t *testing.T) {
	base := newControlledBoundary()
	o := &identityLocalBoundary{&identityBoundary{base, "mixed"}, &localUseBoundary{controlledBoundary: base}}
	req := identityRequest(t, identityTestPolicy)
	req.Root.DownDepth = 1
	deeper := req.Root
	deeper.ID, deeper.DownDepth = "deeper", 3
	req.RequiredTargets = []Target{deeper}
	got, err := AcquireMixedWithBoundary(context.Background(), req, o)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Targets[0].Outgoing.FrontierIDs) != 1 || len(got.Targets[1].Outgoing.FrontierIDs) != 0 || len(got.Targets[1].Outgoing.Expansions) != 2 || !got.Targets[1].Outgoing.Expansions[0].Cached || len(got.LocalUses) == 0 {
		t.Fatalf("ASSERT_PER_TARGET_ALLOWANCE: %+v", got.Targets)
	}
	t.Log("ASSERT_PER_TARGET_ALLOWANCE: pass shared query, separate allowance, retained local uses")
}

func TestIdentityBoundaryInteriorReferenceAndZeroUpDepth(t *testing.T) {
	t.Run("interior-reference", func(t *testing.T) {
		o := &identityBoundary{newControlledBoundary(), "interior"}
		b := item("b", 1)
		p := lsp.PrepareCallHierarchyParams{TextDocument: lsp.TextDocumentIdentifier{URI: b.URI}, Position: lsp.Position{Line: 1, Character: 10}}
		o.fixture.items[prepareKey(p)] = []lsp.CallHierarchyItem{b}
		got, err := AcquireMixedWithBoundary(context.Background(), identityRequest(t, identityTestPolicy), o)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.References) != 1 || got.References[0].SourceRange.Start.Character != 10 || got.References[0].BoundSourceNodeID != "" || got.References[0].Gap == "" || got.Targets[0].Incoming.Expansions[0].Methods[0].Status != SuccessNonempty {
			t.Fatalf("ASSERT_INTERIOR_NOT_IDENTITY: %+v", got.References)
		}
		t.Log("ASSERT_INTERIOR_NOT_IDENTITY: pass raw occurrence retained as existing exact-binding gap")
	})
	t.Run("zero-up-depth", func(t *testing.T) {
		o := &identityBoundary{newControlledBoundary(), "self"}
		req := identityRequest(t, identityTestPolicy)
		req.Root.UpDepth = 0
		got, err := AcquireMixedWithBoundary(context.Background(), req, o)
		if err != nil {
			t.Fatal(err)
		}
		for _, op := range o.inputs {
			if op.Method == "textDocument/references" || op.Method == "callHierarchy/incomingCalls" {
				t.Fatal("ASSERT_ZERO_UP_DEPTH: incoming dispatched")
			}
		}
		if len(got.Targets[0].Incoming.Expansions) != 1 || got.Targets[0].Incoming.Expansions[0].Status != Frontier {
			t.Fatal("terminal frontier lost")
		}
		t.Log("ASSERT_ZERO_UP_DEPTH: pass terminal remains bounded frontier")
	})
}
