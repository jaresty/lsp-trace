package provider

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/sourceobject"
)

// Pure validator specimens. Read an already captured controlled record; never
// call Acquire, start a peer, open its workspace, or invoke an executable.
func partialLifecycleFixture(t *testing.T, stage string) (Record, RetainedRecord, *retainedTestLookup, referenceState) {
	t.Helper()
	raw, err := os.ReadFile("../../../cmd/lsp-trace/testdata/inventory-provider-record.json")
	if err != nil {
		t.Fatal(err)
	}
	var r Record
	if err = json.Unmarshal(raw, &r); err != nil {
		t.Fatal(err)
	}
	var request acquisition.Request
	if err = json.Unmarshal(r.Inputs.Request, &request); err != nil {
		t.Fatal(err)
	}
	r.Failure = context.Canceled.Error()
	var execution acquisition.MixedExecutionResult
	var observations []RecordedObservation
	for _, o := range r.Observations {
		if o.Phase == "discovery" {
			observations = append(observations, o)
		}
	}
	if stage != "recorded execution" {
		r.Observations = observations
	}
	switch stage {
	case "entry", "enumerating":
		r.Files = nil
		r.Discovery = censusacquisition.Discovery{}
		r.Sources = nil
		r.Observations = nil
		r.Inputs.Files = nil
		r.Inputs.Request = nil
		if stage == "entry" {
			r.Inputs.Scope = nil
		}
	case "discovery":
		r.Inputs.Request = nil
	case "constructed": // request recorded; executor rejects negative accounting before creating state
		r.Scope.Limits.MaxNodes = -1
		request.Limits = r.Scope.Limits
		r.Inputs.Scope, _ = json.Marshal(r.Scope)
		r.Inputs.Request, _ = json.Marshal(request)
		r.Failure = "negative acquisition accounting or timeout"
	case "recorded execution":
		execution, err = r.Projection()
		if err != nil {
			t.Fatal(err)
		}
		execution.AcquisitionComplete = false
	case "execution":
		execution.Request = request
		execution.Policy = acquisition.MixedRelationPolicy
		execution.Operations = []acquisition.OperationEvent{{Scheduled: acquisition.ScheduledOperation{Context: r.Scope.Context, Method: "textDocument/prepareCallHierarchy"}, Result: acquisition.OperationResult{Outcome: "CANCELED", Reason: context.Canceled.Error(), ContextStop: acquisition.ContextCanceled, Binding: acquisition.OperationBinding{Disposition: acquisition.OperationRefused}}}}
	default:
		t.Fatal("unknown fixture stage")
	}
	r.Execution, err = marshalExecution(execution)
	if err != nil {
		t.Fatal(err)
	}
	p, objects, err := RetainRecord(r)
	if err != nil {
		t.Fatal("valid lifecycle fixture", stage, err)
	}
	lookup := &retainedTestLookup{objects: map[sourceobject.Identity][]byte{}, gets: map[sourceobject.Identity]int{}}
	for _, object := range objects {
		lookup.objects[object.Identity] = object.Bytes
	}
	var state referenceState
	if err = decodeReference(lookup.objects[p.State], &state); err != nil {
		t.Fatal(err)
	}
	return r, p, lookup, state
}

func TestPartialLifecycleValidControls(t *testing.T) {
	for _, stage := range []string{"entry", "enumerating", "discovery", "constructed", "execution", "recorded execution"} {
		t.Run(stage, func(t *testing.T) {
			r, p, lookup, _ := partialLifecycleFixture(t, stage)
			if err := r.Validate(); err != nil {
				t.Fatal(err)
			}
			retained, err := ValidateRetained(p, lookup)
			if err != nil {
				t.Fatal(err)
			}
			if stage != "entry" && stage != "enumerating" && (len(r.Sources) == 0 || len(r.Discovery.Targets) == 0 || len(r.Observations) == 0) {
				t.Fatal("discovery evidence was erased")
			}
			if _, err = retained.GroupingInput(context.Background()); err == nil {
				t.Fatal("partial evidence admitted grouping")
			}
			if len(retained.e.Observations) != len(r.Observations) {
				t.Fatal("lost original discovery observations")
			}
			for _, source := range r.Sources {
				got, err := retained.ResolveSource(source.URI, lookup)
				if err != nil || string(got.Content) != string(source.Content) {
					t.Fatal("partial source bytes changed", err)
				}
			}
			for i, o := range r.Observations {
				if o.Method != "source/prepareDocument" && string(retained.e.Observations[i].Result) != string(o.Result) {
					t.Fatal("discovery result bytes changed")
				}
			}
		})
	}
}

func TestPartialLifecycleRejectsInconsistentState(t *testing.T) {
	cases := []struct {
		name, stage string
		mutate      func(*referenceState)
	}{
		{"mode absent", "execution", func(s *referenceState) { s.Inputs.Request.Mode = ""; s.Execution.Request.Mode = "" }},
		{"mode unknown", "execution", func(s *referenceState) { s.Inputs.Request.Mode = "UNKNOWN"; s.Execution.Request.Mode = "UNKNOWN" }},
		{"completion absent", "execution", func(s *referenceState) {
			s.Inputs.Request.CompletionPolicy = ""
			s.Execution.Request.CompletionPolicy = ""
		}},
		{"traversal absent", "execution", func(s *referenceState) {
			s.Inputs.Request.RootTraversalPolicy = ""
			s.Execution.Request.RootTraversalPolicy = ""
		}},
		{"completion unknown", "execution", func(s *referenceState) {
			s.Inputs.Request.CompletionPolicy = "UNKNOWN"
			s.Execution.Request.CompletionPolicy = "UNKNOWN"
		}},
		{"traversal unknown", "execution", func(s *referenceState) {
			s.Inputs.Request.RootTraversalPolicy = "UNKNOWN"
			s.Execution.Request.RootTraversalPolicy = "UNKNOWN"
		}},
		{"input request absent", "execution", func(s *referenceState) { s.Inputs.Request = nil }},
		{"execution request absent", "execution", func(s *referenceState) { s.Execution.Request = acquisition.Request{} }},
		{"declared empty request", "discovery", func(s *referenceState) { s.Inputs.Request = &acquisition.Request{} }},
		{"input only missing policy", "constructed", func(s *referenceState) { s.Inputs.Request.CompletionPolicy = "" }},
		{"input only execution observation", "constructed", func(s *referenceState) { s.Observations[0].Phase = "execution" }},
		{"partial root identity", "execution", func(s *referenceState) { s.Inputs.Request.Root.ID = ""; s.Execution.Request.Root.ID = "" }},
		{"request-scope on logical source", "execution", func(s *referenceState) {
			s.Inputs.Request.CompletionPolicy = acquisition.RequestScopeV1
			s.Inputs.Request.RootTraversalPolicy = acquisition.IndependentRootsV1
			s.Execution.Request = *s.Inputs.Request
		}},
		{"requests disagree", "execution", func(s *referenceState) { s.Execution.Request.RootTraversalPolicy = acquisition.IndependentRootsV1 }},
		{"discovery labeled execution", "discovery", func(s *referenceState) { s.Observations[0].Phase = "execution" }},
		{"unknown discovery phase", "discovery", func(s *referenceState) { s.Observations[0].Phase = "other" }},
		{"execution method in discovery", "discovery", func(s *referenceState) { s.Observations[0].Method = "textDocument/references" }},
		{"discovery without enumeration input", "discovery", func(s *referenceState) { s.Inputs.Files = nil }},
		{"enumeration without scope input", "discovery", func(s *referenceState) { s.Inputs.Scope = nil }},
	}
	// Every scheduler result field distinguishes unconstructed state from partial
	// execution. Empty allocated slices are not the producer's zero-value result.
	typ := reflect.TypeOf(acquisition.MixedExecutionResult{})
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i).Name
		cases = append(cases, struct {
			name, stage string
			mutate      func(*referenceState)
		}{"pre-request scheduler " + field, "discovery", func(s *referenceState) {
			e := acquisition.MixedExecutionResult{}
			value := reflect.ValueOf(&e).Elem().FieldByName(field)
			switch value.Kind() {
			case reflect.String:
				value.SetString("present")
			case reflect.Bool:
				value.SetBool(true)
			case reflect.Slice:
				value.Set(reflect.MakeSlice(value.Type(), 0, 0))
			case reflect.Struct:
				if field == "Request" {
					e.Request.Context = s.Scope.Context
				} else {
					// A nonzero JSON field chosen by the concrete type is unnecessary: an
					// existing populated result supplies representative graph/usage state.
					raw, _ := os.ReadFile("../../../cmd/lsp-trace/testdata/inventory-provider-record.json")
					var original Record
					if err := json.Unmarshal(raw, &original); err != nil {
						t.Fatal(err)
					}
					full, err := original.Projection()
					if err != nil {
						t.Fatal(err)
					}
					value.Set(reflect.ValueOf(full).FieldByName(field))
				}
			default:
				t.Fatalf("unhandled execution field %s", field)
			}
			if reflect.DeepEqual(e, acquisition.MixedExecutionResult{}) {
				t.Fatalf("ineffective field specimen %s", field)
			}
			s.Execution = executionFieldsOf(e)
		}})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, p, lookup, state := partialLifecycleFixture(t, tc.stage)
			tc.mutate(&state)
			marshal := func(v any) []byte {
				b, err := json.Marshal(v)
				if err != nil {
					t.Fatal(err)
				}
				return b
			}
			r.Scope, r.Files, r.Discovery = state.Scope, state.Files, state.Discovery
			r.Inputs = RecordedInputs{}
			if state.Inputs.Scope != nil {
				r.Inputs.Scope = marshal(*state.Inputs.Scope)
			}
			if state.Inputs.Files != nil {
				r.Inputs.Files = marshal(*state.Inputs.Files)
			}
			if state.Inputs.Request != nil {
				r.Inputs.Request = marshal(*state.Inputs.Request)
			}
			var err error
			r.Execution, err = marshalExecution(executionFrom(state.Execution))
			if err != nil {
				t.Fatal(err)
			}
			for i, o := range state.Observations {
				r.Observations[i].Phase = o.Phase
				r.Observations[i].Method = o.Method
			}
			if err = r.Validate(); err == nil {
				t.Error("embedded admitted inconsistent lifecycle")
			}
			raw := marshal(state)
			p.State = retainedIdentity(raw)
			lookup.objects[p.State] = raw
			if _, err = ValidateRetained(p, lookup); err == nil {
				t.Error("referenced admitted inconsistent lifecycle")
			}
		})
	}
}
