package inventorysuccessor

import (
	"os"
	"fmt"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"

	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/censussourceplan"
	"lsp-trace/internal/publication"
)

// Cursor transitions are separate from a discovery completion. Finishing a
// cursor step records traversal, not that a source or relation was observed.
const folderCursorSchema = "lsp-trace.first-folder-partition-cursor.v2"

var errFolderCeiling = errors.New("partition lifetime ceiling exhausted")

type folderCursorState struct {
	PageControl, VerifiedIndexReadBytes, IntegrityWindows, PeakIntegrityWindow uint64 `json:",omitempty"`
	Schema, Run, Plan, Denominator, Phase                                      string
	Next, Spent                                                                uint64
	Limit                                                                      uint64
	Charged, Ceiling                                                           [14]uint64
}
type folderCursorV2 struct {
	windowBase, windowTotal int
	root                    *publication.Root
	key                     string
	plan                    censussourceplan.Plan
}
type folderRangeClaim struct {
	owner            *folderCursorV2
	proof            publication.BoundFileCommit
	state            folderCursorState
	completionCaller context.Context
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
	c := &folderCursorV2{root: root, key: "inventory-folder-cursor-v2-" + run + ".json", plan: plan}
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
func (c *folderCursorV2) reserve(ctx context.Context, s folderCursorState) (folderRangeClaim, error) {
	if c == nil || s.Schema != folderCursorSchema || s.Plan != c.plan.Identity || s.Phase != "READY" || s.Next < uint64(c.windowBase) || s.Next-uint64(c.windowBase) >= uint64(len(c.plan.Partitions)) || s.Next != s.Spent {
		return folderRangeClaim{}, ErrPrivateDiscoveryOperationV2
	}
	old, _ := json.Marshal(s)
	if s.Spent >= s.Limit {
		return folderRangeClaim{}, errFolderCeiling
	}
	for i, n := range NewInventoryNativeProfileV1().Allocation {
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
	return folderRangeClaim{owner: c, proof: p, state: s}, nil
}

// A failed, canceled or interrupted effect leaves CLAIMED on disk. A copy of
// the claim shares Take's one-shot bit. No stored state can reconstruct it.
func (q folderRangeClaim) consume(ctx context.Context, effect func(context.Context, []censusacquisition.SourceFile) error) (folderCursorState, error) {
	if q.state.Next == 0 { fmt.Fprintf(os.Stderr, "DENSE0 cursor.consume enter\n") }
	if q.owner == nil || effect == nil {
		if q.state.Next == 0 { fmt.Fprintf(os.Stderr, "DENSE0 cursor.consume return@3 return folderCursorState{}, ErrPrivateDiscoveryOperationV2\n") }
		return folderCursorState{}, ErrPrivateDiscoveryOperationV2
	}
	r, k, _, old, e := q.proof.Take(ctx)
	if e != nil {
		if q.state.Next == 0 { fmt.Fprintf(os.Stderr, "DENSE0 cursor.consume return@7 return folderCursorState{}, e\n") }
		return folderCursorState{}, e
	}
	s := q.state
	expected, _ := json.Marshal(s)
	if r != q.owner.root || k != q.owner.key || !bytes.Equal(expected, old) {
		if q.state.Next == 0 { fmt.Fprintf(os.Stderr, "DENSE0 cursor.consume return@12 return folderCursorState{}, ErrPrivateDiscoveryOperationV2\n") }
		return folderCursorState{}, ErrPrivateDiscoveryOperationV2
	}
	p := q.owner.plan.Partitions[s.Next-uint64(q.owner.windowBase)]
	if q.state.Next == 0 { fmt.Fprintf(os.Stderr, "DENSE0 cursor.consume effect start members=%d\n", len(p.Members)) }
	if e := effect(ctx, slices.Clone(p.Members)); e != nil {
		if q.state.Next == 0 { fmt.Fprintf(os.Stderr, "DENSE0 cursor.consume return@16 return folderCursorState{}, e\n") }
		return folderCursorState{}, e
	}
	s.Next++
	s.Phase = "READY"
	total := q.owner.windowTotal
	if total == 0 {
		total = len(q.owner.plan.Partitions)
	}
	if s.Next == uint64(total) {
		s.Phase = "DONE"
	}
	raw, _ := json.Marshal(s)
	// Only the already-paid completion CAS can borrow the admitted caller.
	// Proof verification and the successful observation effect above used ctx.
	commitCtx := ctx
	if q.completionCaller != nil {
		commitCtx = q.completionCaller
	}
	if q.state.Next == 0 { fmt.Fprintf(os.Stderr, "DENSE0 cursor.consume cursor CAS start caller_bound=%t\n", q.completionCaller != nil) }
	_, e = publication.CommitBoundFile(commitCtx, r, k, old, raw)
	if e != nil {
		if q.state.Next == 0 { fmt.Fprintf(os.Stderr, "DENSE0 cursor.consume return@36 return folderCursorState{}, e\n") }
		return folderCursorState{}, e
	}
	if q.state.Next == 0 { fmt.Fprintf(os.Stderr, "DENSE0 cursor.consume return@38 return s, nil\n") }
	return s, nil
}
