package inventorysuccessor

import (
	"context"
	"encoding/json"

	"lsp-trace/internal/censussourceplan"
	"lsp-trace/internal/publication"
)

const folderDescribeEvidenceNamespace = "folder-describe-evidence-"

type folderDescribeRange struct {
	Ordinal                 int
	Observation, Completion string
	Capture                 RangeCapture
}

// Descriptors of verified originals, not a serialized execution capability.
// The private completionRecord from projectController is the verification
// capability. Only an exact owner claim can consume the retained descriptors.
type folderDescribeEvidence struct {
	Plan                 censussourceplan.Plan
	Eligible             map[string]bool
	Ranges               []folderDescribeRange
	Completion, Coverage string
}

func (p FolderPartitionsV2) storeDescribeEvidence(ctx context.Context, done []PartitionExecutionV2, workspace string) (ref publication.StoredObject, err error) {
	err = p.projectController(ctx, done, workspace, func(record *completionRecord, _ []string) error {
		coverage, e := json.Marshal(record.coverage)
		if e != nil {
			return e
		}
		v := folderDescribeEvidence{Plan: p.plan, Eligible: p.eligible, Completion: record.identity, Coverage: hashLabelV2(string(coverage))}
		for _, d := range done {
			v.Ranges = append(v.Ranges, folderDescribeRange{d.Ordinal, d.observation, d.completion, d.captured})
		}
		raw, e := json.Marshal(v)
		if e != nil {
			return e
		}
		if len(raw) > observationTotalMax {
			return ErrDiscoveryProvenance
		}
		ref, e = publication.StoreObjectContext(ctx, p.root, folderDescribeEvidenceNamespace, raw)
		return e
	})
	return ref, err
}

func describeEvidence(ctx context.Context, root *publication.Root, h preparedDescribeHandoff) (FolderPartitionsV2, []PartitionExecutionV2, folderDescribeEvidence, error) {
	var v folderDescribeEvidence
	var p FolderPartitionsV2
	if h.Evidence == nil || !h.Evidence.Valid() || h.Evidence.Bytes > observationTotalMax {
		return p, nil, v, ErrDiscoveryProvenance
	}
	raw, e := publication.ReadObjectContext(ctx, root, folderDescribeEvidenceNamespace, *h.Evidence)
	if e != nil {
		return p, nil, v, e
	}
	if json.Unmarshal(raw, &v) != nil || v.Plan.Identity != h.Plan || len(v.Ranges) == 0 || !hashV2(v.Completion) || !hashV2(v.Coverage) {
		return p, nil, v, ErrDiscoveryProvenance
	}
	p = FolderPartitionsV2{root: root, run: h.Run, den: h.Denominator, plan: v.Plan, eligible: v.Eligible, auditRoot: h.Audit}
	if h.Audit != "" {
		if h.Receipt.Valid() {
			p.preparedExpiry = &h.CaptureExpiry
		}
		p.windowBase = h.Ordinal
		p.windowTotal = h.Ordinal + 1
	}
	var done []PartitionExecutionV2
	for _, r := range v.Ranges {
		done = append(done, PartitionExecutionV2{Ordinal: r.Ordinal, observation: r.Observation, completion: r.Completion, captured: r.Capture})
	}
	if p.Count() != h.Ordinal+1 {
		return p, nil, v, ErrDiscoveryProvenance
	}
	return p, done, v, nil
}

func evidenceMatches(record *completionRecord, evidence folderDescribeEvidence) bool {
	raw, e := json.Marshal(record.coverage)
	return e == nil && record.identity == evidence.Completion && hashLabelV2(string(raw)) == evidence.Coverage
}

func verifyDescribeHandoffEvidence(ctx context.Context, root *publication.Root, h preparedDescribeHandoff, completion string) error {
	p, done, v, e := describeEvidence(ctx, root, h)
	if e != nil || v.Completion != completion {
		return ErrDiscoveryProvenance
	}
	return p.projectController(ctx, done, h.Workspace, func(record *completionRecord, _ []string) error {
		if !evidenceMatches(record, v) {
			return ErrDiscoveryProvenance
		}
		return nil
	})
}
