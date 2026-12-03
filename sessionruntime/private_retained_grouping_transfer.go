package sessionruntime

import (
	"context"
	"sync/atomic"
)

// RetainedGroupingTransfer cannot be reconstructed from a stored original. It
// moves the remaining use of one successfully retained D/R slot to the caller.
// Creating the transfer performs retention only; redemption needs its own grant.
type RetainedGroupingTransfer struct{ s *retainedGroupingTransfer }
type retainedGroupingTransfer struct {
	methods PrivateDiscoveryOwnedMethods
	index   int
	used    atomic.Bool
}

func (o PrivateDiscoveryOwnedMethods) TransferRetainedGrouping(ctx context.Context, index int, retain func([]byte, OwnedMethodPair) error) (RetainedGroupingTransfer, error) {
	q, ok := o.GroupingQuery(index)
	if !ok || q.ObservedEmpty || (q.Method != "textDocument/references" && q.Method != "textDocument/definition") {
		return RetainedGroupingTransfer{}, ErrPrivateGroupingOwned
	}
	if err := o.ConsumeRetainedMethodV1(ctx, index, retain); err != nil {
		return RetainedGroupingTransfer{}, err
	}
	return RetainedGroupingTransfer{&retainedGroupingTransfer{methods: o, index: index}}, nil
}

func (t RetainedGroupingTransfer) Consume(ctx context.Context, occurrence, revision, privacy string, group func(PrivateGroupingOwnedView) error) (PrivateGroupingSourceEvidence, error) {
	s := t.s
	if s == nil || !s.used.CompareAndSwap(false, true) {
		return PrivateGroupingSourceEvidence{}, ErrPrivateGroupingOwned
	}
	return s.methods.consumeGroupingMethods(ctx, []int{s.index}, occurrence, revision, privacy, group, s)
}
