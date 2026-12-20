package inventorysuccessor

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"lsp-trace/sessionruntime"
)

func TestDiscoveryUntimedReadyKernel(t *testing.T) {
	root := readyTestRoot(t)
	b, c, attempt := prototypeInputs(t, root.Path())
	b.Deadline, c.Deadline, c.Start.Deadline = time.Time{}, time.Time{}, time.Time{}
	b.MemberDigest, b.RuntimeFingerprint = PrivateDiscoveryConstructionIdentityV2(c)
	op, err := provisionLocalFolder(context.Background(), root, b, attempt, false, nil)
	if err != nil {
		t.Fatalf("UNTIMED_READY_KERNEL: %v", err)
	}
	if op.state == nil || op.state.firstPending != nil {
		t.Fatal("did not use common ready/reserve kernel")
	}
	if _, err := op.state.owner.k.reopen(context.Background(), op.state.owner.job, op.state.owner.limits); err != nil {
		t.Fatal("readback", err)
	}
}

func TestFirstPendingUntimedLifetime(t *testing.T) {
	ctx := context.Background()
	root := readyTestRoot(t)
	b, c, attempt := prototypeInputs(t, root.Path())
	b.Deadline, c.Deadline, c.Start.Deadline = time.Time{}, time.Time{}, time.Time{}
	b.MemberDigest, b.RuntimeFingerprint = PrivateDiscoveryConstructionIdentityV2(c)
	op, err := provisionLocalFolder(ctx, root, b, attempt, true, nil)
	if err != nil {
		t.Fatalf("UNTIMED_GRANT: %v", err)
	}
	p := op.state.firstPending
	if !verifyPartitionGrant(p.grant) {
		t.Fatal("untimed grant readback rejected")
	}
	var g partitionOriginalGrant
	if err := json.Unmarshal(p.grant, &g); err != nil {
		t.Fatal(err)
	}
	var a authorizationV2
	if parseV2(g.Authorization, &a) != nil || a.Expires != 0 || a.MaxWindowNS != 0 || g.Tranche.ActiveNS != 0 {
		t.Fatal("timer metadata retained")
	}
	// Advance the charge validator's existing clock input past both old windows.
	later, err := privateDiscoveryChargeV2(g.Binding, time.Unix(0, g.At).Add(181*time.Second))
	if err != nil || later != g.Tranche {
		t.Fatal("elapsed time changed untimed admission", err)
	}
	g.Binding.MemberDigest = hashLabelV2("foreign")
	tampered, _ := json.Marshal(g)
	if verifyPartitionGrant(tampered) {
		t.Fatal("binding tamper accepted")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	starts := 0
	c.NewStarter = func() (sessionruntime.Starter, error) { starts++; return nil, errors.New("must not start") }
	if op.Execute(canceled, c, func(context.Context, *sessionruntime.PrivateDiscoverySession) error { return nil }) == nil {
		t.Fatal("postclaim cancellation accepted")
	}
	if op.Execute(ctx, c, func(context.Context, *sessionruntime.PrivateDiscoverySession) error { return nil }) == nil || starts != 0 {
		t.Fatal("spent operation replayed")
	}
	if op.Complete(canceled) == nil || op.CompletionEvidence().record != nil {
		t.Fatal("canceled completion fabricated")
	}
	if _, err := provisionLocalFolder(ctx, root, b, attempt, true, nil); err == nil {
		t.Fatal("claimed namespace replayed")
	}
}
