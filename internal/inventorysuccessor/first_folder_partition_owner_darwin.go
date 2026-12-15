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
	"lsp-trace/internal/scopejob"
	"lsp-trace/sessionruntime"
	"runtime/trace"
	"time"
)

func (p FolderPartitionsV2) ConfirmedProgress() ConfirmedRangeProgress { return p.progress }

// FolderPartitionsV2 is a frozen projection, not a spendable permit.
type FolderPartitionsV2 struct {
	preparedExpiry           *int64 // set only by the paid terminal service
	native                   *StagedNativePlan
	claimDeadline            time.Time
	windowBase, windowTotal  int
	auditRoot                string
	digests                  map[string][32]byte
	progress                 ConfirmedRangeProgress
	cursorCompletionCaller   context.Context
	index                    *FolderMembershipIndex
	readBytes, windows, peak uint64
	pending                  bool
	root                     *publication.Root
	before                   []byte
	run, den                 string
	plan                     censussourceplan.Plan
	sizes                    map[string]uint32
	eligible                 map[string]bool
}

func PreviewFolderPartitionsV2(ctx context.Context, r *publication.Root, run string, before []byte) (FolderPartitionsV2, error) {
	return previewFolderPartitions(ctx, r, run, before, 0, nil)
}

// This placeholder authorizes no replay and has no fabricated range count.
func PendingPartitionReplay(r *publication.Root, run string, before []byte) FolderPartitionsV2 {
	return FolderPartitionsV2{pending: true, root: r, run: run, before: bytes.Clone(before)}
}
func PendingIndexedFolder(r *publication.Root, run string, b []byte, x *FolderMembershipIndex, deadline time.Time) FolderPartitionsV2 {
	p := PendingPartitionReplay(r, run, b)
	p.index = x
	if x.stream {
		p.claimDeadline = deadline
	}
	return p
}

// RestrictVerificationDeadline can only shorten the live paged claim.
func (p *FolderPartitionsV2) RestrictVerificationDeadline(end time.Time) {
	if !p.claimDeadline.IsZero() && !end.IsZero() && end.Before(p.claimDeadline) {
		p.claimDeadline = end
	}
}
func (p FolderPartitionsV2) NeedsClaimedReplay() bool { return p.pending }
func previewFolderPartitions(ctx context.Context, r *publication.Root, run string, before []byte, extra uint64, index *FolderMembershipIndex) (FolderPartitionsV2, error) {
	bad := ErrPrivateDiscoveryOperationV2
	h, fields, e := inventoryParentDecodeV1(before)
	if e != nil || h.RunID != run || h.Schema != InventoryRetainedHeadVersionV1 || h.Phase != "ReadyForAcquisition" || h.Status != "READY" || h.Native != nil || fields["Acquisition"] != nil {
		return FolderPartitionsV2{}, bad
	}
	raw, e := retainedReadContextV1(ctx, r, "inventory-owned-config-", h.State, 32768)
	var cfg retainedConfigV1
	if e != nil || json.Unmarshal(raw, &cfg) != nil || cfg.AcquisitionLimits == nil || !cfg.AcquisitionLimits.PartitionCursorV2 || !cfg.AcquisitionLimits.FirstFolder || cfg.AcquisitionBytesExplicit || cfg.AcquisitionLimits.DefaultUnit != InventoryFirstUnitV1 || cfg.Enumeration == nil {
		return FolderPartitionsV2{}, bad
	}
	var projection FrozenFolderProjectionV1
	eligible := map[string]bool{}
	sizes := map[string]uint32{}
	var files []censusacquisition.SourceFile
	collect := func(f FrozenFolderFileV1) error {
		if f.Role == "SUPPORTED_UNACQUIRED" && !folderLanguageSelected(*cfg.Enumeration, f.Language) {
			return bad
		}
		if f.Size < 0 {
			return bad
		}
		eligible[f.URI] = f.Role == "SUPPORTED_UNACQUIRED"
		sizes[f.URI] = uint32(max(1, min(f.Size, sessionruntime.MaxDocumentSupplyBytes)))
		files = append(files, censusacquisition.SourceFile{Path: f.Path, URI: f.URI, LanguageID: f.Language})
		return nil
	}
	var readBytes uint64
	if index != nil {
		var en retainedEnumerationV1
		if !inventoryRetainedConfigMatchesHeadV1(h.Schema, cfg) || cfg.Scope != cfg.Enumeration.Workspace || cfg.BudgetBytes != h.Limit || retainedDecodeContextV1(ctx, fields["Enumeration"], &en, true) != nil || en.Config != h.State || !retainedEnumerationFundingValid(cfg, en, len(raw)) {
			return FolderPartitionsV2{}, bad
		}
		if index.stream {
			// The streamed verifier can return a sealed, priced external plan.
			// Never pass a large denominator into the aggregate legacy collector.
			return FolderPartitionsV2{}, index.verifyStream(ctx, r, *cfg.Enumeration, en, run)
		}
		projection, readBytes, e = index.verifyPages(ctx, r, *cfg.Enumeration, en, run, nil, collect)
	} else {
		projection, e = fundedFolderProjection(ctx, r, run, before, true, extra)
	}
	if e != nil {
		return FolderPartitionsV2{}, e
	}
	for _, f := range projection.Files {
		if err := collect(f); err != nil {
			return FolderPartitionsV2{}, err
		}
	}
	plan, e := firstFolderPartitions(cfg.Scope, files, censusacquisition.Filters{Includes: cfg.Enumeration.Includes, Excludes: cfg.Enumeration.Excludes})
	if e != nil {
		return FolderPartitionsV2{}, e
	}
	plan, e = priceFolderRanges(plan, sizes, eligible)
	if e != nil {
		return FolderPartitionsV2{}, e
	}
	var windows, peak uint64
	if index != nil {
		windows, peak = index.windows, index.peak
	}
	return FolderPartitionsV2{windows: windows, peak: peak, readBytes: readBytes, root: r, before: bytes.Clone(before), run: run, den: projection.Denominator, plan: plan, sizes: sizes, eligible: eligible}, nil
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
func (p FolderPartitionsV2) Count() int {
	if p.windowTotal != 0 {
		return p.windowTotal
	}
	return len(p.plan.Partitions)
}

// Only the final range retains a live operation for controller handoff. Captured
// partitions retain no method, document or source authorities.

type RangeCaptureFunc func(context.Context, int, string, string, string, sessionruntime.PrivateDiscoveryOwnedMethods) (RangeCapture, error)
type PartitionExecutionV2 struct {
	cursorAfter             []byte // exact cursor committed by this serviced range, not a grant
	captured                RangeCapture
	observation, completion string
	Ordinal                 int
	operation               PrivateDiscoveryOperationV2
}

type PartitionDefinitionGap struct {
	URI      string
	Position lsp.Position
}

func (p *FolderPartitionsV2) Execute(ctx context.Context, proof publication.BoundFileCommit, construct func(int, []sessionruntime.PrivateDiscoveryMember) (sessionruntime.PrivateDiscoveryConstruction, error), discover func([]censusacquisition.SourceFile, func(string, lsp.Position) error) func(context.Context, *sessionruntime.PrivateDiscoverySession) error, transfer RangeCaptureFunc) ([]PartitionExecutionV2, error) {
	return p.execute(ctx, proof, construct, discover, transfer, nil)
}
func (p *FolderPartitionsV2) ExecuteStart(ctx context.Context, proof publication.BoundFileCommit, construct func(int, []sessionruntime.PrivateDiscoveryMember) (sessionruntime.PrivateDiscoveryConstruction, error), discover func([]censusacquisition.SourceFile, func(string, lsp.Position) error) func(context.Context, *sessionruntime.PrivateDiscoverySession) error, transfer RangeCaptureFunc, freeze func(*FolderPartitionsV2) error) ([]PartitionExecutionV2, error) {
	return p.execute(ctx, proof, construct, discover, transfer, freeze)
}
func (p *FolderPartitionsV2) execute(ctx context.Context, proof publication.BoundFileCommit, construct func(int, []sessionruntime.PrivateDiscoveryMember) (sessionruntime.PrivateDiscoveryConstruction, error), discover func([]censusacquisition.SourceFile, func(string, lsp.Position) error) func(context.Context, *sessionruntime.PrivateDiscoverySession) error, transfer RangeCaptureFunc, freeze func(*FolderPartitionsV2) error) ([]PartitionExecutionV2, error) {
	if transfer == nil {
		return nil, ErrDiscoveryProvenance
	}
	if !p.claimDeadline.IsZero() && ctx != nil {
		var stop context.CancelFunc
		ctx, stop = context.WithDeadline(ctx, p.claimDeadline)
		defer stop()
	}
	r, key, b, a, e := proof.Take(ctx)
	if e != nil || (!p.pending && p.Count() < 2) || r != p.root || !bytes.Equal(b, p.before) || key != "inventory-run-"+p.run+".json" || construct == nil || discover == nil {
		return nil, ErrPrivateDiscoveryOperationV2
	}
	old, of, e := inventoryParentDecodeV1(b)
	h, hf, ae := inventoryParentDecodeV1(a)
	var en retainedEnumerationV1
	if json.Unmarshal(of["Enumeration"], &en) != nil {
		return nil, ErrPrivateDiscoveryOperationV2
	}
	debit, ok := FolderPartitionDebit(en.Policy, en.MetadataBytes)
	var planned IntegrityWindowPlan
	extra := uint64(0)
	if p.index != nil {
		var charged uint64
		if json.Unmarshal(hf["FolderIndexBytes"], &charged) != nil || charged != en.MetadataBytes || of["FolderIndexBytes"] != nil {
			return nil, ErrPrivateDiscoveryOperationV2
		}
		debit, ok = IndexedOwnerDebit(en.Policy, en.Claims, en.ReadbackReserved, charged)
		delete(hf, "FolderIndexBytes")
		if en.Policy == scopejob.InventoryReadbackFunding {
			expected, valid := p.index.WindowPlan()
			if !valid || of["IndexWindows"] != nil || retainedDecodeContextV1(ctx, hf["IndexWindows"], &planned, true) != nil || expected != planned {
				return nil, ErrPrivateDiscoveryOperationV2
			}
			debit, ok = planned.AddPageDebit(debit, ok)
			delete(hf, "IndexWindows")
		}
	} else if debit > InventoryNativeControlBytesV1 {
		extra = debit - InventoryNativeControlBytesV1
	}
	if !ok || (p.index != nil || debit > InventoryNativeControlBytesV1) != p.pending || debit > old.acquisitionRemaining() || e != nil || ae != nil || h.Phase != "FirstFolderPartitionsV2" || h.Status != "CLAIMED" || h.TaskID != cat.NativeDigestV3(b)[7:] || h.Packets != old.Packets+1 || h.Used != old.Used+debit || h.Work != 32*h.Used {
		return nil, ErrPrivateDiscoveryOperationV2
	}
	for _, k := range []string{"Phase", "Status", "TaskID", "Packets", "Used", "Work"} {
		delete(of, k)
		delete(hf, k)
	}
	if !retainedFieldsEqualV1(of, hf) {
		return nil, ErrPrivateDiscoveryOperationV2
	}
	if p.pending {
		verified, err := previewFolderPartitions(ctx, r, p.run, b, extra, p.index)
		if d, ok := err.(*VerifiedFolderDenominator); ok && d.Pages == planned.Count && d.PeakPageBytes == planned.Peak && d.LogicalBytes == planned.OrderedReadback {
			if freeze != nil && d.NativePlan != nil && d.NativePlan.Ranges > PreparedRouteThreshold() && ctx.Err() == nil {
				d.prepPlan = *d.NativePlan
				d.prepHead = cat.NativeDigestV3(a)
				d.prepDeadline = p.claimDeadline.UnixNano()
			}
			if freeze == nil || d.NativePlan == nil || d.NativePlan.Ranges < 3 || d.NativePlan.Ranges > PreparedRouteThreshold() {
				return nil, d
			}
			p.native = d.NativePlan
			if n := p.native; n.SourceDebit+(4<<20)+(n.Ranges-2)*folderContinuationDebit > h.acquisitionRemaining() {
				return nil, d
			}
			p.den = "sha256:" + d.Tail
			p.plan.Identity = p.native.Identity
			p.windowTotal = int(p.native.Ranges)
			p.readBytes = d.ContentBytes
			p.windows = d.Pages
			p.peak = d.PeakPageBytes
			p.pending = false
		} else {
			if err != nil || verified.Count() == 0 || verified.windows != planned.Count || verified.peak != planned.Peak {
				return nil, ErrPrivateDiscoveryOperationV2
			}
			*p = verified
		}
	}
	n := uint64(p.Count())
	cap := NewInventoryNativeProfileV1().Allocation
	for i, v := range cap {
		if v > ^uint64(0)/n {
			return nil, ErrPrivateDiscoveryOperationV2
		}
		cap[i] = v * n
	}
	if p.native != nil {
		if err := freeze(p); err != nil {
			return nil, err
		}
		c, s, e := p.startFrozenWindow(ctx, n, cap, planned)
		if e != nil {
			return nil, e
		}
		return p.service(ctx, c, s, 0, 1, construct, discover, transfer)
	}
	c, s, e := newFolderCursorV2(r, p.run, p.den, p.plan, n, cap, p.readBytes, p.windows, p.peak, planned.PageControl)
	if e != nil {
		return nil, e
	}
	if freeze != nil && p.Count() >= 2 {
		if err := freeze(p); err != nil {
			return nil, err
		}
		return p.service(ctx, c, s, 0, 1, construct, discover, transfer)
	}
	return p.service(ctx, c, s, 0, p.Count(), construct, discover, transfer)
}

// CommittedCursorTransferError identifies a committed cursor checkpoint at
// the transfer boundary. A held candidate prefix has already been transferred.
// It is not a fresh read of the cursor and says nothing about later writes.
type CommittedCursorTransferError struct {
	cause       error
	phase       string
	next, spent uint64
	candidate   CandidateBoundary
}

func (e *CommittedCursorTransferError) Error() string { return e.cause.Error() }
func (e *CommittedCursorTransferError) Unwrap() error { return e.cause }
func (e *CommittedCursorTransferError) CursorCheckpoint() (phase string, next, spent uint64) {
	return e.phase, e.next, e.spent
}

func (p *FolderPartitionsV2) service(ctx context.Context, c *folderCursorV2, s folderCursorState, start, stop int, construct func(int, []sessionruntime.PrivateDiscoveryMember) (sessionruntime.PrivateDiscoveryConstruction, error), discover func([]censusacquisition.SourceFile, func(string, lsp.Position) error) func(context.Context, *sessionruntime.PrivateDiscoverySession) error, transfer RangeCaptureFunc) ([]PartitionExecutionV2, error) {
	var done []PartitionExecutionV2
	for _, part := range p.plan.Partitions[start-p.windowBase : stop-p.windowBase] {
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
			construction.FrozenDigests[i] = p.digests[f.URI]
		}
		q, e := c.reserve(ctx, s, construction.FrozenCensusTraffic)
		if e != nil {
			return done, e
		}
		p.progress.Spent = q.state.Spent
		q.completionCaller = p.cursorCompletionCaller
		q.holdTransfer = transfer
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
		p.progress.Next = s.Next
		if s.Phase == "CANDIDATE_HELD" {
			if !hashV2(s.CandidateHold.Order) || s.CandidateHold.CheckedEnd != 16 || s.CandidateHold.Count <= 16 || s.CandidateHold.Count > sessionruntime.MaxFolderCandidateRows {
				return done, &CommittedCursorTransferError{cause: errCandidateWindowSpent, phase: s.Phase, next: s.Next, spent: s.Spent}
			}
			raw, _ := json.Marshal(s)
			b := CandidateBoundary{Cursor: digest(raw), Deadline: s.CandidateHold.Deadline, Frozen: construction.FrozenDigests, Caps: construction.FrozenReadCaps}
			b.Join = true
			for i, f := range part.Members {
				if p.eligible[f.URI] {
					b.Eligible |= 1 << i
				}
			}
			return done, &CommittedCursorTransferError{errCandidateWindowSpent, s.Phase, s.Next, s.Spent, b}
		}
		d := PartitionExecutionV2{Ordinal: part.Ordinal, operation: op, observation: op.state.partitionReceipt, completion: op.CompletionEvidence().record.identity}
		{
			if p.digests != nil {
				d.cursorAfter, _ = json.Marshal(s)
			}
			owner := op.OwnedMethods()
			bound, membership, ok := bindRangeTransfer(ctx, part.Ordinal, p.run, p.plan.Identity, d.observation, owner)
			if !ok {
				return done, &RangePreclaimRefusal{Cause: ErrDiscoveryProvenance, Reason: "owner_summary_unavailable"}
			}
			if s.TraversalMode == partitionTraversalMode {
				bound = context.WithValue(bound, traversalUsageKey{}, s.LastTraversal)
			}
			sourceCtx, cancel := context.WithDeadline(bound, op.state.binding.Deadline)
			xfer := trace.StartRegion(sourceCtx, "folder.range.transfer")
			receipt, err := transfer(sourceCtx, part.Ordinal, p.run, p.plan.Identity, d.observation, op.OwnedMethods())
			xfer.End()
			cancel()
			if err != nil {
				if refused, ok := err.(interface{ TransferByteRefusalOrdinal() int }); ok && refused.TransferByteRefusalOrdinal() == part.Ordinal {
					return done, &CommittedCursorTransferError{err, s.Phase, s.Next, s.Spent, CandidateBoundary{}}
				}
				return done, err
			}
			if !receipt.Ref.Valid() {
				return done, ErrDiscoveryProvenance
			}
			p.progress.Captured++
			d.captured = receipt
			d.captured.Members = membership()
			op.state.mu.Lock()
			op.state.observation = sessionruntime.PrivateDiscoveryObservation{CleanupJoined: true}
			op.state.construction = sessionruntime.PrivateDiscoveryConstruction{}
			op.state.mu.Unlock()
			if part.Ordinal != p.Count()-1 {
				d.operation = PrivateDiscoveryOperationV2{}
			}
		}
		done = append(done, d)
	}
	return done, nil
}
