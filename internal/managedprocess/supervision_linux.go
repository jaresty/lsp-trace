//go:build linux && (amd64 || arm64)

package managedprocess

import (
	"context"
	"errors"
	"io"
	"math"
	"os"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const linuxOwnedEvidence = "UNADMITTED_LINUX_OWNED_GROUP_CANDIDATE"
const linuxOwnedLimitations = "requires exclusive parent wait custody, no SIGCHLD autoreap, no interfering tracing/reparenting or parent replacement; process groups are not containment; no owner-death helper or production authority"

var errLinuxJoin = errors.New("managedprocess: Linux lifecycle join incomplete")
var errLinuxCustody = errors.New("managedprocess: Linux child wait custody uncertain")

// This candidate assumes exclusive parent custody for the entire unreaped interval.
// A disposition precheck cannot enforce that embedding contract against later
// process-global mutation. No helper survives parent death to signal a stale PGID.
// Lifecycle costs are NOT charged to fixedLinuxCensusQuote. One API call is not
// one raw syscall: in particular Go Start/Wait may allocate pidfds or retry EINTR.
type ownedLinuxEvent uint8

const (
	linuxObserverReturned ownedLinuxEvent = iota
	linuxWaitGateEntered
	linuxFinalSignalEntered
	linuxFinalSignalReturned
	linuxFencePublished
	linuxWaitEntered
	linuxWaitReturned
)

// Only closed package tests install a sink. Production constructors leave it nil.
// A sink must not reenter this owner: signal/fence events run under authority.
// Atomic publication lets a fixture install tracing before releasing its child.
type ownedLinuxEventSink struct{ record func(ownedLinuxEvent) }

type ownedLinux struct {
	events                 atomic.Pointer[ownedLinuxEventSink]
	p                      *Process
	ctx                    context.Context
	deadline               time.Time
	engine                 *linuxCensusEngine // published before returning from start
	pipes                  [6]*ownedLinuxPipe
	stop                   chan struct{}
	stopStarted            chan struct{} // publication/cancellation acknowledgement
	observed               chan struct{}
	fenced                 chan struct{}
	stdoutDone, stderrDone chan struct{}
	finished               chan struct{}
	stopOnce               sync.Once
	authority              sync.Mutex // held through signal eligibility, reservation AND return
	closed                 bool
	attempted              [2]bool
	pgid                   int
	firstStop, due         time.Time
	signal                 func(int, syscall.Signal) error
	observeExit            func(int) error
	waitChild              func() error // sole consuming-wait call site; production cmd.Wait
	mu                     sync.Mutex   // results only; NEVER held across external Write or native work
	fault                  error
	viewMu                 sync.Mutex // serializes phase/history, never the window mutex
	history                [2]linuxObservationRecord
	used                   [2]bool
	closeOnce              sync.Once
	resources              ResourceObservation
}

type ownedLinuxPipe struct {
	file *os.File
	once sync.Once
	mu   sync.Mutex
	err  error
}

func (f *ownedLinuxPipe) Read(b []byte) (int, error)  { return f.file.Read(b) }
func (f *ownedLinuxPipe) Write(b []byte) (int, error) { return f.file.Write(b) }
func (f *ownedLinuxPipe) Close() error {
	f.once.Do(func() { err := f.file.Close(); f.mu.Lock(); f.err = err; f.mu.Unlock() })
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.err
}
func (f *ownedLinuxPipe) failure() error { f.mu.Lock(); defer f.mu.Unlock(); return f.err }

func startOwnedLinux(m *Manager, ctx context.Context, spec Spec, dst io.Writer) (*Process, StartObservation) {
	fail := func(err error) (*Process, StartObservation) {
		return nil, StartObservation{Kind: StartFailed, Reason: "Linux candidate start refused", Err: err, Evidence: linuxOwnedEvidence, Limitations: linuxOwnedLimitations}
	}
	// Old fixtures/receipts without explicit V1 construction funding cannot
	// allocate a candidate buffer or invoke the command factory as a fallback.
	window := privateProviderWindowFrom(ctx)
	if window == nil || !window.exports.configured {
		return fail(errLinuxExportV1)
	}
	b, stderr, cmd, err := prepareOwnedLinuxStart(m, ctx, spec)
	if err != nil {
		return fail(err)
	}
	cmd.Cancel = nil
	cmd.WaitDelay = 0
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pgid: 0}
	p := &Process{cmd: cmd, stderr: stderr, gracePeriod: m.options.GracePeriod, done: make(chan struct{}), privateWindow: b, evidence: linuxOwnedEvidence}
	s := &ownedLinux{p: p, ctx: ctx, deadline: b.deadline, stop: make(chan struct{}), stopStarted: make(chan struct{}), observed: make(chan struct{}), fenced: make(chan struct{}), stdoutDone: make(chan struct{}), stderrDone: make(chan struct{}), finished: make(chan struct{}), signal: syscall.Kill, observeExit: observeOwnedLinuxExit, waitChild: cmd.Wait}
	p.linux = s
	// Closed fixtures must explicitly fund this version before any pipe/start.
	if !b.bindLinuxExportProcessV1(p) {
		return fail(errLinuxExportV1)
	}
	// Reserve and consume coordination BEFORE any pipe/start effect. The runtime
	// can later take this exact grant even after the original lease expires.
	if m.ordinaryLinux && !p.prepareOrdinaryCleanupV1() {
		return fail(errLinuxExportV1)
	}
	for i := 0; i < 6; i += 2 {
		r, w, e := os.Pipe()
		if e != nil {
			s.closePipes()
			return fail(errors.Join(e, s.pipeFailures()))
		}
		s.pipes[i], s.pipes[i+1] = &ownedLinuxPipe{file: r}, &ownedLinuxPipe{file: w}
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = s.pipes[0].file, s.pipes[3].file, s.pipes[5].file
	p.stdin = s.pipes[1]
	if dst == nil {
		p.stdout = s.pipes[2]
		close(s.stdoutDone)
	} else {
		p.stdoutDelivery = &deliveryWriter{writer: dst}
	}
	p.stderrDelivery = &deliveryWriter{writer: p.stderr}
	if err = cmd.Start(); err != nil {
		s.closePipes()
		return fail(errors.Join(err, s.pipeFailures()))
	}
	// Only successful Start supplies this identity. Before publication there is
	// no coordinator, no watcher and no signal path. Cancellation remains latched
	// in ctx and is processed before binding; the child is not yet reaped.
	s.pgid = cmd.Process.Pid
	for _, i := range []int{0, 3, 5} {
		_ = s.pipes[i].Close()
	}
	if s.pgid <= 1 || int64(s.pgid) > math.MaxInt32 {
		s.addFault(errLinuxCustody)
		s.fence(false)
	}
	if dst != nil {
		go s.copyOutput(s.pipes[2], p.stdoutDelivery, s.stdoutDone, false)
	}
	go s.copyOutput(s.pipes[4], p.stderrDelivery, s.stderrDone, true)
	go s.coordinate()
	go s.observeAndReap()
	if ctx.Err() != nil || !time.Now().Before(s.deadline) {
		s.requestStop()
		<-s.stopStarted // pending stop processed before binding work
	}
	s.engine, err = b.bindLinuxCensus(int32(s.pgid), nativeLinuxCensusAdapter{ownedPGID: int32(s.pgid)})
	if err != nil {
		s.addFault(err)
		s.requestStop()
		// Non-nil Process preserves ownership even on post-Start binding failure.
		// The coordinator and sole reaper continue cleanup independent of the caller.
		return p, StartObservation{Kind: StartFailed, Reason: "Linux candidate binding failed; cleanup owned", Err: err, Evidence: linuxOwnedEvidence, Limitations: linuxOwnedLimitations}
	}
	return p, StartObservation{Kind: StartStarted, Evidence: linuxOwnedEvidence, Limitations: linuxOwnedLimitations}
}

func observeOwnedLinuxExit(pid int) error {
	var info unix.Siginfo
	// One non-consuming attempt through the pinned architecture-specific wrapper.
	err := unix.Waitid(unix.P_PID, pid, &info, unix.WEXITED|unix.WNOWAIT, nil)
	if err != nil {
		return err
	}
	// CLD_EXITED/KILLED/DUMPED are 1/2/3 on the admitted Linux ABIs. No opaque
	// siginfo union is decoded: exact P_PID and no WNOHANG establish selection.
	if info.Signo != int32(unix.SIGCHLD) || info.Errno != 0 || info.Code < 1 || info.Code > 3 {
		return errLinuxCustody
	}
	return nil
}
func (s *ownedLinux) addFault(err error) {
	if err != nil {
		s.mu.Lock()
		s.fault = errors.Join(s.fault, err)
		s.mu.Unlock()
	}
}
func (s *ownedLinux) emit(event ownedLinuxEvent) {
	if sink := s.events.Load(); sink != nil {
		sink.record(event)
	}
}
func (s *ownedLinux) requestStop() { s.stopOnce.Do(func() { close(s.stop) }) }
func (s *ownedLinux) observeAndReap() {
	var err error
	if s.pgid <= 1 || int64(s.pgid) > math.MaxInt32 {
		err = errLinuxCustody
	} else {
		err = s.observeExit(s.pgid)
	}
	s.emit(linuxObserverReturned)
	s.recordObservation(err)
	close(s.observed)
	s.requestStop()
	s.emit(linuxWaitGateEntered)
	<-s.fenced
	// Sole consuming wait; it never depends on a pipe drainer or writer lock.
	s.emit(linuxWaitEntered)
	err = s.waitChild()
	s.emit(linuxWaitReturned)
	s.p.death = deathFromWait(s.p.cmd, err, StderrObservation{})
	s.p.death.Evidence, s.p.death.Reap.Evidence = linuxOwnedEvidence, linuxOwnedEvidence
	close(s.p.done)
}
func (s *ownedLinux) recordObservation(err error) {
	if err != nil {
		s.addFault(err)
		// Only these bounded observation failures retain custody. Everything else
		// (especially ECHILD or impossible siginfo) irreversibly forbids new signals.
		if !errors.Is(err, syscall.EINTR) && !errors.Is(err, syscall.ENOSYS) && !errors.Is(err, syscall.EINVAL) {
			s.fence(false)
		}
	}
}
func (s *ownedLinux) signalLocked(slot int) {
	if s.closed || s.attempted[slot] {
		return
	}
	if s.pgid <= 1 || int64(s.pgid) > math.MaxInt32 {
		s.addFault(errLinuxCustody)
		return
	}
	s.attempted[slot] = true
	sig := syscall.SIGINT
	if slot == 1 {
		sig = syscall.SIGKILL
		s.emit(linuxFinalSignalEntered)
	}
	s.addFault(s.signal(-s.pgid, sig))
	if slot == 1 {
		s.emit(linuxFinalSignalReturned)
	}
}
func (s *ownedLinux) fence(kill bool) {
	s.authority.Lock()
	defer s.authority.Unlock()
	if s.closed {
		return
	}
	if kill {
		s.signalLocked(1)
	}
	s.closed = true
	// Record the irreversible state before releasing its gate, so a waking
	// reaper cannot publish wait entry ahead of the closure marker.
	s.emit(linuxFencePublished)
	close(s.fenced) // final syscall has returned; no signal can pass eligibility now
}
func (s *ownedLinux) beginStop(now time.Time) time.Time {
	s.authority.Lock()
	defer s.authority.Unlock()
	if s.firstStop.IsZero() {
		s.firstStop = now
		s.due = now.Add(s.p.gracePeriod)
		if s.deadline.Before(s.due) {
			s.due = s.deadline
		}
		s.signalLocked(0)
		if s.stopStarted != nil {
			close(s.stopStarted)
		}
	}
	return s.due
}
func (s *ownedLinux) coordinate() {
	defer close(s.finished)
	timer := time.NewTimer(time.Until(s.deadline))
	defer timer.Stop()
	select {
	case <-s.stop:
	case <-s.ctx.Done():
	case <-s.observed:
	case <-s.fenced:
	case <-timer.C:
	}
	due := s.beginStop(time.Now())
	if !channelClosed(s.fenced) && time.Now().Before(due) {
		timer.Stop()
		timer.Reset(time.Until(due))
		select {
		case <-timer.C:
		case <-s.fenced:
		}
	}
	s.fence(true)
	// One timer, at most two resets: stop due, then original delivery deadline.
	// No callback is entrusted with signal authority. Late events cannot reopen it.
	timer.Stop()
	timer.Reset(time.Until(s.deadline))
	wait, out, stderr := s.p.done, s.stdoutDone, s.stderrDone
	for wait != nil || out != nil || stderr != nil {
		select {
		case <-wait:
			wait = nil
		case <-out:
			out = nil
		case <-stderr:
			stderr = nil
		case <-timer.C:
			s.closePipes()
			return // outstanding Wait/Write remains owned, never described as joined
		}
	}
	s.closePipes()
}
func channelClosed(c <-chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}
func (s *ownedLinux) copyOutput(src *ownedLinuxPipe, dst *deliveryWriter, done chan struct{}, bounded bool) {
	defer close(done)
	defer src.Close()
	var err error
	if bounded {
		err = s.p.privateWindow.copyStderr(src, dst)
	} else {
		var scratch [PrivateProviderStderrScratch]byte
		// Avoid io.Copy's optional ReaderFrom/WriterTo delegation and growing buffers.
		for {
			n, e := src.Read(scratch[:])
			if n > 0 {
				_, err = dst.Write(scratch[:n])
				if err != nil {
					break
				}
			}
			if e != nil {
				if e != io.EOF {
					err = e
				}
				break
			}
		}
	}
	if err != nil {
		dst.mu.Lock()
		dst.err = errors.Join(dst.err, err)
		dst.mu.Unlock()
	}
}
func (s *ownedLinux) closePipes() {
	for _, f := range s.pipes {
		if f != nil {
			_ = f.Close()
		}
	}
}
func (s *ownedLinux) pipeFailures() error {
	var err error
	for _, f := range s.pipes {
		if f != nil {
			err = errors.Join(err, f.failure())
		}
	}
	return err
}

type ownedLinuxCompletion struct{ wait, stdout, stderr bool }

func (c ownedLinuxCompletion) all() bool { return c.wait && c.stdout && c.stderr }
func (s *ownedLinux) completion() ownedLinuxCompletion {
	return ownedLinuxCompletion{channelClosed(s.p.done), channelClosed(s.stdoutDone), channelClosed(s.stderrDone)}
}
func (s *ownedLinux) joined() bool { return s.completion().all() }
func (s *ownedLinux) await(ctx context.Context) bool {
	if channelClosed(s.finished) {
		return true
	}
	select {
	case <-s.finished:
		return true
	case <-ctx.Done():
		return false
	}
}
func (s *ownedLinux) snapshot() DeathObservation { return s.snapshotAt(nil) }

// snapshotAt reserves and consumes authority even for the closed publication
// barrier; it is not an unmetered export escape.
func (s *ownedLinux) snapshotAt(afterResults func()) DeathObservation {
	g, binding, err := s.p.reserveLinuxExportV1(linuxExportWaitV1)
	if err != nil || !g.consume(binding, linuxExportChildV1) {
		return deniedLinuxExportV1().Death
	}
	o := s.captureAt(afterResults)
	o.Death.Stderr = s.p.stderr.exportPrefix(o.prefix)
	return o.Death
}

// captureAt retains only metadata, never a detached stderr or phase slice.
func (s *ownedLinux) captureAt(afterResults func()) linuxObservationRecord {
	return captureLinuxStatus(s.completion, func(completion ownedLinuxCompletion) linuxObservationRecord {
		d := DeathObservation{Kind: DeathUnknown, ExitCode: -1, Evidence: linuxOwnedEvidence, Reap: ReapObservation{Kind: ReapFailed, Err: errLinuxJoin, Evidence: linuxOwnedEvidence}}
		if completion.wait {
			d = s.p.death
		}
		// Even a future publisher carrying stderr cannot put borrowed bytes in history.
		d.Stderr = StderrObservation{}
		prefix := s.p.stderr.capturePrefix()
		d.StdoutDelivery = s.p.stdoutDelivery.snapshot()
		d.StderrDelivery = s.p.stderrDelivery.snapshot()
		return linuxObservationRecord{Death: d, prefix: prefix}
	}, afterResults, func() error {
		s.mu.Lock()
		fault := s.fault
		s.mu.Unlock()
		return errors.Join(fault, s.pipeFailures())
	})
}

// Dependencies are invocation-local; no test callback is retained by the owner.
func captureLinuxStatus(sample func() ownedLinuxCompletion, results func(ownedLinuxCompletion) linuxObservationRecord, afterResults func(), failures func() error) linuxObservationRecord {
	// Acquire completion BEFORE reading results. A closed channel synchronizes
	// with its publisher's final result writes. Any open channel makes THIS
	// snapshot incomplete even if it closes while the results are being read.
	completion := sample()
	o := results(completion)
	d := &o.Death
	if afterResults != nil {
		afterResults()
	}
	fault := failures()
	if !completion.all() {
		fault = errors.Join(fault, errLinuxJoin)
	}
	if o.prefix.truncated || d.StdoutDelivery.Err != nil || d.StderrDelivery.Err != nil {
		fault = errors.Join(fault, errLinuxJoin, d.StdoutDelivery.Err, d.StderrDelivery.Err)
	}
	if fault != nil {
		d.Reap.Kind = ReapFailed
		d.Reap.Err = errors.Join(d.Reap.Err, fault)
	}
	return o
}
func (s *ownedLinux) wait(ctx context.Context) DeathObservation {
	g, binding, err := s.p.reserveLinuxExportV1(linuxExportWaitV1)
	if err != nil || !g.consume(binding, linuxExportChildV1) {
		return deniedLinuxExportV1().Death
	}
	s.await(ctx)
	o := s.captureAt(nil)
	o.Death.Stderr = s.p.stderr.exportPrefix(o.prefix)
	return o.Death
}
func (s *ownedLinux) observe() SurvivorObservation {
	kind := SurvivorRunning
	// SurvivorObservation is leader-only, never a delivery/cleanup claim.
	if s.completion().wait {
		kind = SurvivorDead
	}
	return SurvivorObservation{Kind: kind, Evidence: linuxOwnedEvidence}
}

// This replaces, rather than supplements, the owner's two history slots.
// Death.Stderr is empty: prefix alone refers to append-only retained storage.
type linuxObservationRecord struct {
	Death      DeathObservation
	Census     GroupCensusObservation
	phases     [4]TeardownPhase
	phaseCount int
	prefix     boundedBufferPrefix
}

func exportLinuxObservation(o linuxObservationRecord, prefix func(boundedBufferPrefix) StderrObservation) TeardownObservation {
	d := o.Death
	d.Stderr = prefix(o.prefix)
	return TeardownObservation{Death: d, Census: o.Census, Phases: append([]TeardownPhase(nil), o.phases[:o.phaseCount]...)}
}

func pendingLinuxCensus() GroupCensusObservation {
	return GroupCensusObservation{Bounded: true, Truncated: true, Err: errLinuxJoin, Evidence: linuxOwnedEvidence}
}

// settleLinuxHistory has no exporter. Cached records incur no capture, census or
// error recomposition. External pending calls require a fresh V1 reservation;
// history captures and the one Close contingency use construction prepayment.
func settleLinuxHistory(finished bool, viewMu *sync.Mutex, history *[2]linuxObservationRecord, used *[2]bool, phase linuxCensusPhase, capture func() linuxObservationRecord, finish func(linuxCensusPhase, *linuxObservationRecord)) linuxObservationRecord {
	// Never queue behind census; only the pending branch captures pending status.
	if !finished || !viewMu.TryLock() {
		o := capture()
		o.phases, o.phaseCount = [4]TeardownPhase{PhaseWait}, 1
		o.Census = pendingLinuxCensus()
		o.Death.Reap.Kind = ReapFailed
		o.Death.Reap.Err = errors.Join(o.Death.Reap.Err, errLinuxJoin)
		return o
	}
	defer viewMu.Unlock()
	for i := linuxTerminal; i <= phase; i++ {
		if used[i] {
			continue
		}
		o := capture()
		finish(i, &o)
		if i == linuxReconciliation && history[linuxTerminal].Death.Reap.Kind == ReapFailed {
			o.Death.Reap.Kind = ReapFailed
			o.Death.Reap.Err = errors.Join(o.Death.Reap.Err, history[linuxTerminal].Death.Reap.Err)
		}
		history[i] = o
		used[i] = true
	}
	return history[phase]
}

func linuxRecordPhases(phase linuxCensusPhase, attempted [2]bool, reaped bool) (phases [4]TeardownPhase, count int) {
	if phase == linuxTerminal && attempted[0] {
		phases[count] = PhaseInterrupt
		count++
	}
	phases[count] = PhaseWait
	count++
	if phase == linuxTerminal && attempted[1] {
		phases[count] = PhaseKill
		count++
	}
	if reaped {
		phases[count] = PhaseReap
		count++
	}
	return
}

func (s *ownedLinux) finishRecord(phase linuxCensusPhase, o *linuxObservationRecord) {
	s.authority.Lock()
	attempted := s.attempted
	s.authority.Unlock()
	o.phases, o.phaseCount = linuxRecordPhases(phase, attempted, channelClosed(s.p.done))
	qualifiedAbsence := false
	if s.engine == nil {
		o.Census = pendingLinuxCensus()
	} else {
		result := s.engine.observe(s.engine.binding, phase) // original engine/residual
		o.Census = result.Group
		qualifiedAbsence = result.cleanupReady()
	}
	if !qualifiedAbsence {
		o.Death.Reap.Kind = ReapFailed
		o.Death.Reap.Err = errors.Join(o.Death.Reap.Err, errLinuxCensus)
	}
}

func (s *ownedLinux) settle(ctx context.Context, reconcile bool) linuxObservationRecord {
	finished := s.await(ctx)
	phase := linuxTerminal
	if reconcile {
		phase = linuxReconciliation
	}
	return settleLinuxHistory(finished, &s.viewMu, &s.history, &s.used, phase, func() linuxObservationRecord { return s.captureAt(nil) }, s.finishRecord)
}

func (s *ownedLinux) observation(ctx context.Context, reconcile bool) TeardownObservation {
	kind := linuxExportTeardownV1
	if reconcile {
		kind = linuxExportReconcileV1
	}
	g, binding, err := s.p.reserveLinuxExportV1(kind)
	if err != nil {
		return deniedLinuxExportV1()
	}
	return s.observationGrantedV1(ctx, reconcile, binding, g)
}
func (s *ownedLinux) observationGrantedV1(ctx context.Context, reconcile bool, binding linuxExportBindingV1, g ReapExportGrantV1) TeardownObservation {
	if binding.process != s.p || !g.consume(binding, linuxExportChildV1) {
		return deniedLinuxExportV1()
	}
	return exportLinuxObservation(s.settle(ctx, reconcile), s.p.stderr.exportPrefix)
}
func (s *ownedLinux) reconcileGrantedV1(ctx context.Context, binding linuxExportBindingV1, g ReapExportGrantV1) TeardownObservation {
	if binding.kind != linuxExportCoordinatedV1 {
		return deniedLinuxExportV1()
	}
	return s.observationGrantedV1(ctx, true, binding, g)
}
func (s *ownedLinux) teardown(ctx context.Context) TeardownObservation {
	s.requestStop()
	return s.observation(ctx, false)
}
func (s *ownedLinux) reconcile(ctx context.Context) TeardownObservation {
	return s.observation(ctx, true)
}
func linuxRecordResources(o linuxObservationRecord) ResourceObservation {
	r := ResourceObservation{Kind: ResourcesClosed, Evidence: linuxOwnedEvidence}
	if o.Death.Reap.Kind != ReapComplete {
		r.Kind, r.Err = ResourcesCloseFailed, o.Death.Reap.Err
	}
	return r
}

// Close consumes only settled metadata. The callbacks are synchronous and are
// not retained; neither this seam nor its production caller accepts an exporter.
func closeLinuxResources(once *sync.Once, resources *ResourceObservation, stop func(), settle func() linuxObservationRecord) ResourceObservation {
	once.Do(func() {
		stop()
		*resources = linuxRecordResources(settle())
	})
	return *resources
}

func (s *ownedLinux) close() ResourceObservation {
	return closeLinuxResources(&s.closeOnce, &s.resources, s.requestStop, func() linuxObservationRecord {
		return s.settle(context.Background(), false)
	})
}
