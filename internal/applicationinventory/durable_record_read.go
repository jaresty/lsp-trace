//go:build darwin || linux

package applicationinventory

import (
	"context"
	"time"

	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	"lsp-trace/internal/publication"
)

// RecordReferencePage binds every page to both the current task and immutable
// record/index/object identities. Next equals Offset+len(Data); Total is fixed.
type RecordReferencePage struct {
	Binding             RecordBinding
	TaskID, Artifact    string
	Index, Original     publication.StoredObject
	Offset, Next, Total int
	Data                []byte
}

func referenceReadPhase(phase string) bool {
	return phase == "DescriptionReview" || phase == "Describe" || phase == "GroupDecision" || phase == "Reviewer" || phase == "Published"
}

func (s DurableStore) RecordRead(ctx context.Context, task string, binding RecordBinding, artifact string, offset, limit int) (RecordReferencePage, error) {
	return s.recordReadReference(ctx, task, binding, artifact, offset, limit, nil)
}

// checkpoint is a package-private deterministic CAS interleaving test seam.
func (s DurableStore) recordReadReference(ctx context.Context, task string, binding RecordBinding, artifact string, offset, limit int, checkpoint func(string)) (RecordReferencePage, error) {
	bad := func(err error) (RecordReferencePage, error) { return RecordReferencePage{}, recordError(ctx, err) }
	if ctx == nil || ctx.Err() != nil || !binding.valid() || !validDurableID(task) || (artifact != "shared-context" && artifact != "rejected-candidate") || offset < 0 || limit < 1 || limit > inventoryChunkBytes {
		return bad(ErrDurableInventory)
	}
	h, old, err := s.headContext(ctx, binding.RunID)
	if err != nil {
		return bad(err)
	}
	if h.TaskID != task || h.Status != "READY" || !referenceReadPhase(h.Phase) || h.RecordsVersion != RecordsVersionV1 {
		return bad(ErrDurableInventory)
	}
	if artifact == "rejected-candidate" && (!h.exactDescriptionReview() || h.Phase != "Describe") {
		return bad(ErrDurableInventory)
	}
	// A bounded I/O watchdog is not a semantic lease renewal. No deadline or
	// task identity field is changed by either reservation below.
	var cancel context.CancelFunc
	if h.durableDescribeWait() || h.Phase == "Published" {
		ctx, cancel = context.WithTimeout(ctx, time.Duration(h.Window))
	} else {
		ctx, cancel = context.WithDeadline(ctx, time.Unix(0, h.operationDeadline()))
	}
	defer cancel()
	quote := uint64(32768)
	for _, n := range []int{h.State.Bytes, binding.Bytes} {
		if n <= 0 || uint64(n) > (^uint64(0)-quote)/8 {
			return bad(ErrDurableInventory)
		}
		quote += 8 * uint64(n)
	}
	// Metadata reads are paid too, before loading state or bounded evidence.
	h, old, err = s.reserve(ctx, h, old, quote, false, false)
	if err != nil {
		return bad(err)
	}
	v, err := s.recordState(ctx, h, binding, artifact == "rejected-candidate")
	if err != nil {
		return bad(err)
	}
	if artifact == "rejected-candidate" {
		candidate, descriptor, err := s.checkedRejectedCandidate(ctx, h, v, binding, func(ref publication.StoredObject) error {
			if !ref.Valid() || uint64(ref.Bytes) > (^uint64(0)-32768)/8 {
				return ErrDurableInventory
			}
			var err error
			h, old, err = s.reserve(ctx, h, old, uint64(ref.Bytes)*8+32768, false, false)
			return err
		})
		if err != nil {
			return bad(err)
		}
		quote, count, err := durablePageQuote(candidate.Raw.Bytes, offset, limit)
		if err != nil {
			return bad(err)
		}
		if checkpoint != nil {
			checkpoint("before-page-reservation")
		}
		if _, _, err = s.reserve(ctx, h, old, quote, false, false); err != nil {
			return bad(err)
		}
		raw, err := s.readRecordObject(ctx, descriptionRawPrefix, candidate.Raw)
		if err != nil {
			return bad(err)
		}
		current, _, err := s.headContext(ctx, binding.RunID)
		if err != nil || current.TaskID != task || current.Status != "READY" || current.Phase != "Describe" {
			return bad(ErrDurableInventory)
		}
		end := offset + count
		return RecordReferencePage{Binding: binding, TaskID: task, Artifact: artifact, Index: descriptor, Original: candidate.Raw, Offset: offset, Next: end, Total: len(raw), Data: append([]byte(nil), raw[offset:end]...)}, ctx.Err()
	}
	raw, err := s.readRecordObject(ctx, "inventory-evidence-", v.Prepared[binding.Index])
	if err != nil {
		return bad(err)
	}
	if !retainedDescribeRawMatchesV4(h, raw) {
		return bad(ErrDurableInventory)
	}
	m, err := sc.ParseRetainedWorkspaceReferenceEvidence(raw, binding.RunID, binding.LeadID)
	if err != nil {
		return bad(err)
	}
	quote, count, err := chunkPageQuote(m.SharedContext.Bytes, m.SharedIndex.Bytes, offset, limit)
	if err != nil {
		return bad(err)
	}
	if checkpoint != nil {
		checkpoint("before-page-reservation")
	}
	// Exact predecessor CAS, no reload, retry, or rebase. Failed/lost fetches
	// consume their reservation. This immutable index is NOT h.Delivery.Index.
	h, _, err = s.reserve(ctx, h, old, quote, false, false)
	if err != nil {
		return bad(err)
	}
	raw, err = s.readRecordObject(ctx, sc.RetainedWorkspaceIndexPrefixV3, m.SharedIndex)
	if err != nil {
		return bad(err)
	}
	index, err := sc.ValidateRetainedWorkspaceIndexV3(raw, m)
	if err != nil {
		return bad(err)
	}
	data := make([]byte, 0, count)
	end := offset + count // count<=total-offset, proven by chunkPageQuote
	for i := offset / inventoryChunkBytes; i <= (end-1)/inventoryChunkBytes; i++ {
		raw, err = s.readRecordObject(ctx, sc.RetainedWorkspaceChunkPrefixV3, index.Chunks[i])
		if err != nil {
			return bad(err)
		}
		lo := max(offset-i*inventoryChunkBytes, 0)
		hi := min(end-i*inventoryChunkBytes, len(raw))
		data = append(data, raw[lo:hi]...)
	}
	if len(data) != count || ctx.Err() != nil {
		return bad(ErrDurableInventory)
	}
	current, _, err := s.headContext(ctx, binding.RunID)
	if err != nil || current.TaskID != task || current.Status != "READY" || current.Phase != h.Phase {
		return bad(ErrDurableInventory)
	}
	return RecordReferencePage{Binding: binding, TaskID: task, Artifact: artifact, Index: m.SharedIndex, Original: m.SharedContext, Offset: offset, Next: end, Total: m.SharedContext.Bytes, Data: data}, nil
}
