//go:build darwin && lsp_trace_controlled_describe_fixture

package inventorysuccessor

import (
	"context"
	"lsp-trace/sessionruntime"
)

// ControlledRangeTransfer delivers a fresh wire-fixture owner through the same
// binding constructor as the service. Not included in ordinary builds.
func ControlledRangeTransfer(ctx context.Context, ordinal int, run, plan, obs string, owner sessionruntime.PrivateDiscoveryOwnedMethods, transfer RangeCaptureFunc) (RangeCapture, bool, error) {
	ctx, membership, ok := bindRangeTransfer(ctx, ordinal, run, plan, obs, owner)
	if !ok {
		return RangeCapture{}, false, ErrDiscoveryProvenance
	}
	// Report whether this transfer evaluated membership, not whether it
	// could have done so. This observation exists only in the test build.
	b := ctx.Value(rangeBindingKey{}).(rangeBinding)
	evaluated := false
	b.membership = func() string { evaluated = true; return membership() }
	result, err := transfer(context.WithValue(ctx, rangeBindingKey{}, b), ordinal, run, plan, obs, owner)
	return result, evaluated, err
}
