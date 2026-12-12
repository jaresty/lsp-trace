package inventorysuccessor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/censussourceplan"
	"lsp-trace/internal/publication"
)

// Cursor transitions are separate from a discovery completion. Finishing a
// cursor step records traversal, not that a source or relation was observed.
const folderCursorSchema = "lsp-trace.first-folder-partition-cursor.v2"

var errFolderCeiling = errors.New("partition lifetime ceiling exhausted")

type folderCursorState struct {
	LastTraversal                                                              partitionTraversalUsage `json:",omitzero"`
	TraversalMode                                                              string                  `json:",omitempty"`
	TraversalRequests, TraversalMessages                                       uint64                  `json:",omitempty"`
	CandidateHold                                                              candidateRangeHold      `json:",omitzero"`
	CandidateReceiptBytes                                                      int                     `json:",omitempty"`
	CandidateReceipt                                                           string                  `json:",omitempty"` // digest of cumulative checked-prefix evidence
	CandidateSet                                                               string                  `json:",omitempty"` // digest of source identity and ordered candidate identities
	CandidateCount, CandidateOffset, CandidateEnd                              uint64                  `json:",omitempty"`
	PageControl, VerifiedIndexReadBytes, IntegrityWindows, PeakIntegrityWindow uint64                  `json:",omitempty"`
	Schema, Run, Plan, Denominator, Phase                                      string
	Next, Spent                                                                uint64
	Limit                                                                      uint64
	Charged, Ceiling                                                           [14]uint64
}
type folderCursorV2 struct {
	freshlyPublished        bool
	windowBase, windowTotal int
	root                    *publication.Root
	key                     string
	plan                    censussourceplan.Plan
}

func (s folderCursorState) matchesTrafficCeiling(cap [14]uint64) bool {
	switch s.TraversalMode {
	case "":
		return s.Ceiling == cap && s.LastTraversal == (partitionTraversalUsage{}) && s.TraversalMessages == 0 && s.TraversalRequests == 0
	case partitionTraversalMode:
		cap[5], cap[6] = 0, 0
		return s.Ceiling == cap && s.Charged[5] == 0 && s.Charged[6] == 0 && s.LastTraversal.Mode == partitionTraversalMode && hashV2(s.LastTraversal.Grant) && s.LastTraversal.Requests <= s.TraversalRequests && s.LastTraversal.Messages <= s.TraversalMessages
	}
	return false
}

type folderRangeClaim struct {
	usage            *partitionTraversalUsage
	owner            *folderCursorV2
	proof            publication.BoundFileCommit
	state            folderCursorState
	completionCaller context.Context
	holdTransfer     RangeCaptureFunc
	checkpoint       *rangeCheckpointShares
}

func newFolderCursorV2(root *publication.Root, run, denominator string, plan censussourceplan.Plan, limit uint64, ceiling [14]uint64, indexRead ...uint64) (*folderCursorV2, folderCursorState, error) {
	bad := ErrPrivateDiscoveryOperationV2
	if root == nil || !hashV2("sha256:"+run) || !hashV2(denominator) || censussourceplan.Validate(plan, 16) != nil {
		return nil, folderCursorState{}, bad
	}
	return publishFolderCursor(root, run, denominator, plan, limit, ceiling, indexRead...)
}

// Only the owner which consumed both the verification and freeze transitions
// supplies this partial view. The full identity was recomputed on both scans.
func (p *FolderPartitionsV2) startFrozenWindow(ctx context.Context, n uint64, cap [14]uint64, planned IntegrityWindowPlan) (*folderCursorV2, folderCursorState, error) {
	if ctx == nil || ctx.Err() != nil || p.native == nil || p.plan.Identity != p.native.Identity || p.digests == nil || len(p.plan.Partitions) != 1 || len(p.plan.Files) == 0 || len(p.plan.Files) > 16 || uint64(p.Count()) != n {
		return nil, folderCursorState{}, ErrDiscoveryProvenance
	}
	c, s, e := publishFolderCursor(p.root, p.run, p.den, p.plan, n, cap, p.readBytes, p.windows, p.peak, planned.PageControl)
	if e == nil && ctx.Err() != nil {
		return nil, folderCursorState{}, ctx.Err()
	}
	if e == nil {
		c.windowTotal = int(n)
	}
	return c, s, e
}
func publishFolderCursor(root *publication.Root, run, denominator string, plan censussourceplan.Plan, limit uint64, ceiling [14]uint64, indexRead ...uint64) (*folderCursorV2, folderCursorState, error) {
	bad := ErrPrivateDiscoveryOperationV2
	// Own all slices; no caller can change a member after the identity check.
	plan.Files = slices.Clone(plan.Files)
	plan.Partitions = slices.Clone(plan.Partitions)
	for i, p := range plan.Partitions {
		if len(p.Members) > 16 {
			return nil, folderCursorState{}, bad
		}
		plan.Partitions[i].Members = slices.Clone(p.Members)
	}
	s := folderCursorState{Schema: folderCursorSchema, Run: run, Plan: plan.Identity, Denominator: denominator, Phase: "READY", Limit: limit, Ceiling: ceiling}
	if len(indexRead) == 4 {
		s.PageControl = indexRead[3]
		indexRead = indexRead[:3]
	}
	if len(indexRead) == 3 {
		s.IntegrityWindows = indexRead[1]
		s.PeakIntegrityWindow = indexRead[2]
	}
	if len(indexRead) == 1 || len(indexRead) == 3 {
		s.VerifiedIndexReadBytes = indexRead[0]
	}
	c := &folderCursorV2{freshlyPublished: true, root: root, key: "inventory-folder-cursor-v2-" + run + ".json", plan: plan}
	raw, _ := json.Marshal(s)
	_, e := publication.PublishBoundFile(root, c.key, raw, func(got []byte) error {
		if !bytes.Equal(raw, got) {
			return bad
		}
		return nil
	})
	if e != nil {
		return nil, folderCursorState{}, e
	}
	return c, s, nil
}

// Reserve requires the exact durable predecessor, not merely the same ordinal.
// The complete maximum allocation of one bounded operation is debited; no path
// reverses the debit. Only the successful CAS owner can enter consume.
func (c *folderCursorV2) reserve(ctx context.Context, s folderCursorState, traversal ...bool) (folderRangeClaim, error) {
	if c == nil || s.Schema != folderCursorSchema || s.Plan != c.plan.Identity || s.Phase != "READY" || s.Next < uint64(c.windowBase) || s.Next-uint64(c.windowBase) >= uint64(len(c.plan.Partitions)) || s.Next != s.Spent {
		return folderRangeClaim{}, ErrPrivateDiscoveryOperationV2
	}
	old, _ := json.Marshal(s)
	if s.Spent >= s.Limit {
		return folderRangeClaim{}, errFolderCeiling
	}
	alloc := NewInventoryNativeProfileV1().Allocation
	ordinary := len(traversal) == 1 && traversal[0]
	if ordinary {
		if s.TraversalMode == "" && s.Next == 0 && c.freshlyPublished {
			s.TraversalMode = partitionTraversalMode
			s.Ceiling[5], s.Ceiling[6] = 0, 0
		}
		if s.TraversalMode != partitionTraversalMode || s.Ceiling[5] != 0 || s.Ceiling[6] != 0 {
			return folderRangeClaim{}, ErrDiscoveryProvenance
		}
		alloc[5], alloc[6] = 0, 0
	} else if s.TraversalMode != "" {
		return folderRangeClaim{}, ErrDiscoveryProvenance
	}
	for i, n := range alloc {
		if s.Charged[i] > s.Ceiling[i] || n > s.Ceiling[i]-s.Charged[i] {
			return folderRangeClaim{}, errFolderCeiling
		}
		s.Charged[i] += n
	}
	s.Spent++
	s.Phase = "CLAIMED"
	raw, _ := json.Marshal(s)
	p, e := publication.CommitBoundFile(ctx, c.root, c.key, old, raw)
	if e != nil {
		return folderRangeClaim{}, e
	}
	q := folderRangeClaim{owner: c, proof: p, state: s}
	if s.Limit == 1 && singleCandidateSource(c.plan.Partitions[s.Next-uint64(c.windowBase)].Members) {
		q.checkpoint = &rangeCheckpointShares{limit: countersFromV2(NewInventoryNativeProfileV1().Child)}
	}
	return q, nil
}

// candidateAdmission is the one-operation bridge to DiscoveryAdapter.ClaimCandidates.
// The adapter supplies its source-bound set only after document enumeration;
// returning coordinates never substitutes for acquiring the durable head.
// The owning operation retains proof until its real observations are available.
// First and resumed operations deliberately have distinct predecessors.
type candidateAdmission struct {
	owner   *folderCursorV2
	initial *folderRangeClaim
	head    folderCursorState
	proof   publication.BoundFileCommit
	claimed folderCursorState
}

func (a *candidateAdmission) claim(ctx context.Context, set string, count int) (int, int, error) {
	if a == nil || a.owner == nil || count < 1 || a.claimed.Phase != "" {
		return 0, 0, ErrPrivateDiscoveryOperationV2
	}
	var p publication.BoundFileCommit
	var s folderCursorState
	var err error
	if a.initial != nil {
		if a.initial.owner != a.owner {
			return 0, 0, ErrPrivateDiscoveryOperationV2
		}
		p, s, err = a.initial.beginCandidateBatch(ctx, set, uint64(count))
	} else {
		if a.head.CandidateCount != uint64(count) {
			return 0, 0, ErrPrivateDiscoveryOperationV2
		}
		p, s, err = a.owner.reserveCandidateBatch(ctx, a.head, set)
	}
	if err != nil {
		return 0, 0, err
	}
	a.proof, a.claimed = p, s
	return int(s.CandidateOffset), int(s.CandidateEnd), nil
}

// beginCandidateBatch spends the exact range claim before any candidate prepare.
// The caller supplies the frozen source/order digest, not a range ordinal alone.
// BATCH_CLAIMED has no recovery path: an uncertain prepare stays spent.
func (q folderRangeClaim) beginCandidateBatch(ctx context.Context, set string, count uint64) (publication.BoundFileCommit, folderCursorState, error) {
	var zero publication.BoundFileCommit
	s := q.state
	if q.owner == nil || s.Phase != "CLAIMED" || !hashV2(set) || count == 0 {
		return zero, folderCursorState{}, ErrPrivateDiscoveryOperationV2
	}
	r, k, _, old, err := q.proof.Take(ctx)
	if err != nil {
		return zero, folderCursorState{}, err
	}
	expected, _ := json.Marshal(s)
	if r != q.owner.root || k != q.owner.key || !bytes.Equal(expected, old) {
		return zero, folderCursorState{}, ErrPrivateDiscoveryOperationV2
	}
	s.CandidateSet, s.CandidateCount, s.CandidateEnd = set, count, min(count, 16)
	s.Phase = "BATCH_CLAIMED"
	raw, _ := json.Marshal(s)
	proof, err := publication.CommitBoundFile(ctx, r, k, old, raw)
	if err != nil {
		return zero, folderCursorState{}, err
	}
	return proof, s, nil
}

type candidateOutcome struct {
	Candidate, Status string
	Original          publication.StoredObject // required for an item, absent for NO_ITEM
}
type candidateBatchReceipt struct {
	Run, Set      string
	Range, Offset uint64
	Previous      publication.StoredObject
	Outcomes      []candidateOutcome
}

const batchObjectPrefix = "inventory-folder-candidate-batch-"

// Consume the one-shot proof before invoking the owner, including on copies.
// Publish the checked interval before advancing the head. Any intervening
// interruption strands the debit, not a retryable interval.
func (c *folderCursorV2) finishCandidateBatch(ctx context.Context, proof publication.BoundFileCommit, s folderCursorState, check func(context.Context, uint64) (candidateOutcome, error)) (folderCursorState, error) {
	if c == nil || s.Phase != "BATCH_CLAIMED" || check == nil {
		return folderCursorState{}, ErrPrivateDiscoveryOperationV2
	}
	r, k, _, old, err := proof.Take(ctx)
	if err != nil {
		return folderCursorState{}, err
	}
	expected, _ := json.Marshal(s)
	if r != c.root || k != c.key || !bytes.Equal(expected, old) {
		return folderCursorState{}, ErrPrivateDiscoveryOperationV2
	}
	batch := candidateBatchReceipt{Run: s.Run, Set: s.CandidateSet, Range: s.Next, Offset: s.CandidateOffset, Previous: publication.StoredObject{ID: s.CandidateReceipt, Bytes: s.CandidateReceiptBytes}}
	for i := s.CandidateOffset; i < s.CandidateEnd; i++ {
		if err := ctx.Err(); err != nil {
			return folderCursorState{}, err
		}
		outcome, err := check(ctx, i)
		if err != nil {
			return folderCursorState{}, err
		}
		if !hashV2(outcome.Candidate) || !(outcome.Status == "NO_ITEM" && outcome.Original == (publication.StoredObject{}) || outcome.Status == "ITEM" && outcome.Original.Valid()) {
			return folderCursorState{}, ErrPrivateDiscoveryOperationV2
		}
		batch.Outcomes = append(batch.Outcomes, outcome)
	}
	data, _ := json.Marshal(batch)
	receipt, err := publication.StoreObject(r, batchObjectPrefix, data)
	if err != nil {
		return folderCursorState{}, err
	}
	s.CandidateReceipt, s.CandidateReceiptBytes, s.CandidateOffset = receipt.ID, receipt.Bytes, s.CandidateEnd
	s.Phase = "BATCH_READY"
	if s.CandidateOffset == s.CandidateCount {
		s.Phase = "BATCH_CHECKED"
	}
	raw, _ := json.Marshal(s)
	_, err = publication.CommitBoundFile(ctx, r, k, old, raw)
	if err != nil {
		return folderCursorState{}, err
	}
	return s, nil
}

// reserveCandidateBatch consumes a fresh allocation without spending a second
// range. The exact predecessor CAS, not the reconstructed Go value, grants entry.
func (c *folderCursorV2) reserveCandidateBatch(ctx context.Context, s folderCursorState, set string) (publication.BoundFileCommit, folderCursorState, error) {
	var zero publication.BoundFileCommit
	if c == nil || s.Schema != folderCursorSchema || s.Plan != c.plan.Identity || s.Phase != "BATCH_READY" || !hashV2(set) || set != s.CandidateSet || !(publication.StoredObject{ID: s.CandidateReceipt, Bytes: s.CandidateReceiptBytes}).Valid() || s.CandidateOffset != s.CandidateEnd || s.CandidateOffset >= s.CandidateCount {
		return zero, folderCursorState{}, ErrPrivateDiscoveryOperationV2
	}
	old, _ := json.Marshal(s)
	for i, n := range NewInventoryNativeProfileV1().Allocation {
		if s.Charged[i] > s.Ceiling[i] || n > s.Ceiling[i]-s.Charged[i] {
			return zero, folderCursorState{}, errFolderCeiling
		}
		s.Charged[i] += n
	}
	s.CandidateEnd += min(16, s.CandidateCount-s.CandidateOffset)
	s.Phase = "BATCH_CLAIMED"
	raw, _ := json.Marshal(s)
	proof, err := publication.CommitBoundFile(ctx, c.root, c.key, old, raw)
	if err != nil {
		return zero, folderCursorState{}, err
	}
	return proof, s, nil
}

// A failed, canceled or interrupted effect leaves CLAIMED on disk. A copy of
// the claim shares Take's one-shot bit. No stored state can reconstruct it.
func (q folderRangeClaim) consume(ctx context.Context, effect func(context.Context, []censusacquisition.SourceFile) error) (folderCursorState, error) {
	return q.consumeWithHold(ctx, effect, nil)
}

// A held prefix uses the same already-paid completion CAS as an ordinary
// range. Neither a second Take nor a second outer allocation is available.
func (q folderRangeClaim) consumeWithHold(ctx context.Context, effect func(context.Context, []censusacquisition.SourceFile) error, hold *candidateRangeHold) (folderCursorState, error) {
	if q.owner == nil || effect == nil {
		return folderCursorState{}, ErrPrivateDiscoveryOperationV2
	}
	r, k, _, old, e := q.proof.Take(ctx)
	if e != nil {
		return folderCursorState{}, e
	}
	s := q.state
	expected, _ := json.Marshal(s)
	if r != q.owner.root || k != q.owner.key || !bytes.Equal(expected, old) {
		return folderCursorState{}, ErrPrivateDiscoveryOperationV2
	}
	guarded := hold != nil && q.checkpoint != nil
	if guarded {
		if e := q.checkpoint.reserve(len(old)); e != nil {
			return folderCursorState{}, e
		}
	}
	p := q.owner.plan.Partitions[s.Next-uint64(q.owner.windowBase)]
	if e := effect(ctx, slices.Clone(p.Members)); e != nil {
		return folderCursorState{}, e
	}
	if s.TraversalMode != "" {
		u := q.usage
		if u == nil || u.Mode != s.TraversalMode || !hashV2(u.Grant) || u.Requests > ^uint64(0)-s.TraversalRequests || u.Messages > ^uint64(0)-s.TraversalMessages {
			return folderCursorState{}, ErrDiscoveryProvenance
		}
		s.TraversalRequests += u.Requests
		s.TraversalMessages += u.Messages
		s.LastTraversal = *u
	}
	if hold != nil && *hold != (candidateRangeHold{}) {
		s.Phase = "CANDIDATE_HELD"
		s.CandidateHold = *hold
	} else {
		s.Next++
		s.Phase = "READY"
		total := q.owner.windowTotal
		if total == 0 {
			total = len(q.owner.plan.Partitions)
		}
		if s.Next == uint64(total) {
			s.Phase = "DONE"
		}
	}
	raw, _ := json.Marshal(s)
	// Only the already-paid completion CAS can borrow the admitted caller.
	// Proof verification and the successful observation effect above used ctx.
	commitCtx := ctx
	if q.completionCaller != nil {
		commitCtx = q.completionCaller
	}
	if s.Phase == "CANDIDATE_HELD" {
		var cancel context.CancelFunc
		commitCtx, cancel = context.WithDeadline(ctx, time.Unix(0, s.CandidateHold.Deadline))
		defer cancel()
		if len(raw) > 8192 {
			return folderCursorState{}, ErrDiscoveryProvenance
		}
	}
	if guarded && len(raw) > checkpointCursorMax {
		return folderCursorState{}, errFolderCeiling
	}
	_, e = publication.CommitBoundFile(commitCtx, r, k, old, raw)
	if e != nil {
		return folderCursorState{}, e
	}
	return s, nil
}
