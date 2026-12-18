package acquisition

import (
	"context"
	"math"
	"strings"
	"testing"
)

type totalsNative struct{ result OperationResult }

func (n totalsNative) Execute(context.Context) OperationResult { return n.result }

// Two individually compatible captures must not become incompatible because a
// preceding operation used bytes. The limit remains per exchange, not cumulative.
func TestExecutionBoundaryObservationalEvidence(t *testing.T) {
	r := controlledRequest()
	c := newRunner(context.Background(), nil, r)
	c.result.Usage.EvidenceBytes = r.Limits.MaxEvidenceBytes
	c.boundary = boundaryFunc(func(context.Context, ScheduledOperation) (OperationAdmission, error) {
		return OperationAdmission{Binding: OperationBinding{ExecutionID: "execution", UseID: "use", Disposition: OperationIssued}, Native: totalsNative{OperationResult{Outcome: "SUCCESS", CaptureComplete: true, EvidenceBytes: 1, ResponseBytes: 1, Value: OperationValue{Supply: &Supply{URI: r.Root.Locator.URI}}}}}, nil
	})
	c.invokeOperation("root", "source/prepareDocument", "", r.Root.Locator, nil)
	if c.boundaryErr != nil || c.result.Usage.EvidenceBytes != r.Limits.MaxEvidenceBytes+1 {
		t.Fatalf("ASSERT_OBSERVATIONAL_TOTAL: err=%v bytes=%d", c.boundaryErr, c.result.Usage.EvidenceBytes)
	}
	t.Log("ASSERT_OBSERVATIONAL_TOTAL: pass")
}

func TestExecutionBoundaryEvidenceOverflow(t *testing.T) {
	r := controlledRequest()
	c := newRunner(context.Background(), nil, r)
	c.result.Usage.EvidenceBytes = math.MaxInt
	c.boundary = boundaryFunc(func(context.Context, ScheduledOperation) (OperationAdmission, error) {
		return OperationAdmission{Binding: OperationBinding{ExecutionID: "execution", UseID: "use", Disposition: OperationIssued}, Native: totalsNative{OperationResult{Outcome: "SUCCESS", CaptureComplete: true, EvidenceBytes: 1, ResponseBytes: 1, Value: OperationValue{Supply: &Supply{URI: r.Root.Locator.URI}}}}}, nil
	})
	c.invokeOperation("root", "source/prepareDocument", "", r.Root.Locator, nil)
	if c.boundaryErr == nil || !strings.Contains(c.boundaryErr.Error(), "overflow") || c.result.Usage.EvidenceBytes != math.MaxInt {
		t.Fatalf("ASSERT_TOTAL_OVERFLOW: err=%v bytes=%d", c.boundaryErr, c.result.Usage.EvidenceBytes)
	}
	t.Log("ASSERT_TOTAL_OVERFLOW: pass")
}
