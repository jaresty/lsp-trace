package inventorysuccessor

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/censussourceplan"
	"lsp-trace/internal/publication"
)

const preparedDescribeHandoffNamespace = "folder-describe-handoff-"
const PreparedDescribeHandoffMax = 32768

type preparedDescribeHandoff struct {
	Owner, Run, Plan, Denominator, Audit, Workspace string
	Receipt                                         publication.StoredObject
	Ordinal                                         int
	Members                                         []censusacquisition.SourceFile
	Eligible                                        map[string]bool
	Grant                                           reservedFolderController
	OperationEnd, CaptureExpiry, TaskExpiry         int64
}

// FreezePreparedDescribeHandoff only accepts the live terminal execution. The
// object is inert until its reference is committed to the exact owner.
func (p FolderPartitionsV2) FreezePreparedDescribeHandoff(ctx context.Context, controller *publication.Root, done []PartitionExecutionV2, owner string, receipt publication.StoredObject, bounds [14]uint64, taskExpiry time.Time, operationOnly bool) (publication.StoredObject, int64, error) {
	var ref publication.StoredObject
	var expires int64
	end, ok := ctx.Deadline()
	if !ok || p.preparedExpiry == nil || p.auditRoot == "" || len(done) != 1 || !hashV2(owner) || !receipt.Valid() || taskExpiry.IsZero() != operationOnly {
		return ref, 0, ErrDiscoveryProvenance
	}
	d := done[0]
	if d.operation.state == nil || d.Ordinal != p.Count()-1 || len(p.plan.Partitions) != 1 || d.operation.CompletionEvidence().record == nil || d.operation.CompletionEvidence().record.identity != d.completion || d.operation.state.partitionReceipt != d.observation {
		return ref, 0, ErrDiscoveryProvenance
	}
	var preparationPolicy, recordedTaskExpiry int64
	if operationOnly {
		preparationPolicy = PreparedDescribeUntimedEnd
	} else {
		recordedTaskExpiry = taskExpiry.UnixNano()
	}
	err := admitLocalFolderController(ctx, controller, d.operation, bounds, true, nil, func(grant reservedFolderController) error {
		h := preparedDescribeHandoff{owner, p.run, p.plan.Identity, p.den, p.auditRoot, d.operation.state.binding.Workspace, receipt, d.Ordinal, p.plan.Partitions[0].Members, p.eligible, grant, end.UnixNano(), *p.preparedExpiry, recordedTaskExpiry}
		expires = min(h.OperationEnd, h.TaskExpiry, grant.Expires)
		if operationOnly {
			expires = PreparedDescribeUntimedEnd
		}
		raw, e := json.Marshal(h)
		if e != nil || len(raw) > PreparedDescribeHandoffMax || ctx.Err() != nil {
			return ErrDiscoveryProvenance
		}
		ref, e = publication.StoreObject(p.root, preparedDescribeHandoffNamespace, raw)
		return e
	}, preparationPolicy)
	return ref, expires, err
}

// ConsumePreparedDescribeHandoff requires the fresh owner's spent transition.
// Its ledger and receipt inputs are independently reopened, never regenerated.
func ConsumePreparedDescribeHandoff(ctx context.Context, proof publication.BoundFileCommit, owner string, fn func(context.Context, time.Time, DiscoveryProducer, DiscoveryCompletion, []string) error, finish func(context.Context) error) error {
	root, key, b, a, e := proof.Take(ctx)
	if e != nil {
		return e
	}
	old, prev, e := inventoryParentDecodeContextV1(ctx, b)
	next, fields, ae := inventoryParentDecodeContextV1(ctx, a)
	var ref, receipt publication.StoredObject
	var spent bool
	var expires int64
	if e != nil || ae != nil || fn == nil || finish == nil || old.Status != "CLAIMED" || old.Phase != "FirstFolderPartitionsV2" || old.RunID != next.RunID || key != "inventory-run-"+old.RunID+".json" || prev["TerminalHandoffSpent"] != nil || json.Unmarshal(fields["TerminalHandoffSpent"], &spent) != nil || !spent || json.Unmarshal(prev["TerminalHandoff"], &ref) != nil || !ref.Valid() || ref.Bytes > PreparedDescribeHandoffMax || json.Unmarshal(prev["TerminalReceipt"], &receipt) != nil || !receipt.Valid() || receipt.Bytes > FolderRangePrefixMax || json.Unmarshal(prev["TerminalHandoffEnd"], &expires) != nil {
		return ErrDiscoveryProvenance
	}
	delete(fields, "TerminalHandoffSpent")
	if !retainedFieldsEqualV1(fields, prev) {
		return ErrDiscoveryProvenance
	}
	raw, e := publication.ReadObject(root, preparedDescribeHandoffNamespace, ref)
	var h preparedDescribeHandoff
	var idx PreparedIndex
	var audit PreparedTerminalAudit
	var en retainedEnumerationV1
	if e != nil || json.Unmarshal(raw, &h) != nil || json.Unmarshal(prev["NativePrep"], &idx) != nil || json.Unmarshal(prev["PreparedAudit"], &audit) != nil || json.Unmarshal(prev["Enumeration"], &en) != nil || h.Owner != owner || h.Run != old.RunID || h.Plan != idx.Plan.Identity || h.Denominator != "sha256:"+en.Last || h.Audit != audit.Root || h.Receipt != receipt || h.Ordinal < 0 || uint64(h.Ordinal)+1 != idx.Plan.Ranges || h.CaptureExpiry != idx.Deadline || h.OperationEnd <= 0 || h.Grant.Expires <= 0 || h.Grant.Charge.Calls != 0 || h.Grant.Attempt != hashLabelV2(partitionHandoffDomain+hashLabelV2(fmt.Sprintf("partition.v2/%s/%s/%d", h.Run, h.Plan, h.Ordinal))) || h.Grant.Job.SourceAuthorization != h.Denominator {
		return ErrDiscoveryProvenance
	}
	wantExpiry := min(h.OperationEnd, h.Grant.Expires, h.TaskExpiry)
	if untimedPreparedDescribe(h.Grant.Job) {
		if h.TaskExpiry != 0 || !idx.OperationOnly {
			return ErrDiscoveryProvenance
		}
		wantExpiry = PreparedDescribeUntimedEnd
	} else if h.TaskExpiry <= 0 {
		return ErrDiscoveryProvenance
	} else if h.Grant.Job.PreparedDescribeTaskExpiry != 0 {
		if !preparedDescribeOperationGrant(h.Grant.Job) || h.Grant.Job.PreparedDescribeTaskExpiry != h.TaskExpiry || !idx.OperationOnly {
			return ErrDiscoveryProvenance
		}
		wantExpiry = h.TaskExpiry
	}
	if expires != wantExpiry {
		return ErrDiscoveryProvenance
	}
	if expires != PreparedDescribeUntimedEnd {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, time.Unix(0, expires))
		defer cancel()
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	raw, e = publication.ReadObject(root, "folder-prefix-", receipt)
	var t CapturedRangePrefix
	if e != nil || json.Unmarshal(raw, &t) != nil || t.Ordinal != h.Ordinal || t.Captured.Observation != t.Observation {
		return ErrDiscoveryProvenance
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
	d := PartitionExecutionV2{Ordinal: h.Ordinal, observation: t.Observation, completion: t.Completion, captured: t.Captured}
	g := h.Grant
	var projected *completionRecord
	readback, e := useReservedFolderController(ctx, &kernelV2{root: ctrl}, g.Job, verificationLimitsV2{4096, 64 << 20, 16384}, g.Pending, g.Attempt, g.Charge, g.Child, true, func([14]uint64, string) error {
		return p.projectController(ctx, []PartitionExecutionV2{d}, h.Workspace, func(record *completionRecord, coverage []string) error {
			projected = record
			record.preparedOwner = h.Run
				var auth struct { CallerBoundFinalization bool }
				if json.Unmarshal(prev["NativePrep"], &auth) != nil { return ErrDiscoveryProvenance }
				record.fixtureFreshSeal = auth.CallerBoundFinalization && untimedPreparedDescribe(g.Job) && expires == PreparedDescribeUntimedEnd
			return issueProjectedFolder(record, coverage, func(producer DiscoveryProducer, completion DiscoveryCompletion, coverage []string) error {
				var taskEnd time.Time
				if !untimedPreparedDescribe(g.Job) {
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
