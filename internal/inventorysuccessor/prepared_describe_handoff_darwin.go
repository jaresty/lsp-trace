package inventorysuccessor

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"lsp-trace/internal/censussourceplan"
	"lsp-trace/internal/publication"
)

// FreezeDescribeHandoff accepts the genuine completed acquisition: a full live
// indexed capture or an audited prepared terminal. Neither grants consumption
// until its evidence reference is bound to the exact current owner.
func (p FolderPartitionsV2) FreezeDescribeHandoff(ctx context.Context, controller *publication.Root, done []PartitionExecutionV2, owner string, receipt publication.StoredObject, bounds [14]uint64, taskExpiry time.Time, operationOnly bool) (publication.StoredObject, int64, error) {
	var ref publication.StoredObject
	var expires int64
	if ctx == nil || ctx.Err() != nil || len(done) == 0 || !hashV2(owner) || !taskExpiry.IsZero() || !operationOnly {
		return ref, 0, ErrDiscoveryProvenance
	}
	prepared := p.preparedExpiry != nil
	audited := p.auditRoot != ""
	if prepared && (!audited || *p.preparedExpiry != 0 || !receipt.Valid()) || !prepared && receipt.Valid() || audited && (len(done) != 1 || len(p.plan.Partitions) != 1) || !audited && len(done) != p.Count() {
		return ref, 0, ErrDiscoveryProvenance
	}
	d := done[len(done)-1]
	if d.operation.state == nil || d.Ordinal != p.Count()-1 || d.operation.CompletionEvidence().record == nil || d.operation.CompletionEvidence().record.identity != d.completion || d.operation.state.partitionReceipt != d.observation {
		return ref, 0, ErrDiscoveryProvenance
	}
	// The legacy marker selects the already-sealed one-shot policy; it is
	// never written as a timestamp in a newly produced handoff.
	preparationPolicy := int64(0)
	if prepared {
		preparationPolicy = PreparedDescribeUntimedEnd
	}
	err := admitLocalFolderController(ctx, controller, d.operation, bounds, true, nil, func(grant reservedFolderController) error {
		evidence, e := p.storeDescribeEvidence(ctx, done, d.operation.state.binding.Workspace)
		if e != nil {
			return e
		}
		h := preparedDescribeHandoff{Owner: owner, Run: p.run, Plan: p.plan.Identity, Denominator: p.den, Audit: p.auditRoot, Workspace: d.operation.state.binding.Workspace, Receipt: receipt, Ordinal: d.Ordinal, Grant: grant, Evidence: &evidence}
		if grant.Expires != 0 || grant.Charge.ActiveNS != 0 || grant.Child[8] != 0 {
			return ErrDiscoveryProvenance
		}
		raw, e := json.Marshal(h)
		if e != nil || len(raw) > PreparedDescribeHandoffMax || ctx.Err() != nil {
			return ErrDiscoveryProvenance
		}
		ref, e = publication.StoreObjectContext(ctx, p.root, preparedDescribeHandoffNamespace, raw)
		return e
	}, preparationPolicy)
	return ref, expires, err
}

// preparedDescribeLifetimeValid checks representation only. Elapsed time cannot
// turn absence into expiration, or a historical sealed tuple into a new grant.
func preparedDescribeLifetimeValid(h preparedDescribeHandoff, idx PreparedIndex, expires int64) bool {
	if h.CaptureExpiry != idx.Deadline {
		return false
	}
	if h.OperationEnd == 0 {
		return expires == 0 && h.CaptureExpiry == 0 && h.Grant.Expires == 0 && h.Grant.Charge.ActiveNS == 0 && h.Grant.Child[8] == 0 && h.TaskExpiry == 0 && idx.OperationOnly && idx.Deadline == 0 && idx.InitialClaimDeadline == 0 && idx.OperationWindow == 0 && untimedPreparedDescribe(h.Grant.Job)
	}
	if h.OperationEnd < 0 || h.Grant.Expires <= 0 {
		return false
	}
	want := min(h.OperationEnd, h.Grant.Expires, h.TaskExpiry)
	if untimedPreparedDescribe(h.Grant.Job) {
		if h.TaskExpiry != 0 || !idx.OperationOnly {
			return false
		}
		want = PreparedDescribeUntimedEnd
	} else if h.TaskExpiry <= 0 {
		return false
	} else if h.Grant.Job.PreparedDescribeTaskExpiry != 0 {
		if !preparedDescribeOperationGrant(h.Grant.Job) || h.Grant.Job.PreparedDescribeTaskExpiry != h.TaskExpiry || !idx.OperationOnly {
			return false
		}
		want = h.TaskExpiry
	}
	return expires == want
}

// ConsumeDescribeHandoff requires the fresh owner's spent transition.
// Its ledger and original evidence are independently reopened, never regenerated.
func ConsumeDescribeHandoff(ctx context.Context, proof publication.BoundFileCommit, owner string, fn func(context.Context, time.Time, DiscoveryProducer, DiscoveryCompletion, []string) error, finish func(context.Context) error) error {
	root, key, b, a, e := proof.Take(ctx)
	if e != nil {
		return e
	}
	old, prev, e := inventoryParentDecodeContextV1(ctx, b)
	next, fields, ae := inventoryParentDecodeContextV1(ctx, a)
	var ref, receipt publication.StoredObject
	var spent bool
	var expires int64
	if e != nil || ae != nil || fn == nil || finish == nil || old.Status != "CLAIMED" || old.Phase != "FirstFolderPartitionsV2" || old.RunID != next.RunID || key != "inventory-run-"+old.RunID+".json" || prev["TerminalHandoffSpent"] != nil || json.Unmarshal(fields["TerminalHandoffSpent"], &spent) != nil || !spent || json.Unmarshal(prev["TerminalHandoff"], &ref) != nil || !ref.Valid() || ref.Bytes > PreparedDescribeHandoffMax || prev["TerminalHandoffEnd"] != nil && json.Unmarshal(prev["TerminalHandoffEnd"], &expires) != nil {
		return ErrDiscoveryProvenance
	}
	delete(fields, "TerminalHandoffSpent")
	if !retainedFieldsEqualV1(fields, prev) {
		return ErrDiscoveryProvenance
	}
	raw, e := publication.ReadObjectContext(ctx, root, preparedDescribeHandoffNamespace, ref)
	var h preparedDescribeHandoff
	var idx PreparedIndex
	var audit PreparedTerminalAudit
	var en retainedEnumerationV1
	if e != nil || json.Unmarshal(raw, &h) != nil || json.Unmarshal(prev["Enumeration"], &en) != nil || h.Owner != owner || h.Run != old.RunID || h.Denominator != "sha256:"+en.Last || h.Ordinal < 0 || h.Grant.Charge.Calls != 0 || h.Grant.Attempt != hashLabelV2(partitionHandoffDomain+hashLabelV2(fmt.Sprintf("partition.v2/%s/%s/%d", h.Run, h.Plan, h.Ordinal))) || h.Grant.Job.SourceAuthorization != h.Denominator {
		return ErrDiscoveryProvenance
	}
	prepared := prev["NativePrep"] != nil
	if prepared {
		if json.Unmarshal(prev["NativePrep"], &idx) != nil || json.Unmarshal(prev["PreparedAudit"], &audit) != nil || json.Unmarshal(prev["TerminalReceipt"], &receipt) != nil || !receipt.Valid() || receipt.Bytes > FolderRangePrefixMax || h.Plan != idx.Plan.Identity || h.Audit != audit.Root || h.Receipt != receipt || uint64(h.Ordinal)+1 != idx.Plan.Ranges || !preparedDescribeLifetimeValid(h, idx, expires) {
			return ErrDiscoveryProvenance
		}
	} else if prev["NativePrep"] != nil || prev["PreparedAudit"] != nil || prev["TerminalReceipt"] != nil || h.Evidence == nil || h.Receipt.Valid() || expires != 0 || h.OperationEnd != 0 || h.CaptureExpiry != 0 || h.TaskExpiry != 0 || h.Grant.Expires != 0 || h.Grant.Charge.ActiveNS != 0 || h.Grant.Child[8] != 0 {
		return ErrDiscoveryProvenance
	}
	if !prepared && h.Audit != "" {
		var retained struct{ Audit *FinalRangeAudit }
		if json.Unmarshal(prev["TwoRange"], &retained) != nil || retained.Audit == nil || retained.Audit.Root != h.Audit || !retained.Audit.Valid(h.Ordinal, "SPENT") {
			return ErrDiscoveryProvenance
		}
	}
	if expires > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, time.Unix(0, expires))
		defer cancel()
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var t CapturedRangePrefix
	if prepared {
		raw, e = publication.ReadObjectContext(ctx, root, "folder-prefix-", receipt)
		if e != nil || json.Unmarshal(raw, &t) != nil || t.Ordinal != h.Ordinal || t.Captured.Observation != t.Observation {
			return ErrDiscoveryProvenance
		}
	}
	work, e := root.OpenPrivateChild("first-folder-"+h.Run, false)
	if e != nil {
		return e
	}
	defer work.Close()
	ctrl, e := work.OpenPrivateChild("folder-controller", false)
	if e != nil {
		return e
	}
	defer ctrl.Close()
	p := FolderPartitionsV2{root: root, run: h.Run, den: h.Denominator, auditRoot: h.Audit, preparedExpiry: &h.CaptureExpiry, windowBase: h.Ordinal, windowTotal: h.Ordinal + 1, eligible: h.Eligible, plan: censussourceplan.Plan{Identity: h.Plan, Partitions: []censussourceplan.Partition{{Ordinal: h.Ordinal, Members: h.Members}}}}
	done := []PartitionExecutionV2{{Ordinal: h.Ordinal, observation: t.Observation, completion: t.Completion, captured: t.Captured}}
	var evidence folderDescribeEvidence
	if h.Evidence != nil {
		p, done, evidence, e = describeEvidence(ctx, root, h)
		if e != nil {
			return e
		}
		if prepared && (len(done) != 1 || done[0].observation != t.Observation || done[0].completion != t.Completion || done[0].captured.Ref != t.Captured.Ref) {
			return ErrDiscoveryProvenance
		}
	}
	g := h.Grant
	var projected *completionRecord
	readback, e := useReservedFolderController(ctx, &kernelV2{root: ctrl}, g.Job, verificationLimitsV2{4096, 64 << 20, 16384}, g.Pending, g.Attempt, g.Charge, g.Child, true, func([14]uint64, string) error {
		return p.projectController(ctx, done, h.Workspace, func(record *completionRecord, coverage []string) error {
			if h.Evidence != nil && !evidenceMatches(record, evidence) {
				return ErrDiscoveryProvenance
			}
			projected = record
			record.preparedOwner = h.Run
			var auth struct{ CallerBoundFinalization bool }
			if prepared && json.Unmarshal(prev["NativePrep"], &auth) != nil {
				return ErrDiscoveryProvenance
			}
			record.fixtureFreshSeal = auth.CallerBoundFinalization && untimedPreparedDescribe(g.Job) && (expires == 0 || expires == PreparedDescribeUntimedEnd)
			return issueProjectedFolder(record, coverage, func(producer DiscoveryProducer, completion DiscoveryCompletion, coverage []string) error {
				var taskEnd time.Time
				if h.TaskExpiry != 0 {
					taskEnd = time.Unix(0, h.TaskExpiry)
				}
				return fn(ctx, taskEnd, producer, completion, coverage)
			})
		})
	})
	if e != nil {
		return e
	}
	projected.controllerHead, projected.charge = readback.Identity, readback.Charged.vector()
	return finish(ctx)
}
