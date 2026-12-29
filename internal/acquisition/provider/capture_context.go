package provider

import (
	"context"
	"errors"
	"reflect"

	"lsp-trace/internal/lsp"
)

// CaptureContextStop is a client-observed typed stop, not inferred from error text
// or an RPC error number. Server cancellation remains separately code-qualified.
type CaptureContextStop string

// The execution owner records the boundary independently from the attempt row;
// replay checks ID and RequestResult-entry correspondence without claiming a
// transport frame was sent. A stop outside a query has no such boundary.
type CaptureStopBoundary struct {
	ContextStop CaptureContextStop
	Error       string // exact diagnostic at the typed execution boundary, including wrappers
	ID          string
	Attempted   bool
}

const (
	CaptureCanceled CaptureContextStop = "canceled"
	CaptureDeadline CaptureContextStop = "deadline-exceeded"
)

func captureStop(err error) CaptureContextStop {
	if errors.Is(err, context.DeadlineExceeded) {
		return CaptureDeadline
	}
	if errors.Is(err, context.Canceled) {
		return CaptureCanceled
	}
	return ""
}
func captureStops(err error) []CaptureContextStop {
	var stops []CaptureContextStop
	if errors.Is(err, context.Canceled) {
		stops = append(stops, CaptureCanceled)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		stops = append(stops, CaptureDeadline)
	}
	return stops
}
func captureValidStops(stops []CaptureContextStop) bool {
	if len(stops) == 0 {
		return stops == nil
	}
	for i, stop := range stops {
		if stop == "" || !stop.valid() || i > 0 && stops[i-1] >= stop {
			return false
		}
	}
	return true
}
func (s CaptureContextStop) valid() bool {
	return s == "" || s == CaptureCanceled || s == CaptureDeadline
}
func captureUnstarted(state CaptureState) bool {
	return reflect.DeepEqual(state.Initialization, lsp.InitializationObservation{}) && state.Encoding == "" && state.EncodingBasis == ""
}
