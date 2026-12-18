package censusacquisition

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"testing"
)

// Optional retained-byte integration check. No runtime, provider, or acquisition
// is constructed. The fixture is identified by exact content, not its path.
func TestRetainedSubstratePinnedCapture(t *testing.T) {
	path := os.Getenv("LSP_TRACE_RETAINED_SUBSTRATE_FIXTURE")
	if path == "" {
		t.Skip("optional pinned retained capture not supplied")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	const digest = "sha256:c2fe8b0131bc38a3c916410ed68b3361c01d553d00dd70bc3d131c76f835eb25"
	if len(raw) != 84977400 || fmt.Sprintf("sha256:%x", sha256.Sum256(raw)) != digest {
		t.Fatal("retained fixture identity mismatch")
	}
	ctx := context.Background()
	seal, err := OpenMixedSeal(ctx, raw, digest)
	if err != nil {
		t.Fatal(err)
	}
	if seal.Digest() != digest {
		t.Fatal("seal digest drift")
	}
	grouping, err := GroupRetainedWorkspaceMixedForVersion(ctx, seal, RetainedWorkspaceGroupingVersionV2)
	if err != nil {
		t.Fatal(err)
	}
	d := grouping.Document()
	if d.Authority != 0 || d.Accepted || d.Status != "PROVISIONAL" || d.Completeness != "UNKNOWN" || d.Absence != "PROHIBITED" || d.PolicyStatus != "CANDIDATE_UNQUALIFIED" {
		t.Fatalf("claim ceiling drift: status=%s authority=%d accepted=%v completeness=%s absence=%s policy=%s", d.Status, d.Authority, d.Accepted, d.Completeness, d.Absence, d.PolicyStatus)
	}
	if len(d.Input.Roots) != 8 {
		t.Fatalf("pinned root count: %d", len(d.Input.Roots))
	}
	if _, err := SelectedRootCorrespondence(ctx, seal, grouping); err != nil {
		t.Fatal(err)
	}
}

func TestRetainedSubstrateOpeningGuards(t *testing.T) {
	if _, err := OpenMixedSeal(nil, nil, ""); err == nil {
		t.Fatal("nil context accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := OpenMixedSeal(ctx, nil, ""); err != context.Canceled {
		t.Fatalf("cancellation: %v", err)
	}
	raw := []byte("{}\n")
	if _, err := OpenMixedSeal(context.Background(), raw, "wrong"); err == nil {
		t.Fatal("invalid digest accepted")
	}
	digest := fmt.Sprintf("sha256:%x", sha256.Sum256(raw))
	if _, err := OpenMixedSeal(context.Background(), raw, digest); err == nil {
		t.Fatal("digest-valid incomplete carrier accepted")
	}
}
