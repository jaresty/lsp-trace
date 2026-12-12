package inventorysuccessor

import (
	"context"
	"encoding/json"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/sessionruntime"
	"sync"
)

// PartitionTraversalUsage is evidence of admissions, not a dispatch capability.
type PartitionTraversalUsage = partitionTraversalUsage
type traversalUsageKey struct{}

func RangeTraversalUsage(ctx context.Context) PartitionTraversalUsage {
	u, _ := ctx.Value(traversalUsageKey{}).(PartitionTraversalUsage)
	return u
}

type rangeBindingKey struct{}
type rangeBinding struct {
	ordinal                int
	run, plan, observation string
	owner                  sessionruntime.PrivateDiscoveryOwnedMethods
	membership             func() string
}

// The service selects the owner. Delay the prepaid identity encoding until
// admission needs it; a refused transfer never enumerates the frozen IDs.
func bindRangeTransfer(ctx context.Context, ordinal int, run, plan, obs string, owner sessionruntime.PrivateDiscoveryOwnedMethods) (context.Context, func() string, bool) {
	s, ok := owner.FolderSummary()
	if owner.HasFolderMixed() && !ok {
		return nil, nil, false
	}
	membership := sync.OnceValue(func() string {
		var leads []string
		for i := 0; i < s.Count(); i++ {
			leads = append(leads, PartitionLeadID(ordinal, s.ID(i)))
		}
		raw, _ := json.Marshal(leads)
		return cat.NativeDigestV3(raw)
	})
	return context.WithValue(ctx, rangeBindingKey{}, rangeBinding{ordinal, run, plan, obs, owner, membership}), membership, true
}

// RangeTransferMembership verifies the service binding without evaluating the
// digest. Only legacy direct empty captures have no source owner to bind.
func RangeTransferMembership(ctx context.Context, ordinal int, run, plan, obs string, owner sessionruntime.PrivateDiscoveryOwnedMethods) (func() string, bool) {
	b, ok := ctx.Value(rangeBindingKey{}).(rangeBinding)
	if !ok {
		return nil, !owner.HasFolderMixed()
	}
	if b.ordinal != ordinal || b.run != run || b.plan != plan || b.observation != obs || b.owner != owner {
		return nil, false
	}
	return b.membership, true
}
