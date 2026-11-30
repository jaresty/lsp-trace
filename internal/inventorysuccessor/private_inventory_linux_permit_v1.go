//go:build darwin || linux

package inventorysuccessor

import (
	"bytes"
	"context"
	"encoding/json"
	"lsp-trace/internal/managedprocess"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
	"os"
	"slices"
	"sync/atomic"
	"time"
)

func inventoryRetainedConfigMatchesHeadV1(schema string, c retainedConfigV1) bool {
	if schema == InventoryLinuxHeadVersionV1 {
		return c.Schema == InventoryLinuxConfigVersionV1 && c.LinuxPolicy != nil && c.LinuxPolicy.Valid()
	}
	return schema == InventoryRetainedHeadVersionV1 && c.Schema == InventoryRetainedConfigVersionV1 && c.LinuxPolicy == nil
}

type InventoryLinuxPreparationPermitV1 struct {
	state *inventoryLinuxPreparationPermitV1
}
type inventoryLinuxPreparationPermitV1 struct {
	used, nativeUsed, frozen         atomic.Bool
	root                             *publication.Root
	selector                         string
	before, claimed                  []byte
	receipt                          InventoryLinuxPreparationV1
	policy                           InventoryLinuxConfigV1
	memberDigest, runtimeFingerprint string
	quote                            managedprocess.OrdinaryLinuxQuoteV1
}

// PrepareConstruction publishes live attestation only after the already committed,
// one-use subaccount has funded freezing and both pre-native identity passes.
func (p InventoryLinuxPreparationPermitV1) PrepareConstruction(ctx context.Context, c sessionruntime.PrivateDiscoveryConstruction, profileEnv []string, ambient func() []string) (sessionruntime.PrivateDiscoveryConstruction, string, string, error) {
	return p.PrepareConstructed(ctx, func(*managedprocess.OrdinaryLinuxPreparationV1) (sessionruntime.PrivateDiscoveryConstruction, []string, error) {
		return c, profileEnv, nil
	}, ambient)
}

// The same committed account funds construction before any profile effects, then
// freezes and attests it. No second Consume or replenishment is possible.
func (p InventoryLinuxPreparationPermitV1) PrepareConstructed(ctx context.Context, construct func(*managedprocess.OrdinaryLinuxPreparationV1) (sessionruntime.PrivateDiscoveryConstruction, []string, error), ambient func() []string) (sessionruntime.PrivateDiscoveryConstruction, string, string, error) {
	bad := func() (sessionruntime.PrivateDiscoveryConstruction, string, string, error) {
		return sessionruntime.PrivateDiscoveryConstruction{}, "", "", ErrPrivateDiscoveryOperationV2
	}
	account, e := p.Consume(ctx)
	if e != nil {
		return bad()
	}
	if construct == nil {
		return bad()
	}
	c, profileEnv, e := construct(account)
	if e != nil {
		return bad()
	}
	s := p.state
	deadline := time.Unix(0, s.receipt.Deadline)
	if !c.Deadline.Equal(deadline) || !c.Start.Deadline.Equal(deadline) || len(c.Members) == 0 || len(c.Members) > 16 || len(c.Start.RelationProviders) > 16 || len(c.Start.Process.Args) > 128 || len(profileEnv) > 256 || len(c.Start.Process.Env) > 256 || c.OrdinaryLinuxPolicy != (managedprocess.OrdinaryLinuxQuoteV1{}) {
		return bad()
	}
	var environment []string
	if c.Start.Process.Env == nil {
		if ambient == nil {
			ambient = os.Environ
		}
		environment = ambient()
	}
	env := c.Start.Process.Env
	if env == nil {
		env = environment
	}
	if len(env) > 256 || len(profileEnv) > 256-len(env) {
		return bad()
	}
	bytes := uint64(len(c.Start.Process.Path)) + uint64(len(c.Start.Process.Dir))
	for _, list := range [][]string{c.Start.Process.Args, env, profileEnv} {
		for _, v := range list {
			if len(v) > 8192 {
				return bad()
			}
			bytes += uint64(len(v))
		}
	}
	frozen, ok := account.FreezeSpec(c.Start.Process, environment, profileEnv, bytes)
	if !ok {
		return bad()
	}
	c.Start.Process = frozen
	q, ok := OrdinaryLinuxConstructionQuoteV1(c, s.policy.ExportAttempts, managedprocess.PrivateProviderStderrReadLimit)
	if !ok {
		return bad()
	}
	identityH := 2 * (q.Request.Input.InputBytes + 4*q.Request.Input.SerializedBytes)
	if !account.ReserveH(identityH + uint64(3*len(c.Members)+len(c.Start.RelationProviders))) {
		return bad()
	}
	c.Members = slices.Clone(c.Members)
	c.Start.RelationProviders = slices.Clone(c.Start.RelationProviders)
	c.OrdinaryLinuxPolicy = q
	members, runtime := PrivateDiscoveryConstructionIdentityV2(c)
	if members == "" || runtime == "" || ctx.Err() != nil || !time.Now().Before(deadline) {
		return bad()
	}
	s.memberDigest, s.runtimeFingerprint, s.quote = members, runtime, q
	s.frozen.Store(true)
	return c, members, runtime, nil
}
func (p InventoryLinuxPreparationPermitV1) Consume(ctx context.Context) (*managedprocess.OrdinaryLinuxPreparationV1, error) {
	if p.state == nil || !p.state.used.CompareAndSwap(false, true) {
		return nil, ErrPrivateDiscoveryOperationV2
	}
	s := p.state
	if ctx == nil || ctx.Err() != nil || time.Now().UnixNano() >= s.receipt.Deadline {
		return nil, ErrPrivateDiscoveryOperationV2
	}
	raw, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, s.root, s.selector, int64(len(s.claimed)))
	if e != nil || !bytes.Equal(raw, s.claimed) {
		return nil, ErrPrivateDiscoveryOperationV2
	}
	return managedprocess.NewOrdinaryLinuxPreparationV1(s.receipt.H - InventoryLinuxPreparationControlH), nil
}
func inventoryLinuxConfigV1(ctx context.Context, root *publication.Root, h inventoryParentViewV1) (retainedConfigV1, int, error) {
	var c retainedConfigV1
	raw, e := retainedReadContextV1(ctx, root, "inventory-owned-config-", h.State, 32768)
	if e != nil || retainedDecodeContextV1(ctx, raw, &c, false) != nil || !inventoryRetainedConfigMatchesHeadV1(h.Schema, c) || !originalRetentionStateMatchesV3(h.Linux, c.LinuxPolicy) || c.AcquisitionLimits == nil || c.BudgetBytes != h.Limit {
		return c, 0, ErrPrivateDiscoveryOperationV2
	}
	return c, len(raw), nil
}
func linuxPreparationShapeV1(p InventoryLinuxPreparationV1, c retainedConfigV1, configID string) bool {
	v, ok := InventoryLinuxPreparationVectorV1(p.H)
	return ok && c.LinuxPolicy != nil && p.Schema == "lsp-trace.inventory-linux-preparation.v1" && hashV2(p.ParentHead) && hashV2("sha256:"+p.Nonce) && p.ConfigID == configID && p.H == c.LinuxPolicy.PreparationH && p.Vector == v && p.Deadline > 0
}
func linuxStableFieldsV1(src map[string]json.RawMessage, native bool) map[string]json.RawMessage {
	out := make(map[string]json.RawMessage, len(src))
	for k, v := range src {
		switch k {
		case "Linux", "Used", "Work", "Packets", "Status", "Deadline", "TaskID":
			continue
		case "Native", "Acquisition", "Phase":
			if native {
				continue
			}
		}
		out[k] = v
	}
	return out
}
func InventoryLinuxPreparationFromCommitV1(ctx context.Context, proof publication.BoundFileCommit) (InventoryLinuxPreparationPermitV1, error) {
	bad := func() (InventoryLinuxPreparationPermitV1, error) {
		return InventoryLinuxPreparationPermitV1{}, ErrPrivateDiscoveryOperationV2
	}
	root, selector, before, after, e := proof.Take(ctx)
	if e != nil {
		return bad()
	}
	h, _, e := inventoryParentDecodeV1(after)
	if e != nil || selector != "inventory-run-"+h.RunID+".json" {
		return bad()
	}
	c, _, e := inventoryLinuxConfigV1(ctx, root, h)
	if e != nil || !linuxPreparationClaimV1(before, after, c) {
		return bad()
	}
	r := *h.Linux.Preparation
	if !time.Now().Before(time.Unix(0, r.Deadline)) || time.Until(time.Unix(0, r.Deadline)) > 15*time.Second {
		return bad()
	}
	if _, e = retainedEnumerationMembersV1(ctx, root, h.RunID, before); e != nil {
		return bad()
	}
	return InventoryLinuxPreparationPermitV1{&inventoryLinuxPreparationPermitV1{root: root, selector: selector, before: bytes.Clone(before), claimed: bytes.Clone(after), receipt: r, policy: *c.LinuxPolicy}}, nil
}

// Fresh CAS plus the exact live freeze; historical replay never issues this token.
func InventoryLinuxNativePermitFromCommitV1(ctx context.Context, proof publication.BoundFileCommit, p InventoryLinuxPreparationPermitV1) (InventoryNativePermitV1, error) {
	bad := func() (InventoryNativePermitV1, error) {
		return InventoryNativePermitV1{}, ErrPrivateDiscoveryOperationV2
	}
	if p.state == nil || !p.state.frozen.Load() || !p.state.nativeUsed.CompareAndSwap(false, true) {
		return bad()
	}
	s := p.state
	root, selector, before, after, e := proof.Take(ctx)
	if e != nil || root != s.root || selector != s.selector {
		return bad()
	}
	old, _, e := inventoryParentDecodeV1(before)
	if e != nil || old.Linux == nil || old.Linux.Preparation == nil {
		return bad()
	}
	r := old.Linux.Preparation
	if r.MemberDigest != s.memberDigest || r.RuntimeFingerprint != s.runtimeFingerprint || r.Quote != s.quote || !time.Now().Before(time.Unix(0, r.Deadline)) {
		return bad()
	}
	ctx, cancel := context.WithDeadline(ctx, time.Unix(0, r.Deadline))
	defer cancel()
	source, e := retainedReadContextV1(ctx, root, "inventory-linux-preparation-", r.Source, 16384)
	if e != nil || !bytes.Equal(source, s.claimed) {
		return bad()
	}
	h, hf, e := inventoryParentDecodeV1(after)
	if e != nil || h.Native == nil {
		return bad()
	}
	c, _, e := inventoryLinuxConfigV1(ctx, root, h)
	if e != nil {
		return bad()
	}
	a, e := retainedProgressFromV1(hf)
	if e != nil || a.Batches == 0 {
		return bad()
	}
	members, e := retainedEnumerationMembersV1(ctx, root, h.RunID, before)
	if e != nil || a.Batches > uint64(len(members)) || linuxHistoricalOperationV1(ctx, s.before, s.claimed, before, after, c, members[a.Batches-1], a.Batches-1) != nil {
		return bad()
	}
	// The native reservation has paid its history quote. Verify the complete prior
	// chain, not a normalized enumeration view, before any child namespace/factory.
	if verifyRetainedHistoryV1(ctx, root, s.before, c, members) != nil {
		return bad()
	}
	current, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, root, selector, int64(len(after)))
	if e != nil || !bytes.Equal(current, after) || ctx.Err() != nil {
		return bad()
	}
	history := &InventoryLinuxPreparationHistoryV1{Before: bytes.Clone(s.before), Claimed: bytes.Clone(s.claimed)}
	return InventoryNativePermitV1{&inventoryNativePermitV1{root: root, selector: selector, schema: h.Schema, claimed: bytes.Clone(after), before: bytes.Clone(before), retainedMembers: len(members), claim: *h.Native, linuxHistory: history, originalRetention: c.LinuxPolicy.OriginalRetention}}, nil
}
