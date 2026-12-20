package inventorysuccessor

import (
	"context"
	"errors"
	"testing"
)

func TestDescribeHandoffEvidenceLinuxUnsupported(t *testing.T) {
	if err := verifyDescribeHandoffEvidence(context.Background(), nil, preparedDescribeHandoff{}, ""); !errors.Is(err, errors.ErrUnsupported) {
		t.Fatalf("unavailable replay mechanism: got %v, want unsupported", err)
	}
}
