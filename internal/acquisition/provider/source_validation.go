package provider

import (
	"encoding/json"
	"errors"
	"reflect"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/censusacquisition"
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

func validatePartialRequest(scope Scope, discovery censusacquisition.Discovery, request acquisition.Request) error {
	if request.Mode == "" {
		return nil
	}
	if request.Context != scope.Context || !equalJSON(request.Limits, scope.Limits) {
		return errors.New("partial request scope mismatch")
	}
	targets := append([]acquisition.Target{request.Root}, request.RequiredTargets...)
	if len(targets) != len(discovery.Targets) {
		return errors.New("partial request denominator mismatch")
	}
	for i, t := range targets {
		d := discovery.Targets[i]
		if t.Locator.URI != d.URI || t.Locator.Line == nil || *t.Locator.Line != d.SelectionRange.Start.Line || t.Locator.Character == nil || *t.Locator.Character != d.SelectionRange.Start.Character || t.DownDepth != scope.DownDepth || t.UpDepth != scope.UpDepth {
			return errors.New("partial target mismatch")
		}
	}
	return nil
}
