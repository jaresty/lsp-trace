package provider

import (
	json "encoding/json"
	errors "errors"
	fmt "fmt"
	acquisition "lsp-trace/internal/acquisition"
	censusacquisition "lsp-trace/internal/censusacquisition"
	reflect "reflect"
)

// Source checks are the only content-dependent seam in discovery/scheduler
// correspondence. A reference adapter checks bindings here; actual source bytes
// are verified separately when selected. Neither adapter grants analyzed custody.
type sourceValidation interface {
	source(Source) error
	supply(Observation, map[string]Source) (acquisition.OperationValue, error)
}

type embeddedSourceValidation struct{}

func (embeddedSourceValidation) source(s Source) error {
	if s.Digest != digest(s.Content) {
		return errors.New("source digest mismatch")
	}
	return nil
}

func (embeddedSourceValidation) supply(o Observation, sources map[string]Source) (acquisition.OperationValue, error) {
	var s Source
	if json.Unmarshal(o.Result, &s) != nil || !reflect.DeepEqual(s, sources[s.URI]) {
		return acquisition.OperationValue{}, errors.New("supply mismatch")
	}
	return acquisition.OperationValue{Supply: &acquisition.Supply{URI: s.URI, LanguageID: s.LanguageID, Observation: o.Result}}, nil
}

// validatePartialLifecycle follows Acquire's capture order: scope, enumeration,
// discovery, recorded request, scheduler result. A zero scheduler result may also
// follow request construction when executor preflight fails. It is not evidence
// that the request was absent; only the absent input pointer says that.
func validatePartialLifecycle(e Evidence, inputs referenceInputs) error {
	if inputs.Scope == nil && (inputs.Files != nil || inputs.Request != nil) {
		return errors.New("partial lifecycle missing scope input")
	}
	if inputs.Files == nil && (inputs.Request != nil || e.Files != nil || !reflect.DeepEqual(e.Discovery, censusacquisition.Discovery{}) || len(e.Sources) != 0 || len(e.Observations) != 0) {
		return errors.New("partial lifecycle missing enumeration input")
	}
	unconstructed := reflect.DeepEqual(e.Execution, acquisition.MixedExecutionResult{})
	if inputs.Request == nil {
		if !unconstructed {
			return errors.New("partial scheduler state without recorded request")
		}
	} else {
		if err := validatePartialRequest(e.Scope, e.Discovery, *inputs.Request); err != nil {
			return err
		}
		if !unconstructed && !equalJSON(e.Execution.Request, *inputs.Request) {
			return errors.New("partial scheduler request differs from recorded input")
		}
	}
	if unconstructed {
		// Supply appends Sources directly. Only these two discoveryClient methods
		// append observations before request construction; preserve their full bytes.
		for _, o := range e.Observations {
			if o.Phase != "discovery" || (o.Method != "textDocument/documentSymbol" && o.Method != "textDocument/prepareCallHierarchy") {
				return errors.New("partial pre-execution observation is not discovery")
			}
		}
	}
	return validatePartialLanguagePolicy(e, inputs)
}

func validatePartialRequest(scope Scope, discovery censusacquisition.Discovery, request acquisition.Request) error {
	if request.Mode != acquisition.Slice {
		return errors.New("partial request mode must be SLICE")
	}
	if err := acquisition.ValidateIntentPolicies(request); err != nil {
		return err
	}
	if request.CompletionPolicy == acquisition.RequestScopeV1 {
		return errors.New("unsupported completion policy")
	}
	if len(discovery.Targets) == 0 {
		return errors.New("partial request denominator missing")
	}
	// Exact declared shape produced at adapter.go's request-construction boundary.
	// Keep the admitted explicit policies; this comparison does not supply defaults
	// or modify the observed request.
	want := acquisition.Request{Mode: acquisition.Slice, RootTraversalPolicy: request.RootTraversalPolicy, CompletionPolicy: request.CompletionPolicy, Context: scope.Context, Limits: scope.Limits}
	for i, d := range discovery.Targets {
		line, col := d.SelectionRange.Start.Line, d.SelectionRange.Start.Character
		target := acquisition.Target{ID: fmt.Sprintf("selected-%d", d.CensusOrdinal), Locator: acquisition.Locator{URI: d.URI, LanguageID: d.LanguageID, Line: &line, Character: &col}, DownDepth: scope.DownDepth, UpDepth: scope.UpDepth}
		if i == 0 {
			target.ID = "root"
			want.Root = target
		} else {
			want.RequiredTargets = append(want.RequiredTargets, target)
		}
	}
	if !equalJSON(request, want) {
		return errors.New("partial request scope or shape mismatch")
	}
	return nil
}
