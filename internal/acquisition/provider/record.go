package provider

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/graph"
)

// Record is a portable observation, NOT invocation authority or authenticated
// custody. Exact result tokens use []byte so JSON persistence does not compact
// their whitespace. Recorded inputs are detached observations, checked against
// the derived discovery and scheduler outputs on every reopening.
type Record struct {
	Version      int
	Failure      string // Nonempty: interrupted/unable observation only, never assignment admission.
	Scope        Scope
	Files        []censusacquisition.SourceFile
	Discovery    censusacquisition.Discovery
	Sources      []Source
	Observations []RecordedObservation
	Execution    []byte
	Inputs       RecordedInputs
}
type RecordedInputs struct{ Scope, Files, Request []byte }
type RecordedObservation struct {
	ReturnedSources   []ResultSourceReceipt `json:",omitempty"`
	ID, Phase, Method string
	Params, Result    []byte
	Digest, Error     string
	ErrorCode         *int
	ContextStop       acquisition.ContextStopCause `json:",omitempty"`
}

func (e Evidence) Record() (Record, error) {
	if e.invocation == nil {
		return Record{}, errors.New("original invocation required")
	}
	if e.Failure == "" {
		if err := e.Validate(); err != nil {
			return Record{}, err
		}
	}
	execution, err := marshalExecution(e.Execution)
	if err != nil {
		return Record{}, err
	}
	r := Record{Version: 1, Failure: e.Failure, Scope: e.Scope, Files: e.Files, Discovery: e.Discovery, Sources: e.Sources, Execution: execution,
		Inputs: RecordedInputs{[]byte(e.invocation.scope), []byte(e.invocation.files), []byte(e.invocation.request)}}
	if e.BindingVersion == ResultSourceVersion {
		r.Version = 2
	}
	for _, o := range e.Observations {
		r.Observations = append(r.Observations, RecordedObservation{o.ReturnedSources, o.ID, o.Phase, o.Method, o.Params, o.Result, o.Digest, o.Error, o.ErrorCode, o.ContextStop})
	}
	// Detach caller-owned mutable memory; this does not transport the private receipt.
	raw, err := json.Marshal(r)
	if err != nil {
		return Record{}, err
	}
	var out Record
	err = json.Unmarshal(raw, &out)
	return out, err
}
func (r Record) evidence() (Evidence, error) {
	e := Evidence{Scope: r.Scope, Files: r.Files, Discovery: r.Discovery, Sources: r.Sources}
	if r.Version == 2 {
		e.BindingVersion = ResultSourceVersion
	}
	var stored recordedExecution
	if err := json.Unmarshal(r.Execution, &stored); err != nil {
		return e, err
	}
	e.Execution = acquisition.MixedExecutionResult(stored.executionFields)
	if !reflect.DeepEqual(e.Execution.Request, acquisition.Request{}) {
		if err := validatePartialRequest(r.Scope, r.Discovery, e.Execution.Request); err != nil {
			return e, err
		}
	}
	e.Execution.Graph = graph.Result(stored.Graph.graphFields)
	e.Execution.Graph.Seeds = stored.Graph.Seeds
	e.Execution.Graph.Tool = stored.Graph.Tool
	e.Execution.Graph.Slice = stored.Graph.Slice
	for _, o := range r.Observations {
		e.Observations = append(e.Observations, Observation{o.ReturnedSources, o.ID, o.Phase, o.Method, o.Params, o.Result, o.Digest, o.Error, o.ErrorCode, o.ContextStop})
	}
	byID := map[string]Observation{}
	for _, o := range e.Observations {
		byID[o.ID] = o
	}
	for i := range e.Execution.Operations {
		event := &e.Execution.Operations[i]
		if event.Result.Outcome == "SUCCESS" && event.Result.Value.Locations != nil {
			o := byID[event.Result.Binding.ExecutionID]
			v, err := acquisition.DecodeOperationPayload(o.Method, o.Result)
			if err != nil {
				return e, err
			}
			event.Result.Value.Locations = v.Locations
		}
	}
	raw, err := marshalExecution(e.Execution)
	if err != nil || string(raw) != string(r.Execution) {
		return e, fmt.Errorf("recorded execution projection mismatch: %v lengths %d/%d", err, len(raw), len(r.Execution))
	}
	return e, nil
}

// Projection reconstructs parser views from recorded original payloads. It
// returns no live invocation receipt and cannot authorize provider execution.
func (r Record) Projection() (acquisition.MixedExecutionResult, error) {
	e, err := r.evidence()
	return e.Execution, err
}

func (r Record) Validate() error {
	if r.Version != 1 && r.Version != 2 {
		return errors.New("source observation version")
	}
	if r.Failure != "" {
		return r.validatePartial()
	}
	e, err := r.evidence()
	if err != nil {
		return err
	}
	for _, p := range []struct {
		v   any
		raw []byte
	}{{r.Scope, r.Inputs.Scope}, {r.Files, r.Inputs.Files}, {e.Execution.Request, r.Inputs.Request}} {
		raw, err := json.Marshal(p.v)
		if err != nil || string(raw) != string(p.raw) {
			return errors.New("recorded invocation correspondence")
		}
	}
	if r.Discovery.Workspace != r.Scope.Workspace || e.Execution.Request.Context != r.Scope.Context {
		return errors.New("recorded scope mismatch")
	}
	return e.validateContents()
}

// The graph's external MarshalJSON is a separate report projection, not a
// round-trip format for scheduler state. Retain its actual fields explicitly.
type executionFields acquisition.MixedExecutionResult
type graphFields graph.Result
type recordedGraph struct {
	graphFields
	Seeds []graph.SeedResult
	Tool  graph.ToolIdentity
	Slice *graph.SliceEvidence
}
type recordedExecution struct {
	executionFields
	Graph recordedGraph
}

func marshalExecution(e acquisition.MixedExecutionResult) ([]byte, error) {
	return json.Marshal(recordedExecution{executionFields(e), recordedGraph{graphFields(e.Graph), e.Graph.Seeds, e.Graph.Tool, e.Graph.Slice}})
}

// Partial records preserve failed preparation and interrupted execution without
// admitting downstream assignments. This checks local observation correspondence;
// it deliberately does not claim completed discovery/scheduler replay.
func (r Record) validatePartial() error {
	e, err := r.evidence()
	if err != nil {
		return err
	}
	inputs := referenceInputs{}
	if inputs.Scope, err = inputValue[Scope](r.Inputs.Scope); err != nil {
		return err
	}
	if inputs.Files, err = inputValue[[]censusacquisition.SourceFile](r.Inputs.Files); err != nil {
		return err
	}
	if inputs.Request, err = inputValue[acquisition.Request](r.Inputs.Request); err != nil {
		return err
	}
	if err := validatePartialLifecycle(e, inputs); err != nil {
		return err
	}
	var request acquisition.Request
	if inputs.Request != nil {
		request = *inputs.Request
	}
	for _, p := range []struct {
		v   any
		raw []byte
	}{{r.Scope, r.Inputs.Scope}, {r.Files, r.Inputs.Files}, {request, r.Inputs.Request}} {
		if len(p.raw) == 0 {
			continue
		}
		raw, err := json.Marshal(p.v)
		if err != nil || string(raw) != string(p.raw) {
			return errors.New("partial input mismatch")
		}
	}
	return e.validatePartialContents(embeddedSourceValidation{})
}

func (e Evidence) validatePartialContents(sourceCheck sourceValidation) error {
	if err := e.validateReturnedSources(sourceCheck); err != nil {
		return err
	}
	var err error
	sources := map[string]Source{}
	for _, s := range e.Sources {
		if sourceCheck.source(s) != nil || sources[s.URI].URI != "" {
			return errors.New("partial source mismatch")
		}
		sources[s.URI] = s
	}
	obs := map[string]Observation{}
	for _, o := range e.Observations {
		if o.ID == "" || obs[o.ID].ID != "" || o.Digest != digest(o.Result) || !json.Valid(o.Params) {
			return errors.New("partial observation mismatch")
		}
		if o.Error == "" && o.Method != "source/prepareDocument" {
			if _, err := acquisition.DecodeOperationPayload(o.Method, o.Result); err != nil {
				return err
			}
		}
		obs[o.ID] = o
	}
	for _, event := range e.Execution.Operations {
		if event.Result.BoundaryFailure && event.Result.Outcome == "FAILED" && event.Result.Reason != "" && event.Result.Binding.Disposition == acquisition.OperationRefused && event.Result.Binding.ExecutionID == "" && event.Result.ContextStop == "" && !event.Result.CaptureComplete && event.Scheduled.Context == e.Scope.Context {
			continue
		}
		if event.Result.Binding.Disposition == acquisition.OperationRefused && event.Result.Binding.ExecutionID == "" && (event.Result.Outcome == "CANCELED" && event.Result.ContextStop == acquisition.ContextCanceled || event.Result.Outcome == "TIMED_OUT" && event.Result.ContextStop == acquisition.ContextDeadline) && event.Result.Reason != "" && !event.Result.CaptureComplete && event.Scheduled.Context == e.Scope.Context {
			continue
		}
		o, ok := obs[event.Result.Binding.ExecutionID]
		if !ok || o.Phase != "execution" || o.Method != event.Scheduled.Method || string(o.Params) != string(event.Scheduled.Params) || event.Scheduled.Context != e.Scope.Context {
			return fmt.Errorf("partial operation correspondence: binding=%+v method=%s outcome=%s reason=%s", event.Result.Binding, event.Scheduled.Method, event.Result.Outcome, event.Result.Reason)
		}
		if event.Result.Outcome == "SUCCESS" {
			if o.Error != "" {
				return errors.New("partial success mismatch")
			}
			var value acquisition.OperationValue
			if o.Method == "source/prepareDocument" {
				value, err = sourceCheck.supply(o, sources)
				if err != nil {
					return err
				}
			} else {
				value, err = acquisition.DecodeOperationPayload(o.Method, o.Result)
				if err != nil {
					return err
				}
			}
			if !equalJSON(value, event.Result.Value) {
				return errors.New("partial result mismatch")
			}
		} else if o.Error != event.Result.Reason || o.ContextStop != event.Result.ContextStop {
			return errors.New("partial failure mismatch")
		}
	}
	return nil
}

func equalJSON(a, b any) bool {
	x, e := json.Marshal(a)
	y, f := json.Marshal(b)
	return e == nil && f == nil && string(x) == string(y)
}
