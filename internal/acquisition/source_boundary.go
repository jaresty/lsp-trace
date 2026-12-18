package acquisition

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/sourcepolicy"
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

func SourceBoundaryID(ctx AcquisitionContext, epoch, policy, uri string, reason sourcepolicy.Disposition) string {
	b, _ := json.Marshal([]string{ctx.SessionID, fmt.Sprint(ctx.Generation), ctx.PositionEncoding, epoch, policy, uri, string(reason)})
	return fmt.Sprintf("scope-boundary:%x", sha256.Sum256(b))
}
func boundaryResult(e SourceBoundaryEvent) *OperationResult {
	return &OperationResult{Outcome: "SCOPE_BOUNDARY", Reason: string(e.Reason)}
}
