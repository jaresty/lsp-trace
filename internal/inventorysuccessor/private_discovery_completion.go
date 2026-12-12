package inventorysuccessor

import (
	"context"
	"errors"
	"fmt"
	pa "lsp-trace/internal/partitionaccounting"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
	"sync/atomic"
)

// DiscoveryCompletion is evidence only: no session, owner or execution methods.
// The private record is allocated only after exact OBSERVED readback in Complete.
type DiscoveryCompletion struct{ record *completionRecord }
type RangeCapture struct {
	originalCount int
	originals     [16]struct {
		Prefix string
		Ref    publication.StoredObject
	}
	DocumentReadWork uint64 `json:",omitempty"`
	InlineEmpty      bool   `json:",omitempty"`
	Ref              publication.StoredObject
	Used             uint64
	Observation      string
	Members          string
}

func (r RangeCapture) CandidateOriginalCount() int { return r.originalCount }
func (r RangeCapture) CandidateOriginal(i int) (string, publication.StoredObject) {
	return r.originals[i].Prefix, r.originals[i].Ref
}
func (c DiscoveryCompletion) PartitionRun() string {
	if c.record == nil || c.record.coverage == nil {
		return ""
	}
	return c.record.coverage.Run
}
func (c DiscoveryCompletion) CaptureBounds() (count int, last RangeCapture, observationBytes uint64) {
	if c.record == nil || len(c.record.captured) == 0 {
		return
	}
	count = len(c.record.captured)
	return count, c.record.captured[count-1], c.record.observationBytes
}
func (c DiscoveryCompletion) CapturedRanges() []RangeCapture {
	if c.record == nil {
		return nil
	}
	return append([]RangeCapture(nil), c.record.captured...)
}

func (c DiscoveryCompletion) CaptureLifetime(fallback int64) int64 {
	if c.record != nil && c.record.preparedExpiry != nil {
		return *c.record.preparedExpiry
	}
	return fallback
}

// PreparedOwner identifies the owner link required before this child is usable.
// Legacy direct completion proofs do not require a prepared handoff link.
func (c DiscoveryCompletion) PreparedOwner() string {
	if c.record == nil {
		return ""
	}
	return c.record.preparedOwner
}

type completionRecord struct {
	preparedOwner    string
	fixtureFreshSeal bool
	preparedExpiry   *int64
	observationBytes uint64
	captured         []RangeCapture
	identity         string
	coverage         *pa.Coverage
	controllerHead   string
	charge           [14]uint64
}

// PartitionController returns a readback only after the admitted controller completes.
func (c DiscoveryCompletion) PartitionController() (string, [14]uint64, bool) {
	if c.record == nil || c.record.coverage == nil || !hashV2(c.record.controllerHead) {
		return "", [14]uint64{}, false
	}
	return c.record.controllerHead, c.record.charge, true
}

// PartitionAccounting returns detached metadata, not a new producer or claim.
func (c DiscoveryCompletion) PartitionAccounting() *pa.Coverage {
	if c.record == nil || c.record.coverage == nil {
		return nil
	}
	v := *c.record.coverage
	v.Ranges = append([]pa.Range(nil), v.Ranges...)
	for i := range v.Ranges {
		v.Ranges[i].Selections = append([]pa.Selection(nil), v.Ranges[i].Selections...)
		v.Ranges[i].Calls = append([]pa.Call(nil), v.Ranges[i].Calls...)
		v.Ranges[i].ObservedQueries = append([]pa.Query(nil), v.Ranges[i].ObservedQueries...)
		v.Ranges[i].Members = append([]pa.Member(nil), v.Ranges[i].Members...)
		v.Ranges[i].Unavailable = append([]pa.Gap(nil), v.Ranges[i].Unavailable...)
	}
	return &v
}

func (op PrivateDiscoveryOperationV2) CompletionEvidence() DiscoveryCompletion {
	if op.state == nil {
		return DiscoveryCompletion{}
	}
	op.state.mu.Lock()
	defer op.state.mu.Unlock()
	return DiscoveryCompletion{op.state.completion}
}

// DiscoveryProducer is scoped to the already admitted controller callback. Its
// expectation comes from that controller's acquisition, not the proposed proof.
func PartitionLeadID(ordinal int, id string) string { return fmt.Sprintf("range-%06d-%s", ordinal, id) }

type DiscoveryProducer struct{ slot *producerSlot }

func (p DiscoveryProducer) TakeFolderSources(c DiscoveryCompletion) (string, []sessionruntime.PrivateDiscoveryOwnedMethods, error) {
	id, e := p.TakeCompletion(c)
	if e != nil {
		return "", nil, e
	}
	return id, p.slot.mixed, nil
}

type producerSlot struct {
	mixed    []sessionruntime.PrivateDiscoveryOwnedMethods
	expected *completionRecord
	spent    atomic.Bool
}

var ErrDiscoveryProvenance = errors.New("discovery completion does not match the admitted producer")

var (
	ErrDiscoveryMismatch = fmt.Errorf("%w: proof mismatch", ErrDiscoveryProvenance)
	ErrDiscoverySpent    = fmt.Errorf("%w: slot spent", ErrDiscoveryProvenance)
)

func (p DiscoveryProducer) TakeCompletion(c DiscoveryCompletion) (string, error) {
	if p.slot == nil {
		return "", ErrDiscoveryProvenance
	}
	if !p.slot.spent.CompareAndSwap(false, true) {
		return "", ErrDiscoverySpent
	}
	if p.slot.expected == nil || c.record != p.slot.expected {
		return "", ErrDiscoveryMismatch
	}
	return c.record.identity, nil
}

func WithBoundFolderControllerV1(ctx context.Context, root *publication.Root, op PrivateDiscoveryOperationV2, child [14]uint64, consume func([14]uint64, string, DiscoveryProducer) error) error {
	return withBoundFolderController(ctx, root, op, child, false, consume)
}
func withBoundFolderController(ctx context.Context, root *publication.Root, op PrivateDiscoveryOperationV2, child [14]uint64, handoff bool, consume func([14]uint64, string, DiscoveryProducer) error) error {
	if consume == nil {
		return ErrDiscoveryProvenance
	}
	return withLocalFolderController(ctx, root, op, child, handoff, func(admitted [14]uint64, executable string) error {
		expected := op.CompletionEvidence().record
		if expected == nil {
			return ErrDiscoveryProvenance
		}
		slot := &producerSlot{expected: expected, mixed: []sessionruntime.PrivateDiscoveryOwnedMethods{op.OwnedMethods()}}
		defer slot.spent.Store(true)
		return consume(admitted, executable, DiscoveryProducer{slot})
	})
}

func (c DiscoveryCompletion) FixtureFreshSeal() bool {
	return c.record != nil && c.record.fixtureFreshSeal
}
