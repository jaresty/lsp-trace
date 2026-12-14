package sessionruntime

// Private discovery is a separate bounded resource enclosure. Limits are
// declarations, not funding. Opted-in original method/directional custody is
// retained during actual requests; neither metadata nor originals confer native
// admission, grouping authority, or inventory completeness.
import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"lsp-trace/internal/discoveryfailure"
	"reflect"
	"runtime/trace"
	"sync"
	"time"

	"lsp-trace/internal/lsp"
	"lsp-trace/internal/lspwire"
	"lsp-trace/internal/managedprocess"
	"lsp-trace/internal/session"
)

var ErrPrivateDiscovery = errors.New("private discovery enclosure refused")

type PrivateDiscoveryLimits struct {
	SourceBytes, RequestBytes, ResponseBytes, WireBytes, RetainedBytes, Work uint64
	// Messages counts logical inbound and outbound LSP frames, not raw writes.
	Messages, Requests      uint64
	FrameBytes, HeaderBytes uint64
}

func (l PrivateDiscoveryLimits) Valid() bool {
	return l.SourceBytes > 1 && l.SourceBytes <= 16*(MaxDocumentSupplyBytes+1) &&
		l.RequestBytes > 0 && l.RequestBytes <= 64<<20 && l.ResponseBytes > 0 && l.ResponseBytes <= 64<<20 &&
		l.WireBytes > 0 && l.WireBytes <= 128<<20 && l.RetainedBytes > 0 && l.RetainedBytes <= 512<<20 &&
		l.Work > 0 && l.Work <= 1<<32 && l.Messages > 0 && l.Messages <= 4096 && l.Requests > 0 && l.Requests <= 1024 &&
		l.FrameBytes > 0 && l.FrameBytes <= 4<<20 && l.HeaderBytes > 0 && l.HeaderBytes <= 16<<10
}

type FolderMixedDepths struct {
	Enabled  bool
	Down, Up int
}
type PrivateDiscoveryConstruction struct {
	// IndexedOrdinaryAckWait bounds only the graceful reply on a fresh indexed folder start.
	IndexedOrdinaryAckWait bool
	FolderDepths           FolderMixedDepths
	FrozenDigests          [16][32]byte // all zero is the historical, non-resumed route
	FrozenReadCaps         [16]uint32   // zero preserves the legacy full-size per-read bound
	// OrdinaryLinuxPolicy is a new, explicit logical policy binding. Zero retains
	// legacy semantics; nonzero must be matched by a successor committed permit.
	OrdinaryLinuxPolicy managedprocess.OrdinaryLinuxQuoteV1
	// Bound into the execution fingerprint; retention spends the existing pools.
	CaptureOwnedMethods   bool
	CapturePartitionCalls bool // freeze bounded display observations at range completion
	FrozenCensusTraffic   bool // Authorized frozen work; independent of cleanup and acknowledgement options.
	PartitionOnlyRecovery bool // No durable candidate prefix within this partition grant.
	PreparedDirectCleanup bool // prepared nonterminal Darwin range; not group verification
	CaptureCallDirections PrivateCallDirections
	// This factory is invoked only inside the already reserved operation. It
	// constructs a process starter, never target/native authority.
	NewStarter func() (Starter, error)
	Start      StartRequest
	Limits     PrivateDiscoveryLimits
	Deadline   time.Time
	Members    []PrivateDiscoveryMember
	// Optional caller-preverified diagnostics, not runtime identity/authority.
	Fingerprints PrivateDiscoveryFingerprints
	// Original monotonic funded-window anchor, supplied only by its trusted
	// owner. The operation installs its reserve snapshot, overriding caller
	// values. The runner rejects wall-clock-only anchors and never invents one.
	DiagnosticAnchor time.Time
	// Explicit opt-in only. Admission is overwritten by the reserved operation.
	FailureCapture   *PrivateDiscoveryCaptureOptions
	CaptureAdmission PrivateDiscoveryCaptureAdmission
}
type PrivateDiscoveryMember struct{ Path, URI, LanguageID string }
type PrivateDiscoveryObservation struct {
	candidateResidual *candidateRuntimeResidual
	// Ordinary partition-only reservations, including nonrefundable failed attempts.
	TraversalMessages, TraversalRequests uint64                     `json:"-"`
	Candidates                           FolderCandidateObservation `json:"-"`
	OwnedMethods                         PrivateDiscoveryOwnedMethods
	CleanupJoined                        bool
	Failed                               bool
	ResponseFacts                        PrivateDiscoveryResponseFacts
	SuppliedDocuments                    PrivateDiscoverySuppliedDocuments
}

type privateDiscoveryContextKey struct{}
type privateDiscoveryWindow struct {
	firstMixedCheck            string
	firstDelivery              censusDelivery
	lastSliceAt                time.Time
	folderDepths               FolderMixedDepths
	expectedDigests            map[string][32]byte
	readCaps                   map[string]uint32
	ownedMethods               *privateDiscoveryOwnedMethods
	ownedReleased              bool
	ownedCallFailed            bool
	mu                         sync.Mutex
	ctx                        context.Context
	limits, remaining          PrivateDiscoveryLimits
	messagesUsed, requestsUsed uint64
	failed                     bool
	retainedSpend              PrivateDiscoveryRetainedSpend
	acquisition                acquisitionDiagnostic
	cleanupDiagnostic          PrivateCleanupDiagnostic
	refusal                    PrivateDiscoveryRefusal
	manager                    *Manager
	child                      *privateDiscoveryChild
	backendCtx                 context.Context
	expectedSpec               managedprocess.Spec
	backendOwner               *managedprocess.Manager
	backendProfile             managedprocess.PrivateProviderWindowProfile
	backendPaid                bool
	frozenCensusTraffic        bool
	partitionOnlyRecovery      bool
	indexedOrdinaryAckWait     bool
	preparedDirect             bool
	ordinaryLinux              managedprocess.OrdinaryLinuxQuoteV1
	responseFacts              *PrivateDiscoveryResponseFacts
	capture                    *privateDiscoveryCapture
	// Preparation uncertainty exists independently of a capture owner, the
	// first functional refusal and accounting poison. It is monotonic.
	capturePreparationUncertain          bool
	diagnosticAnchor, diagnosticDeadline time.Time
}

// Pay the entire nonrefundable backend pool, not retained bytes observed later.
// Census shares one 4096-byte pool across two invocations; scratch/parser/member bookkeeping
// has an additional fixed retained/work allowance. No new currency is created.
func (w *privateDiscoveryWindow) prepayBackend() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.backendPaid || w.failed || w.ctx.Err() != nil {
		w.failLocked(PrivateDiscoveryRefusal{Stage: PrivateDiscoveryBackend})
		return false
	}
	if w.ordinaryLinux != (managedprocess.OrdinaryLinuxQuoteV1{}) {
		q, ok := managedprocess.QuoteOrdinaryLinuxV1(w.ordinaryLinux.Request)
		if !ok || q != w.ordinaryLinux {
			w.failLocked(PrivateDiscoveryRefusal{Stage: PrivateDiscoveryBackend})
			return false
		}
		// Admission checks the exact policy and managed backend before effects.
		// Byte read and retention-append passes use the base discovery pool; fixed storage,
		// named operation sites, copies and census use their distinct policy pools.
		// No legacy 65536 work slack or Darwin census allowance is recycled here.
		raw := uint64(managedprocess.PrivateProviderStderrReadLimit) + q.CensusResponse
		retained := q.Request.Input.StderrRetention + managedprocess.PrivateProviderStderrScratch + q.CensusRetained
		work := 32 * (uint64(managedprocess.PrivateProviderStderrReadLimit) + q.Request.Input.StderrRetention)
		for _, n := range []uint64{q.Work, q.CensusWork} {
			if n > ^uint64(0)-work {
				w.failLocked(PrivateDiscoveryRefusal{Stage: PrivateDiscoveryBackend})
				return false
			}
			work += n
		}
		if !w.reserveLocked(PrivateDiscoveryBackend, privateDiscoveryCharge{&w.remaining.ResponseBytes, raw}, privateDiscoveryCharge{&w.remaining.WireBytes, raw}, privateDiscoveryCharge{&w.remaining.RetainedBytes, retained}, privateDiscoveryCharge{&w.remaining.Work, work}) {
			return false
		}
		w.backendPaid = true
		return true
	}
	raw := uint64(managedprocess.PrivateProviderStderrReadLimit + managedprocess.PrivateProviderCensusReadLimit)
	retained := uint64(managedprocess.PrivateProviderStderrReadLimit + managedprocess.PrivateProviderStderrScratch + 16384)
	work := 32*(raw+retained) + 65536
	if !w.reserveLocked(PrivateDiscoveryBackend, privateDiscoveryCharge{&w.remaining.ResponseBytes, raw}, privateDiscoveryCharge{&w.remaining.WireBytes, raw}, privateDiscoveryCharge{&w.remaining.RetainedBytes, retained}, privateDiscoveryCharge{&w.remaining.Work, work}) {
		return false
	}
	w.backendPaid = true
	return true
}

// Adds only the already-parent-funded backend vector. This is arithmetic, not
// backend admission; the public runner's explicit nonzero-policy refusal stays.
func ordinaryLinuxBackendPoolsV1(base PrivateDiscoveryLimits, q managedprocess.OrdinaryLinuxQuoteV1) (PrivateDiscoveryLimits, bool) {
	expected, ok := managedprocess.QuoteOrdinaryLinuxV1(q.Request)
	if !ok || expected != q {
		return base, false
	}
	add := func(dst *uint64, n uint64) bool {
		if n > ^uint64(0)-*dst {
			return false
		}
		*dst += n
		return true
	}
	if !add(&base.ResponseBytes, q.CensusResponse) || !add(&base.WireBytes, q.CensusWire) || !add(&base.RetainedBytes, q.CensusRetained) || !add(&base.Work, q.Work) || !add(&base.Work, q.CensusWork) {
		return PrivateDiscoveryLimits{}, false
	}
	return base, true
}

// bindManaged is reached from the actual concrete ManagedStarter before its
// Manager.Start. One context belongs to the complete discovery lifetime; retries
// may inspect it but cannot install a fresh residual or change owner/spec/time.
func (w *privateDiscoveryWindow) bindManaged(ctx context.Context, m *managedprocess.Manager, spec managedprocess.Spec) (context.Context, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	d, ok := w.ctx.Deadline()
	if !ok || ctx.Err() != nil || w.ctx.Err() != nil || w.failed || !w.backendPaid || !reflect.DeepEqual(spec, w.expectedSpec) {
		w.failLocked(PrivateDiscoveryRefusal{Stage: PrivateDiscoveryUnknownStage})
		return nil, ErrPrivateDiscovery
	}
	p := m.PrivateProviderWindowProfile()
	ordinary := w.ordinaryLinux != (managedprocess.OrdinaryLinuxQuoteV1{})
	backendMatch := !ordinary && p.LocalDarwin && !p.OrdinaryLinux || ordinary && p.OrdinaryLinux && p.LinuxOwnedGroupCandidate && !p.LocalDarwin && uint64(p.StderrRetention) == w.ordinaryLinux.Request.Input.StderrRetention
	if !p.Available || !backendMatch || p.StderrReadLimit != managedprocess.PrivateProviderStderrReadLimit || p.StderrScratch != managedprocess.PrivateProviderStderrScratch || p.CensusReadLimit != managedprocess.PrivateProviderCensusReadLimit || p.StderrRetention < 0 || p.StderrRetention > managedprocess.PrivateProviderStderrReadLimit {
		w.failLocked(PrivateDiscoveryRefusal{Stage: PrivateDiscoveryUnknownStage})
		return nil, ErrPrivateDiscovery
	}
	if w.backendOwner != nil {
		if w.backendOwner != m || w.backendProfile != p {
			w.failLocked(PrivateDiscoveryRefusal{Stage: PrivateDiscoveryUnknownStage})
			return nil, ErrPrivateDiscovery
		}
		return w.backendCtx, nil
	}
	var bound context.Context
	var e error
	if ordinary {
		bound, e = m.OrdinaryLinuxPrepaidContextV1(w.ctx, p, d, w.ordinaryLinux)
	} else {
		bound, e = m.PrivateProviderWindowContext(w.ctx, p, d)
	}
	if e != nil {
		w.failLocked(PrivateDiscoveryRefusal{Stage: PrivateDiscoveryUnknownStage})
		return nil, ErrPrivateDiscovery
	}
	w.backendOwner = m
	w.backendProfile = p
	w.backendCtx = bound
	return bound, nil
}
func privateDiscoveryFrom(ctx context.Context) *privateDiscoveryWindow {
	if ctx == nil {
		return nil
	}
	w, _ := ctx.Value(privateDiscoveryContextKey{}).(*privateDiscoveryWindow)
	return w
}
func (w *privateDiscoveryWindow) spend(field *uint64, n uint64) bool {
	return w.spendAt(privateDiscoveryNoSite, field, n)
}
func (w *privateDiscoveryWindow) spendAt(site PrivateDiscoverySite, field *uint64, n uint64) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.reserveAtLocked(site, PrivateDiscoveryAccounting, privateDiscoveryCharge{field, n})
}
func (w *privateDiscoveryWindow) work(n uint64) bool { return w.spend(&w.remaining.Work, n) }
func (w *privateDiscoveryWindow) sourceLimit() int   { return w.sourceLimitFor("") }
func (w *privateDiscoveryWindow) sourceLimitFor(uri string) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.failed || w.ctx.Err() != nil {
		w.failLocked(PrivateDiscoveryRefusal{Stage: PrivateDiscoverySource})
		return 0
	}
	if w.remaining.SourceBytes <= 1 {
		w.failLocked(PrivateDiscoveryRefusal{Stage: PrivateDiscoverySource, Currency: PrivateDiscoverySourceBytes, Requested: 2, Remaining: w.remaining.SourceBytes, AmountsAvailable: true})
		return 0
	}
	n := w.remaining.SourceBytes - 1
	if bound := w.readCaps[uri]; bound != 0 {
		n = min(n, uint64(bound))
	}
	if n > MaxDocumentSupplyBytes {
		n = MaxDocumentSupplyBytes
	}
	// n is capped by MaxDocumentSupplyBytes before multiplication. Reserve all
	// currencies, including the rejecting byte, before counters or source opens.
	cost := 32*(n+1) + 65536
	if !w.reserveLocked(PrivateDiscoverySource, privateDiscoveryCharge{&w.remaining.SourceBytes, n + 1}, privateDiscoveryCharge{&w.remaining.Work, cost}, privateDiscoveryCharge{&w.remaining.RetainedBytes, 16 * (n + 1)}) {
		return 0
	}
	return int(n)
}

// For ordinary partition traversal the configured message width bounds each
// operation, not the lifetime. Record lifetime debits independently of it.
func (w *privateDiscoveryWindow) traversalCounter(field *uint64) *uint64 {
	if !w.frozenCensusTraffic {
		return nil
	}
	switch field {
	case &w.remaining.Messages:
		return &w.messagesUsed
	case &w.remaining.Requests:
		return &w.requestsUsed
	}
	return nil
}

func (w *privateDiscoveryWindow) quoteRequest(params int) bool {
	if params < 0 || params > 64<<10 {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.reserveLocked(PrivateDiscoveryAccounting, privateDiscoveryCharge{&w.remaining.Requests, 1}, privateDiscoveryCharge{&w.remaining.Work, 16 * (uint64(params) + 4096)})
}
func (w *privateDiscoveryWindow) frame(c wireChild) (lspwire.Message, lspwire.ReadFrameObservation, []byte, bool, error) {
	dc, ok := privateDiscoveryBase(c)
	if !ok {
		w.mu.Lock()
		w.failLocked(PrivateDiscoveryRefusal{Stage: PrivateDiscoveryFrame})
		w.mu.Unlock()
		return lspwire.Message{}, lspwire.ReadFrameObservation{}, nil, false, ErrPrivateDiscovery
	}
	f, err := w.frameRecord(dc)
	if err != nil {
		return lspwire.Message{}, lspwire.ReadFrameObservation{}, nil, false, err
	}
	return f.message, f.observation, f.raw, true, nil
}

type privateDiscoveryStarter struct {
	next   Starter
	window *privateDiscoveryWindow
}

func (s privateDiscoveryStarter) Start(ctx context.Context, spec managedprocess.Spec) (Child, managedprocess.StartObservation) {
	if s.window.backendOwner != nil && s.window.backendProfile.LocalDarwin && !s.window.preparedDirect {
		return nil, managedprocess.StartObservation{Kind: managedprocess.StartUnavailable, Reason: "Darwin process group census unavailable"}
	}
	if s.window.ctx.Err() != nil || !s.window.work(65536) {
		return nil, managedprocess.StartObservation{Kind: managedprocess.StartUnavailable, Reason: "private discovery refused"}
	}
	c, o := s.next.Start(s.window.ctx, spec)
	if c != nil {
		wc, ok := c.(wireChild)
		if !ok {
			c.Teardown(s.window.ctx)
			c.Close()
			return nil, managedprocess.StartObservation{Kind: managedprocess.StartUnavailable, Reason: "private discovery wire unavailable"}
		}
		d := &privateDiscoveryChild{wireChild: wc, window: s.window}
		if p, exact := c.(*managedprocess.Process); exact && s.window.preparedDirect && s.window.backendProfile.LocalDarwin && s.window.backendOwner != nil {
			d.preparedDirect = p
		}
		s.window.mu.Lock()
		s.window.child = d
		s.window.mu.Unlock()
		// Only the actual managed process may expose the closed grant path.
		// Interface presence (or merely a Linux lifecycle) is not an allowance.
		if p, ok := c.(*managedprocess.Process); ok && p.LinuxExportReservationBoundV1() {
			if o.Kind != managedprocess.StartStarted && s.window.ordinaryLinux != (managedprocess.OrdinaryLinuxQuoteV1{}) {
				// Failed startup has no published runtime session to own cleanup.
				// Consume the pre-start ticket; this does not renew native time.
				if grant, e := p.ReserveReapExportV1(1); e == nil {
					d.teardown = p.ReconcileReapGrantedV1(context.Background(), 1, grant)
				}
				d.Close()
			}
			return &privateDiscoveryGrantedChild{privateDiscoveryChild: d, delegate: p}, o
		}
		return d, o
	}
	return c, o
}

type privateDiscoveryChild struct {
	wireChild
	window                  *privateDiscoveryWindow
	observationMu           sync.Mutex
	shutdownDeadlineBytes   *uint64
	shutdown                IndexedShutdownDiagnostic
	preparedDirect          *managedprocess.Process // exact concrete child only
	teardownOnce, closeOnce sync.Once
	teardown                managedprocess.TeardownObservation
	resources               managedprocess.ResourceObservation
}

// privateDiscoveryGrantedChild preserves the ordinary/Darwin method set. The
// named delegate prevents accidental optional-method promotion. The base remains
// window.child and owns the one teardown/close cache.
type privateDiscoveryGrantedChild struct {
	*privateDiscoveryChild
	delegate *managedprocess.Process
	// Immutable after publication under Manager.mu; never lazily rebound.
	manager    *Manager
	session    *runtimeSession
	id         string
	generation uint64
}

// Closed exact-type classification: arbitrary wrappers cannot opt into private
// discovery accounting by implementing an unwrap interface.
func privateDiscoveryBase(child Child) (*privateDiscoveryChild, bool) {
	switch c := child.(type) {
	case *privateDiscoveryChild:
		return c, c != nil
	case *privateDiscoveryGrantedChild:
		if c != nil {
			return c.privateDiscoveryChild, c.privateDiscoveryChild != nil
		}
	}
	return nil, false
}

// Called only at publication, under Manager.mu. The runtime retains the original
// variant so replacing both process and reap.child cannot regain legacy fallback.
func (m *Manager) bindDiscoveryGrantLocked(id string, r *runtimeSession) {
	r.discoveryGrant = nil
	if c, ok := r.process.(*privateDiscoveryGrantedChild); ok {
		if c.manager == nil {
			c.manager, c.session, c.id, c.generation = m, r, id, r.record.Generation
		}
		r.discoveryGrant = c
	}
}

func (c *privateDiscoveryGrantedChild) exactOwnerLocked(m *Manager, r *runtimeSession, id string) bool {
	if c == nil || c.manager != m || c.session != r || c.id != id ||
		r == nil || r.record.SessionID != id || r.record.Generation != c.generation ||
		m.sessions[id] != r || r.process != c || c.privateDiscoveryChild == nil ||
		c.window == nil || c.wireChild != c.delegate {
		return false
	}
	c.window.mu.Lock()
	sameBase := c.window.child == c.privateDiscoveryChild
	c.window.mu.Unlock()
	// No window lock is held when acquiring the allowance mutex.
	return sameBase && c.delegate.LinuxExportReservationBoundV1()
}

// Once selected, denial must never fall back to public reconciliation.
func (*privateDiscoveryGrantedChild) LinuxExportReservationV1() bool { return true }
func (c *privateDiscoveryGrantedChild) ReserveReapExportV1(generation uint64) (managedprocess.ReapExportGrantV1, error) {
	if c.manager == nil || generation != c.generation {
		return managedprocess.ReapExportGrantV1{}, ErrPrivateDiscovery
	}
	return c.delegate.ReserveReapExportV1(generation)
}
func (c *privateDiscoveryGrantedChild) ReconcileReapGrantedV1(ctx context.Context, generation uint64, grant managedprocess.ReapExportGrantV1) managedprocess.TeardownObservation {
	if c.manager == nil || generation != c.generation {
		return managedprocess.TeardownObservation{}
	}
	// Manager admitted this exact dispatch under its lock. A replacement after
	// admission may not revoke old-owner cleanup; completion publication is still
	// independently guarded by Manager. Do not consult window.ctx or its deadline.
	observed := c.delegate.ReconcileReapGrantedV1(ctx, generation, grant)
	if observed.Death.Reap.Kind == managedprocess.ReapComplete &&
		(observed.Death.Kind == managedprocess.DeathExited || observed.Death.Kind == managedprocess.DeathSignaled) {
		c.observationMu.Lock()
		c.teardown = observed
		c.observationMu.Unlock()
	}
	return observed
}

func (c *privateDiscoveryChild) Stdin() io.WriteCloser {
	return privateDiscoveryWriter{c.wireChild.Stdin(), c.window}
}
func (c *privateDiscoveryChild) Stdout() io.ReadCloser {
	return privateDiscoveryReader{c.wireChild.Stdout(), c.window}
}
func (c *privateDiscoveryChild) Teardown(context.Context) managedprocess.TeardownObservation {
	c.teardownOnce.Do(func() {
		var observed managedprocess.TeardownObservation
		if c.preparedDirect != nil {
			observed = c.preparedDirect.TeardownPreparedDirect(c.window.ctx)
		} else {
			observed = c.wireChild.Teardown(c.window.ctx)
		}
		c.observationMu.Lock()
		c.teardown = observed
		c.observationMu.Unlock()
	})
	c.observationMu.Lock()
	defer c.observationMu.Unlock()
	return c.teardown
}
func (c *privateDiscoveryChild) Close() managedprocess.ResourceObservation {
	c.closeOnce.Do(func() {
		observed := c.wireChild.Close()
		c.observationMu.Lock()
		c.resources = observed
		c.observationMu.Unlock()
	})
	c.observationMu.Lock()
	defer c.observationMu.Unlock()
	return c.resources
}
func (c *privateDiscoveryChild) cleanupJoined() bool { return c.cleanupCondition() == "" }

// cleanupCondition reads the stored observations once, in join decision order.
func (c *privateDiscoveryChild) cleanupCondition() string {
	var ignored string
	return c.cleanupConditionObserved(&ignored)
}

func (c *privateDiscoveryChild) cleanupConditionObserved(cause *string) string {
	var d PrivateCleanupDiagnostic
	condition := c.cleanupDiagnosticObserved(&d)
	*cause = d.StderrDeliveryCause
	return condition
}

func (c *privateDiscoveryChild) cleanupDiagnosticObserved(d *PrivateCleanupDiagnostic) string {
	c.observationMu.Lock()
	defer c.observationMu.Unlock()
	d.IndexedShutdownDiagnostic = c.shutdown
	if c.shutdownDeadlineBytes != nil {
		n := *c.shutdownDeadlineBytes
		d.ShutdownDeadlineBytes = &n
	}
	death, group := c.teardown.Death, c.teardown.Census
	switch {
	case death.Reap.Kind != managedprocess.ReapComplete:
		return "reap_incomplete"
	case c.resources.Kind != managedprocess.ResourcesClosed:
		return "resources_not_closed"
	case death.StderrDelivery.Err != nil:
		d.PreparedDirectTrigger = c.teardown.PreparedDirectTrigger
		d.PrivateStderrCloseInitiated = c.teardown.PrivateStderrCloseInitiated
		switch death.StderrDelivery.PrivateStderrCause {
		case "reader_admission_denied", "reader_closed":
			d.StderrDeliveryCause = death.StderrDelivery.PrivateStderrCause
		default:
			d.StderrDeliveryCause = "unknown"
		}
		return "stderr_delivery_error"
	}
	if c.preparedDirect != nil {
		switch {
		case death.Reap.Err != nil:
			return "reap_error"
		case c.resources.Err != nil:
			return "resource_error"
		case death.Kind != managedprocess.DeathExited && death.Kind != managedprocess.DeathSignaled:
			return "death_unconfirmed"
		case group != (managedprocess.GroupCensusObservation{NotChecked: true}):
			if group.Members > 0 {
				return "observed_survivor"
			}
			return "direct_census_mismatch"
		case c.preparedDirect.KnownGroupSurvivor():
			return "observed_survivor"
		}
	} else if group.NotChecked || !group.Bounded || group.Truncated || group.Err != nil || group.Members != 0 {
		return "unavailable"
	}
	return ""
}
func (c *privateDiscoveryChild) Observe() managedprocess.SurvivorObservation {
	if o, ok := c.wireChild.(interface {
		Observe() managedprocess.SurvivorObservation
	}); ok {
		return o.Observe()
	}
	return managedprocess.SurvivorObservation{Kind: managedprocess.SurvivorRunning}
}
func (c *privateDiscoveryChild) ReconcileReap(ctx context.Context) managedprocess.TeardownObservation {
	if c.preparedDirect != nil {
		// Failed direct cleanup never becomes authorized through reconciliation.
		return managedprocess.TeardownObservation{Census: managedprocess.GroupCensusObservation{NotChecked: true}}
	}
	if r, ok := c.wireChild.(reapReconciler); ok {
		return r.ReconcileReap(c.window.ctx)
	}
	return managedprocess.TeardownObservation{}
}

type privateDiscoveryWriter struct {
	io.WriteCloser
	w *privateDiscoveryWindow
}

func (x privateDiscoveryWriter) frameCharges(n uint64) [3]privateDiscoveryCharge {
	return [3]privateDiscoveryCharge{{&x.w.remaining.Messages, 1}, {&x.w.remaining.RequestBytes, n}, {&x.w.remaining.WireBytes, n}}
}

// An unframed write never reaches stdin. Preserve pre-effect currency diagnostics
// when the raw operation would also have exceeded its budget.
func (x privateDiscoveryWriter) Write(p []byte) (int, error) {
	x.w.mu.Lock()
	defer x.w.mu.Unlock()
	charges := x.frameCharges(uint64(len(p)))
	if x.w.canReserveLocked(PrivateDiscoveryWrite, charges[:]...) {
		x.w.failLocked(PrivateDiscoveryRefusal{Stage: PrivateDiscoveryWrite})
	}
	return 0, ErrPrivateDiscovery
}

// Reservation is nonrefundable on error or short delivery. No residual credit
// is stored on the child or window; only this encoder operation can spend it.
func (x privateDiscoveryWriter) WriteLSPFrame(f lspwire.OutboundFrame) error {
	left := f.Bytes()
	x.w.mu.Lock()
	if left == 0 {
		x.w.failLocked(PrivateDiscoveryRefusal{Stage: PrivateDiscoveryWrite})
		x.w.mu.Unlock()
		return ErrPrivateDiscovery
	}
	charges := x.frameCharges(left)
	ok := x.w.reserveLocked(PrivateDiscoveryWrite, charges[:]...)
	x.w.mu.Unlock()
	if !ok {
		return ErrPrivateDiscovery
	}
	defer func() { left = 0 }() // revoke any unspent bytes even on failure
	err := f.Forward(frameChunkWriter(func(p []byte) (int, error) {
		x.w.mu.Lock()
		if uint64(len(p)) > left || x.w.failed || x.w.ctx.Err() != nil {
			x.w.failLocked(PrivateDiscoveryRefusal{Stage: PrivateDiscoveryWrite})
			x.w.mu.Unlock()
			return 0, ErrPrivateDiscovery
		}
		x.w.mu.Unlock()
		n, err := x.WriteCloser.Write(p)
		if n < 0 || n > len(p) {
			return 0, io.ErrShortWrite
		}
		left -= uint64(n)
		return n, err
	}))
	if err == nil && left != 0 {
		return io.ErrShortWrite
	}
	return err
}

type privateDiscoveryReader struct {
	io.ReadCloser
	w *privateDiscoveryWindow
}

func (x privateDiscoveryReader) Read(p []byte) (int, error) {
	x.w.mu.Lock()
	if x.w.failed || x.w.ctx.Err() != nil {
		x.w.failLocked(PrivateDiscoveryRefusal{Stage: PrivateDiscoveryRead})
		x.w.mu.Unlock()
		return 0, ErrPrivateDiscovery
	}
	n := min(uint64(len(p)), x.w.remaining.ResponseBytes, x.w.remaining.WireBytes)
	if n == 0 {
		field := &x.w.remaining.ResponseBytes
		if x.w.remaining.WireBytes == 0 {
			field = &x.w.remaining.WireBytes
		}
		if len(p) == 0 {
			x.w.failLocked(PrivateDiscoveryRefusal{Stage: PrivateDiscoveryRead})
		} else {
			x.w.reserveLocked(PrivateDiscoveryRead, privateDiscoveryCharge{field, 1})
		}
		x.w.mu.Unlock()
		return 0, ErrPrivateDiscovery
	}
	// Reserve before the syscall, not after observing the length. Short reads do
	// not refund logical currency. The caller never receives unadmitted bytes.
	x.w.remaining.ResponseBytes -= n
	x.w.remaining.WireBytes -= n
	x.w.mu.Unlock()
	return x.ReadCloser.Read(p[:int(n)])
}

// FrozenPartitionWindow includes the acquisition ceiling and checked cleanup reserve.
const FrozenPartitionWindow = 2*time.Minute + indexedResponseBudget

// RunPrivateDiscovery constructs and owns the entire Manager lifetime. Callers
// must hold a confirmed kernel reservation before calling this concrete runner.
// The runner itself creates no funding, kernel records, native proof or grants.
func RunPrivateDiscovery(parent context.Context, c PrivateDiscoveryConstruction, consume func(context.Context, *PrivateDiscoverySession) error) (observation PrivateDiscoveryObservation, err error) {
	observation.Failed = true
	// The independently reserved operation validates both construction identities
	// before this runner. Never reinterpret a legacy/Darwin policy as Linux.
	if c.OrdinaryLinuxPolicy != (managedprocess.OrdinaryLinuxQuoteV1{}) {
		q, ok := managedprocess.QuoteOrdinaryLinuxV1(c.OrdinaryLinuxPolicy.Request)
		if !ok || q != c.OrdinaryLinuxPolicy || !managedprocess.OrdinaryLinuxSupportedV1() || c.Start.Process.Env == nil || q.Request.Input.IdentityPasses != 2 || q.Request.Input.MemberEntries != uint64(len(c.Members)) || q.Request.Input.ProviderEntries != uint64(len(c.Start.RelationProviders)) || q.Request.Input.ArgumentEntries != uint64(len(c.Start.Process.Args)) || q.Request.Input.EnvironmentEntries != uint64(len(c.Start.Process.Env)) || !c.Start.Deadline.Equal(c.Deadline) {
			return observation, ErrPrivateDiscovery
		}
	}
	now := time.Now()
	window := 15 * time.Second
	if c.FrozenCensusTraffic && c.PartitionOnlyRecovery {
		window = FrozenPartitionWindow
	}
	if !c.Fingerprints.Valid() || !c.DiagnosticAnchor.IsZero() && (c.DiagnosticAnchor == c.DiagnosticAnchor.Round(0) || c.DiagnosticAnchor.After(now) || !c.Deadline.After(c.DiagnosticAnchor) || c.Deadline.Sub(c.DiagnosticAnchor) > window) {
		return observation, ErrPrivateDiscovery
	}
	if c.CaptureCallDirections & ^(PrivateCallsIncoming|PrivateCallsOutgoing) != 0 || c.CaptureCallDirections != 0 && !c.CaptureOwnedMethods {
		return observation, ErrPrivateDiscovery
	}
	if parent == nil || consume == nil || c.NewStarter == nil || !c.Limits.Valid() || len(c.Members) == 0 || len(c.Members) > 16 || c.Deadline.IsZero() || !now.Before(c.Deadline) || c.Deadline.Sub(now) > window || c.Start.SeedBinding != nil || len(c.Start.Profile.Workspace().String()) > 4096 {
		return observation, ErrPrivateDiscovery
	}
	for _, f := range c.Members {
		if len(f.URI) == 0 || len(f.URI) > 4096 || len(f.Path) > 4096 || len(f.LanguageID) > 64 {
			return observation, ErrPrivateDiscovery
		}
	}
	ctx, cancel := context.WithDeadline(parent, c.Deadline)
	defer cancel()
	remaining := c.Limits
	if c.OrdinaryLinuxPolicy != (managedprocess.OrdinaryLinuxQuoteV1{}) {
		var ok bool
		remaining, ok = ordinaryLinuxBackendPoolsV1(remaining, c.OrdinaryLinuxPolicy)
		if !ok {
			return observation, ErrPrivateDiscovery
		}
	}
	w := &privateDiscoveryWindow{frozenCensusTraffic: c.FrozenCensusTraffic, partitionOnlyRecovery: c.PartitionOnlyRecovery, indexedOrdinaryAckWait: c.IndexedOrdinaryAckWait, folderDepths: c.FolderDepths, ctx: ctx, limits: c.Limits, remaining: remaining, expectedSpec: c.Start.Process, ordinaryLinux: c.OrdinaryLinuxPolicy, preparedDirect: c.PreparedDirectCleanup}
	w.retainedSpend.Initial = remaining.RetainedBytes
	for i, cap := range c.FrozenReadCaps {
		if cap == 0 {
			continue
		}
		if i >= len(c.Members) || cap > MaxDocumentSupplyBytes {
			return observation, ErrPrivateDiscovery
		}
		if w.readCaps == nil {
			w.readCaps = make(map[string]uint32)
		}
		w.readCaps[c.Members[i].URI] = cap
	}
	if err := w.verifyFrozenMembers(c); err != nil {
		return observation, err
	}
	ctx = context.WithValue(ctx, privateDiscoveryContextKey{}, w)
	w.ctx = ctx
	var candidates FolderCandidateObservation
	var suppliedDocuments PrivateDiscoverySuppliedDocuments
	defer func() {
		if w.capture != nil && !w.capture.close(ctx) {
			observation.CleanupJoined = false
			observation.Failed = true
			err = w.refusalErrorFrom(err, PrivateDiscoveryCleanup, true)
		}
		w.mu.Lock()
		preparationUncertain := w.capturePreparationUncertain
		w.mu.Unlock()
		if preparationUncertain {
			observation.CleanupJoined = false
			observation.Failed = true
			err = w.refusalErrorFrom(err, PrivateDiscoveryUnknownStage, true)
		}
		observation.ResponseFacts = w.responseFactsSnapshot()
		w.mu.Lock()
		observation.TraversalMessages, observation.TraversalRequests = w.messagesUsed, w.requestsUsed
		w.mu.Unlock()
		if err != nil || observation.Failed || !observation.CleanupJoined {
			observation.Candidates = FolderCandidateObservation{}
			observation.SuppliedDocuments = PrivateDiscoverySuppliedDocuments{}
			observation.OwnedMethods = PrivateDiscoveryOwnedMethods{}
		} else if candidates.data != nil && c.OrdinaryLinuxPolicy == (managedprocess.OrdinaryLinuxQuoteV1{}) {
			observation.candidateResidual = w.snapshotCandidateRuntimeResidual()
		}
		if err != nil {
			err = w.refusalErrorFrom(err, PrivateDiscoveryUnknownStage, false)
		}
	}()
	effectiveDeadline, _ := ctx.Deadline()
	w.diagnosticAnchor, w.diagnosticDeadline = c.DiagnosticAnchor, effectiveDeadline
	// Fixed Manager/supervisor bookkeeping is reserved before either constructor.
	if !w.work(4<<20) || !w.spend(&w.remaining.RetainedBytes, 4<<20) || !w.prepayBackend() || !w.prepayResponseFacts() || !w.prepaySuppliedDocuments() || !w.prepayOwnedMethods(c.CaptureOwnedMethods, c.CaptureCallDirections) {
		return observation, ErrPrivateDiscovery
	}
	w.responseFacts.Context.Fingerprints = c.Fingerprints
	if !w.prepayCapture(c.FailureCapture, c.CaptureAdmission) {
		return observation, ErrPrivateDiscovery
	}
	starter, e := c.NewStarter()
	if w.ordinaryLinux != (managedprocess.OrdinaryLinuxQuoteV1{}) {
		managed, ok := starter.(ManagedStarter)
		if !ok || managed.Manager == nil || !managed.Manager.PrivateProviderWindowProfile().OrdinaryLinux {
			return observation, ErrPrivateDiscovery
		}
	}
	if e != nil || starter == nil {
		return observation, ErrPrivateDiscovery
	}
	m, e := New(Config{Limits: Limits{MaxSessions: 1, MaxRequests: 128, MaxChildren: 2, MaxCancels: 2, MaxTombstones: 128, MaxObservations: 64}, Starter: privateDiscoveryStarter{starter, w}, Wire: lspwire.Limits{MaxBodyBytes: int64(c.Limits.FrameBytes), MaxHeaderBytes: int64(c.Limits.HeaderBytes)}})
	if e != nil {
		return observation, e
	}
	w.manager = m
	var timing cleanupTiming
	var acquisitionReturned time.Time
	defer func() {
		first := privateCleanupPrefix(func(ctx context.Context) error { return timing.shutdown(ctx, m.Shutdown) }, ctx, func() int { return int(m.Census().Workers) })
		w.mu.Lock()
		failed := w.failed || w.ownedCallFailed
		child := w.child
		backend := w.backendCtx
		w.mu.Unlock()
		var condition string
		var d PrivateCleanupDiagnostic
		if first == "" && child != nil {
			unmet := child.cleanupDiagnosticObserved(&d)
			if !c.IndexedOrdinaryAckWait || !c.PreparedDirectCleanup {
				d = PrivateCleanupDiagnostic{}
			}
			if unmet != "" {
				first = "child"
				if c.IndexedOrdinaryAckWait && c.PreparedDirectCleanup {
					condition = unmet
				}
			}
		}
		// Direct teardown alone cannot prove an acknowledged STOP: the manager
		// releases the session only after successful lifecycle completion.
		if first == "" && c.IndexedOrdinaryAckWait && c.PreparedDirectCleanup {
			switch {
			case child == nil || child.preparedDirect == nil:
				first, condition = "indexed_stop", "unavailable"
			case m.Census().Sessions != 0:
				first, condition = "indexed_stop", "session_unretired"
			}
		}
		joined := first == ""
		if c.FrozenCensusTraffic && c.PartitionOnlyRecovery && !acquisitionReturned.IsZero() && err != nil {
			w.mu.Lock()
			w.acquisition.Partition.AcquisitionNS = acquisitionReturned.Sub(now).Nanoseconds()
			w.acquisition.Partition.CleanupNS = time.Since(acquisitionReturned).Nanoseconds()
			w.mu.Unlock()
		}
		if !joined {
			d.Timing, d.FirstFailed, d.ChildCondition, d.Helper = timing, first, condition, managedprocess.DarwinHelperSnapshot(backend)
			w.mu.Lock()
			w.cleanupDiagnostic = d
			w.mu.Unlock()
		}
		observation = PrivateDiscoveryObservation{CleanupJoined: joined, Failed: err != nil || failed || !joined, SuppliedDocuments: suppliedDocuments, Candidates: candidates}
		if !observation.Failed {
			observation.OwnedMethods = w.takeOwnedMethods(c.CapturePartitionCalls)
			w.mu.Lock()
			observation.Failed = w.failed
			w.mu.Unlock()
		}
		if observation.Failed {
			fallback := PrivateDiscoveryUnknownStage
			if err == nil && !joined {
				fallback = PrivateDiscoveryCleanup
			}
			err = w.refusalErrorFrom(err, fallback, !joined)
		}
	}()
	startup := trace.StartRegion(ctx, "folder.peer.start-and-ready")
	started := m.Start(ctx, c.Start)
	if started.Failure != "" {
		startup.End()
		return observation, ErrPrivateDiscovery
	}
	ready := m.BeginReadiness(ctx, started.SessionID, started.Generation, effectiveDeadline)
	ready, _ = m.WaitReadiness(ctx, ready.ID)
	startup.End()
	if ready.State != ReadinessReady {
		return observation, ErrPrivateDiscovery
	}
	metadata, failure := m.Metadata(started.SessionID, started.Generation)
	if failure != "" {
		return observation, ErrPrivateDiscovery
	}
	w.bindOwnedContext(metadata, started.SessionID, started.Generation, c.Start.Profile.Workspace().String())
	surface := &PrivateDiscoverySession{client: privateDiscoveryClient{m: m, w: w, id: started.SessionID, generation: started.Generation, deadline: effectiveDeadline, metadata: metadata}, members: append([]PrivateDiscoveryMember(nil), c.Members...), supplied: make(map[string]bool)}
	surface.client.members = surface.members
	service := trace.StartRegion(ctx, "folder.peer.service")
	acquisitionCtx := ctx
	if c.FrozenCensusTraffic {
		var endAcquisition context.CancelFunc
		acquisitionCtx, endAcquisition = context.WithDeadline(ctx, effectiveDeadline.Add(-indexedResponseBudget))
		defer endAcquisition()
	}
	err = consume(acquisitionCtx, surface)
	acquisitionReturned = time.Now()
	if c.FrozenCensusTraffic && err == nil {
		err = acquisitionCtx.Err()
	}
	timing.AcquisitionReturn = sampleCleanupDeadline(effectiveDeadline)
	if c.IndexedOrdinaryAckWait && c.PreparedDirectCleanup {
		w.snapshotConsume(err)
	}
	err = surface.finalize(err)
	service.End()
	if err == nil {
		suppliedDocuments = surface.suppliedDocumentsSnapshot()
		candidates = surface.candidates
	}
	stop := m.Stop(ctx, started.SessionID, "private-discovery")
	if stop.Failure != "" {
		err = w.refusalErrorFrom(err, PrivateDiscoveryUnknownStage, false)
	}
	return observation, err
}

// PrivateDiscoverySession exposes no Manager, underlying transport, grouping,
// prepared handoff, native target or other proof-producing operation.
type PrivateDiscoverySession struct {
	candidates      FolderCandidateObservation
	client          privateDiscoveryClient
	members         []PrivateDiscoveryMember
	mu              sync.Mutex
	closed          bool
	supplied        map[string]bool
	digests         [16][32]byte
	digestAvailable [16]bool
}

func (s *PrivateDiscoverySession) admitURI(uri, language string, requireSupplied bool) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	for _, f := range s.members {
		if f.URI == uri && (language == "" || language == f.LanguageID) {
			return s.supplied[uri] == requireSupplied
		}
	}
	return false
}
func (s *PrivateDiscoverySession) isClosed() bool {
	if s == nil {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}
func (s *PrivateDiscoverySession) SessionID() string  { return s.client.id }
func (s *PrivateDiscoverySession) Generation() uint64 { return s.client.generation }
func (s *PrivateDiscoverySession) SupportsDocumentSymbols() bool {
	return !s.isClosed() && s.client.SupportsDocumentSymbols()
}
func (s *PrivateDiscoverySession) SupportsCallHierarchy() bool {
	return !s.isClosed() && s.client.SupportsCallHierarchy()
}
func (s *PrivateDiscoverySession) Supply(ctx context.Context, uri, language string) error {
	if !s.admitURI(uri, language, false) {
		return ErrPrivateDiscovery
	}
	r := s.client.m.PrepareDocument(s.client.w.ctx, DocumentRequest{SessionID: s.client.id, Generation: s.client.generation, URI: uri, LanguageID: language, CaptureSupply: true, PreparedNoFollow: true, PrivateSourceByteLimit: MaxDocumentSupplyBytes})
	if r.Failure != "" || r.Supply == nil {
		return ErrPrivateDiscovery
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ErrPrivateDiscovery
	}
	// Reuse the exact hash already computed by PrepareDocument AFTER its bounded
	// source read and successful supply. No new read, hash pass or URI export.
	s.captureSuppliedDigestLocked(uri, r)
	s.client.w.ownSupply(r.Supply)
	s.supplied[uri] = true
	return nil
}
func (s *PrivateDiscoverySession) DocumentSymbols(ctx context.Context, p lsp.DocumentSymbolParams) ([]lsp.DocumentSymbol, error) {
	if !s.admitURI(p.TextDocument.URI, "", true) {
		return nil, ErrPrivateDiscovery
	}
	return s.client.DocumentSymbols(s.diagnosticContext(ctx, p.TextDocument.URI), p)
}
func (s *PrivateDiscoverySession) PrepareCallHierarchy(ctx context.Context, p lsp.PrepareCallHierarchyParams) ([]lsp.CallHierarchyItem, error) {
	if !s.admitURI(p.TextDocument.URI, "", true) {
		return nil, ErrPrivateDiscovery
	}
	if s.client.w.ownedMethods != nil && s.client.w.ownedMethods.directions != 0 {
		return s.prepareOwnedCalls(ctx, p)
	}
	return s.client.PrepareCallHierarchy(s.diagnosticContext(ctx, p.TextDocument.URI), p)
}

type privateDiscoveryClient struct {
	members    []PrivateDiscoveryMember
	m          *Manager
	w          *privateDiscoveryWindow
	id         string
	generation uint64
	deadline   time.Time
	metadata   SessionMetadata
}

func (c privateDiscoveryClient) SupportsDocumentSymbols() bool {
	return c.metadata.DocumentSymbolSupport
}
func (c privateDiscoveryClient) SupportsCallHierarchy() bool { return c.metadata.CallHierarchySupport }
func (c privateDiscoveryClient) call(ctx context.Context, method string, p any, out any) (err error) {
	record := -1
	defer func() {
		if record >= 0 {
			c.w.classifyResponseFacts(record, err)
		}
	}()
	// Only the private prepare boundary gains a bounded cause. Other discovery
	// methods keep their existing error/public-payload compatibility.
	if method == "textDocument/prepareCallHierarchy" {
		defer func() {
			if err != nil {
				err = c.w.prepareFailure(ctx.Err(), err)
			}
		}()
	}
	// Closed parameter types have bounded URI/position values. Relation items
	// are explicitly bounded before serialization; no arbitrary payload is exposed.
	var uri string
	switch value := p.(type) {
	case lsp.DocumentSymbolParams:
		uri = value.TextDocument.URI
	case lsp.PrepareCallHierarchyParams:
		uri = value.TextDocument.URI
	case privateDiscoveryRelationPosition:
		uri = value.TextDocument.URI
	case lsp.CallHierarchyOutgoingCallsParams:
		if !boundedPrivateDiscoveryItem(value.Item) {
			return ErrPrivateDiscovery
		}
		uri = value.Item.URI
	case lsp.CallHierarchyIncomingCallsParams:
		if !boundedPrivateDiscoveryItem(value.Item) {
			return ErrPrivateDiscovery
		}
		uri = value.Item.URI
	default:
		return ErrPrivateDiscovery
	}
	if len(uri) == 0 || len(uri) > 4096 || !c.w.work(64<<10) {
		return ErrPrivateDiscovery
	}
	raw, e := json.Marshal(p)
	if e != nil || len(raw) > 64<<10 {
		return ErrPrivateDiscovery
	}
	c.w.mu.Lock()
	b := min(c.w.remaining.ResponseBytes, c.w.limits.FrameBytes)
	n := c.w.remaining.Messages
	c.w.mu.Unlock()
	if b == 0 || n == 0 {
		return ErrPrivateDiscovery
	}
	if !c.w.admitDiagnosticContext() {
		return ErrPrivateDiscovery
	}
	ctx = privatePositionContext(ctx, p)
	req := RoundTripRequest{SessionID: c.id, Generation: c.generation, Method: method, Params: raw, Deadline: c.deadline, MaxBytes: int64(b), MaxMessages: int(n)}
	if c.w.ownedMethods != nil {
		req.MaxMessages = min(req.MaxMessages, 64)
	}
	if !c.w.quoteOwnedMethod(&req, uri) {
		return ErrPrivateDiscovery
	}
	rpcStart := time.Now()
	r := c.m.RoundTrip(ctx, req)
	record = int(r.privateDiscoveryRecord) - 1
	if r.Failure != session.Failure("") || r.ServerError != nil {
		c.w.recordFrozenRPCInterval(rpcStart)
		c.reportFailedRPC(method, uri, raw, r)
		if method == "textDocument/prepareCallHierarchy" {
			return privateDiscoveryPrepareRPCCodeFailure(r.Failure, r.ServerError)
		}
		return ErrPrivateDiscovery
	}
	if !c.w.retainOwnedMethod(req, r) {
		return ErrPrivateDiscovery
	}
	if !c.w.work(64*uint64(len(r.Result))) || !c.w.spendAt(PrivateDiscoverySemanticDecode, &c.w.remaining.RetainedBytes, 64*uint64(len(r.Result))) {
		return ErrPrivateDiscovery
	}
	err = json.Unmarshal(r.Result, out)
	return err
}
func (c privateDiscoveryClient) DocumentSymbols(ctx context.Context, p lsp.DocumentSymbolParams) ([]lsp.DocumentSymbol, error) {
	var out []lsp.DocumentSymbol
	e := c.call(ctx, "textDocument/documentSymbol", p, &out)
	return out, e
}
func (c privateDiscoveryClient) PrepareCallHierarchy(ctx context.Context, p lsp.PrepareCallHierarchyParams) ([]lsp.CallHierarchyItem, error) {
	var out []lsp.CallHierarchyItem
	e := c.call(ctx, "textDocument/prepareCallHierarchy", p, &out)
	return out, e
}

func (c privateDiscoveryClient) reportFailedRPC(method, uri string, params []byte, r RoundTripResult) {
	cause := privateDiscoveryRPCCause(r.Failure, r.ServerError != nil)
	var site *failedSite
	if c.w.indexedOrdinaryAckWait && c.w.preparedDirect && method == "textDocument/prepareCallHierarchy" && r.ServerError != nil && cause == discoveryfailure.RPCServer {
		var p struct {
			Position *struct{ Line, Character *int }
		}
		member := 0
		for i, m := range c.members {
			if m.URI == uri {
				if member != 0 {
					member = 0
					break
				}
				member = i + 1
			}
		}
		if member > 0 && json.Unmarshal(params, &p) == nil && p.Position != nil && p.Position.Line != nil && p.Position.Character != nil {
			code := r.ServerError.Code
			category := discoveryfailure.ClassifyServerCode(code)
			if category == discoveryfailure.ServerCodeOther {
				code = 0
			}
			v := failedSite{member, *p.Position.Line, *p.Position.Character, code, category}
			if v.valid() {
				site = &v
			}
		}
	}
	c.w.observeRPCFailure(method, cause, site)
}
