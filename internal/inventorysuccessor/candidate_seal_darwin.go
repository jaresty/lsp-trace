package inventorysuccessor

import (
	"context"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/censussourceplan"
	pa "lsp-trace/internal/partitionaccounting"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
	"time"
)

// Only the live executor that took the checked suffix commit constructs this.
type CandidateSealOwner struct {
	op                  PrivateDiscoveryOperationV2
	outer, checked, run string
	root                *publication.Root
	bound               CandidateBoundary
	cap                 RangeCapture
	suffix              publication.StoredObject
}
type candidateSealManifest struct {
	Run, Checked, Outer string
	Bound               CandidateBoundary
	Suffix              publication.StoredObject
	Grant               reservedFolderController
}

func (o CandidateSealOwner) Freeze(ctx context.Context, ctrl *publication.Root, bounds [14]uint64) (ref publication.StoredObject, expected string, err error) {
	if o.op.state == nil || !o.bound.Join || !o.suffix.Valid() {
		return ref, "", ErrDiscoveryProvenance
	}
	err = admitLocalFolderController(ctx, ctrl, o.op, bounds, true, nil, func(g reservedFolderController) error {
		v := candidateSealManifest{o.run, o.checked, o.outer, o.bound, o.suffix, g}
		raw, e := json.Marshal(v)
		if e != nil || len(raw) > 32768 {
			return ErrDiscoveryProvenance
		}
		ref, e = publication.StoreObject(o.root, "candidate-seal-", raw)
		return e
	}, 0)
	return ref, o.outer, err
}

// Keep the selected range/order and every identity field. Only observed outcomes
// may differ between the prior unqueried suffix and its checked interval.
func joinCandidateRows(a *pa.CandidateCoverage, h candidateRangeHold, suffix []pa.Candidate) (*pa.CandidateCoverage, error) {
	if a == nil || a.Partial || h.CheckedEnd != 16 || len(a.Rows) != h.Count || len(suffix) != h.Count-h.CheckedEnd || len(suffix) < 1 || len(suffix) > sessionruntime.MaxFolderCandidateRows {
		return nil, ErrDiscoveryProvenance
	}
	rows := append([]pa.Candidate(nil), a.Rows...)
	seen := map[[2]int]bool{}
	for i, v := range rows {
		key := [2]int{v.FileOrdinal, v.Ordinal}
		if seen[key] || v.URI == "" || v.SourceDigest == ([32]byte{}) || v.Evidence != "" {
			return nil, ErrDiscoveryProvenance
		}
		seen[key] = true
		if i < h.CheckedEnd {
			if v.Outcome != "CONFIRMED" && !(v.Outcome == "QUERIED_NOT_CONFIRMED" && v.Reason == "NO_ITEM") {
				return nil, ErrDiscoveryProvenance
			}
			continue
		}
		s := suffix[i-h.CheckedEnd]
		if v.Outcome != "NOT_QUERIED" || v.Reason != "CANDIDATE_LIMIT" || !(s.Outcome == "CONFIRMED" || s.Outcome == "QUERIED_NOT_CONFIRMED" && s.Reason == "NO_ITEM") {
			return nil, ErrDiscoveryProvenance
		}
		v.Outcome, v.Reason = s.Outcome, s.Reason
		if v != s {
			return nil, ErrDiscoveryProvenance
		}
		rows[i] = s
	}
	return &pa.CandidateCoverage{Rows: rows}, nil
}

func ConsumeCandidateSeal(ctx context.Context, proof publication.BoundFileCommit, ctrl *publication.Root, check func(context.Context, RangeCapture, string, []pa.Candidate) (int64, error), fn func(DiscoveryProducer, DiscoveryCompletion, []string) error) (err error) {
	r, key, old, newRaw, e := proof.Take(ctx)
	if e != nil {
		return e
	}
	p0, f0, e := inventoryParentDecodeContextV1(ctx, old)
	p1, f1, e1 := inventoryParentDecodeContextV1(ctx, newRaw)
	if e != nil || e1 != nil || key != "inventory-run-"+p0.RunID+".json" || p0.RunID != p1.RunID || p0.Phase != "FirstFolderPartitionsV2" || p0.Status != "CLAIMED" {
		return ErrDiscoveryProvenance
	}
	var c struct {
		CandidateBoundary
		Handoff          publication.StoredObject
		Spent, SealSpent bool
	}
	if json.Unmarshal(f0["Candidate"], &c) != nil || !c.Join || !c.Spent || c.SealSpent || !c.Handoff.Valid() || c.Handoff.Bytes > 32768 {
		return ErrDiscoveryProvenance
	}
	var cm, cm1 map[string]json.RawMessage
	if json.Unmarshal(f0["Candidate"], &cm) != nil || json.Unmarshal(f1["Candidate"], &cm1) != nil || string(cm1["SealSpent"]) != "true" {
		return ErrDiscoveryProvenance
	}
	delete(cm1, "SealSpent")
	delete(f0, "Candidate")
	delete(f1, "Candidate")
	if !retainedFieldsEqualV1(cm, cm1) || !retainedFieldsEqualV1(f0, f1) {
		return ErrDiscoveryProvenance
	}
	ctx, cancel := context.WithDeadline(ctx, time.Unix(0, c.Deadline))
	defer cancel()
	raw, e := publication.ReadObject(r, "candidate-seal-", c.Handoff)
	var m candidateSealManifest
	if e != nil || json.Unmarshal(raw, &m) != nil || m.Run != p0.RunID || m.Bound != c.CandidateBoundary || !m.Suffix.Valid() || m.Suffix.Bytes > folderPriorObservationMax {
		return ErrDiscoveryProvenance
	}
	k := "inventory-folder-cursor-v2-" + m.Run + ".json"
	raw, e = publication.ReadVerifiedBoundFileCheckedContext(ctx, r, k, 8192)
	var s folderCursorState
	if e != nil || digest(raw) != m.Checked || json.Unmarshal(raw, &s) != nil || s.Phase != "CANDIDATE_SUFFIX_CHECKED" || s.Run != m.Run || s.CandidateReceipt != m.Suffix.ID || s.CandidateReceiptBytes != m.Suffix.Bytes || s.CandidateOffset != uint64(s.CandidateHold.Count) {
		return ErrDiscoveryProvenance
	}
	h := s.CandidateHold
	data, e := publication.ReadObject(r, "candidate-suffix-", m.Suffix)
	var suffix struct {
		Originals                 []publication.StoredObject
		Grant, Predecessor, Order string
		Start                     int
		Original                  *publication.StoredObject
		Rows                      []pa.Candidate
	}
	if e != nil || json.Unmarshal(data, &suffix) != nil || suffix.Grant != h.Grant || suffix.Predecessor != c.Cursor || suffix.Order != h.Order || suffix.Start != h.CheckedEnd {
		return ErrDiscoveryProvenance
	}
	ch, e := r.OpenPrivateChild("partition-"+m.Run+"-000000", false)
	if e != nil {
		return e
	}
	defer ch.Close()
	attempt := hashLabelV2(fmt.Sprintf("partition.v2/%s/%s/0", m.Run, s.Plan))
	j := jobV2{StableID: hashLabelV2("local-folder-acquisition.v1/" + attempt)}
	grant, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, ch, initialSelectorV2(j), 32768)
	if e != nil || digest(grant) != h.Grant || !verifyPartitionGrant(grant) {
		return ErrDiscoveryProvenance
	}
	term, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, ch, currentSelectorV2(j), 4096)
	if e != nil || digest(term) != h.Completion {
		return ErrDiscoveryProvenance
	}
	obs, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, ch, "observation.json", folderPriorObservationMax)
	var a struct {
		Candidates *pa.CandidateCoverage
		Members    []censusacquisition.SourceFile
	}
	if e != nil || digest(obs) != h.Observation || json.Unmarshal(obs, &a) != nil || len(a.Members) > 16 {
		return ErrDiscoveryProvenance
	}
	joined, e := joinCandidateRows(a.Candidates, h, suffix.Rows)
	if e != nil {
		return CandidateRefusal("candidate identity, original or outcome unavailable")
	}
	cap := h.Capture
	refs := suffix.Originals
	if suffix.Original != nil {
		if len(refs) != 0 {
			return ErrDiscoveryProvenance
		}
		refs = []publication.StoredObject{*suffix.Original}
	}
	seen := map[string]bool{}
	for _, row := range suffix.Rows {
		if row.Outcome != "CONFIRMED" {
			continue
		}
		i := cap.originalCount
		if i >= len(refs) || i >= len(cap.originals) || !refs[i].Valid() || refs[i].Bytes > 1<<20 || seen[refs[i].ID] {
			return ErrDiscoveryProvenance
		}
		seen[refs[i].ID] = true
		cap.originalCount++
		cap.originals[i].Ref = refs[i]
		cap.originals[i].Prefix = fmt.Sprintf("range-%06d-suffix-%d-", 0, row.Ordinal)
	}
	if len(refs) != cap.originalCount {
		return ErrDiscoveryProvenance
	}
	expiry, e := check(ctx, cap, s.Plan, joined.Rows)
	if e != nil {
		return e
	}
	eligible := map[string]bool{}
	for i, f := range a.Members {
		eligible[f.URI] = c.Eligible&(1<<i) != 0
	}
	p := FolderPartitionsV2{root: r, run: m.Run, den: s.Denominator, eligible: eligible, plan: censussourceplan.Plan{Identity: s.Plan, Files: a.Members, Partitions: []censussourceplan.Partition{{Members: a.Members}}}}
	d := PartitionExecutionV2{captured: cap, observation: h.Observation, completion: h.Completion}
	g := m.Grant
	if g.Expires != c.Deadline || g.Job.SourceAuthorization != s.Denominator || g.Attempt != hashLabelV2(partitionHandoffDomain+attempt) {
		return ErrDiscoveryProvenance
	}
	s.Next = 1
	s.Phase = "DONE"
	done, _ := json.Marshal(s)
	if _, e := publication.CommitBoundFile(ctx, r, k, raw, done); e != nil {
		return e
	}
	var record *completionRecord
	ret, e := useReservedFolderController(ctx, &kernelV2{root: ctrl}, g.Job, verificationLimitsV2{4096, 64 << 20, 16384}, g.Pending, g.Attempt, g.Charge, g.Child, true, func([14]uint64, string) error {
		return p.projectController(ctx, []PartitionExecutionV2{d}, "", func(rec *completionRecord, coverage []string) error {
			record = rec
			rec.preparedExpiry = &expiry
			rec.preparedOwner = m.Run
			rec.coverage.Ranges[0].Candidates = joined
			rec.identity = hashLabelV2("candidate-completion.v1/" + rec.identity + "/" + s.CandidateReceipt)
			return issueProjectedFolder(rec, coverage, fn)
		})
	})
	if e != nil {
		return e
	}
	record.controllerHead, record.charge = ret.Identity, ret.Charged.vector()
	return nil
}
