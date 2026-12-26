package retainedoperation

import (
	"context"
	"errors"
	"fmt"

	"lsp-trace/internal/operation"
	"lsp-trace/internal/retainedinspection"
	"lsp-trace/internal/retainedprojection"
	"lsp-trace/internal/retainedresolver"
)

// Failure is the operation-owned retained projection failure cause.
type Failure struct {
	Phase       string
	State       string
	Diagnostics []string
}

func (e *Failure) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("retained source projection failed in %s: %s", e.Phase, e.State)
}

// NewInspectHydratedHandler captures the host-owned immutable source lookup.
// Only native reference inspection is supported; no snapshot or legacy route
// can infer intent from absent fields or select an alternative decoder.
func NewInspectHydratedHandler(lookup retainedprojection.Lookup) operation.Handler {
	return func(ctx context.Context, request operation.Request) (operation.Result, *operation.Failure) {
		input, err := retainedinspection.DecodeMixed(request.Input)
		if err != nil {
			return mixedFailure("DECODE", err)
		}
		raw, err := retainedprojection.ProjectMixed(ctx, input, request.ArtifactStore, lookup)
		if err != nil {
			return mixedFailure("RESOLVE", err)
		}
		return operation.Result{Artifact: raw, ArtifactSchemaID: retainedinspection.MixedProjectionSchemaID}, nil
	}
}

func mixedFailure(phase string, err error) (operation.Result, *operation.Failure) {
	state := "PROJECTION_FAILED"
	if phase == "DECODE" {
		state = "INVALID_REQUEST"
	}
	var typed *retainedresolver.Error
	if errors.As(err, &typed) {
		state = string(typed.Code)
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		state = "CANCELLED"
	}
	// Never echo source-bearing schema errors, paths, or provider-authored text.
	cause := &Failure{Phase: phase, State: state, Diagnostics: []string{"native reference inspection rejected: " + state}}
	return operation.Result{}, &operation.Failure{Code: state, Diagnostics: append([]string(nil), cause.Diagnostics...), Err: cause}
}
