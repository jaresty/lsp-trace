package inventorysuccessor

import (
	"bytes"
	"context"
	"encoding/json"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/censussourceplan"
	"lsp-trace/internal/lsp"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
)

// FolderPartitionsV2 is a frozen projection, not a spendable permit.
type FolderPartitionsV2 struct {
	root     *publication.Root
	before   []byte
	run, den string
	plan     censussourceplan.Plan
	sizes    map[string]uint32
	eligible map[string]bool
}

func PreviewFolderPartitionsV2(ctx context.Context, r *publication.Root, run string, before []byte) (FolderPartitionsV2, error) {
	bad := ErrPrivateDiscoveryOperationV2
	h, fields, e := inventoryParentDecodeV1(before)
	if e != nil || h.RunID != run || h.Schema != InventoryRetainedHeadVersionV1 || h.Phase != "ReadyForAcquisition" || h.Status != "READY" || h.Native != nil || fields["Acquisition"] != nil {
		return FolderPartitionsV2{}, bad
	}
	raw, e := retainedReadContextV1(ctx, r, "inventory-owned-config-", h.State, 32768)
	var cfg retainedConfigV1
	if e != nil || json.Unmarshal(raw, &cfg) != nil || cfg.AcquisitionLimits == nil || !cfg.AcquisitionLimits.PartitionCursorV2 || !cfg.AcquisitionLimits.FirstFolder || cfg.AcquisitionBytesExplicit || cfg.AcquisitionLimits.DefaultUnit != InventoryFirstUnitV1 || !cfg.EnumerationRequireGoRoot || cfg.Enumeration == nil {
		return FolderPartitionsV2{}, bad
	}
	projection, e := verifyFolderProjection(ctx, r, run, before, true)
	if e != nil {
		return FolderPartitionsV2{}, e
	}
	eligible := map[string]bool{}
	sizes := make(map[string]uint32, len(projection.Files))
	var files []censusacquisition.SourceFile
	for _, f := range projection.Files {
		if f.Role == "SUPPORTED_UNACQUIRED" && f.Language != "go" {
			return FolderPartitionsV2{}, bad
		}
		if f.Size < 0 {
			return FolderPartitionsV2{}, bad
		}
		eligible[f.URI] = f.Role == "SUPPORTED_UNACQUIRED"
		sizes[f.URI] = uint32(max(1, min(f.Size, sessionruntime.MaxDocumentSupplyBytes)))
		files = append(files, censusacquisition.SourceFile{Path: f.Path, URI: f.URI, LanguageID: f.Language})
	}
	plan, e := firstFolderPartitions(cfg.Scope, files, censusacquisition.Filters{Includes: cfg.Enumeration.Includes, Excludes: cfg.Enumeration.Excludes})
	if e != nil {
		return FolderPartitionsV2{}, e
	}
	plan, e = priceFolderRanges(plan, sizes, eligible)
	if e != nil {
		return FolderPartitionsV2{}, e
	}
	return FolderPartitionsV2{r, bytes.Clone(before), run, projection.Denominator, plan, sizes, eligible}, nil
}

// Budget initial supply plus one directional preparation per eligible member.
// Further callable preparations are unknowable before discovery: each still
// pays its actual enforced cap and can stop the operation without a refund.
func priceFolderRanges(plan censussourceplan.Plan, sizes map[string]uint32, eligible map[string]bool) (censussourceplan.Plan, error) {
	const memberLimit = 16
	budget := NewInventoryNativeProfileV1().Limits.SourceBytes
	plan.Partitions = nil
	var used uint64
	for _, f := range plan.Files {
		n := uint64(sizes[f.URI])
		if n == 0 || n > sessionruntime.MaxDocumentSupplyBytes {
			return censussourceplan.Plan{}, ErrPrivateDiscoveryOperationV2
		}
		cost := n + 1
		if eligible[f.URI] {
			cost *= 2
		}
		last := len(plan.Partitions) - 1
		if last < 0 || len(plan.Partitions[last].Members) == memberLimit || cost > budget-used {
			plan.Partitions = append(plan.Partitions, censussourceplan.Partition{Ordinal: last + 1})
			last++
			used = 0
		}
		if cost > budget {
			return censussourceplan.Plan{}, ErrPrivateDiscoveryOperationV2
		}
		plan.Partitions[last].Members = append(plan.Partitions[last].Members, f)
		used += cost
	}
	return plan, censussourceplan.Validate(plan, memberLimit)
}
func (p FolderPartitionsV2) Count() int { return len(p.plan.Partitions) }

type PartitionExecutionV2 struct {
	Ordinal     int
	Files       []censusacquisition.SourceFile
	Operation   PrivateDiscoveryOperationV2
	Unavailable []PartitionDefinitionGap
}

type PartitionDefinitionGap struct {
	URI      string
	Position lsp.Position
}

func (p FolderPartitionsV2) Execute(ctx context.Context, proof publication.BoundFileCommit, construct func(int, []sessionruntime.PrivateDiscoveryMember) (sessionruntime.PrivateDiscoveryConstruction, error), discover func([]censusacquisition.SourceFile, func(string, lsp.Position) error) func(context.Context, *sessionruntime.PrivateDiscoverySession) error) ([]PartitionExecutionV2, error) {
	r, key, b, a, e := proof.Take(ctx)
	if e != nil || p.Count() < 2 || r != p.root || !bytes.Equal(b, p.before) || key != "inventory-run-"+p.run+".json" || construct == nil || discover == nil {
		return nil, ErrPrivateDiscoveryOperationV2
	}
	old, of, e := inventoryParentDecodeV1(b)
	h, hf, ae := inventoryParentDecodeV1(a)
	if e != nil || ae != nil || h.Phase != "FirstFolderPartitionsV2" || h.Status != "CLAIMED" || h.TaskID != cat.NativeDigestV3(b)[7:] || h.Packets != old.Packets+1 || h.Used != old.Used+InventoryNativeControlBytesV1 || h.Work != 32*h.Used {
		return nil, ErrPrivateDiscoveryOperationV2
	}
	for _, k := range []string{"Phase", "Status", "TaskID", "Packets", "Used", "Work"} {
		delete(of, k)
		delete(hf, k)
	}
	if !retainedFieldsEqualV1(of, hf) {
		return nil, ErrPrivateDiscoveryOperationV2
	}
	n := uint64(p.Count())
	cap := NewInventoryNativeProfileV1().Allocation
	for i, v := range cap {
		if v > ^uint64(0)/n {
			return nil, ErrPrivateDiscoveryOperationV2
		}
		cap[i] = v * n
	}
	c, s, e := newFolderCursorV2(r, p.run, p.den, p.plan, n, cap)
	if e != nil {
		return nil, e
	}
	var done []PartitionExecutionV2
	for _, part := range p.plan.Partitions {
		var members []sessionruntime.PrivateDiscoveryMember
		for _, f := range part.Members {
			members = append(members, sessionruntime.PrivateDiscoveryMember{Path: f.Path, URI: f.URI, LanguageID: f.LanguageID})
		}
		construction, e := construct(part.Ordinal, members)
		if e != nil {
			return done, e
		}
		construction.FrozenReadCaps = [16]uint32{}
		for i, f := range part.Members {
			construction.FrozenReadCaps[i] = p.sizes[f.URI]
		}
		q, e := c.reserve(ctx, s)
		if e != nil {
			return done, e
		}
		var op PrivateDiscoveryOperationV2
		var gaps []PartitionDefinitionGap
		capture := func(uri string, pos lsp.Position) error {
			if len(gaps) >= 128 || len(uri) > 4096 {
				return ErrPrivateDiscoveryOperationV2
			}
			gaps = append(gaps, PartitionDefinitionGap{uri, pos})
			return nil
		}
		s, op, e = q.consumeDiscoveryRecord(ctx, construction, discover(part.Members, capture), &gaps)
		if e != nil {
			return done, e
		}
		done = append(done, PartitionExecutionV2{part.Ordinal, part.Members, op, gaps})
	}
	return done, nil
}
