package inventorysuccessor

import (
	"testing"
	"time"
)

func TestPreparedDescribeUntimedLifetime(t *testing.T) {
	h := preparedDescribeHandoff{Grant: reservedFolderController{Job: jobV2{
		Application:      hashLabelV2(partitionHandoffDomain + "census"),
		Scope:            hashLabelV2(partitionHandoffDomain + "one-existing-controller"),
		SemanticPolicies: []string{hashLabelV2(partitionHandoffDomain + preparedDescribeUntimedPolicy)},
	}}}
	idx := PreparedIndex{OperationOnly: true}
	if !preparedDescribeLifetimeValid(h, idx, 0) {
		t.Fatal("absent lifetime rejected")
	}
	for name, mutate := range map[string]func(*preparedDescribeHandoff, *PreparedIndex, *int64){
		"operation":    func(h *preparedDescribeHandoff, _ *PreparedIndex, _ *int64) { h.OperationEnd = 1 },
		"capture":      func(h *preparedDescribeHandoff, i *PreparedIndex, _ *int64) { h.CaptureExpiry = 1; i.Deadline = 1 },
		"grant":        func(h *preparedDescribeHandoff, _ *PreparedIndex, _ *int64) { h.Grant.Expires = 1 },
		"active":       func(h *preparedDescribeHandoff, _ *PreparedIndex, _ *int64) { h.Grant.Charge.ActiveNS = 1 },
		"child-active": func(h *preparedDescribeHandoff, _ *PreparedIndex, _ *int64) { h.Grant.Child[8] = 1 },
		"task":         func(h *preparedDescribeHandoff, _ *PreparedIndex, _ *int64) { h.TaskExpiry = 1 },
		"initial":      func(_ *preparedDescribeHandoff, i *PreparedIndex, _ *int64) { i.InitialClaimDeadline = 1 },
		"window":       func(_ *preparedDescribeHandoff, i *PreparedIndex, _ *int64) { i.OperationWindow = time.Second },
		"mode":         func(_ *preparedDescribeHandoff, i *PreparedIndex, _ *int64) { i.OperationOnly = false },
		"marker":       func(_ *preparedDescribeHandoff, _ *PreparedIndex, e *int64) { *e = PreparedDescribeUntimedEnd },
		"policy":       func(h *preparedDescribeHandoff, _ *PreparedIndex, _ *int64) { h.Grant.Job.SemanticPolicies = nil },
	} {
		t.Run(name, func(t *testing.T) {
			c, i, e := h, idx, int64(0)
			mutate(&c, &i, &e)
			if preparedDescribeLifetimeValid(c, i, e) {
				t.Fatal("mixed lifetime accepted")
			}
		})
	}
	// Historical sealed objects retain their representation; zero cannot renew them.
	historical := h
	historical.OperationEnd = 100
	historical.Grant.Expires = 100
	if !preparedDescribeLifetimeValid(historical, idx, PreparedDescribeUntimedEnd) || preparedDescribeLifetimeValid(historical, idx, 0) {
		t.Fatal("historical representation changed")
	}
}

func TestPreparedDescribeUntimedControllerElapsed(t *testing.T) {
	root := readyTestRoot(t)
	b, c, attempt := prototypeInputs(t, root.Path())
	b.Deadline, c.Deadline, c.Start.Deadline = time.Time{}, time.Time{}, time.Time{}
	b.MemberDigest, b.RuntimeFingerprint = PrivateDiscoveryConstructionIdentityV2(c)
	// The same real READY/reserve kernel receives an observation 181 seconds
	// later: no active-time or expiry field supplies a veto.
	op, err := provisionLocalFolder(t.Context(), root, b, attempt, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := op.state
	later := time.Now().Add(181 * time.Second).UnixNano()
	observed, err := s.owner.k.observe(t.Context(), s.owner.job, s.head, s.attempt, "OBSERVED", later, s.owner.limits)
	if err != nil {
		t.Fatal("elapsed observation", err)
	}
	reopened, err := s.owner.k.reopen(t.Context(), s.owner.job, s.owner.limits)
	if err != nil || reopened.Identity != observed.Identity || reopened.Charged.ActiveNS != 0 {
		t.Fatal("elapsed readback", err)
	}
}
