package inventorysuccessor

import (
	"context"
	"errors"
	"time"

	"lsp-trace/internal/censusacquisition"
	"lsp-trace/sessionruntime"
)

// The mandatory module declaration participates in frozen membership, but is
// not a second Go source. Do not collapse two source documents into one range.
func singleCandidateSource(files []censusacquisition.SourceFile) bool {
	n := 0
	for _, f := range files {
		if f.Path == "go.mod" {
			continue
		}
		if f.LanguageID != "go" {
			return false
		}
		n++
	}
	return n == 1
}

var errCandidateWindowSpent = errors.New("candidate prefix retained; original partition grant permits one window and has no funded successor")

// This is evidence, not a startup permit. Observation binds the source digests,
// ordered rows and their actual dispositions; Capture binds the result of the
// original range transfer. Runtime contains no durable-publication currencies.
type candidateRangeHold struct {
	AdmittedHead                   string `json:",omitempty"`
	Order                          string `json:",omitempty"`
	CheckedEnd                     int    `json:",omitempty"`
	Count                          int    `json:",omitempty"`
	Grant, Completion, Observation string
	Deadline                       int64
	Runtime                        sessionruntime.PrivateDiscoveryLimits
	Capture                        RangeCapture
}

func (q folderRangeClaim) captureHeldPrefix(ctx context.Context, op PrivateDiscoveryOperationV2) (candidateRangeHold, error) {
	var zero candidateRangeHold
	s := op.state
	if s == nil || !s.completed || s.firstPending == nil || s.completion == nil || !hashV2(s.partitionReceipt) || q.holdTransfer == nil {
		return zero, ErrDiscoveryProvenance
	}
	// Complete has verified both the original grant and terminal OBSERVED bytes.
	// Keep the existing deadline for the transfer as well as in the checkpoint.
	bound, membership, ok := bindRangeTransfer(ctx, int(q.state.Next), q.state.Run, q.state.Plan, s.partitionReceipt, op.OwnedMethods())
	if !ok {
		return zero, ErrDiscoveryProvenance
	}
	bound, cancel := context.WithDeadline(bound, s.binding.Deadline)
	defer cancel()
	capture, err := q.holdTransfer(bound, int(q.state.Next), q.state.Run, q.state.Plan, s.partitionReceipt, op.OwnedMethods())
	if err != nil {
		return zero, err
	}
	if bound.Err() != nil || !capture.Ref.Valid() || capture.Observation != s.partitionReceipt {
		return zero, ErrDiscoveryProvenance
	}
	capture.Members = membership()
	residual, ok := s.observation.TakeCandidateRuntimeResidual()
	if !ok || !time.Now().Before(s.binding.Deadline) {
		return zero, ErrDiscoveryProvenance
	}
	return candidateRangeHold{Grant: s.firstPending.grantID, Completion: s.completion.identity, Observation: s.partitionReceipt, Deadline: s.binding.Deadline.UnixNano(), Runtime: residual, Capture: capture}, nil
}
