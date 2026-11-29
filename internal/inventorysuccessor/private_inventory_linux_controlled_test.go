//go:build darwin || linux

package inventorysuccessor

import (
	"context"
	"lsp-trace/internal/managedprocess"
	"lsp-trace/sessionruntime"
	"strings"
	"testing"
	"time"
)

func TestOrdinaryLinuxActualKernelCharge(t *testing.T) {
	now := time.Now()
	digest := "sha256:" + strings.Repeat("a", 64)
	b := PrivateDiscoveryBindingV2{Revision: "e1b9c3b13ace77cd015ebe0f6c4bfe63d970ba73", PlanIdentity: digest, DenominatorDigest: digest, MemberDigest: digest, RuntimeFingerprint: digest, PolicyDigest: digest, Workspace: "/controlled", Deadline: now.Add(time.Second), Limits: NewInventoryNativeProfileV1().Limits}
	base, e := privateDiscoveryChargeV2(b, now)
	if e != nil {
		t.Fatal(e)
	}
	q, ok := managedprocess.QuoteOrdinaryLinuxV1(managedprocess.OrdinaryLinuxPolicyRequestV1{Version: managedprocess.OrdinaryLinuxPolicyV1, Backend: managedprocess.OrdinaryLinuxBackendV1, Target: managedprocess.OrdinaryLinuxQualifiedTargetV1, ExportAttempts: 1, Input: managedprocess.OrdinaryLinuxInputV1{IdentityPasses: 2}})
	if !ok {
		t.Fatal("quote")
	}
	b.OrdinaryLinuxPolicy = q
	actual, e := privateDiscoveryChargeV2(b, now)
	if e != nil {
		t.Fatal(e)
	}
	expected := [14]uint64{q.H, 0, 0, 0, 0, 0, 0, 32*q.H + q.CensusWork, 0, q.Entries, 0, q.CensusResponse, q.CensusWire, 65536}
	av, bv := actual.vector(), base.vector()
	for i, n := range expected {
		if av[i] != bv[i]+n {
			t.Fatal("backend not debited exactly once", i, av[i], bv[i], n)
		}
	}
}

// RetainedLinuxControlledForTest is linked only into this package's test binary.
// It substitutes a controlled io.Pipe runtime AFTER real Linux permit validation
// and kernel charging. No persisted grant/binding/result is fabricated or changed.
// The ephemeral execution binding uses the existing controlled legacy enclosure;
// this is explicitly NOT ordinary Linux backend admission or qualification.
func RetainedLinuxControlledForTest(t *testing.T, ctx context.Context, p InventoryNativePermitV1, c sessionruntime.PrivateDiscoveryConstruction, otherURI string) InventoryRetainedResultV1 {
	t.Helper()
	name := "A"
	if strings.HasSuffix(c.Members[0].URI, "/b.go") {
		name = "B"
	}
	pipe := newRetainedNativePipe(t, c.Members[0].URI, otherURI, name, true, true)
	c.NewStarter = func() (sessionruntime.Starter, error) {
		pipe.mu.Lock()
		pipe.starts++
		pipe.mu.Unlock()
		return discoveryKernelStarterV2{pipe}, nil
	}
	o, e := OpenInventoryFundedDiscoveryV1(ctx, p, c)
	if e != nil {
		t.Fatal("real Linux permit open/charge", e)
	}
	shadow := c
	shadow.OrdinaryLinuxPolicy = managedprocess.OrdinaryLinuxQuoteV1{}
	_, runtime := PrivateDiscoveryConstructionIdentityV2(shadow)
	o.state.operation.state.binding.OrdinaryLinuxPolicy = managedprocess.OrdinaryLinuxQuoteV1{}
	o.state.operation.state.binding.RuntimeFingerprint = runtime
	result, e := AcquireRetainedInventoryBatchV1(ctx, o, shadow)
	if e != nil {
		t.Fatal("controlled retention", e)
	}
	for _, f := range result.state.evidence.Families {
		if !f.Original.Valid() || f.ConversionUnavailable {
			t.Fatal("controlled original/conversion missing", f)
		}
	}
	pipe.mu.Lock()
	defer pipe.mu.Unlock()
	if pipe.starts != 1 {
		t.Fatal("controlled starts", pipe.starts)
	}
	counts := map[string]int{}
	for _, r := range pipe.requests {
		counts[r.Method]++
	}
	for _, method := range []string{"textDocument/definition", "textDocument/references", "textDocument/prepareCallHierarchy", "callHierarchy/incomingCalls", "callHierarchy/outgoingCalls"} {
		if counts[method] != 2 {
			t.Fatal("two functions not acquired", method, counts)
		}
	}
	return result
}
