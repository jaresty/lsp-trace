package acquisition

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	syntax "lsp-trace/internal/adr0011methodsyntax"
	"lsp-trace/internal/lsp"
)

// This digest was captured against the inherited working tree before the
// execution-boundary refactor. It includes full records, accounting and graph,
// not only a method-count summary. The fixture uses no wall-clock evidence.
func TestExecutionBoundaryLegacyParity(t *testing.T) {
	var outputs []Result
	a, b := item("a", 0), item("b", 1)
	for _, scenario := range []string{"edge", "zero", "failure", "mixed"} {
		f := fixtureForEdge(a, b)
		r := request(a, b)
		switch scenario {
		case "zero":
			r.Root.DownDepth, r.Root.UpDepth = 0, 0
			r.RequiredTargets[0].DownDepth, r.RequiredTargets[0].UpDepth = 0, 0
		case "failure":
			f.errors["out:a"] = errors.New("controlled failed outgoing")
		}
		var got Result
		var err error
		if scenario == "mixed" {
			got, err = AcquireMixed(context.Background(), f, r, func(context.Context, AcquisitionContext, Supply, string, lsp.Position, int, int) (DefinitionObservation, error) {
				return DefinitionObservation{}, errors.New("controlled unavailable location")
			})
		} else {
			got, err = Acquire(context.Background(), f, r)
		}
		if err != nil {
			t.Fatalf("%s: %v", scenario, err)
		}
		if err := validateRecordReplay(got); err != nil {
			t.Fatalf("%s replay: %v", scenario, err)
		}
		outputs = append(outputs, got)
	}
	raw, err := json.Marshal(outputs)
	if err != nil {
		t.Fatal(err)
	}
	got := fmt.Sprintf("%x", sha256.Sum256(raw))
	const want = "2b7933878c44955adc59d1323efd3ab1363adb42dbc2cba49508ca69de29bb43"
	if got != want {
		t.Fatalf("ASSERT_LEGACY_BYTES: got=%s want=%s", got, want)
	}
	t.Log("ASSERT_LEGACY_BYTES: pass", got)
}

// A controlled, sequential owner, NOT a managed custody implementation. It
// reserves above NativeOperation, never below Client, and retains spent results.
type controlledBoundary struct {
	fixture    *fakeClient
	slots      map[string]*OperationResult
	inputs     []ScheduledOperation
	attempts   int
	failMethod string
}

func newControlledBoundary() *controlledBoundary {
	a, b := item("a", 0), item("b", 1)
	return &controlledBoundary{fixture: fixtureForEdge(a, b), slots: map[string]*OperationResult{}}
}
func (o *controlledBoundary) Reserve(ctx context.Context, op ScheduledOperation) (OperationAdmission, error) {
	if err := ctx.Err(); err != nil {
		return OperationAdmission{}, err
	}
	o.inputs = append(o.inputs, op)
	// Use-local IDs, roots, direction/depth and limits do not enter query identity.
	// Limits are checked separately; source/dependency/opaque params do enter it.
	raw, _ := json.Marshal(struct {
		Session          string
		Generation       uint64
		Encoding, Method string
		Params           json.RawMessage
		Source           *Supply
		Dependencies     []OperationDependency
	}{op.Context.SessionID, op.Context.Generation, op.Context.PositionEncoding, op.Method, op.Params, op.Source, op.Dependencies})
	key := fmt.Sprintf("execution-%x", sha256.Sum256(raw))
	binding := OperationBinding{ExecutionID: key, UseID: fmt.Sprintf("use-%06d", len(o.inputs))}
	if old, exists := o.slots[key]; exists {
		if old == nil {
			return OperationAdmission{}, errors.New("controlled owner already reserved")
		}
		result := *old
		binding.Disposition = OperationReused
		if old.Outcome != "SUCCESS" {
			binding.Disposition = OperationSpent
		}
		if old.ResponseBytes > op.Limits.MaxResponseBytes || old.EvidenceBytes > op.Limits.MaxEvidenceBytes {
			binding.Disposition = OperationRefused
			result = OperationResult{Outcome: "BUDGET_BLOCKED", Reason: "INCOMPATIBLE_CAPTURE"}
		}
		return OperationAdmission{Binding: binding, Completed: &result}, nil
	}
	if op.Before.EvidenceBytes >= op.Limits.MaxEvidenceBytes || (op.Method == "textDocument/prepareCallHierarchy" && op.Before.PrepareProbes >= MaxPrepareProbes) {
		binding.Disposition = OperationRefused
		return OperationAdmission{Binding: binding, Completed: &OperationResult{Outcome: "BUDGET_BLOCKED", Reason: "CONTROLLED_BUDGET"}}, nil
	}
	o.slots[key] = nil // reservation is observable BEFORE the native attempt
	binding.Disposition = OperationIssued
	return OperationAdmission{Binding: binding, Native: &controlledNative{o, op, key}}, nil
}

type controlledNative struct {
	owner *controlledBoundary
	op    ScheduledOperation
	key   string
}

func (n *controlledNative) Execute(ctx context.Context) OperationResult {
	o, op := n.owner, n.op
	if slot, ok := o.slots[n.key]; !ok || slot != nil {
		panic("native dispatch without fresh reservation")
	}
	o.attempts++
	r := OperationResult{Outcome: "SUCCESS", CaptureComplete: true}
	var value any
	var err error
	var p lsp.PrepareCallHierarchyParams
	_ = json.Unmarshal(op.Params, &p)
	switch op.Method {
	case "source/prepareDocument":
		var loc Locator
		_ = json.Unmarshal(op.Params, &loc)
		value = Supply{URI: loc.URI, LanguageID: "go", Observation: json.RawMessage(`{"version":1,"supplied":"controlled-only"}`)}
	case "textDocument/documentSymbol":
		value, err = o.fixture.DocumentSymbols(ctx, lsp.DocumentSymbolParams{TextDocument: p.TextDocument})
	case "textDocument/prepareCallHierarchy":
		value, err = o.fixture.PrepareCallHierarchy(ctx, p)
	case "callHierarchy/incomingCalls", "callHierarchy/outgoingCalls":
		var params struct {
			Item lsp.CallHierarchyItem `json:"item"`
		}
		_ = json.Unmarshal(op.Params, &params)
		if op.Method == "callHierarchy/outgoingCalls" {
			value, _, err = o.fixture.OutgoingCalls(ctx, params.Item)
		} else {
			value, _, err = o.fixture.IncomingCalls(ctx, params.Item)
		}
	case "textDocument/definition", "textDocument/references":
		raw := []byte(`[]`)
		if op.Method == "textDocument/definition" && p.Position.Line == 0 {
			raw, _ = json.Marshal([]any{map[string]any{"uri": item("b", 1).URI, "range": item("b", 1).SelectionRange}})
		}
		if op.Method == "textDocument/references" && p.Position.Line == 1 {
			loc := map[string]any{"uri": item("b", 1).URI, "range": item("b", 1).SelectionRange}
			raw, _ = json.Marshal([]any{loc, loc})
		}
		parsed, e := syntax.ParseRaw(op.Method, raw, len(raw)+1)
		if e != nil {
			err = e
		}
		value = DefinitionObservation{Pair: raw, Locations: parsed}
	default:
		err = errors.New("unexpected scheduled method")
	}
	if op.Method == o.failMethod {
		err = errors.New("CONTROLLED_SPENT")
	}
	if err != nil {
		r.Outcome = "FAILED"
		r.Reason = err.Error()
	} else {
		r.Value = legacyOperationValue(op.Method, value)
	}
	raw, _ := json.Marshal(value)
	r.ResponseBytes = len(raw)
	r.EvidenceBytes = len(op.Params) + len(raw)
	o.slots[n.key] = &r
	return r
}
func controlledRequest() Request {
	a, b := item("a", 0), item("b", 1)
	r := request(a, b)
	r.Root.Locator = Locator{URI: a.URI, Symbol: a.Name}
	r.Root.DownDepth, r.Root.UpDepth = 1, 1
	r.RequiredTargets[0].DownDepth, r.RequiredTargets[0].UpDepth = 1, 1
	return r
}
func runControlled(t *testing.T, o *controlledBoundary, r Request) MixedExecutionResult {
	t.Helper()
	got, err := AcquireMixedWithBoundary(context.Background(), r, o)
	if err != nil {
		t.Fatal(err)
	}
	return got
}
func TestExecutionBoundaryReuse(t *testing.T) {
	o := newControlledBoundary()
	first := runControlled(t, o, controlledRequest())
	before := o.attempts
	r := controlledRequest()
	r.Context.ID = "second-batch"
	second := runControlled(t, o, r)
	if before == 0 || len(first.Operations) == 0 {
		t.Fatal("fixture did not issue native executions")
	}
	if o.attempts != before {
		t.Errorf("ASSERT_REUSE_NO_DISPATCH: fail before=%d after=%d", before, o.attempts)
	} else {
		t.Log("ASSERT_REUSE_NO_DISPATCH: pass")
	}
	if second.Usage.Requests != 0 || second.Usage.PrepareProbes != 0 || second.Usage.EvidenceBytes != 0 {
		t.Errorf("ASSERT_REUSE_NO_ATTEMPT: fail usage=%+v", second.Usage)
	} else {
		t.Log("ASSERT_REUSE_NO_ATTEMPT: pass")
	}
	if len(first.Operations) != len(second.Operations) || len(second.Operations) == 0 {
		t.Fatal("boundary uses missing")
	}
	for i, event := range second.Operations {
		prior := first.Operations[i]
		if event.Result.LegacyRecord != nil || event.Result.Binding.Disposition != OperationReused || event.Result.Binding.ExecutionID != prior.Result.Binding.ExecutionID || event.Result.Binding.UseID == prior.Result.Binding.UseID {
			t.Errorf("ASSERT_REUSE_BINDING: fail at %d: %+v", i, event.Result.Binding)
		}
	}
	if !reflect.DeepEqual(first.Targets, second.Targets) || !reflect.DeepEqual(first.References, second.References) || !reflect.DeepEqual(first.Definitions, second.Definitions) {
		t.Fatal("reuse changed local scheduling output")
	}
	t.Log("ASSERT_REUSE_BINDING: pass")
}
func TestExecutionBoundaryMixedSchedule(t *testing.T) {
	o := newControlledBoundary()
	got := runControlled(t, o, controlledRequest())
	methods := map[string]int{}
	issued := 0
	for _, event := range got.Operations {
		methods[event.Scheduled.Method]++
		if event.Result.Binding.Disposition == OperationIssued {
			issued++
		}
		if event.Result.LegacyRecord != nil {
			t.Fatal("fabricated legacy native record")
		}
		if event.Result.Binding.ExecutionID == "" || event.Result.Binding.UseID == "" {
			t.Fatal("missing execution/use identity")
		}
	}
	if got.Usage.Requests != issued || o.attempts != issued {
		t.Fatal("issued operation/native accounting mismatch")
	}
	for _, method := range []string{"source/prepareDocument", "textDocument/documentSymbol", "textDocument/prepareCallHierarchy", "textDocument/definition", "textDocument/references", "callHierarchy/outgoingCalls", "callHierarchy/incomingCalls"} {
		if methods[method] == 0 {
			t.Fatalf("ASSERT_ONE_MIXED_BOUNDARY: missing %s", method)
		}
	}
	if len(got.Definitions) == 0 || len(got.References) != 2 || got.References[0].Ordinal != 0 || got.References[1].Ordinal != 1 {
		t.Fatalf("controlled D/R fixtures not consumed: definitions=%d references=%+v", len(got.Definitions), got.References)
	}
	if len(got.Graph.Edges) == 0 || got.Targets[0].Resolution.Status != Resolved || got.Targets[1].Resolution.Status != Resolved {
		t.Fatal("controlled CALLS/prepared fixtures not consumed")
	}
	t.Logf("ASSERT_ONE_MIXED_BOUNDARY: pass methods=%v uses=%d native=%d", methods, len(got.Operations), o.attempts)
}

type boundaryFunc func(context.Context, ScheduledOperation) (OperationAdmission, error)

func (f boundaryFunc) Reserve(ctx context.Context, op ScheduledOperation) (OperationAdmission, error) {
	return f(ctx, op)
}

type forbiddenNative struct{ calls *int }

func (n forbiddenNative) Execute(context.Context) OperationResult {
	*n.calls++
	return OperationResult{}
}
func TestExecutionBoundaryInputsAndBounds(t *testing.T) {
	o := newControlledBoundary()
	req := controlledRequest()
	got := runControlled(t, o, req)
	sawItem := false
	for _, event := range got.Operations {
		op := event.Scheduled
		if op.Context != req.Context || !reflect.DeepEqual(op.Limits, req.Limits) || len(op.Params) == 0 {
			t.Fatal("scheduled context/limits/params elided")
		}
		if op.Method != "source/prepareDocument" {
			if op.Source == nil || len(op.Source.Observation) == 0 || len(op.Dependencies) == 0 || op.Dependencies[0].Method != "source/prepareDocument" {
				t.Fatalf("source dependency elided: %+v", op)
			}
		}
		if strings.HasPrefix(op.Method, "callHierarchy/") {
			if len(op.Dependencies) != 2 || op.Dependencies[1].ExecutionID == "" || !strings.Contains(string(op.Params), "opaque") {
				t.Fatalf("prepared/endpoint dependency or opaque params elided: %+v", op)
			}
			sawItem = true
		}
	}
	if !sawItem {
		t.Fatal("no CALLS item observed")
	}
	before := o.attempts
	req.Limits.MaxResponseBytes = 1
	blocked := runControlled(t, o, req)
	if o.attempts != before || blocked.Targets[0].Resolution.Status != ResolutionBlocked {
		t.Fatal("incompatible reuse redispatched or succeeded")
	}
	t.Log("ASSERT_INPUTS_AND_BOUNDS: pass")
	for _, bad := range []string{"native-on-reuse", "legacy-record", "wrong-result-type", "oversized-result", "oversized-capture", "spent-success", "missing-binding"} {
		t.Run(bad, func(t *testing.T) {
			calls := 0
			boundary := boundaryFunc(func(context.Context, ScheduledOperation) (OperationAdmission, error) {
				s := Supply{URI: item("a", 0).URI}
				r := OperationResult{Outcome: "SUCCESS", CaptureComplete: true, Value: OperationValue{Supply: &s}}
				a := OperationAdmission{Binding: OperationBinding{ExecutionID: "execution", UseID: "use", Disposition: OperationReused}, Completed: &r}
				switch bad {
				case "native-on-reuse":
					a.Native = forbiddenNative{&calls}
				case "legacy-record":
					r.LegacyRecord = &RequestRecord{ID: "fabricated"}
				case "wrong-result-type":
					r.Value = OperationValue{}
				case "oversized-result":
					r.ResponseBytes = controlledRequest().Limits.MaxResponseBytes + 1
					r.EvidenceBytes = r.ResponseBytes
				case "oversized-capture":
					r.EvidenceBytes = controlledRequest().Limits.MaxEvidenceBytes + 1
					r.ResponseBytes = 1
				case "spent-success":
					a.Binding.Disposition = OperationSpent
				case "missing-binding":
					a.Binding.UseID = ""
				}
				return a, nil
			})
			result, err := AcquireMixedWithBoundary(context.Background(), controlledRequest(), boundary)
			if err == nil || calls != 0 || result.Usage.Requests != 0 {
				t.Fatalf("malformed admission accepted/dispatched: calls=%d err=%v", calls, err)
			}
		})
	}
}
func TestExecutionBoundarySpent(t *testing.T) {
	o := newControlledBoundary()
	o.failMethod = "callHierarchy/outgoingCalls"
	first := runControlled(t, o, controlledRequest())
	before := o.attempts
	second := runControlled(t, o, controlledRequest())
	if first.AcquisitionComplete || second.AcquisitionComplete || o.attempts != before || second.Usage.Requests != 0 {
		t.Fatal("ASSERT_SPENT_NO_REPLAY: spent use dispatched or reported complete")
	}
	found := false
	for _, event := range second.Operations {
		if event.Scheduled.Method == o.failMethod {
			if event.Result.Binding.Disposition != OperationSpent || event.Result.Reason != "CONTROLLED_SPENT" {
				t.Fatal("spent outcome lost")
			}
			found = true
		}
	}
	if !found {
		t.Fatal("spent operation not used")
	}
	t.Log("ASSERT_SPENT_NO_REPLAY: pass")
}
func TestExecutionBoundaryDepthAndOrder(t *testing.T) {
	o := newControlledBoundary()
	req := controlledRequest()
	req.Root.DownDepth, req.Root.UpDepth = 0, 0
	req.RequiredTargets[0].DownDepth, req.RequiredTargets[0].UpDepth = 0, 0
	zero := runControlled(t, o, req)
	for _, event := range zero.Operations {
		if event.Scheduled.Direction != "" || event.Scheduled.Method == "textDocument/definition" || event.Scheduled.Method == "textDocument/references" || strings.HasPrefix(event.Scheduled.Method, "callHierarchy/") {
			t.Fatal("zero depth dispatched relations")
		}
	}
	for _, target := range zero.Targets {
		if target.Outgoing.Status != Frontier || target.Incoming.Status != Frontier {
			t.Fatal("zero-depth frontier lost")
		}
	}
	o = newControlledBoundary()
	got := runControlled(t, o, controlledRequest())
	incoming := false
	for _, event := range got.Operations {
		switch event.Scheduled.Direction {
		case IncomingDirection:
			incoming = true
		case Outgoing:
			if incoming {
				t.Fatal("outgoing work followed incoming work")
			}
		}
	}
	if !incoming {
		t.Fatal("no incoming work")
	}
	for _, target := range got.Targets {
		starts := append(append([]string{}, target.Outgoing.FrontierIDs...), target.Outgoing.SuccessfulEmptyIDs...)
		if len(starts) != 1 || !reflect.DeepEqual(starts, target.Incoming.StartIDs) || starts[0] != node(item("b", 1)).ID {
			t.Fatalf("incoming did not start from outgoing frontier/empty: %+v", target)
		}
	}
	t.Log("ASSERT_DEPTH_AND_ORDER: pass")
}
