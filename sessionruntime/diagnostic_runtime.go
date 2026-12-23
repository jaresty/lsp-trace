package sessionruntime

import (
	"context"

	"lsp-trace/internal/manageddiagnostic"
	"lsp-trace/internal/managedprocess"
)

type diagnosticCapability struct{ identity byte }
type DiagnosticSessionHandle struct {
	attemptID  manageddiagnostic.StartupAttemptID
	sessionID  string
	capability *diagnosticCapability
}
type DiagnosticGenerationHandle struct {
	session    DiagnosticSessionHandle
	generation uint64
}

// DiagnosticOperationHandle is valid only within its explicit consumer scope.
// It is not a manager-history lookup key and cannot recreate released evidence.
type DiagnosticOperationHandle struct {
	generation DiagnosticGenerationHandle
	sequence   uint64
	ref        diagnosticOwnedRef
	scope      *diagnosticAcquisitionScope
}
type DiagnosticSnapshot struct {
	Operation       DiagnosticOperationHandle       `json:"-"`
	Events          manageddiagnostic.EventSnapshot `json:"-"`
	ProcessIdentity managedprocess.Identity         `json:"-"`
	Method          string                          `json:"-"`
	DocumentURI     string                          `json:"-"`
	Initialize      SessionMetadata                 `json:"-"`
}
type DiagnosticSnapshotSet struct {
	attempt    manageddiagnostic.StartupAttemptID
	sessionID  string
	generation uint64
	operations []DiagnosticSnapshot
	omitted    uint64
	certified  *diagnosticCapability
}

func (s DiagnosticSnapshotSet) AttemptID() manageddiagnostic.StartupAttemptID { return s.attempt }
func (s DiagnosticSnapshotSet) SessionID() string                             { return s.sessionID }
func (s DiagnosticSnapshotSet) Generation() uint64                            { return s.generation }
func (s DiagnosticSnapshotSet) Omitted() uint64                               { return s.omitted }
func (s DiagnosticSnapshotSet) Operations() []DiagnosticSnapshot {
	out := append([]DiagnosticSnapshot(nil), s.operations...)
	for i := range out {
		out[i].Events.Events = append([]manageddiagnostic.Event(nil), out[i].Events.Events...)
	}
	return out
}
func (s DiagnosticSnapshotSet) Certified() bool { return s.certified != nil }
func (s DiagnosticSnapshot) Handle() uint64     { return s.Operation.sequence }

const (
	diagnosticEventBegin uint16 = iota + 1
	diagnosticEventWriteAttempt
	diagnosticEventWriteComplete
	diagnosticEventReadComplete
	diagnosticEventMatched
	diagnosticEventUnmatched
	diagnosticEventLate
	diagnosticEventInitialized
	diagnosticEventCacheHit
	diagnosticEventTerminalResponse
	diagnosticEventTerminalDeadline
	diagnosticEventTerminalFailure
	diagnosticEventResponseDecoded
	diagnosticEventSemanticMatched
	diagnosticEventSemanticUnmatched
)

func DiagnosticEventName(code uint16) string {
	switch code {
	case diagnosticEventBegin:
		return "BEGIN"
	case diagnosticEventWriteAttempt:
		return "WRITE_ATTEMPT"
	case diagnosticEventWriteComplete:
		return "WRITE_COMPLETE"
	case diagnosticEventReadComplete:
		return "READ_COMPLETE"
	case diagnosticEventMatched:
		return "CORRELATED"
	case diagnosticEventUnmatched:
		return "UNCORRELATED"
	case diagnosticEventLate:
		return "LATE"
	case diagnosticEventInitialized:
		return "INITIALIZED"
	case diagnosticEventCacheHit:
		return "CACHE_HIT"
	case diagnosticEventTerminalResponse:
		return "TERMINAL_RESPONSE"
	case diagnosticEventTerminalDeadline:
		return "TERMINAL_DEADLINE"
	case diagnosticEventTerminalFailure:
		return "TERMINAL_FAILURE"
	case diagnosticEventResponseDecoded:
		return "RESPONSE_DECODED"
	case diagnosticEventSemanticMatched:
		return "SEMANTIC_MATCHED"
	case diagnosticEventSemanticUnmatched:
		return "SEMANTIC_UNMATCHED"
	default:
		return ""
	}
}

// DiagnosticCaptureOptions is independent of normalized runtime observation and
// operation limits. Nil options/MaxEvents means no application capture quota.
type DiagnosticCaptureOptions = diagnosticCaptureOptions
type diagnosticScopeContextKey struct{}
type DiagnosticScope struct{ scope *diagnosticAcquisitionScope }

func (s *DiagnosticScope) Abandon() {
	if s != nil && s.scope != nil {
		s.scope.abandon()
	}
}

// WithDiagnosticScope must precede readiness. Context propagation elects capture
// for ordinary and B4 producers alike. Startup aggregate diagnostics are separate.
func (m *Manager) WithDiagnosticScope(ctx context.Context, g DiagnosticGenerationHandle, options *DiagnosticCaptureOptions) (context.Context, *DiagnosticScope, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.sessions[g.session.sessionID]
	if ctx == nil || m.closed || r == nil || r.diagnosticGeneration != g {
		return ctx, nil, errDiagnosticRef
	}
	if r.diagnosticFailure != nil {
		return ctx, nil, r.diagnosticFailure
	}
	scope, err := m.diagnosticOwner.scope(g, options)
	if err != nil {
		return ctx, nil, err
	}
	return context.WithValue(ctx, diagnosticScopeContextKey{}, scope), &DiagnosticScope{scope: scope}, nil
}

// Lock order: Manager.mu -> diagnosticOwner.mu. Generation installation callers
// hold Manager.mu. Certification holds it through the owner's validation/copy/
// release, so no real manager transition can occur in a check/read gap. Owner
// methods never acquire Manager.mu.
func (m *Manager) newDiagnosticGeneration(attempt manageddiagnostic.StartupAttemptID, id string, generation uint64) (DiagnosticGenerationHandle, error) {
	g, err := m.diagnosticOwner.activate(attempt, id, generation)
	if err != nil {
		// Keep the optional diagnostic failure bound to the actual runtime record,
		// without issuing a capability or changing the public startup outcome.
		return DiagnosticGenerationHandle{session: DiagnosticSessionHandle{attemptID: attempt, sessionID: id}, generation: generation}, err
	}
	return g, nil
}
func (m *Manager) newDiagnosticOperation(ctx context.Context, g DiagnosticGenerationHandle, identity managedprocess.Identity) (DiagnosticOperationHandle, diagnosticRecorder) {
	s, _ := ctx.Value(diagnosticScopeContextKey{}).(*diagnosticAcquisitionScope)
	if s == nil || s.owner != m.diagnosticOwner || s.generation != g {
		return DiagnosticOperationHandle{}, diagnosticRecorder{}
	}
	recorder, ref, err := s.begin(diagnosticOperationMetadata{ProcessIdentity: identity})
	if err != nil {
		return DiagnosticOperationHandle{}, diagnosticRecorder{}
	}
	_ = recorder.Record(diagnosticEventBegin, 0, false)
	return DiagnosticOperationHandle{generation: g, sequence: ref.sequence, ref: ref, scope: s}, recorder
}
func (m *Manager) describeDiagnosticOperation(h DiagnosticOperationHandle, method, uri string, initialize SessionMetadata) {
	o := m.diagnosticOwner
	o.mu.Lock()
	defer o.mu.Unlock()
	c := o.resolve(h.ref)
	if c == nil || c.scope != h.scope || c.state != diagnosticControlOpen || c.producerDone {
		return
	}
	c.metadata.Method, c.metadata.DocumentURI, c.metadata.Initialize = method, uri, initialize
}
func (m *Manager) completeDiagnosticOperationLocked(h DiagnosticOperationHandle, c diagnosticRecorder, terminal uint16) {
	_ = c.Terminal(terminal)
}
func (m *Manager) completeDiagnosticOperation(h DiagnosticOperationHandle, c diagnosticRecorder, terminal uint16) {
	_ = c.Terminal(terminal)
}

// DiagnosticSnapshotSetFor consumes closed, quiesced sources in one explicit
// scope. Empty, foreign, open, stale and already-consumed sets are unavailable.
func (m *Manager) DiagnosticSnapshotSetFor(attempt manageddiagnostic.StartupAttemptID, g DiagnosticGenerationHandle, handles []DiagnosticOperationHandle, maxRecords int) (DiagnosticSnapshotSet, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.sessions[g.session.sessionID]
	if m.closed || r == nil || r.diagnosticGeneration != g || r.attemptID != attempt || len(handles) == 0 {
		return DiagnosticSnapshotSet{}, false
	}
	scope := handles[0].scope
	if scope == nil || scope.owner != m.diagnosticOwner {
		return DiagnosticSnapshotSet{}, false
	}
	refs := make([]diagnosticOwnedRef, len(handles))
	for i, h := range handles {
		if h.scope != scope || h.generation != g || h.sequence != h.ref.sequence {
			return DiagnosticSnapshotSet{}, false
		}
		refs[i] = h.ref
	}
	set, err := scope.snapshotSetFor(attempt, g, refs, maxRecords)
	return set, err == nil
}
