package sessionruntime

import (
	"errors"
	"math"
	"slices"
	"sync"
	"time"

	"lsp-trace/internal/manageddiagnostic"
	"lsp-trace/internal/managedprocess"
)

// Consumer-scope operation ownership, used by ordinary and B4 producers alike.
// B4 does not budget or retain this storage. There is no history, physical-byte
// ledger, platform predicate or default quota.
type diagnosticCaptureOptions struct {
	// Nil means absent. Zero explicitly permits no captured events. The actual
	// terminal counts as an event; omission is reported, never replaced by success.
	MaxEvents *uint64
}

var (
	errDiagnosticRef      = errors.New("diagnostic owner: invalid or unavailable reference")
	errDiagnosticLimit    = errors.New("diagnostic owner: explicit capture limit")
	errDiagnosticSequence = errors.New("diagnostic owner: identity sequence exhausted")
	errDiagnosticOutput   = errors.New("diagnostic owner: source output bound")
)

type diagnosticControlState uint8

const (
	diagnosticControlOpen diagnosticControlState = iota
	diagnosticControlClosed
	diagnosticControlReleased
	diagnosticControlDiscarded
)

type diagnosticOperationOwner struct {
	mu       sync.Mutex
	next     uint64
	stopping bool
	current  map[string]DiagnosticGenerationHandle
	owned    map[*diagnosticControl]struct{}

	// Test-only scheduling seam, nil in production. Set before concurrent use.
	// Invoked after validation at the copy boundary with mu still held; it must
	// not call owner methods. It never changes locking or admission semantics.
	beforeSnapshotCopy func()
}

type diagnosticAcquisitionScope struct {
	owner      *diagnosticOperationOwner
	generation DiagnosticGenerationHandle
	maxEvents  *uint64
	abandoned  bool
}

type diagnosticOperationMetadata struct {
	ProcessIdentity managedprocess.Identity
	Method          string
	DocumentURI     string
	Initialize      SessionMetadata
}

type diagnosticControl struct {
	sequence     uint64
	scope        *diagnosticAcquisitionScope
	state        diagnosticControlState
	producerDone bool
	consumerDone bool
	start        time.Time
	nextEvent    uint64
	events       []manageddiagnostic.Event
	omitted      uint64
	metadata     diagnosticOperationMetadata
}

// References name objects, never reusable slots. The recorder and consumer use
// distinct types; only the producer can establish its completion barrier.
type diagnosticOwnedRef struct {
	control  *diagnosticControl
	sequence uint64
}
type diagnosticRecorder struct {
	owner *diagnosticOperationOwner
	ref   diagnosticOwnedRef
}

func newDiagnosticOperationOwner() *diagnosticOperationOwner {
	return &diagnosticOperationOwner{current: make(map[string]DiagnosticGenerationHandle), owned: make(map[*diagnosticControl]struct{})}
}

// activate runs inside the Manager's locked generation-transition boundary.
// It invalidates new certification without destroying producer-owned storage.
func (o *diagnosticOperationOwner) activate(attempt manageddiagnostic.StartupAttemptID, sessionID string, generation uint64) (DiagnosticGenerationHandle, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	old := o.current[sessionID]
	if o.stopping || attempt == "" || sessionID == "" || generation == 0 || generation <= old.generation {
		return DiagnosticGenerationHandle{}, errDiagnosticRef
	}
	g := DiagnosticGenerationHandle{session: DiagnosticSessionHandle{attemptID: attempt, sessionID: sessionID, capability: new(diagnosticCapability)}, generation: generation}
	o.current[sessionID] = g
	return g, nil
}

// retire is called after the exact Manager Stop joins, under Manager.mu.
// Matching the complete capability prevents delayed old retirement from removing
// a fresh incarnation with the same session ID and numeric generation. Sources
// still owned by a producer remain until FinishProducer; copied sets are detached.
func (o *diagnosticOperationOwner) retire(g DiagnosticGenerationHandle) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	if g.session.capability == nil || o.current[g.session.sessionID] != g {
		return false
	}
	delete(o.current, g.session.sessionID)
	for c := range o.owned {
		// A joined Stop ends all scopes of this session, including earlier Restart
		// generations. A successor cannot be installed while Manager.mu is held.
		if c.scope.generation.session.sessionID == g.session.sessionID {
			c.scope.abandoned = true
			c.consumerDone = true
			if c.producerDone {
				o.clear(c, diagnosticControlReleased)
			}
		}
	}
	return true
}

func (o *diagnosticOperationOwner) scope(g DiagnosticGenerationHandle, options *diagnosticCaptureOptions) (*diagnosticAcquisitionScope, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.stopping || g.session.capability == nil || o.current[g.session.sessionID] != g {
		return nil, errDiagnosticRef
	}
	s := &diagnosticAcquisitionScope{owner: o, generation: g}
	if options != nil && options.MaxEvents != nil {
		n := *options.MaxEvents
		s.maxEvents = &n
	}
	return s, nil
}
func (s *diagnosticAcquisitionScope) begin(metadata diagnosticOperationMetadata) (diagnosticRecorder, diagnosticOwnedRef, error) {
	o := s.owner
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.stopping || s.abandoned || o.current[s.generation.session.sessionID] != s.generation {
		return diagnosticRecorder{}, diagnosticOwnedRef{}, errDiagnosticRef
	}
	if o.next == math.MaxUint64 {
		return diagnosticRecorder{}, diagnosticOwnedRef{}, errDiagnosticSequence
	}
	o.next++
	c := &diagnosticControl{sequence: o.next, scope: s, start: time.Now(), metadata: metadata}
	o.owned[c] = struct{}{}
	ref := diagnosticOwnedRef{control: c, sequence: c.sequence}
	return diagnosticRecorder{owner: o, ref: ref}, ref, nil
}
func (o *diagnosticOperationOwner) resolve(ref diagnosticOwnedRef) *diagnosticControl {
	c := ref.control
	if c == nil || ref.sequence == 0 {
		return nil
	}
	if _, ok := o.owned[c]; !ok {
		return nil
	}
	if c.sequence != ref.sequence {
		return nil
	}
	return c
}

// Describe permits metadata discovered by the producer (for example initialize
// capabilities) to be installed before terminal. Closed metadata is immutable.
func (r diagnosticRecorder) Describe(metadata diagnosticOperationMetadata) error {
	if r.owner == nil {
		return errDiagnosticRef
	}
	o := r.owner
	o.mu.Lock()
	defer o.mu.Unlock()
	c := o.resolve(r.ref)
	if c == nil || c.state != diagnosticControlOpen || c.producerDone {
		return errDiagnosticRef
	}
	c.metadata = metadata
	return nil
}

func (r diagnosticRecorder) Record(code uint16, count int64, flag bool) error {
	if r.owner == nil {
		return errDiagnosticRef
	}
	o := r.owner
	o.mu.Lock()
	defer o.mu.Unlock()
	c := o.resolve(r.ref)
	if c == nil || c.state != diagnosticControlOpen || c.producerDone {
		return errDiagnosticRef
	}
	return c.append(manageddiagnostic.Event{Kind: manageddiagnostic.EventOperation, Code: code, Count: count, Flag: flag})
}
func (c *diagnosticControl) append(e manageddiagnostic.Event) error {
	var err error
	if c.nextEvent == math.MaxUint64 {
		err = errDiagnosticSequence
	} else if c.scope.maxEvents != nil && uint64(len(c.events)) >= *c.scope.maxEvents {
		err = errDiagnosticLimit
	}
	if err != nil {
		if c.omitted < math.MaxUint64 {
			c.omitted++
		}
		return err
	}
	c.nextEvent++
	e.Sequence = c.nextEvent
	e.ElapsedNS = time.Since(c.start).Nanoseconds()
	c.events = append(c.events, e)
	return nil
}

// Terminal records only the supplied observed terminal. It is NOT producer join.
// Late calls fail without changing already-closed evidence or counters.
func (r diagnosticRecorder) Terminal(code uint16) error {
	if r.owner == nil {
		return errDiagnosticRef
	}
	if code != diagnosticEventTerminalResponse && code != diagnosticEventTerminalDeadline && code != diagnosticEventTerminalFailure {
		return errDiagnosticRef
	}
	o := r.owner
	o.mu.Lock()
	defer o.mu.Unlock()
	c := o.resolve(r.ref)
	if c == nil || c.state != diagnosticControlOpen || c.producerDone {
		return errDiagnosticRef
	}
	err := c.append(manageddiagnostic.Event{Kind: manageddiagnostic.EventTerminal, Code: code})
	c.state = diagnosticControlClosed
	return err
}

// FinishProducer is called only after producer work/readers have quiesced. If no
// terminal was observed, discard instead of fabricating completion. Abandonment
// cannot substitute for this barrier, even after a real terminal was recorded.
func (r diagnosticRecorder) FinishProducer() bool {
	if r.owner == nil {
		return false
	}
	o := r.owner
	o.mu.Lock()
	defer o.mu.Unlock()
	c := o.resolve(r.ref)
	if c == nil || c.producerDone {
		return false
	}
	c.producerDone = true
	if c.state == diagnosticControlOpen {
		o.clear(c, diagnosticControlDiscarded)
	} else if c.consumerDone {
		o.clear(c, diagnosticControlReleased)
	}
	return true
}
func (o *diagnosticOperationOwner) clear(c *diagnosticControl, state diagnosticControlState) {
	delete(o.owned, c)
	c.events = nil
	c.metadata = diagnosticOperationMetadata{}
	c.scope = nil
	c.start = time.Time{}
	c.nextEvent = 0
	c.omitted = 0
	c.state = state
}

// release relinquishes the consumer. False,nil means producer finish is still
// required; it does not claim storage was released. Repeated release refuses.
func (s *diagnosticAcquisitionScope) release(ref diagnosticOwnedRef) (bool, error) {
	o := s.owner
	o.mu.Lock()
	defer o.mu.Unlock()
	c := o.resolve(ref)
	if c == nil || c.scope != s || c.consumerDone {
		return false, errDiagnosticRef
	}
	c.consumerDone = true
	if !c.producerDone {
		return false, nil
	}
	o.clear(c, diagnosticControlReleased)
	return true, nil
}
func (s *diagnosticAcquisitionScope) abandon() {
	o := s.owner
	o.mu.Lock()
	defer o.mu.Unlock()
	s.abandoned = true
	for c := range o.owned {
		if c.scope == s {
			c.consumerDone = true
			if c.producerDone {
				o.clear(c, diagnosticControlReleased)
			}
		}
	}
}

// abandonAll closes admission and relinquishes consumers, but reports false
// while any producer still owns storage. It never joins or cancels transports.
func (o *diagnosticOperationOwner) abandonAll() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.stopping = true
	for c := range o.owned {
		c.scope.abandoned = true
		c.consumerDone = true
		if c.producerDone {
			o.clear(c, diagnosticControlReleased)
		}
	}
	clear(o.current)
	return len(o.owned) == 0
}

// snapshotSetFor certifies and defensively copies a nonempty exact-scope set,
// then releases its sources in the SAME critical section as generation checks.
// maxRecords is solely an output/source-projection limit, never a capture cap.
// Refusal leaves sources intact so the caller may retry or abandon the scope.
func (s *diagnosticAcquisitionScope) snapshotSetFor(attempt manageddiagnostic.StartupAttemptID, g DiagnosticGenerationHandle, refs []diagnosticOwnedRef, maxRecords int) (DiagnosticSnapshotSet, error) {
	o := s.owner
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.stopping || s.abandoned || attempt == "" || attempt != g.session.attemptID || g != s.generation || o.current[g.session.sessionID] != g || len(refs) == 0 {
		return DiagnosticSnapshotSet{}, errDiagnosticRef
	}
	if maxRecords < 1 || len(refs) > maxRecords {
		return DiagnosticSnapshotSet{}, errDiagnosticOutput
	}
	seen := make(map[*diagnosticControl]bool, len(refs))
	remaining := maxRecords
	var omitted uint64
	for _, ref := range refs {
		c := o.resolve(ref)
		if c == nil || c.scope != s || c.consumerDone || c.state != diagnosticControlClosed || !c.producerDone || seen[c] {
			return DiagnosticSnapshotSet{}, errDiagnosticRef
		}
		seen[c] = true
		if remaining < 1 || len(c.events) > remaining-1 {
			return DiagnosticSnapshotSet{}, errDiagnosticOutput
		}
		remaining -= 1 + len(c.events)
		if c.omitted > math.MaxUint64-omitted {
			return DiagnosticSnapshotSet{}, errDiagnosticOutput
		}
		omitted += c.omitted
	}
	if o.beforeSnapshotCopy != nil {
		o.beforeSnapshotCopy()
	}
	out := make([]DiagnosticSnapshot, 0, len(refs))
	for _, ref := range refs {
		c := ref.control
		m := c.metadata
		out = append(out, DiagnosticSnapshot{Operation: DiagnosticOperationHandle{generation: g, sequence: c.sequence}, Events: manageddiagnostic.EventSnapshot{Events: slices.Clone(c.events), Omitted: c.omitted, Closed: true}, ProcessIdentity: m.ProcessIdentity, Method: m.Method, DocumentURI: m.DocumentURI, Initialize: m.Initialize})
	}
	for _, ref := range refs {
		ref.control.consumerDone = true
		o.clear(ref.control, diagnosticControlReleased)
	}
	return DiagnosticSnapshotSet{attempt: attempt, sessionID: g.session.sessionID, generation: g.generation, operations: out, omitted: omitted, certified: g.session.capability}, nil
}
