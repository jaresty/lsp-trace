//go:build darwin || linux

package applicationinventory

import (
	"context"

	is "lsp-trace/internal/inventorysuccessor"
)

// A lifetime tuple is not evidence. Both platforms verify the same retained
// binding in addition to the caller's independent history and owner checks.
func (s DurableStore) verifyUntimedHandoffBinding(ctx context.Context, h durableInventoryHead, producer string) bool {
	if ctx == nil || ctx.Err() != nil || h.TerminalHandoff == nil || h.Enumeration == nil {
		return false
	}
	return is.VerifyDescribeHandoffBinding(ctx, s.Root, *h.TerminalHandoff, h.RunID, "sha256:"+h.Enumeration.Last, producer)
}
