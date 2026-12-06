//go:build darwin || linux

package applicationinventory

import (
	"context"
	"fmt"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/managedprocess"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/scopejob"
	"lsp-trace/sessionruntime"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// RetainedLinuxAcquisitionConfig fixes caller capacities, not a prepaid promise
// of every future acquisition/inspection. Creation funds enumeration; every
// preparation, native batch/history read and inspection commits its own checked
// aggregate debit. Insufficient later capacity stays inspectable and spent.
func RetainedLinuxAcquisitionConfig(c scopejob.Config, h uint64, limits InventoryAcquisitionLimits, policy is.InventoryLinuxConfigV1) (OwnedInventoryConfig, error) {
	base, e := RetainedAcquisitionConfig(c, h, limits)
	if e != nil {
		return OwnedInventoryConfig{}, e
	}
	return WithRetainedLinuxPolicy(base, policy)
}

// WithRetainedLinuxPolicy validates the already versioned owner before selecting Linux preparation.
func WithRetainedLinuxPolicy(base OwnedInventoryConfig, policy is.InventoryLinuxConfigV1) (OwnedInventoryConfig, error) {
	if !retainedAcquisitionConfigValid(base) || !policy.Valid() {
		return OwnedInventoryConfig{}, ErrDurableInventory
	}
	base.Schema = is.InventoryLinuxConfigVersionV1
	base.LinuxPolicy = &policy
	if !retainedLinuxConfigValid(base) {
		return OwnedInventoryConfig{}, ErrDurableInventory
	}
	return base, nil
}
func retainedLinuxConfigValid(c OwnedInventoryConfig) bool {
	if c.Schema != is.InventoryLinuxConfigVersionV1 || c.LinuxPolicy == nil || !c.LinuxPolicy.Valid() || c.AcquisitionLimits == nil || c.AcquisitionLimits.FirstFolder {
		return false
	}
	v, ok := is.InventoryLinuxPreparationVectorV1(c.LinuxPolicy.PreparationH)
	if !ok || c.ResourcePolicy != splitFundingPolicy && c.LinuxPolicy.PreparationH > c.BudgetBytes {
		return false
	}
	for i, n := range v {
		if n > c.AcquisitionLimits.Vector[i] {
			return false
		}
	}
	c.Schema = retainedAcquisitionConfigVersion
	c.LinuxPolicy = nil
	return retainedAcquisitionConfigValid(c)
}
func retainedLinuxHeadValid(h durableInventoryHead) bool {
	if h.Schema != is.InventoryLinuxHeadVersionV1 || h.Enumeration != nil && (h.Enumeration.Policy == operationFundingPolicy || h.Enumeration.Policy == splitFundingPolicy) && (h.acquisitionUsed() > h.Limit || h.Limit > 1<<40 || h.Work != 32*h.Used) {
		return false
	}
	if h.Phase == "Creating" {
		return h.Linux == nil && ownedCreationValid(h)
	}
	base := h
	base.Schema = retainedAcquisitionHeadVersion
	base.Linux = nil
	if h.Linux == nil {
		return retainedAcquisitionHeadValid(base)
	}
	l := h.Linux
	r := l.Preparation
	extra, packets, _, ok := is.InventoryLinuxTotalsV1(l)
	if !ok || extra > h.Used || packets > h.Packets || r.Schema != "lsp-trace.inventory-linux-preparation.v1" || !inventoryAcquisitionDigest(r.ParentHead) || r.ConfigID != h.State.ID || !validDurableID(r.Nonce) || r.H < is.InventoryLinuxPreparationControlH || r.Deadline <= 0 {
		return false
	}
	v, ok := is.InventoryLinuxPreparationVectorV1(r.H)
	if !ok || v != r.Vector {
		return false
	}
	batches := uint64(0)
	if h.Acquisition != nil {
		batches = h.Acquisition.Batches
	}
	if r.Stage == "CLAIMED" {
		if r.Source != (publication.StoredObject{}) || r.MemberDigest != "" || r.RuntimeFingerprint != "" || r.Quote != (managedprocess.OrdinaryLinuxQuoteV1{}) {
			return false
		}
	} else {
		q, ok := managedprocess.QuoteOrdinaryLinuxV1(r.Quote.Request)
		if !ok || q != r.Quote || !r.Source.Valid() || r.Source.Bytes > 16384 || !inventoryAcquisitionDigest(r.MemberDigest) || !inventoryAcquisitionDigest(r.RuntimeFingerprint) {
			return false
		}
	}
	if r.Stage != "NATIVE" {
		if l.Preparations != batches+1 || h.Native != nil || h.Status != "CLAIMED" || h.TaskID != r.Nonce || h.Deadline != r.Deadline {
			return false
		}
		base.Status = "READY"
		if h.Acquisition != nil {
			base.Status = "PARTIAL"
		}
		base.TaskID = ""
		base.Deadline = 0
	} else {
		if l.Preparations != batches || l.NativeH < r.Quote.H {
			return false
		}
		if h.Native != nil {
			n := *h.Native
			if !n.Valid() || n.Schema != is.InventoryLinuxClaimVersionV1 || n.Binding.OrdinaryLinuxPolicy != r.Quote || n.Binding.MemberDigest != r.MemberDigest || n.Binding.RuntimeFingerprint != r.RuntimeFingerprint || n.Binding.Deadline.UnixNano() != r.Deadline || h.TaskID != r.Nonce {
				return false
			}
			n.Schema = "lsp-trace.inventory-native-claim.v3"
			n.Binding.OrdinaryLinuxPolicy = managedprocess.OrdinaryLinuxQuoteV1{}
			n.Profile = is.NewInventoryNativeProfileV1()
			n.Allocated = n.Profile.Allocation
			base.Native = &n
		}
	}
	base.Used -= extra
	base.Work = 32 * base.Used
	base.Packets -= packets
	if l.OriginalRetention == is.InventoryOriginalRetentionPolicyV3 {
		var valid bool
		base, valid = retainedOriginalV3LegacyShape(base)
		if !valid {
			return false
		}
	}
	return retainedAcquisitionHeadValid(base)
}

// All Linux operations use this cumulative balance, never just the latest receipt.
func retainedLinuxSpent(h durableInventoryHead) ([14]uint64, bool) {
	var spent [14]uint64
	if h.Acquisition != nil {
		spent = h.Acquisition.Charged
	}
	if m := h.MixedAdmission; m != nil {
		_, v, ok := m.Charges()
		if !ok {
			return spent, false
		}
		for i, n := range v {
			if n > ^uint64(0)-spent[i] {
				return spent, false
			}
			spent[i] += n
		}
	}
	_, _, extra, ok := is.InventoryLinuxTotalsV1(h.Linux)
	if !ok {
		return spent, false
	}
	for i, n := range extra {
		if n > ^uint64(0)-spent[i] {
			return spent, false
		}
		spent[i] += n
	}
	return spent, true
}
func retainedLinuxPreparationFunding(h durableInventoryHead, c OwnedInventoryConfig) (InventoryOperationBudget, [14]uint64, error) {
	var zero [14]uint64
	if c.LinuxPolicy == nil || c.AcquisitionLimits == nil {
		return InventoryOperationBudget{}, zero, ErrDurableInventory
	}
	if h.Acquisition != nil && h.Acquisition.Batches >= c.AcquisitionLimits.MaxOperations {
		b := InventoryOperationBudget{Operation: "prepare-linux", Currency: "BATCH_OPERATIONS", Required: 1, Shortfall: 1}
		return b, zero, &InventoryBudgetShortfall{Budget: b}
	}
	v, ok := is.InventoryLinuxPreparationVectorV1(c.LinuxPolicy.PreparationH)
	if !ok {
		return InventoryOperationBudget{}, zero, ErrDurableInventory
	}
	b, ok := quoteInventoryOperation("prepare-linux", "H_LOGICAL_BYTES", h.acquisitionUsed(), h.Limit, c.LinuxPolicy.PreparationH)
	if !ok {
		return b, v, ErrDurableInventory
	}
	if e := b.requireFunding(); e != nil {
		return b, v, e
	}
	spent, ok := retainedLinuxSpent(h)
	if !ok {
		return b, v, ErrDurableInventory
	}
	for i, n := range v {
		x, ok := quoteInventoryOperation("prepare-linux", nativeVectorName(i), spent[i], c.AcquisitionLimits.Vector[i], n)
		if !ok {
			return b, v, ErrDurableInventory
		}
		if e := x.requireFunding(); e != nil {
			return b, v, e
		}
	}
	return b, v, nil
}

func nativeVectorName(i int) string { return fmt.Sprintf("NATIVE_VECTOR_%02d", i) }

type LinuxPreparationOperation struct{ state *linuxPreparationOperation }
type linuxPreparationOperation struct {
	mu                 sync.Mutex
	prepared, reserved atomic.Bool
	store              DurableStore
	head               durableInventoryHead
	raw                []byte
	permit             is.InventoryLinuxPreparationPermitV1
	policy             is.InventoryLinuxConfigV1
	construction       sessionruntime.PrivateDiscoveryConstruction
}

func (s DurableStore) BeginLinuxPreparation(ctx context.Context, run, expected string, deadline time.Time) (LinuxPreparationOperation, error) {
	bad := func() (LinuxPreparationOperation, error) { return LinuxPreparationOperation{}, ErrDurableInventory }
	if ctx == nil || ctx.Err() != nil || !time.Now().Before(deadline) || time.Until(deadline) > 15*time.Second {
		return bad()
	}
	h, old, e := s.headContext(ctx, run)
	if e != nil || h.Schema != is.InventoryLinuxHeadVersionV1 || h.Native != nil || cat.NativeDigestV3(old) != expected {
		return bad()
	}
	if h.Acquisition == nil {
		if h.Linux != nil || h.Phase != "ReadyForAcquisition" || h.Status != "READY" {
			return bad()
		}
	} else if h.Phase != "RetainedAcquisition" || h.Status != "PARTIAL" || h.Acquisition.Slot != nil || h.Acquisition.Inspection != nil || h.Acquisition.Done {
		return bad()
	}
	c, e := s.ownedConfig(h)
	if e != nil || c.LinuxPolicy == nil {
		return bad()
	}
	policy := *c.LinuxPolicy
	_, v, e := retainedLinuxPreparationFunding(h, c)
	if e != nil {
		return LinuxPreparationOperation{}, e
	}
	nonce, e := newDurableID()
	if e != nil {
		return bad()
	}
	r := &is.InventoryLinuxPreparationV1{Schema: "lsp-trace.inventory-linux-preparation.v1", ParentHead: expected, ConfigID: h.State.ID, Nonce: nonce, Stage: "CLAIMED", Deadline: deadline.UnixNano(), H: policy.PreparationH, Vector: v}
	l := is.InventoryLinuxStateV1{}
	if h.Linux != nil {
		l = *h.Linux
	}
	if policy.OriginalRetention == is.InventoryOriginalRetentionPolicyV3 {
		l.OriginalRetention = policy.OriginalRetention
	}
	l.Preparations++
	l.PreparationH += r.H
	l.Preparation = r
	h.Linux = &l
	h.Used += r.H
	h.Work = 32 * h.Used
	h.Packets++
	h.Status = "CLAIMED"
	h.TaskID = nonce
	h.Deadline = r.Deadline
	if !h.completionValid() {
		return bad()
	}
	raw, e := encodeInventoryHead(h)
	if e != nil || len(raw) > inventoryHeadLimit(h) {
		return bad()
	}
	proof, e := publication.CommitBoundFile(ctx, s.Root, inventoryHeadName(run), old, raw)
	if e != nil {
		return LinuxPreparationOperation{}, e
	}
	permit, e := is.InventoryLinuxPreparationFromCommitV1(ctx, proof)
	if e != nil {
		return LinuxPreparationOperation{}, e
	}
	return LinuxPreparationOperation{&linuxPreparationOperation{store: s, head: h, raw: raw, permit: permit, policy: policy}}, nil
}
func (op LinuxPreparationOperation) Prepare(ctx context.Context, c sessionruntime.PrivateDiscoveryConstruction, profileEnv []string, ambient func() []string) (sessionruntime.PrivateDiscoveryConstruction, error) {
	return op.PrepareConstructed(ctx, func(*managedprocess.OrdinaryLinuxPreparationV1) (sessionruntime.PrivateDiscoveryConstruction, []string, error) {
		return c, profileEnv, nil
	}, ambient)
}
func (op LinuxPreparationOperation) PrepareConstructed(ctx context.Context, construct func(*managedprocess.OrdinaryLinuxPreparationV1) (sessionruntime.PrivateDiscoveryConstruction, []string, error), ambient func() []string) (sessionruntime.PrivateDiscoveryConstruction, error) {
	bad := func() (sessionruntime.PrivateDiscoveryConstruction, error) {
		return sessionruntime.PrivateDiscoveryConstruction{}, ErrDurableInventory
	}
	if op.state == nil || !op.state.prepared.CompareAndSwap(false, true) {
		return bad()
	}
	s := op.state
	s.mu.Lock()
	defer s.mu.Unlock()
	c, m, rt, e := s.permit.PrepareConstructed(ctx, construct, ambient)
	if e != nil {
		return bad()
	}
	source, e := publication.StoreObject(s.store.Root, "inventory-linux-preparation-", s.raw)
	if e != nil {
		return bad()
	}
	h := s.head
	l := *h.Linux
	r := *l.Preparation
	r.Stage = "PREPARED"
	r.Source = source
	r.MemberDigest = m
	r.RuntimeFingerprint = rt
	r.Quote = c.OrdinaryLinuxPolicy
	l.Preparation = &r
	h.Linux = &l
	h.Packets++
	raw, e := s.store.change(ctx, s.raw, h)
	if e != nil {
		return bad()
	}
	s.head, s.raw, s.construction = h, raw, c
	return c, nil
}

// Shared by actual reservation and exact-boundary tests. Legacy batch/history
// allocations remain separate; the aggregate includes ALL prior Linux spending.
func retainedLinuxNativeFunding(h durableInventoryHead, c OwnedInventoryConfig) (InventoryOperationBudget, [14]uint64, [14]uint64, error) {
	var zero [14]uint64
	if h.Linux == nil || h.Linux.Preparation == nil {
		return InventoryOperationBudget{}, zero, zero, ErrDurableInventory
	}
	base, allocation, e := retainedBatchFunding(h, c)
	if e != nil {
		return base, allocation, zero, e
	}
	q := h.Linux.Preparation.Quote
	v, ok := is.InventoryLinuxBackendVectorV1(q)
	if !ok {
		return base, allocation, v, ErrDurableInventory
	}
	budget, ok := quoteInventoryOperation("acquire-linux", "H_LOGICAL_BYTES", h.acquisitionUsed(), h.Limit, base.Required, q.H)
	if !ok {
		return budget, allocation, v, ErrDurableInventory
	}
	if e = budget.requireFunding(); e != nil {
		return budget, allocation, v, e
	}
	spent, ok := retainedLinuxSpent(h)
	if !ok {
		return budget, allocation, v, ErrDurableInventory
	}
	for i, n := range allocation {
		x, ok := quoteInventoryOperation("acquire-linux", nativeVectorName(i), spent[i], c.AcquisitionLimits.Vector[i], n, v[i])
		if !ok {
			return budget, allocation, v, ErrDurableInventory
		}
		if e = x.requireFunding(); e != nil {
			return budget, allocation, v, e
		}
	}
	return budget, allocation, v, nil
}
func (op LinuxPreparationOperation) ReserveNative(ctx context.Context) (is.InventoryNativePermitV1, sessionruntime.PrivateDiscoveryConstruction, error) {
	proof, c, e := op.reserveNativeClaim(ctx)
	if e != nil {
		return is.InventoryNativePermitV1{}, c, e
	}
	permit, e := is.InventoryLinuxNativePermitFromCommitV1(ctx, proof, op.state.permit)
	return permit, c, e
}

// Private owner seam: returns a one-use committed claim, not native authority.
// The public operation immediately submits it to the independent permit issuer.
func (op LinuxPreparationOperation) reserveNativeClaim(ctx context.Context) (publication.BoundFileCommit, sessionruntime.PrivateDiscoveryConstruction, error) {
	bad := func() (publication.BoundFileCommit, sessionruntime.PrivateDiscoveryConstruction, error) {
		return publication.BoundFileCommit{}, sessionruntime.PrivateDiscoveryConstruction{}, ErrDurableInventory
	}
	if op.state == nil || !op.state.prepared.Load() || !op.state.reserved.CompareAndSwap(false, true) {
		return bad()
	}
	s := op.state
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx == nil || ctx.Err() != nil {
		return bad()
	}
	h, old, e := s.store.headContext(ctx, s.head.RunID)
	if e != nil || cat.NativeDigestV3(old) != cat.NativeDigestV3(s.raw) || h.Linux == nil || h.Linux.Preparation.Stage != "PREPARED" || !time.Now().Before(time.Unix(0, h.Deadline)) {
		return bad()
	}
	c := s.construction
	r := h.Linux.Preparation
	m, rt := is.PrivateDiscoveryConstructionIdentityV2(c)
	if m != r.MemberDigest || rt != r.RuntimeFingerprint || c.OrdinaryLinuxPolicy != r.Quote {
		return bad()
	}
	config, e := s.store.ownedConfig(h)
	if e != nil || config.LinuxPolicy == nil || *config.LinuxPolicy != s.policy {
		return bad()
	}
	budget, allocation, v, e := retainedLinuxNativeFunding(h, config)
	if e != nil {
		return publication.BoundFileCommit{}, c, e
	}
	a := InventoryRetainedAcquisition{Denominator: "sha256:" + h.Enumeration.Last, Next: InventoryAcquisitionCursor{Family: "SYMBOLS"}, BatchQueries: config.AcquisitionLimits.MaxQueriesPerOperation}
	if h.Acquisition != nil {
		a = *h.Acquisition
	}
	si, mi, member, found, e := is.VerifyRetainedEnumerationMemberV1(ctx, s.store.Root, h.RunID, old, a.Next.Segment, a.Next.Member)
	profile, ok := is.NewInventoryNativeLinuxProfileV1(r.Quote)
	if e != nil || !found || !ok || !reflect.DeepEqual(c.Members, []sessionruntime.PrivateDiscoveryMember{member}) || c.Limits != profile.Limits || !c.CaptureOwnedMethods || c.CaptureCallDirections != sessionruntime.PrivateCallsIncoming|sessionruntime.PrivateCallsOutgoing || c.Start.Profile.Workspace().String() != config.Scope {
		return bad()
	}
	hq, hv, ok := is.InventoryRetainedHistoryQuoteForPolicyV3(a.Retained+a.Inspections, a.HistoryBytes, a.HistoryObjects, config.LinuxPolicy)
	if !ok {
		return bad()
	}
	a.HistoryH += hq
	for i, n := range hv {
		a.HistoryVector[i] += n
	}
	for i, n := range allocation {
		a.Charged[i] += n
	}
	expected := cat.NativeDigestV3(old)
	index := int(a.Batches)
	a.Next = InventoryAcquisitionCursor{Segment: si, Member: mi, Family: "SYMBOLS", Ordinal: a.Next.Ordinal}
	a.Slot = &InventoryAcquisitionSlot{Cursor: a.Next, ParentHead: expected, Denominator: a.Denominator, URI: member.URI, Disposition: "CLAIMED"}
	a.Batches++
	h.Acquisition = &a
	binding := is.PrivateDiscoveryBindingV2{OrdinaryLinuxPolicy: r.Quote, Revision: "e1b9c3b13ace77cd015ebe0f6c4bfe63d970ba73", PlanIdentity: cat.NativeDigestV3([]byte("inventory-retained-plan.v1/" + h.RunID + "/" + h.Enumeration.Last)), DenominatorDigest: a.Denominator, MemberDigest: m, RuntimeFingerprint: rt, Workspace: config.Scope, Ordinal: index, Deadline: c.Deadline, Limits: c.Limits}
	h.Native = &is.InventoryNativeClaimV1{Schema: is.InventoryLinuxClaimVersionV1, RunID: h.RunID, ParentHead: expected, ChildNamespace: is.InventoryNamespaceV1("native", h.RunID, index), Policy: h.Enumeration.Policy + "/" + h.State.ID, Ordinal: index, Binding: binding, Members: slices.Clone(c.Members), Profile: profile, Allocated: profile.Allocation, Outcome: "CLAIMED"}
	l := *h.Linux
	receipt := *r
	receipt.Stage = "NATIVE"
	l.Preparation = &receipt
	l.NativeH += r.Quote.H
	for i, n := range v {
		l.NativeVector[i] += n
	}
	h.Linux = &l
	h.Used += budget.Required
	h.Work = 32 * h.Used
	h.Packets++
	h.Phase = "RetainedAcquisition"
	if !h.completionValid() {
		return bad()
	}
	raw, e := encodeInventoryHead(h)
	if e != nil || len(raw) > inventoryHeadLimit(h) {
		return bad()
	}
	proof, e := publication.CommitBoundFile(ctx, s.store.Root, inventoryHeadName(h.RunID), old, raw)
	return proof, c, e
}
