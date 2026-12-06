//go:build darwin || linux

package applicationinventory

import (
	"context"
	"fmt"
	is "lsp-trace/internal/inventorysuccessor"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
	"reflect"
	"time"
)

func retainedBatchFunding(h durableInventoryHead, c OwnedInventoryConfig) (InventoryOperationBudget, [14]uint64, error) {
	if h.Acquisition != nil && h.Acquisition.Batches >= c.AcquisitionLimits.MaxOperations {
		b := InventoryOperationBudget{Operation: "acquire-retain", Currency: "BATCH_OPERATIONS", Required: 1, Remaining: 0, Shortfall: 1}
		return b, [14]uint64{}, &InventoryBudgetShortfall{Budget: b}
	}
	q, v, ok := is.InventoryRetainedBatchQuoteForPolicyV3(c.AcquisitionLimits.MaxQueriesPerOperation, c.LinuxPolicy)
	if !ok {
		return InventoryOperationBudget{}, v, ErrDurableInventory
	}
	if h.Acquisition != nil {
		a := h.Acquisition
		hq, hv, valid := is.InventoryRetainedHistoryQuoteForPolicyV3(a.Retained+a.Inspections, a.HistoryBytes, a.HistoryObjects, c.LinuxPolicy)
		if !valid || hq > ^uint64(0)-q {
			return InventoryOperationBudget{}, v, ErrDurableInventory
		}
		q += hq
		for i, n := range hv {
			if n > ^uint64(0)-v[i] {
				return InventoryOperationBudget{}, v, ErrDurableInventory
			}
			v[i] += n
		}
	}
	budget, ok := quoteInventoryOperation("acquire-retain", "H_LOGICAL_BYTES", h.acquisitionUsed(), h.Limit, q)
	if !ok {
		return budget, v, ErrDurableInventory
	}
	if e := budget.requireFunding(); e != nil {
		return budget, v, e
	}
	spent, valid := retainedLinuxSpent(h)
	if !valid {
		return budget, v, ErrDurableInventory
	}
	for i, n := range v {
		b, ok := quoteInventoryOperation("acquire-retain", fmt.Sprintf("NATIVE_VECTOR_%02d", i), spent[i], c.AcquisitionLimits.Vector[i], n)
		if !ok {
			return budget, v, ErrDurableInventory
		}
		if e := b.requireFunding(); e != nil {
			return budget, v, e
		}
	}
	return budget, v, nil
}

func (s DurableStore) retainedBatchAt(ctx context.Context, h durableInventoryHead, raw []byte, expected string) (InventoryNativeBatchV1, error) {
	bad := func() (InventoryNativeBatchV1, error) { return InventoryNativeBatchV1{}, ErrDurableInventory }
	if cat.NativeDigestV3(raw) != expected || h.Native != nil || h.Status == "INSPECTING" || h.Status == "CLAIMED" || (h.Phase != "ReadyForAcquisition" && h.Phase != "RetainedAcquisition") {
		return bad()
	}
	c, e := s.ownedConfig(h)
	if e != nil || c.AcquisitionLimits == nil {
		return bad()
	}
	// Preview only: never read the retained prefix before its variable quote
	// has been committed. The independent permit consumer validates history.
	funding, _, e := retainedBatchFunding(h, c)
	if e != nil {
		return InventoryNativeBatchV1{}, e
	}
	start := InventoryAcquisitionCursor{Family: "SYMBOLS"}
	ordinal := uint64(0)
	if h.Acquisition != nil {
		if h.Acquisition.Slot != nil || h.Acquisition.Done {
			return bad()
		}
		start = h.Acquisition.Next
		ordinal = h.Acquisition.Batches
	}
	if ordinal >= c.AcquisitionLimits.MaxOperations {
		return bad()
	}
	si, mi, m, found, e := is.VerifyRetainedEnumerationMemberV1(ctx, s.Root, h.RunID, raw, start.Segment, start.Member)
	if e != nil || !found {
		return bad()
	}
	_ = si
	_ = mi
	status, e := s.inspectEnumeration(ctx, h)
	if e != nil {
		return bad()
	}
	batch := InventoryNativeBatchV1{RunID: h.RunID, Head: expected, Workspace: c.Scope, PlanIdentity: cat.NativeDigestV3([]byte("inventory-retained-plan.v1/" + h.RunID + "/" + h.Enumeration.Last)), DenominatorDigest: "sha256:" + h.Enumeration.Last, Policy: h.Enumeration.Policy + "/" + h.State.ID, Ordinal: int(ordinal), Members: []sessionruntime.PrivateDiscoveryMember{m}, Counts: status.Counts, UnknownRemainder: status.UnknownRemainder, Retained: true, MaxQueries: c.AcquisitionLimits.MaxQueriesPerOperation}
	batch.Provider = c.AcquisitionLimits.Provider
	if len(c.AcquisitionLimits.LanguageRoutes) > 0 {
		provider, disposition := frozenProvider(c.AcquisitionLimits.LanguageRoutes, m.LanguageID)
		if status.RouteDisposition != "MATCHED" || disposition != "MATCHED" {
			return bad()
		}
		batch.Provider = provider
	}
	batch.AcquisitionBudget = funding
	return batch, nil
}

func (s DurableStore) reserveRetainedNative(ctx context.Context, h durableInventoryHead, old []byte, expected string, construction sessionruntime.PrivateDiscoveryConstruction) (is.InventoryNativePermitV1, error) {
	bad := func() (is.InventoryNativePermitV1, error) { return is.InventoryNativePermitV1{}, ErrDurableInventory }
	batch, e := s.retainedBatchAt(ctx, h, old, expected)
	if e != nil {
		return is.InventoryNativePermitV1{}, e
	}
	c, e := s.ownedConfig(h)
	if e != nil {
		return bad()
	}
	budget, allocation, e := retainedBatchFunding(h, c)
	if e != nil {
		return is.InventoryNativePermitV1{}, e
	}
	members, runtime := is.PrivateDiscoveryConstructionIdentityV2(construction)
	profile := is.NewInventoryNativeProfileV1()
	if !reflect.DeepEqual(construction.Members, batch.Members) || construction.Start.Profile.Workspace().String() != batch.Workspace || construction.Limits != profile.Limits || !construction.CaptureOwnedMethods || construction.CaptureCallDirections != sessionruntime.PrivateCallsIncoming|sessionruntime.PrivateCallsOutgoing || members == "" || runtime == "" || !time.Now().Before(construction.Deadline) || time.Until(construction.Deadline) > 15*time.Second || construction.Start.Deadline.After(construction.Deadline) {
		return bad()
	}
	a := InventoryRetainedAcquisition{Denominator: batch.DenominatorDigest, Next: InventoryAcquisitionCursor{Family: "SYMBOLS"}, BatchQueries: batch.MaxQueries}
	if h.Acquisition != nil {
		a = *h.Acquisition
	}
	si, mi, _, found, e := is.VerifyRetainedEnumerationMemberV1(ctx, s.Root, h.RunID, old, a.Next.Segment, a.Next.Member)
	if e != nil || !found {
		return bad()
	}
	a.Next = InventoryAcquisitionCursor{Segment: si, Member: mi, Family: "SYMBOLS", Ordinal: a.Next.Ordinal}
	a.Slot = &InventoryAcquisitionSlot{Cursor: a.Next, ParentHead: expected, Denominator: a.Denominator, URI: batch.Members[0].URI, Disposition: "CLAIMED"}
	a.BatchQueries = batch.MaxQueries
	hq, hv, ok := is.InventoryRetainedHistoryQuoteForPolicyV3(a.Retained+a.Inspections, a.HistoryBytes, a.HistoryObjects, c.LinuxPolicy)
	if !ok || hq > ^uint64(0)-a.HistoryH {
		return bad()
	}
	a.HistoryH += hq
	for i, n := range hv {
		if n > ^uint64(0)-a.HistoryVector[i] {
			return bad()
		}
		a.HistoryVector[i] += n
	}
	a.Batches++
	for i, n := range allocation {
		a.Charged[i] += n
	}
	binding := is.PrivateDiscoveryBindingV2{Revision: "e1b9c3b13ace77cd015ebe0f6c4bfe63d970ba73", PlanIdentity: batch.PlanIdentity, DenominatorDigest: batch.DenominatorDigest, MemberDigest: members, Workspace: batch.Workspace, RuntimeFingerprint: runtime, Ordinal: batch.Ordinal, Deadline: construction.Deadline, Limits: construction.Limits}
	h.Native = &is.InventoryNativeClaimV1{Schema: "lsp-trace.inventory-native-claim.v3", RunID: h.RunID, ParentHead: expected, ChildNamespace: is.InventoryNamespaceV1("native", h.RunID, batch.Ordinal), Policy: batch.Policy, Ordinal: batch.Ordinal, Binding: binding, Members: append([]sessionruntime.PrivateDiscoveryMember(nil), batch.Members...), Profile: profile, Allocated: profile.Allocation, Outcome: "CLAIMED"}
	h.Acquisition = &a
	h.Phase, h.Status = "RetainedAcquisition", "CLAIMED"
	h.Deadline = construction.Deadline.UnixNano()
	h.TaskID, e = newDurableID()
	if e != nil {
		return bad()
	}
	h.Used += budget.Required
	h.Work = h.Used * 32
	h.Packets++
	if !h.completionValid() {
		return bad()
	}
	raw, e := encodeInventoryHead(h)
	if e != nil || len(raw) > inventoryHeadLimit(h) {
		return bad()
	}
	proof, e := publication.CommitBoundFile(ctx, s.Root, inventoryHeadName(h.RunID), old, raw)
	if e != nil {
		return is.InventoryNativePermitV1{}, e
	}
	return is.InventoryNativePermitFromCommitV1(ctx, proof)
}
