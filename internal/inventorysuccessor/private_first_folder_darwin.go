package inventorysuccessor

import (
	"bytes"
	"context"
	"encoding/json"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/censussourceplan"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/scopejob"
	"lsp-trace/sessionruntime"
	"reflect"
	"slices"
	"time"
)

// FirstFolderPlan contains no authority. Pin the complete static selection to
// the exact verified bytes; exported accessors return copies, not mutable state.
type FirstFolderPlan struct{ p *firstFolderPlan }
type firstFolderPlan struct {
	index                             *FolderMembershipIndex
	enum                              retainedEnumerationV1
	root                              *publication.Root
	prior                             []byte
	run, workspace, denominator, plan string
	files                             []censusacquisition.SourceFile
	members                           []sessionruntime.PrivateDiscoveryMember
}

func (p FirstFolderPlan) Files() []censusacquisition.SourceFile {
	if p.p == nil {
		return nil
	}
	return slices.Clone(p.p.files)
}
func (p FirstFolderPlan) Members() []sessionruntime.PrivateDiscoveryMember {
	if p.p == nil {
		return nil
	}
	return slices.Clone(p.p.members)
}
func PreviewFirstFolder(ctx context.Context, r *publication.Root, run string, prior []byte) (FirstFolderPlan, error) {
	return PreviewIndexedFirstFolder(ctx, r, run, prior, nil)
}
func PreviewIndexedFirstFolder(ctx context.Context, r *publication.Root, run string, prior []byte, index *FolderMembershipIndex) (FirstFolderPlan, error) {
	bad := func() (FirstFolderPlan, error) { return FirstFolderPlan{}, ErrPrivateDiscoveryOperationV2 }
	h, f, e := inventoryParentDecodeV1(prior)
	if e != nil || h.Phase != "ReadyForAcquisition" || h.Status != "READY" || h.Native != nil || h.RunID != run || h.Sequence != 0 || h.Schema != InventoryRetainedHeadVersionV1 || f["Acquisition"] != nil {
		return bad()
	}
	raw, e := retainedReadContextV1(ctx, r, "inventory-owned-config-", h.State, 32768)
	var cfg retainedConfigV1
	var en retainedEnumerationV1
	if e != nil || json.Unmarshal(raw, &cfg) != nil || json.Unmarshal(f["Enumeration"], &en) != nil || cfg.AcquisitionLimits == nil || cfg.AcquisitionLimits.DefaultUnit != InventoryFirstUnitV1 || cfg.AcquisitionBytesExplicit || cfg.Enumeration == nil || !retainedAbsolutePredecessorV1(h, retainedProgressV1{}, en, cfg, len(raw)) {
		return bad()
	}
	l := cfg.AcquisitionLimits
	hq, cap, ok := InventoryRetainedBatchQuoteV1(1)
	if !ok || !l.FirstFolder || !cfg.EnumerationRequireGoRoot || len(l.Provider) != 0 || len(l.LanguageRoutes) != 0 || cfg.LinuxPolicy != nil || cfg.BudgetBytes != 64<<20 || l.MaxOperations != 1 || l.MaxQueriesPerOperation != 1 || l.Vector != cap || hq > h.acquisitionRemaining() || l.SelectMixedPair || l.PrepareFirst || (!scopejob.FolderTraversalPolicy(en.Policy) && h.Packets > 62) || !scopejob.InventoryFolderPacketAvailable(en.Policy, en.Claims, h.Packets, false) {
		return bad()
	}
	for i, n := range NewInventoryNativeProfileV1().Allocation {
		if n > cap[i] {
			return bad()
		}
	}
	var projection FrozenFolderProjectionV1
	if index == nil {
		projection, e = VerifyFrozenFolderProjectionV1(ctx, r, run, prior)
	} else {
		if !SingleIndexFits(en.MetadataBytes) || en.Config != h.State {
			return bad()
		}
		projection, e = index.preview(*cfg.Enumeration, en, run)
	}
	if e != nil {
		return bad()
	}
	v := &firstFolderPlan{index: index, enum: en, root: r, prior: bytes.Clone(prior), run: run, workspace: cfg.Scope, denominator: projection.Denominator}
	for _, file := range projection.Files {
		if file.Role == "SUPPORTED_UNACQUIRED" && file.Language != "go" {
			return bad()
		}
		v.files = append(v.files, censusacquisition.SourceFile{Path: file.Path, URI: file.URI, LanguageID: file.Language})
	}
	parts, e := firstFolderPartitions(cfg.Scope, v.files, censusacquisition.Filters{Includes: cfg.Enumeration.Includes, Excludes: cfg.Enumeration.Excludes})
	// The v1 permit below binds exactly one operation. Do not mint it for a
	// prefix of a larger plan: that would falsely certify a complete folder.
	if e != nil || len(parts.Partitions) != 1 {
		return bad()
	}
	v.plan = cat.NativeDigestV3([]byte(parts.Identity))
	for _, m := range parts.Partitions[0].Members {
		v.members = append(v.members, sessionruntime.PrivateDiscoveryMember{Path: m.Path, URI: m.URI, LanguageID: m.LanguageID})
	}
	return FirstFolderPlan{v}, nil
}

// firstFolderPartitions works only on frozen metadata, never on the live tree.
// All ranges share the same full-plan identity. They convey no provider authority.
func firstFolderPartitions(workspace string, files []censusacquisition.SourceFile, filters censusacquisition.Filters) (censussourceplan.Plan, error) {
	selected, e := censusacquisition.SelectedSourceFiles(workspace, files, filters)
	if e != nil {
		return censussourceplan.Plan{}, e
	}
	plan, e := censussourceplan.Build(selected, workspace, 16)
	if e != nil {
		return censussourceplan.Plan{}, e
	}
	if e := censussourceplan.Validate(plan, 16); e != nil {
		return censussourceplan.Plan{}, e
	}
	return plan, nil
}
func (p FirstFolderPlan) Claim(c sessionruntime.PrivateDiscoveryConstruction) (InventoryNativeClaimV1, error) {
	if p.p == nil || !c.CaptureOwnedMethods || c.CaptureCallDirections != sessionruntime.PrivateCallsIncoming|sessionruntime.PrivateCallsOutgoing || c.Start.Profile.Workspace().String() != p.p.workspace || !reflect.DeepEqual(p.p.members, c.Members) {
		return InventoryNativeClaimV1{}, ErrPrivateDiscoveryOperationV2
	}
	v := p.p
	members, runtime := PrivateDiscoveryConstructionIdentityV2(c)
	profile := NewInventoryNativeProfileV1()
	b := PrivateDiscoveryBindingV2{Revision: "e1b9c3b13ace77cd015ebe0f6c4bfe63d970ba73", PlanIdentity: v.plan, DenominatorDigest: v.denominator, MemberDigest: members, Workspace: v.workspace, RuntimeFingerprint: runtime, Deadline: c.Deadline, Limits: c.Limits}
	claim := InventoryNativeClaimV1{Schema: "lsp-trace.inventory-native-claim.v1", RunID: v.run, ParentHead: cat.NativeDigestV3(v.prior), ChildNamespace: InventoryNamespaceV1("native", v.run, 0), Policy: "first-folder.v1", Binding: b, Members: slices.Clone(v.members), Profile: profile, Allocated: profile.Allocation, Outcome: "CLAIMED"}
	if !claim.Valid() {
		return InventoryNativeClaimV1{}, ErrPrivateDiscoveryOperationV2
	}
	return claim, nil
}

// The new claim is selected by a distinct committed phase. No retained slot or
// retained query permit participates. No constructor accepts a stored claim.
type FirstFolderPermit struct{ permit InventoryNativePermitV1 }

func (p FirstFolderPlan) Consume(ctx context.Context, proof publication.BoundFileCommit, c sessionruntime.PrivateDiscoveryConstruction) (FirstFolderPermit, error) {
	bad := func() (FirstFolderPermit, error) { return FirstFolderPermit{}, ErrPrivateDiscoveryOperationV2 }
	root, key, b, a, e := proof.Take(ctx)
	if e != nil || p.p == nil || root != p.p.root || !bytes.Equal(b, p.p.prior) || key != "inventory-run-"+p.p.run+".json" {
		return bad()
	}
	claim, e := p.Claim(c)
	if e != nil {
		return bad()
	}
	old, of, e := inventoryParentDecodeV1(b)
	if e != nil {
		return bad()
	}
	h, hf, e := inventoryParentDecodeV1(a)
	expectedClaim, marshalErr := json.Marshal(claim)
	if e != nil || marshalErr != nil || !bytes.Equal(hf["Native"], expectedClaim) || h.Phase != "FirstFolderDiscovery" || h.Status != "CLAIMED" || h.Deadline != c.Deadline.UnixNano() || !time.Now().Before(c.Deadline) || h.Packets != old.Packets+1 || h.Used != old.Used+2*InventoryNativeControlBytesV1 || h.Work != 32*h.Used || !hashV2("sha256:"+h.TaskID) {
		return bad()
	}
	for _, k := range []string{"Native", "Phase", "Status", "TaskID", "Deadline", "Used", "Work", "Packets"} {
		delete(of, k)
		delete(hf, k)
	}
	if !retainedFieldsEqualV1(of, hf) {
		return bad()
	}
	if ix := p.p.index; ix != nil {
		if _, _, e = ix.verify(ctx, root, ix.c, p.p.enum, p.p.run); e != nil {
			return bad()
		}
	}
	return FirstFolderPermit{InventoryNativePermitV1{&inventoryNativePermitV1{root: root, selector: key, schema: h.Schema, claimed: bytes.Clone(a), claim: claim}}}, nil
}

type FirstFolderCharges struct {
	ControllerHead string
	Controller     [14]uint64
}

func (p FirstFolderPermit) CompletedOwner(op PrivateDiscoveryOperationV2) (string, string, FirstFolderCharges, bool) {
	if op.state == nil || p.permit.state == nil {
		return "", "", FirstFolderCharges{}, false
	}
	op.state.mu.Lock()
	defer op.state.mu.Unlock()
	if op.state.firstFolderOwner != p.permit.state || op.state.completion == nil || op.state.controllerCompletion == "" {
		return "", "", FirstFolderCharges{}, false
	}
	return p.permit.state.claim.RunID, cat.NativeDigestV3(p.permit.state.claimed), FirstFolderCharges{op.state.controllerCompletion, op.state.controllerCharge}, true
}
func (p FirstFolderPermit) Open(ctx context.Context, c sessionruntime.PrivateDiscoveryConstruction) (PrivateDiscoveryOperationV2, *publication.Root, error) {
	d, e := OpenInventoryFundedDiscoveryV1(ctx, p.permit, c)
	if e != nil {
		return PrivateDiscoveryOperationV2{}, nil, e
	}
	d.state.operation.state.firstFolderOwner = p.permit.state
	return d.state.operation, d.state.root, nil
}
