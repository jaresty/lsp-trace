package acquisition

import (
	context "context"
	sourcepolicy "lsp-trace/internal/sourcepolicy"
)

// SourceBoundaryEvent is a local scheduling disposition, NOT an execution.
// Valid retained events have no request/execution ID and nil Scheduled.Source;
// Scheduled.Params is query identity, never a source observation or native result.
type SourceBoundaryEvent struct {
	Scheduled                           ScheduledOperation
	ID, UseID, Epoch, PolicySHA256, URI string
	Reason                              sourcepolicy.Disposition
	Reused                              bool
	NativeAttempts                      uint64
}

type SourceBoundaryOwner interface {
	CheckSourceBoundary(context.Context, ScheduledOperation) (*SourceBoundaryEvent, error)
}

func boundaryResult(e SourceBoundaryEvent) *OperationResult {
	return &OperationResult{Outcome: "SCOPE_BOUNDARY", Reason: string(e.Reason)}
}
