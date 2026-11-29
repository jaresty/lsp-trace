//go:build linux && (amd64 || arm64)

package managedprocess

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// Closed construction seam: no environment bypass, exported constructor, or
// caller-selected PGID. Native tests below run ONLY on authorized hosted Linux.
// The harness owns SIGCHLD policy and must not install autoreap/competing waits.
func newOwnedLinuxLifecycleTestManager(deadline time.Time) (*Manager, context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	m := &Manager{available: true, linuxCandidate: true, options: normalizedOptions(Options{StderrLimit: 32, GracePeriod: 30 * time.Millisecond}), factory: commandFromSpec}
	b := &privateProviderWindow{ctx: ctx, manager: m, profile: m.PrivateProviderWindowProfile(), deadline: deadline, stderr: PrivateProviderStderrReadLimit}
	// Closed native fixture contract V1: 64 explicit attempts, not a default.
	if err := b.configureLinuxExportsV1(exportFixtureConfigV1(64)); err != nil {
		panic(err)
	}
	return m, context.WithValue(ctx, privateProviderWindowKey{}, b), cancel
}
func ownedLinuxFixtureSpec(mode string) Spec {
	return Spec{Path: os.Args[0], Args: []string{"-test.run=^TestOwnedLinuxFixture$", "--", "owned-linux-fixture", mode}}
}
func TestOwnedLinuxFixture(t *testing.T) {
	if len(os.Args) < 3 || os.Args[len(os.Args)-2] != "owned-linux-fixture" {
		return
	}
	mode := os.Args[len(os.Args)-1]
	fixtureDeadline := time.Now().Add(3 * time.Second)
	switch mode {
	case "exit0", "exit7":
		ownedLinuxFixtureExitGate(fixtureDeadline)
		if mode == "exit7" {
			os.Exit(7)
		}
		os.Exit(0)
	case "output", "output-gated":
		if mode == "output-gated" {
			ownedLinuxFixtureExitGate(fixtureDeadline)
		}
		_, _ = io.WriteString(os.Stdout, "output")
		_, _ = io.WriteString(os.Stderr, strings.Repeat("x", 64))
		os.Exit(0)
	case "hold", "hold-ready":
		signal.Ignore(os.Interrupt)
		if mode == "hold-ready" {
			ack := os.NewFile(3, "owned-child-ready")
			if ack == nil {
				os.Exit(82)
			}
			if _, err := ack.Write([]byte{'R'}); err != nil {
				os.Exit(82)
			}
			_ = ack.Close()
		}
		_, _ = io.WriteString(os.Stdout, "ready\n")
		time.Sleep(time.Until(fixtureDeadline)) // original finite fixture lifetime, no renewed wait
		os.Exit(0)
	case "survivor":
		ready, ack, err := os.Pipe()
		if err != nil {
			os.Exit(80)
		}
		child := exec.Command(os.Args[0], "-test.run=^TestOwnedLinuxFixture$", "--", "owned-linux-fixture", "hold-ready")
		child.Stdout, child.Stderr = os.Stdout, os.Stderr // inherits the parent's owned group
		child.ExtraFiles = []*os.File{ack}                // fixture-only child readiness, not candidate stdio
		if child.Start() != nil {
			_ = ready.Close()
			_ = ack.Close()
			os.Exit(80)
		}
		_ = ack.Close()
		var token [1]byte
		err = ready.SetReadDeadline(fixtureDeadline)
		if err == nil {
			_, err = io.ReadFull(ready, token[:])
		}
		_ = ready.Close()
		if err != nil || token[0] != 'R' {
			// This fixture still owns its unreaped direct child; no recovered target.
			_ = child.Process.Kill()
			_ = child.Wait()
			os.Exit(82)
		}
		// ACK establishes ignored SIGINT before leader exit. The original test
		// installs its trace before opening this gate; no sleep selects the order.
		ownedLinuxFixtureExitGate(fixtureDeadline)
		os.Exit(0)
	default:
		os.Exit(81)
	}
}
func ownedLinuxFixtureExitGate(deadline time.Time) {
	// Independently bounded even when a test assertion fails before release.
	// Inherited blocking stdin need not support File.SetReadDeadline. This
	// fixture-only watchdog preserves the existing three-second live limit.
	timer := time.AfterFunc(time.Until(deadline), func() { os.Exit(82) })
	defer timer.Stop()
	var token [1]byte
	if _, err := io.ReadFull(os.Stdin, token[:]); err != nil || token[0] != 'G' {
		os.Exit(82)
	}
}
func startedOwnedLinux(t *testing.T, mode string, dst io.Writer, lifetime time.Duration) (*Process, *ownedLinux, context.CancelFunc) {
	t.Helper()
	m, ctx, cancel := newOwnedLinuxLifecycleTestManager(time.Now().Add(lifetime))
	var p *Process
	var obs StartObservation
	if dst == nil {
		p, obs = m.Start(ctx, ownedLinuxFixtureSpec(mode))
	} else {
		p, obs = m.StartWithStdout(ctx, ownedLinuxFixtureSpec(mode), dst)
	}
	if p != nil {
		t.Cleanup(func() {
			p.linux.teardown(context.Background())
			_ = p.Close()
			cancel()
			owner := p.linux.(*ownedLinux)
			awaitOwnedLinuxTest(t, p.done, "native owned wait cleanup")
			awaitOwnedLinuxTest(t, owner.stdoutDone, "native stdout cleanup")
			awaitOwnedLinuxTest(t, owner.stderrDone, "native stderr cleanup")
		})
	} else {
		t.Cleanup(cancel)
	}
	if p == nil || obs.Kind != StartStarted {
		t.Fatalf("owned start: %+v", obs)
	}
	return p, p.linux.(*ownedLinux), cancel
}
func TestOwnedLinuxNativeExitFence(t *testing.T) {
	for _, tc := range []struct {
		mode string
		code int
	}{{"exit0", 0}, {"exit7", 7}} {
		t.Run(tc.mode, func(t *testing.T) {
			p, s, _ := startedOwnedLinux(t, tc.mode, nil, 2*time.Second)
			trace := installOwnedLinuxTrace(s)
			if _, err := p.Stdin().Write([]byte{'G'}); err != nil {
				t.Fatal(err)
			}
			d := p.Wait()
			trace.assertOrder(t)
			if d.ExitCode != tc.code || d.Kind != DeathExited {
				t.Fatalf("ASSERT_LINUX_EXIT_STATUS: %+v", d)
			}
			if !channelClosed(s.observed) || !channelClosed(s.fenced) || !channelClosed(p.done) {
				t.Fatal("ASSERT_LINUX_WAIT_AFTER_FENCE")
			}
			if !s.closed || !s.attempted[0] || !s.attempted[1] {
				t.Fatal("ASSERT_LINUX_SINGLE_SCHEDULE")
			}
			before := s.firstStop
			_ = p.Teardown(context.Background())
			_ = p.ReconcileReap(context.Background())
			_ = p.Close()
			if s.firstStop != before {
				t.Fatal("ASSERT_LINUX_NO_SCHEDULE_RESET")
			}
		})
	}
}

// Test-only acquisition helper: observation grants are bound to the already
// started Process. This creates no public API or new production allowance.
func reserveOwnedLinuxFixtureObservationV1(t *testing.T, p *Process, kind linuxExportKindV1) (linuxExportBindingV1, ReapExportGrantV1) {
	t.Helper()
	if kind != linuxExportTeardownV1 && kind != linuxExportReconcileV1 {
		t.Fatal("fixture observation kind")
	}
	grant, binding, err := p.reserveLinuxExportV1(kind)
	if err != nil {
		t.Fatal(err)
	}
	return binding, grant
}

func TestOwnedLinuxNativeCancelEscalation(t *testing.T) {
	p, s, cancel := startedOwnedLinux(t, "hold", nil, 2*time.Second)
	binding, grant := reserveOwnedLinuxFixtureObservationV1(t, p, linuxExportTeardownV1)
	deadline, spent, remaining := s.deadline, p.privateWindow.exports.next, p.privateWindow.exports.remaining
	var ready [6]byte
	if _, err := io.ReadFull(p.Stdout(), ready[:]); err != nil {
		t.Fatal(err)
	}
	cancel()
	// Cancellation owns the ordinary stop schedule; consume prepaid observation,
	// not a fresh public Wait reservation after cancellation.
	d := s.observationGrantedV1(context.Background(), false, binding, grant).Death
	if errors.Is(d.Reap.Err, errLinuxExportV1) || p.privateWindow.exports.next != spent || p.privateWindow.exports.remaining != remaining || s.deadline != deadline || p.privateWindow.deadline != deadline {
		t.Fatal("ASSERT_LINUX_CANCEL_GRANT_BOUND")
	}
	if d.Kind != DeathSignaled || !s.attempted[1] || s.due.After(s.deadline) {
		t.Fatalf("ASSERT_LINUX_ESCALATE: %+v", d)
	}
	if !channelClosed(p.done) {
		t.Fatal("ASSERT_LINUX_SOLE_WAIT_JOINED")
	}
	before := s.firstStop
	if fresh := p.Wait(); fresh.Reap.Err != errLinuxExportV1 || fresh.Stderr.Bytes != nil {
		t.Fatal("ASSERT_LINUX_CANCEL_FRESH_WAIT_DENIED")
	}
	if fresh := p.Teardown(context.Background()); fresh.Death.Reap.Err != errLinuxExportV1 || fresh.Phases != nil || !channelClosed(s.stop) || s.firstStop != before {
		t.Fatal("ASSERT_LINUX_CANCEL_DENIED_TEARDOWN_STOP")
	}
}
func TestOwnedLinuxNativeLeaderExitInheritedPipes(t *testing.T) {
	p, s, _ := startedOwnedLinux(t, "survivor", io.Discard, 2*time.Second)
	trace := installOwnedLinuxTrace(s)
	if _, err := p.Stdin().Write([]byte{'G'}); err != nil {
		t.Fatal(err)
	}
	d := p.Wait()
	if d.Kind != DeathExited || d.ExitCode != 0 {
		t.Fatalf("ASSERT_LINUX_SURVIVOR_ACK_BEFORE_LEADER_EXIT: %+v", d)
	}
	trace.assertOrder(t)
	if !channelClosed(s.fenced) || !channelClosed(p.done) || !s.attempted[1] {
		t.Fatal("ASSERT_LINUX_SURVIVOR_SIGNAL_BEFORE_WAIT")
	}
	// A hosted init may retain orphan zombies: no false claim of census absence.
	if !s.joined() {
		t.Fatal("ASSERT_LINUX_INHERITED_PIPES_JOINED")
	}
}
func TestOwnedLinuxNativeBlockedWriterHistory(t *testing.T) {
	w := newOwnedLinuxBlockedWriter(nil)
	var s *ownedLinux
	// Both release and cleanup are installed before startup can fail.
	defer w.unblock()
	t.Cleanup(func() {
		w.unblock()
		if channelClosed(w.started) {
			awaitOwnedLinuxTest(t, w.returned, "writer return")
		}
		if s != nil {
			awaitOwnedLinuxTest(t, s.stdoutDone, "delivery cleanup join")
		}
	})
	p, owner, _ := startedOwnedLinux(t, "output-gated", w, 300*time.Millisecond)
	s = owner
	terminalBinding, terminalGrant := reserveOwnedLinuxFixtureObservationV1(t, p, linuxExportTeardownV1)
	againBinding, againGrant := reserveOwnedLinuxFixtureObservationV1(t, p, linuxExportTeardownV1)
	reconcileBinding, reconcileGrant := reserveOwnedLinuxFixtureObservationV1(t, p, linuxExportReconcileV1)
	deadline, spent, remaining := s.deadline, p.privateWindow.exports.next, p.privateWindow.exports.remaining
	if channelClosed(w.started) {
		t.Fatal("ASSERT_LINUX_RESERVE_BEFORE_WRITER_BLOCK")
	}
	if _, err := p.Stdin().Write([]byte{'G'}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-w.started:
	case <-time.After(time.Second):
		t.Fatal("fixture did not write")
	}
	if !awaitOwnedLinuxTest(t, s.finished, "original blocked-writer deadline") {
		t.FailNow()
	}
	before := s.firstStop
	fresh := p.Teardown(context.Background())
	if fresh.Death.Reap.Err != errLinuxExportV1 || fresh.Phases != nil || fresh.Death.Stderr.Bytes != nil || !channelClosed(s.stop) || s.firstStop != before {
		t.Fatal("ASSERT_LINUX_EXPIRED_TEARDOWN_DENIED_STOP")
	}
	terminal := s.observationGrantedV1(context.Background(), false, terminalBinding, terminalGrant)
	if errors.Is(terminal.Death.Reap.Err, errLinuxExportV1) {
		t.Fatal("ASSERT_LINUX_PREPAID_TERMINAL_NOT_DENIAL")
	}
	if terminal.Death.Reap.Kind != ReapFailed || channelClosed(s.stdoutDone) {
		t.Fatal("ASSERT_LINUX_BLOCKED_WRITE_NOT_JOINED")
	}
	if !terminal.Death.Stderr.Truncated {
		t.Fatal("ASSERT_LINUX_STDERR_TRUNCATION")
	}
	// Release explicitly rather than force-closing an external writer.
	w.unblock()
	select {
	case <-s.stdoutDone:
	case <-time.After(time.Second):
		t.Fatal("eventual writer join")
	}
	again := s.observationGrantedV1(context.Background(), false, againBinding, againGrant)
	if errors.Is(again.Death.Reap.Err, errLinuxExportV1) {
		t.Fatal("ASSERT_LINUX_PREPAID_HISTORY_NOT_DENIAL")
	}
	if again.Death.Reap.Kind != ReapFailed || !errors.Is(again.Death.Reap.Err, errLinuxJoin) {
		t.Fatal("ASSERT_LINUX_TERMINAL_FAILURE_IMMUTABLE")
	}
	reconciled := s.observationGrantedV1(context.Background(), true, reconcileBinding, reconcileGrant)
	if errors.Is(reconciled.Death.Reap.Err, errLinuxExportV1) {
		t.Fatal("ASSERT_LINUX_PREPAID_RECONCILIATION_NOT_DENIAL")
	}
	if reconciled.Death.Reap.Kind != ReapFailed {
		t.Fatal("ASSERT_LINUX_RECONCILE_RETAINS_FAILURE")
	}
	if fresh := p.ReconcileReap(context.Background()); fresh.Death.Reap.Err != errLinuxExportV1 || fresh.Phases != nil {
		t.Fatal("ASSERT_LINUX_EXPIRED_RECONCILIATION_DENIED")
	}
	if p.privateWindow.exports.next != spent || p.privateWindow.exports.remaining != remaining || s.deadline != deadline || p.privateWindow.deadline != deadline || s.firstStop != before {
		t.Fatal("ASSERT_LINUX_PREPAID_NO_REDEBIT_OR_RENEWAL")
	}
}

// Fixed event buffer: instrumentation is private and never grants authority.
type ownedLinuxTrace struct {
	mu       sync.Mutex
	events   [8]ownedLinuxEvent
	n        int
	overflow bool
}

func (e ownedLinuxEvent) String() string {
	return [...]string{"observer-return", "wait-gate-entry", "final-signal-entry", "final-signal-return", "fence-publication", "wait-entry", "wait-return"}[e]
}
func (l *ownedLinuxTrace) record(e ownedLinuxEvent) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.n == len(l.events) {
		l.overflow = true
		return
	}
	l.events[l.n] = e
	l.n++
}
func (l *ownedLinuxTrace) count(e ownedLinuxEvent) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for _, got := range l.events[:l.n] {
		if got == e {
			n++
		}
	}
	return n
}
func installOwnedLinuxTrace(s *ownedLinux) *ownedLinuxTrace {
	l := &ownedLinuxTrace{}
	s.events.Store(&ownedLinuxEventSink{record: l.record})
	return l
}
func (l *ownedLinuxTrace) assertOrder(t *testing.T) {
	t.Helper()
	l.mu.Lock()
	events, n, overflow := l.events, l.n, l.overflow
	l.mu.Unlock()
	positions := [7]int{-1, -1, -1, -1, -1, -1, -1}
	for i, e := range events[:n] {
		if positions[e] != -1 {
			t.Fatalf("ASSERT_LINUX_EVENT_ONCE: %v", events[:n])
		}
		positions[e] = i
	}
	if overflow || n != len(positions) {
		t.Fatalf("ASSERT_LINUX_EVENT_TRACE_COMPLETE: %v", events[:n])
	}
	for _, pair := range [][2]ownedLinuxEvent{{linuxFinalSignalEntered, linuxFinalSignalReturned}, {linuxFinalSignalReturned, linuxFencePublished}, {linuxFencePublished, linuxWaitEntered}, {linuxWaitEntered, linuxWaitReturned}, {linuxObserverReturned, linuxWaitGateEntered}, {linuxWaitGateEntered, linuxWaitEntered}} {
		if positions[pair[0]] >= positions[pair[1]] {
			t.Errorf("ASSERT_LINUX_FINAL_RETURN_FENCE_WAIT_ORDER: %v", events[:n])
		}
	}
	t.Logf("LINUX_ORDERED_EVENTS=%v", events[:n])
}
func awaitOwnedLinuxTest(t *testing.T, done <-chan struct{}, what string) bool {
	t.Helper()
	remaining := time.Second
	if deadline, ok := t.Deadline(); ok && time.Until(deadline) < remaining {
		remaining = time.Until(deadline)
	}
	timer := time.NewTimer(remaining)
	defer timer.Stop()
	select {
	case <-done:
		return true
	case <-timer.C:
		t.Errorf("fixture join timeout: %s", what)
		return false
	}
}

type ownedLinuxBlockedWriter struct {
	started, release, returned         chan struct{}
	startOnce, releaseOnce, returnOnce sync.Once
	err                                error
}

func newOwnedLinuxBlockedWriter(err error) *ownedLinuxBlockedWriter {
	return &ownedLinuxBlockedWriter{started: make(chan struct{}), release: make(chan struct{}), returned: make(chan struct{}), err: err}
}
func (w *ownedLinuxBlockedWriter) unblock() { w.releaseOnce.Do(func() { close(w.release) }) }
func (w *ownedLinuxBlockedWriter) Write(p []byte) (int, error) {
	w.startOnce.Do(func() { close(w.started) })
	<-w.release
	defer w.returnOnce.Do(func() { close(w.returned) })
	if w.err != nil {
		return 0, w.err
	}
	return len(p), nil
}

type ownedLinuxFailWriter struct{}

func (ownedLinuxFailWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
func TestOwnedLinuxNativeWriteFailure(t *testing.T) {
	p, _, _ := startedOwnedLinux(t, "output", ownedLinuxFailWriter{}, 2*time.Second)
	d := p.Wait()
	if d.StdoutDelivery.Err == nil || d.Reap.Kind != ReapFailed {
		t.Fatal("ASSERT_LINUX_WRITE_FAILURE_RETAINED")
	}
}
func TestOwnedLinuxPrestartRefusal(t *testing.T) {
	m, ctx, cancel := newOwnedLinuxLifecycleTestManager(time.Now().Add(time.Second))
	cancel()
	m.factory = func(context.Context, Spec) (*exec.Cmd, error) {
		t.Fatal("factory after cancelled context")
		return nil, nil
	}
	if p, o := m.Start(ctx, Spec{}); p != nil || o.Kind == StartStarted {
		t.Fatal("ASSERT_LINUX_CANCEL_BEFORE_START")
	}
	if _, e := m.PrivateProviderWindowContext(context.Background(), m.PrivateProviderWindowProfile(), time.Now().Add(time.Second)); e == nil {
		t.Fatal("ASSERT_LINUX_PUBLIC_WINDOW_REFUSED")
	}
}

// Pure state witnesses: no process, native provider, SELF or proc calls.
func TestLinuxExportV1OwnerDenialAndCleanup(t *testing.T) {
	b, p := exportFixtureV1(t, 1)
	p.done, p.stderr = make(chan struct{}), &boundedBuffer{limit: 4}
	s := &ownedLinux{p: p, stop: make(chan struct{}), finished: make(chan struct{}), stdoutDone: make(chan struct{}), stderrDone: make(chan struct{})}
	p.linux = s
	close(s.finished)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	signals := 0
	s.pgid, s.signal = 123, func(int, syscall.Signal) error { signals++; return nil }
	first := p.ReconcileReap(ctx)
	if first.Death.Reap.Kind != ReapFailed || b.exports.next != 1 {
		t.Fatal("PENDING_ATTEMPT_NOT_CHARGED")
	}
	if channelClosed(s.stop) || signals != 0 {
		t.Fatal("RECONCILE_SIGNAL_EFFECT")
	}
	callbacks := 0
	denied := s.snapshotAt(func() { callbacks++ })
	if callbacks != 0 || denied.Stderr.Bytes != nil || denied.Reap.Err != errLinuxExportV1 {
		t.Fatal("DENIAL_CAPTURE_EFFECT")
	}
	got := p.Teardown(ctx)
	if !channelClosed(s.stop) || got.Phases != nil || got.Death.Stderr.Bytes != nil || got.Death.Reap.Err != errLinuxExportV1 {
		t.Fatal("STOP_SUPPRESSED_OR_DENIAL_SLICES")
	}
	if signals != 0 || s.attempted != [2]bool{} {
		t.Fatal("DENIAL_ADDED_SIGNAL_EFFECT")
	}
	b.deadline = time.Now().Add(-time.Second)
	resources := p.Close()
	if !s.used[linuxTerminal] || b.exports.next != 1 || resources.Kind != ResourcesCloseFailed || s.resources.Evidence != linuxOwnedEvidence {
		t.Fatal("CLEANUP_EXHAUSTION_OR_EXPIRY")
	}
	_ = p.Close()
	if b.exports.next != 1 {
		t.Fatal("CLOSE_EXPORT_DEBIT")
	}
}

func TestLinuxExportV1OwnerPendingCharges(t *testing.T) {
	b, p := exportFixtureV1(t, 2)
	p.done, p.stderr = make(chan struct{}), &boundedBuffer{limit: 4}
	s := &ownedLinux{p: p, stop: make(chan struct{}), finished: make(chan struct{}), stdoutDone: make(chan struct{}), stderrDone: make(chan struct{})}
	p.linux = s
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for i := uint64(1); i <= 2; i++ {
		got := p.ReconcileReap(ctx)
		if got.Death.Reap.Kind != ReapFailed || got.Death.Reap.Err == errLinuxExportV1 || b.exports.next != i || s.used != [2]bool{} {
			t.Fatal("PENDING_EXTERNAL_CHARGE")
		}
	}
	_, _ = p.stderr.Write([]byte("x"))
	close(s.finished)
	_ = p.Close()
	if !s.used[linuxTerminal] || s.history[linuxTerminal].prefix.length != 1 || b.exports.next != 2 {
		t.Fatal("LATER_HISTORY_PREPAY")
	}
}

func TestLinuxExportV1OwnerNoBudget(t *testing.T) {
	p := &Process{}
	s := &ownedLinux{p: p, stop: make(chan struct{})}
	p.linux = s
	if p.Wait().Reap.Err != errLinuxExportV1 {
		t.Fatal("NIL_BUDGET_WAIT_BYPASS")
	}
	if p.ReconcileReap(context.Background()).Death.Reap.Err != errLinuxExportV1 {
		t.Fatal("NIL_BUDGET_RECONCILE_BYPASS")
	}
	if p.Teardown(context.Background()).Death.Reap.Err != errLinuxExportV1 || !channelClosed(s.stop) {
		t.Fatal("NIL_BUDGET_TEARDOWN_BYPASS")
	}
}

func TestLinuxExportV1OwnerCachedAndGranted(t *testing.T) {
	b, p := exportFixtureV1(t, 3)
	p.done, p.stderr = make(chan struct{}), &boundedBuffer{limit: 4}
	s := &ownedLinux{p: p, stop: make(chan struct{}), finished: make(chan struct{}), stdoutDone: make(chan struct{}), stderrDone: make(chan struct{})}
	p.linux = s
	close(s.finished)
	_ = p.ReconcileReap(context.Background())
	_ = p.ReconcileReap(context.Background())
	if b.exports.next != 2 {
		t.Fatal("CACHED_FAILURE_NOT_CHARGED")
	}
	if _, err := p.ReserveReapExportV1(2); err != errLinuxExportV1 || b.exports.next != 2 {
		t.Fatal("WRONG_GENERATION_RESERVED")
	}
	grant, err := p.ReserveReapExportV1(1)
	if err != nil {
		t.Fatal(err)
	}
	remaining := b.exports.remaining
	if bad := p.ReconcileReapGrantedV1(context.Background(), 2, grant); bad.Death.Reap.Err != errLinuxExportV1 {
		t.Fatal("WRONG_GENERATION_CHILD")
	}
	b.deadline = time.Now().Add(-time.Second)
	got := p.ReconcileReapGrantedV1(context.Background(), 1, grant)
	if got.Death.Reap.Err == errLinuxExportV1 || b.exports.next != 3 || b.exports.remaining != remaining {
		t.Fatal("GRANTED_CHILD_REDEBIT_OR_EXPIRED")
	}
	got = p.ReconcileReapGrantedV1(context.Background(), 1, grant)
	if got.Death.Reap.Err != errLinuxExportV1 || got.Phases != nil {
		t.Fatal("GRANTED_CHILD_REPLAY")
	}
}

func TestOwnedLinuxSnapshotCompletionCoherent(t *testing.T) {
	for _, mode := range []string{"stdout-error", "stderr-error", "stderr-truncation", "stdout-success"} {
		t.Run(mode, func(t *testing.T) {
			_, p := exportFixtureV1(t, 2)
			p.done, p.stderr, p.death = make(chan struct{}), &boundedBuffer{limit: 1}, DeathObservation{Reap: ReapObservation{Kind: ReapComplete}}
			close(p.done)
			s := &ownedLinux{p: p, stdoutDone: make(chan struct{}), stderrDone: make(chan struct{})}
			done := s.stdoutDone
			if strings.HasPrefix(mode, "stderr") {
				done = s.stderrDone
				close(s.stdoutDone)
			} else {
				close(s.stderrDone)
			}
			err := error(io.ErrClosedPipe)
			if mode == "stdout-success" {
				err = nil
			}
			w := newOwnedLinuxBlockedWriter(err)
			// Release/join remains registered even if a guard fails inside snapshotAt.
			defer w.unblock()
			t.Cleanup(func() { w.unblock(); awaitOwnedLinuxTest(t, done, "snapshot publisher") })
			delivery := &deliveryWriter{writer: w}
			if mode == "stderr-error" {
				p.stderrDelivery = delivery
			} else if mode != "stderr-truncation" {
				p.stdoutDelivery = delivery
			}
			go func() {
				defer close(done)
				if mode == "stderr-truncation" {
					close(w.started)
					<-w.release
					_, _ = p.stderr.Write([]byte("xx"))
				} else {
					_, _ = delivery.Write([]byte("x"))
				}
			}()
			if !awaitOwnedLinuxTest(t, w.started, "withheld publisher") {
				t.FailNow()
			}
			got := s.snapshotAt(func() {
				// The OLD body has already sampled error-free results here. Complete the
				// actual deliveryWriter publication before its former trailing joined().
				w.unblock()
				if !awaitOwnedLinuxTest(t, done, "publication at snapshot barrier") {
					t.FailNow()
				}
			})
			if got.Reap.Kind != ReapFailed || !errors.Is(got.Reap.Err, errLinuxJoin) {
				t.Fatalf("ASSERT_LINUX_SNAPSHOT_COMPLETION_COHERENT: %+v", got)
			}
			later := s.snapshot()
			if mode == "stdout-error" && later.StdoutDelivery.Err == nil || mode == "stderr-error" && later.StderrDelivery.Err == nil || mode == "stderr-truncation" && !later.Stderr.Truncated {
				t.Fatalf("ASSERT_LINUX_JOINED_RESULTS_PUBLISHED: %+v", later)
			}
			if mode == "stdout-success" && later.Reap.Kind != ReapComplete || mode != "stdout-success" && later.Reap.Kind != ReapFailed {
				t.Fatalf("ASSERT_LINUX_JOINED_RESULT_CLASSIFICATION: %+v", later)
			}
			if got.Reap.Kind != ReapFailed {
				t.Fatal("ASSERT_LINUX_PRIOR_SNAPSHOT_IMMUTABLE")
			}
		})
	}
}

func TestOwnedLinuxFinalSignalReturnFence(t *testing.T) {
	p := &Process{cmd: &exec.Cmd{}, done: make(chan struct{})}
	entered, release, fenceDone, atGate := make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	var waits atomic.Int32
	s := &ownedLinux{p: p, pgid: 99, stop: make(chan struct{}), observed: make(chan struct{}), fenced: make(chan struct{}), observeExit: func(int) error { return nil }, waitChild: func() error { waits.Add(1); return syscall.ECHILD }, signal: func(_ int, sig syscall.Signal) error {
		if sig != syscall.SIGKILL {
			t.Error("unexpected pure signal")
		}
		close(entered)
		<-release
		return nil // hold RETURN, not just entry
	}}
	trace := &ownedLinuxTrace{}
	s.events.Store(&ownedLinuxEventSink{record: func(e ownedLinuxEvent) {
		trace.record(e)
		if e == linuxWaitGateEntered {
			close(atGate)
		}
	}})
	fenceStarted := false
	defer func() {
		unblock()
		s.fence(false)
		awaitOwnedLinuxTest(t, p.done, "pure reaper cleanup")
		if fenceStarted {
			awaitOwnedLinuxTest(t, fenceDone, "pure fence cleanup")
		}
	}()
	go s.observeAndReap()
	if !awaitOwnedLinuxTest(t, atGate, "reaper reached wait gate") {
		t.FailNow()
	}
	fenceStarted = true
	go func() { s.fence(true); close(fenceDone) }()
	if !awaitOwnedLinuxTest(t, entered, "final signal actually entered") {
		t.FailNow()
	}
	// Both contenders reached their exact seams; no sleep or scheduler guess.
	if waits.Load() != 0 || trace.count(linuxWaitEntered) != 0 || channelClosed(s.fenced) {
		t.Error("ASSERT_LINUX_FINAL_RETURN_REQUIRED_WHILE_HELD")
	}
	unblock()
	if !awaitOwnedLinuxTest(t, fenceDone, "final signal/fence returned") || !awaitOwnedLinuxTest(t, p.done, "consuming wait returned") {
		t.FailNow()
	}
	trace.assertOrder(t)
	if waits.Load() != 1 {
		t.Fatal("ASSERT_LINUX_ONE_CONSUMING_WAIT_ENTRY")
	}
}

func TestOwnedLinuxFenceState(t *testing.T) {
	now := time.Unix(100, 0)
	calls := []syscall.Signal{}
	s := &ownedLinux{p: &Process{gracePeriod: time.Second}, pgid: 99, deadline: now.Add(500 * time.Millisecond), fenced: make(chan struct{}), signal: func(pid int, sig syscall.Signal) error {
		if pid != -99 {
			t.Fatal("ASSERT_LINUX_STORED_TARGET")
		}
		calls = append(calls, sig)
		return nil
	}}
	due := s.beginStop(now)
	if due != s.deadline || s.beginStop(now.Add(time.Second)) != due {
		t.Fatal("ASSERT_LINUX_ORIGINAL_DUE")
	}
	s.fence(true)
	for i := 0; i < 4; i++ {
		s.beginStop(now.Add(time.Hour))
		s.fence(true)
	}
	if len(calls) != 2 || calls[0] != syscall.SIGINT || calls[1] != syscall.SIGKILL || !channelClosed(s.fenced) {
		t.Fatal("ASSERT_LINUX_NO_POST_FENCE_SIGNAL")
	}
}
func TestOwnedLinuxObserverWaitFence(t *testing.T) {
	p := &Process{cmd: &exec.Cmd{}, done: make(chan struct{})}
	var observations, waits atomic.Int32
	s := &ownedLinux{p: p, pgid: 99, stop: make(chan struct{}), observed: make(chan struct{}), fenced: make(chan struct{}), observeExit: func(int) error { observations.Add(1); return nil }}
	s.waitChild = func() error {
		if !channelClosed(s.fenced) {
			t.Error("ASSERT_LINUX_WAIT_CALL_AFTER_FENCE")
		}
		waits.Add(1)
		return syscall.ECHILD
	}
	go s.observeAndReap()
	<-s.observed
	if waits.Load() != 0 {
		t.Error("ASSERT_LINUX_NO_CONSUMING_WAIT_BEFORE_FENCE")
	}
	s.fence(false)
	<-p.done
	if observations.Load() != 1 || waits.Load() != 1 {
		t.Fatal("ASSERT_LINUX_ONE_OBSERVER_ONE_WAIT")
	}
}
func TestOwnedLinuxObserverErrorPolicy(t *testing.T) {
	for _, err := range []error{syscall.EINTR, syscall.ENOSYS, syscall.EINVAL, syscall.ECHILD, errLinuxCustody, syscall.EPERM} {
		t.Run(err.Error(), func(t *testing.T) {
			calls := 0
			s := &ownedLinux{p: &Process{gracePeriod: time.Second}, pgid: 99, deadline: time.Now().Add(time.Second), fenced: make(chan struct{}), signal: func(int, syscall.Signal) error { calls++; return syscall.ESRCH }}
			s.recordObservation(err)
			s.beginStop(time.Now())
			s.fence(true)
			retain := err == syscall.EINTR || err == syscall.ENOSYS || err == syscall.EINVAL
			want := 0
			if retain {
				want = 2
			}
			if calls != want || !s.closed || !errors.Is(s.fault, err) {
				t.Fatal("ASSERT_LINUX_OBSERVER_ERROR_CUSTODY_POLICY")
			}
		})
	}
}
func TestOwnedLinuxNativeBindingFailureOwnsCleanup(t *testing.T) {
	m, ctx, cancel := newOwnedLinuxLifecycleTestManager(time.Now().Add(time.Second))
	defer cancel()
	// Force rejection of a second binding, without binding any native target.
	privateProviderWindowFrom(ctx).linuxCensus = &linuxCensusEngine{}
	p, o := m.Start(ctx, ownedLinuxFixtureSpec("hold"))
	if p == nil {
		t.Fatalf("successful start owner missing: %+v", o)
	}
	t.Cleanup(func() { _ = p.Teardown(context.Background()); _ = p.Close() })
	if o.Kind != StartFailed {
		t.Fatal("ASSERT_LINUX_BINDING_FAILURE_RETAINED")
	}
	_ = p.Wait()
	s := p.linux.(*ownedLinux)
	if !channelClosed(p.done) || !channelClosed(s.fenced) || !s.attempted[1] {
		t.Fatal("ASSERT_LINUX_BINDING_FAILURE_CLEANUP_OWNED")
	}
}
func TestOwnedLinuxLostCustodyFence(t *testing.T) {
	s := &ownedLinux{p: &Process{gracePeriod: time.Second}, pgid: 99, deadline: time.Now().Add(time.Second), fenced: make(chan struct{}), signal: func(int, syscall.Signal) error { t.Fatal("ASSERT_LINUX_CUSTODY_LOST_NO_SIGNAL"); return nil }}
	s.fence(false)
	s.beginStop(time.Now())
	s.fence(true)
	if !s.closed || s.attempted[0] || s.attempted[1] {
		t.Fatal("ASSERT_LINUX_CUSTODY_LOST_NO_SIGNAL")
	}
}
func TestOwnedLinuxSignalSerialization(t *testing.T) {
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var firstReturned atomic.Bool
	s := &ownedLinux{p: &Process{gracePeriod: time.Second}, pgid: 99, deadline: time.Now().Add(time.Second), fenced: make(chan struct{}), signal: func(_ int, sig syscall.Signal) error {
		if sig == syscall.SIGINT {
			close(entered)
			<-release
			firstReturned.Store(true)
		} else if !firstReturned.Load() {
			t.Error("ASSERT_LINUX_SIGNAL_RESERVATION_SERIALIZED")
		}
		return nil
	}}
	go func() { s.beginStop(time.Now()); close(done) }()
	<-entered
	go s.fence(true)
	if channelClosed(s.fenced) {
		t.Error("ASSERT_LINUX_FENCE_AFTER_SIGNAL_RETURN")
	}
	close(release)
	<-done
	select {
	case <-s.fenced:
	case <-time.After(time.Second):
		t.Fatal("fence did not complete")
	}
	s.fence(true)
}

// These helper witnesses are extractable with only standard-library imports.
// They perform no process, provider, pipe, filesystem or kernel operations.
func TestLinuxHistoryPureExports(t *testing.T) {
	for _, phase := range []linuxCensusPhase{linuxTerminal, linuxReconciliation} {
		var mu sync.Mutex
		var history [2]linuxObservationRecord
		var used [2]bool
		b := &boundedBuffer{limit: 3, bytes: make([]byte, 0, 3)}
		_, _ = b.Write([]byte("abc"))
		captures, censusCalls, exports := 0, 0, 0
		var order []linuxCensusPhase
		terminalError := errors.New("terminal census uncertainty")
		capture := func() linuxObservationRecord {
			captures++
			return linuxObservationRecord{Death: DeathObservation{Reap: ReapObservation{Kind: ReapComplete}}, prefix: b.capturePrefix()}
		}
		finish := func(p linuxCensusPhase, o *linuxObservationRecord) {
			censusCalls++
			order = append(order, p)
			o.phases, o.phaseCount = linuxRecordPhases(p, [2]bool{true, true}, true)
			o.Census = GroupCensusObservation{ProcessGroupID: 99, Bounded: true, Members: int(p)}
			if p == linuxTerminal {
				o.Death.Reap = ReapObservation{Kind: ReapFailed, Err: terminalError}
			}
		}
		prefix := func(p boundedBufferPrefix) StderrObservation { exports++; return b.exportPrefix(p) }
		record := settleLinuxHistory(true, &mu, &history, &used, phase, capture, finish)
		if exports != 0 || captures != int(phase)+1 || censusCalls != captures || len(order) != captures || order[0] != linuxTerminal || (phase == linuxReconciliation && order[1] != linuxReconciliation) {
			t.Fatal("HISTORY_SETTLEMENT: captures/census/exports or phase order")
		}
		if record.Death.Stderr.Bytes != nil || !errors.Is(record.Death.Reap.Err, terminalError) || record.Death.Reap.Kind != ReapFailed || record.Census.ProcessGroupID != 99 || record.Census.Members != int(phase) {
			t.Fatal("HISTORY_UNCERTAINTY: status, census or terminal failure lost")
		}
		first := exportLinuxObservation(record, prefix)
		if exports != 1 || string(first.Death.Stderr.Bytes) != "abc" || first.Death.Stderr.Truncated {
			t.Fatal("HISTORY_ONE_EXPORT: first explicit observation")
		}
		first.Death.Stderr.Bytes[0] = 'z'
		first.Phases[0] = PhaseKill
		_, _ = b.Write([]byte("later truncation"))
		savedErr := record.Death.Reap.Err
		for n := 0; n < 3; n++ {
			record = settleLinuxHistory(true, &mu, &history, &used, phase, capture, finish)
			got := exportLinuxObservation(record, prefix)
			if captures != int(phase)+1 || censusCalls != captures || record.Death.Reap.Err != savedErr {
				t.Fatal("HISTORY_CACHED: recaptured, repeated census or recomposed errors")
			}
			wantPhase := PhaseInterrupt
			if phase == linuxReconciliation {
				wantPhase = PhaseWait
			}
			if exports != n+2 || string(got.Death.Stderr.Bytes) != "abc" || got.Death.Stderr.Truncated || got.Phases[0] != wantPhase {
				t.Fatal("HISTORY_DETACHED: wrong export count, alias or historical truncation")
			}
			got.Death.Stderr.Bytes[0] = 'x'
			got.Phases[0] = PhaseKill
		}
		t.Logf("phase=%d captures=%d census=%d explicit_exports=%d", phase, captures, censusCalls, exports)
	}
}

func TestLinuxHistoryPurePending(t *testing.T) {
	for _, finished := range []bool{false, true} {
		var mu sync.Mutex
		mu.Lock() // TryLock must return; no goroutine, sleep or native census.
		var history [2]linuxObservationRecord
		used := [2]bool{true, true}
		history[0].Death.Reap.Err = errors.New("existing history")
		before := history
		captures := 0
		o := settleLinuxHistory(finished, &mu, &history, &used, linuxReconciliation, func() linuxObservationRecord {
			captures++
			return linuxObservationRecord{Death: DeathObservation{Reap: ReapObservation{Kind: ReapComplete}}}
		}, func(linuxCensusPhase, *linuxObservationRecord) { t.Fatal("PENDING_NO_CENSUS") })
		mu.Unlock()
		if captures != 1 || o.Death.Reap.Kind != ReapFailed || !errors.Is(o.Death.Reap.Err, errLinuxJoin) || !o.Census.Truncated || o.phaseCount != 1 || o.phases[0] != PhaseWait || used != [2]bool{true, true} || history[0].Death.Reap.Err != before[0].Death.Reap.Err || history[1].phaseCount != before[1].phaseCount {
			t.Fatal("PENDING_ISOLATION: pending capture changed historical settlement")
		}
	}
}

func TestLinuxHistoryPurePendingUnlocked(t *testing.T) {
	for _, phase := range []linuxCensusPhase{linuxTerminal, linuxReconciliation} {
		for _, cached := range []bool{false, true} {
			var mu sync.Mutex // deliberately UNLOCKED: finished, not contention, gates settlement
			var history [2]linuxObservationRecord
			used := [2]bool{cached, cached}
			history[0].phaseCount, history[1].phaseCount = 2, 3
			before := history
			finished := make(chan struct{})
			captures, census := 0, 0
			prior := errors.New("pending retained failure")
			capture := func() linuxObservationRecord {
				captures++
				if captures == 1 {
					close(finished) // completion AFTER the call's false sample
				}
				return linuxObservationRecord{Death: DeathObservation{Reap: ReapObservation{Kind: ReapFailed, Err: prior}}}
			}
			finish := func(linuxCensusPhase, *linuxObservationRecord) { census++ }
			pending := settleLinuxHistory(false, &mu, &history, &used, phase, capture, finish)
			if captures != 1 || census != 0 || used != [2]bool{cached, cached} || history[0].phaseCount != before[0].phaseCount || history[1].phaseCount != before[1].phaseCount || history[0].Death.Reap.Err != nil || history[1].Death.Reap.Err != nil {
				t.Fatal("PENDING_UNLOCKED_NO_SETTLEMENT")
			}
			if pending.Death.Reap.Kind != ReapFailed || !errors.Is(pending.Death.Reap.Err, prior) || !errors.Is(pending.Death.Reap.Err, errLinuxJoin) || !pending.Census.Truncated || pending.Census.Err != errLinuxJoin || pending.phaseCount != 1 || pending.phases[0] != PhaseWait {
				t.Fatal("PENDING_UNLOCKED_STATUS")
			}
			if !mu.TryLock() {
				t.Fatal("PENDING_UNLOCKED_LOCK_RELEASED")
			}
			mu.Unlock()
			<-finished
			_ = settleLinuxHistory(true, &mu, &history, &used, phase, capture, finish)
			want := int(phase) + 1
			if cached {
				want = 0
			}
			if census != want || captures != 1+want || pending.Death.Reap.Kind != ReapFailed || !errors.Is(pending.Death.Reap.Err, prior) || !pending.Census.Truncated || pending.Census.Err != errLinuxJoin || pending.phaseCount != 1 {
				t.Fatal("PENDING_UNLOCKED_NOT_RETROACTIVE")
			}
		}
	}
}

func TestLinuxHistoryPureConcurrentExports(t *testing.T) {
	b := &boundedBuffer{limit: 2, bytes: make([]byte, 0, 2)}
	_, _ = b.Write([]byte("a"))
	var mu sync.Mutex
	var history [2]linuxObservationRecord
	var used [2]bool
	capture := func() linuxObservationRecord { return linuxObservationRecord{prefix: b.capturePrefix()} }
	finish := func(p linuxCensusPhase, o *linuxObservationRecord) {
		o.phases, o.phaseCount = linuxRecordPhases(p, [2]bool{true, true}, true)
	}
	record := settleLinuxHistory(true, &mu, &history, &used, linuxTerminal, capture, finish)
	start := make(chan struct{})
	var workers sync.WaitGroup
	for i := 0; i < 4; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			<-start
			for j := 0; j < 128; j++ {
				x := exportLinuxObservation(record, b.exportPrefix)
				if string(x.Death.Stderr.Bytes) != "a" || x.Death.Stderr.Truncated || len(x.Phases) != 4 || x.Phases[0] != PhaseInterrupt || x.Phases[3] != PhaseReap {
					t.Error("CONCURRENT_HISTORY_DETACHED")
					return
				}
				x.Death.Stderr.Bytes[0] = 'x'
				for k := range x.Phases {
					x.Phases[k] = PhaseWait
				}
			}
		}()
	}
	workers.Add(1)
	go func() {
		defer workers.Done()
		<-start
		for j := 0; j < 128; j++ {
			_, _ = b.Write([]byte("b"))
			_ = b.capturePrefix()
		}
	}()
	close(start)
	workers.Wait()
	x := exportLinuxObservation(history[0], b.exportPrefix)
	if string(x.Death.Stderr.Bytes) != "a" || x.Death.Stderr.Truncated || len(x.Phases) != 4 || x.Phases[0] != PhaseInterrupt || x.Phases[3] != PhaseReap {
		t.Fatal("CONCURRENT_HISTORY_RETAINED")
	}
}

func TestLinuxHistoryPureCompletion(t *testing.T) {
	for _, mode := range []string{"wait", "stdout", "stderr", "complete", "truncated", "delivery", "fault"} {
		completion := ownedLinuxCompletion{true, true, true}
		switch mode {
		case "wait":
			completion.wait = false
		case "stdout":
			completion.stdout = false
		case "stderr":
			completion.stderr = false
		}
		original := completion
		samples := 0
		err := errors.New("retained failure")
		o := captureLinuxStatus(func() ownedLinuxCompletion { samples++; return completion }, func(c ownedLinuxCompletion) linuxObservationRecord {
			if samples != 1 || c != original {
				t.Fatal("COMPLETION_BEFORE_RESULTS")
			}
			r := linuxObservationRecord{Death: DeathObservation{Reap: ReapObservation{Kind: ReapComplete}}}
			if mode == "truncated" {
				r.prefix.truncated = true
			}
			if mode == "delivery" {
				r.Death.StdoutDelivery.Err = err
			}
			return r
		}, func() { completion = ownedLinuxCompletion{true, true, true} }, func() error {
			if mode == "fault" {
				return err
			}
			return nil
		})
		if samples != 1 || (o.Death.Reap.Kind == ReapComplete) != (mode == "complete") {
			t.Fatal("COMPLETION_BARRIER: late completion qualified old results or failure lost")
		}
	}
}

func TestLinuxHistoryPureClose(t *testing.T) {
	for _, mode := range []string{"complete", "failed", "contended"} {
		var once sync.Once
		var mu sync.Mutex
		var resources ResourceObservation
		var history [2]linuxObservationRecord
		var used [2]bool
		stops, captures, census, settlements := 0, 0, 0, 0
		err := errors.New("terminal cleanup uncertainty")
		if mode == "contended" {
			mu.Lock()
		}
		settle := func() linuxObservationRecord {
			settlements++
			return settleLinuxHistory(true, &mu, &history, &used, linuxTerminal, func() linuxObservationRecord {
				captures++
				r := linuxObservationRecord{Death: DeathObservation{Reap: ReapObservation{Kind: ReapComplete}}}
				if mode == "failed" {
					r.Death.Reap = ReapObservation{Kind: ReapFailed, Err: err}
				}
				return r
			}, func(phase linuxCensusPhase, r *linuxObservationRecord) {
				census++
				if phase != linuxTerminal {
					t.Fatal("CLOSE_TERMINAL_ONLY")
				}
			})
		}
		first := closeLinuxResources(&once, &resources, func() { stops++ }, settle)
		if mode == "contended" {
			mu.Unlock()
		}
		for i := 0; i < 3; i++ {
			got := closeLinuxResources(&once, &resources, func() { stops++ }, settle)
			if got != first {
				t.Fatal("CLOSE_ONCE: resource result changed")
			}
		}
		if stops != 1 || settlements != 1 || captures != 1 || (mode == "contended" && (census != 0 || used[0])) || (mode != "contended" && (census != 1 || !used[0])) {
			t.Fatal("CLOSE_ONCE: repeated work or contention changed history")
		}
		if (first.Kind == ResourcesClosed) != (mode == "complete") || (mode == "failed" && !errors.Is(first.Err, err)) || (mode == "contended" && !errors.Is(first.Err, errLinuxJoin)) {
			t.Fatal("CLOSE_FAILURE: uncertainty lost")
		}
		t.Logf("mode=%s stops=%d settlements=%d captures=%d census=%d; close helper has no exporter", mode, stops, settlements, captures, census)
	}
}

func TestLinuxHistoryPurePhasesAndResources(t *testing.T) {
	for bits := 0; bits < 8; bits++ {
		attempted := [2]bool{bits&1 != 0, bits&2 != 0}
		reaped := bits&4 != 0
		for _, phase := range []linuxCensusPhase{linuxTerminal, linuxReconciliation} {
			phases, n := linuxRecordPhases(phase, attempted, reaped)
			want := []TeardownPhase{}
			if phase == linuxTerminal && attempted[0] {
				want = append(want, PhaseInterrupt)
			}
			want = append(want, PhaseWait)
			if phase == linuxTerminal && attempted[1] {
				want = append(want, PhaseKill)
			}
			if reaped {
				want = append(want, PhaseReap)
			}
			if n != len(want) {
				t.Fatal("FIXED_PHASES: wrong count")
			}
			for i := range want {
				if phases[i] != want[i] {
					t.Fatal("FIXED_PHASES: wrong order")
				}
			}
		}
	}
	for _, kind := range []ReapKind{ReapComplete, ReapFailed, ""} {
		err := errors.New("resource uncertainty")
		r := linuxRecordResources(linuxObservationRecord{Death: DeathObservation{Reap: ReapObservation{Kind: kind, Err: err}}})
		if (r.Kind == ResourcesClosed) != (kind == ReapComplete) || (kind != ReapComplete && r.Err != err) || r.Evidence != linuxOwnedEvidence {
			t.Fatal("RESOURCE_UNCERTAINTY: cleanup erased failure")
		}
	}
}

// One closed fixture owner binds both export authority and the in-memory census.
// The deadline and finite export configuration are fixed before either binding.
func newOwnedLinuxReconciliationFixtureV1(t *testing.T, ctx context.Context, deadline time.Time, attempts uint64) (*Process, *ownedLinux, *linuxCensusEngine, *linuxFixture) {
	t.Helper()
	m := &Manager{available: true, linuxCandidate: true}
	b := &privateProviderWindow{ctx: ctx, manager: m, profile: m.PrivateProviderWindowProfile(), deadline: deadline}
	if err := b.configureLinuxExportsV1(exportFixtureConfigV1(attempts)); err != nil {
		t.Fatal(err)
	}
	p := &Process{privateWindow: b, done: make(chan struct{}), stderr: &boundedBuffer{}, death: DeathObservation{Reap: ReapObservation{Kind: ReapComplete}}}
	if !b.bindLinuxExportProcessV1(p) {
		t.Fatal("fixture export binding")
	}
	f := &linuxFixture{now: deadline.Add(-time.Second), magic: linuxProcMagic, selfGroup: 8, closeFD: -1}
	e, err := b.bindLinuxCensus(99, f)
	if err != nil {
		t.Fatal(err)
	}
	s := &ownedLinux{p: p, engine: e, deadline: deadline, stop: make(chan struct{}), finished: make(chan struct{}), stdoutDone: make(chan struct{}), stderrDone: make(chan struct{})}
	p.linux = s
	return p, s, e, f
}

// Pure counterpart of the native cancellation/blocked-writer grant schedule.
// Expiry uses the existing private acquisition-clock seam: the original deadline
// is already past at wall time and is never rewritten or renewed.
func TestOwnedLinuxReservedObservationLateV1(t *testing.T) {
	for _, mode := range []string{"cancel", "expired"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			deadline := time.Now().Add(time.Second)
			if mode == "expired" {
				deadline = time.Unix(1000, 0)
			}
			p, s, _, f := newOwnedLinuxReconciliationFixtureV1(t, ctx, deadline, 3)
			f.probes = []linuxCensusErrno{linuxESRCH}
			p.death.Kind = DeathSignaled
			p.stderr = &boundedBuffer{limit: 1}
			_, _ = p.stderr.Write([]byte("xx"))
			close(p.done)
			close(s.stderrDone)
			w := newOwnedLinuxBlockedWriter(nil)
			p.stdoutDelivery = &deliveryWriter{writer: w}
			var bindings [3]linuxExportBindingV1
			var grants [3]ReapExportGrantV1
			for i, kind := range []linuxExportKindV1{linuxExportTeardownV1, linuxExportTeardownV1, linuxExportReconcileV1} {
				bindings[i] = p.linuxExportBindingV1(kind, 1)
				var err error
				if mode == "expired" {
					grants[i], err = p.privateWindow.reserveLinuxExportV1(bindings[i], deadline.Add(-time.Nanosecond))
				} else {
					grants[i], bindings[i], err = p.reserveLinuxExportV1(kind)
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			if channelClosed(w.started) || p.privateWindow.exports.next != 3 {
				t.Fatal("ASSERT_LINUX_PURE_RESERVE_BEFORE_BLOCK")
			}
			remaining := p.privateWindow.exports.remaining
			go func() { defer close(s.stdoutDone); _, _ = p.stdoutDelivery.Write([]byte("x")) }()
			t.Cleanup(func() { w.unblock(); awaitOwnedLinuxTest(t, s.stdoutDone, "pure writer cleanup") })
			if !awaitOwnedLinuxTest(t, w.started, "pure blocked writer") {
				t.FailNow()
			}
			if mode == "cancel" {
				cancel()
			}
			var signals []syscall.Signal
			s.pgid, s.fenced = 99, make(chan struct{})
			s.signal = func(pid int, sig syscall.Signal) error {
				if pid != -99 {
					t.Error("pure signal identity")
				}
				signals = append(signals, sig)
				return nil
			}
			s.beginStop(deadline.Add(-time.Nanosecond))
			s.fence(true)
			close(s.finished)
			firstStop := s.firstStop
			if fresh := p.Wait(); fresh.Reap.Err != errLinuxExportV1 || fresh.Stderr.Bytes != nil {
				t.Fatal("ASSERT_LINUX_PURE_FRESH_WAIT_DENIED")
			}
			if fresh := p.ReconcileReap(context.Background()); fresh.Death.Reap.Err != errLinuxExportV1 || fresh.Phases != nil || channelClosed(s.stop) {
				t.Fatal("ASSERT_LINUX_PURE_FRESH_RECONCILE_DENIED")
			}
			if fresh := p.Teardown(context.Background()); fresh.Death.Reap.Err != errLinuxExportV1 || fresh.Phases != nil || !channelClosed(s.stop) {
				t.Fatal("ASSERT_LINUX_PURE_DENIED_TEARDOWN_STOP")
			}
			wrong := bindings[0]
			wrong.kind = linuxExportReconcileV1
			if bad := s.observationGrantedV1(context.Background(), false, wrong, grants[0]); bad.Death.Reap.Err != errLinuxExportV1 {
				t.Fatal("ASSERT_LINUX_PURE_WRONG_KIND_DENIED")
			}
			terminal := s.observationGrantedV1(context.Background(), false, bindings[0], grants[0])
			if terminal.Death.Kind != DeathSignaled || terminal.Death.Reap.Kind != ReapFailed || errors.Is(terminal.Death.Reap.Err, errLinuxExportV1) || !terminal.Death.Stderr.Truncated || channelClosed(s.stdoutDone) || !channelClosed(p.done) {
				t.Fatal("ASSERT_LINUX_PURE_PREPAID_TERMINAL")
			}
			w.unblock()
			if !awaitOwnedLinuxTest(t, s.stdoutDone, "pure writer joined") {
				t.FailNow()
			}
			again := s.observationGrantedV1(context.Background(), false, bindings[1], grants[1])
			if again.Death.Reap.Kind != ReapFailed || !errors.Is(again.Death.Reap.Err, errLinuxJoin) || again.Death.Reap.Err != terminal.Death.Reap.Err || !again.Death.Stderr.Truncated {
				t.Fatal("ASSERT_LINUX_PURE_HISTORY_IMMUTABLE")
			}
			reconciled := s.observationGrantedV1(context.Background(), true, bindings[2], grants[2])
			wantProbes, wantClocks := 1, 4
			// Cancellation independently refuses new census work, not prepaid
			// metadata export. Both history captures still record that uncertainty.
			if mode == "cancel" {
				wantProbes, wantClocks = 0, 4
			}
			if reconciled.Death.Reap.Kind != ReapFailed || errors.Is(reconciled.Death.Reap.Err, errLinuxExportV1) || !errors.Is(reconciled.Death.Reap.Err, terminal.Death.Reap.Err) || s.used != [2]bool{true, true} || f.calls[fProbe] != wantProbes || f.clocks != wantClocks {
				t.Fatal("ASSERT_LINUX_PURE_RECONCILIATION_HISTORY")
			}
			if repeat := s.observationGrantedV1(context.Background(), false, bindings[0], grants[0]); repeat.Death.Reap.Err != errLinuxExportV1 {
				t.Fatal("ASSERT_LINUX_PURE_GRANT_REPLAY")
			}
			if p.privateWindow.exports.next != 3 || p.privateWindow.exports.remaining != remaining || p.privateWindow.deadline != deadline || s.deadline != deadline || s.firstStop != firstStop || len(signals) != 2 || signals[0] != syscall.SIGINT || signals[1] != syscall.SIGKILL || s.due.After(deadline) {
				t.Fatal("ASSERT_LINUX_PURE_NO_REDEBIT_RENEWAL_OR_SIGNAL")
			}
			t.Logf("mode=%s debits=%d signals=%d census=%v history=%v", mode, p.privateWindow.exports.next, len(signals), f.calls, s.used)
		})
	}
}

func TestOwnedLinuxReconciliationRetainsUncertainty(t *testing.T) {
	p, s, e, f := newOwnedLinuxReconciliationFixtureV1(t, context.Background(), time.Now().Add(time.Second), 2)
	f.probes = []linuxCensusErrno{0, linuxESRCH}
	f.dirErr = 5
	close(p.done)
	close(s.finished)
	close(s.stdoutDone)
	close(s.stderrDone)
	terminal := s.teardown(context.Background())
	if errors.Is(terminal.Death.Reap.Err, errLinuxExportV1) || !s.used[0] || !e.used[0] || f.calls[fProbe] != 1 || f.calls[fDir] != 1 {
		t.Error("ASSERT_LINUX_TERMINAL_CENSUS_REACHED")
	}
	f.dirErr = 0
	reconciled := s.reconcile(context.Background())
	if errors.Is(reconciled.Death.Reap.Err, errLinuxExportV1) || !s.used[1] || !e.used[1] || f.calls[fProbe] != 2 || f.calls[fDir] != 1 {
		t.Error("ASSERT_LINUX_RECONCILIATION_CENSUS_REACHED")
	}
	t.Logf("uncertainty census=%v history=%v", f.calls, s.used)
	if terminal.Death.Reap.Kind != ReapFailed || reconciled.Census.Err != nil || reconciled.Death.Reap.Kind != ReapFailed {
		t.Fatal("ASSERT_LINUX_SUCCESSFUL_RECONCILIATION_RETAINS_TERMINAL_FAILURE")
	}
	if s.close().Kind != ResourcesCloseFailed {
		t.Fatal("ASSERT_LINUX_CLOSE_RETAINS_UNCERTAINTY")
	}
}
func TestOwnedLinuxReconciliationPhases(t *testing.T) {
	p, s, e, f := newOwnedLinuxReconciliationFixtureV1(t, context.Background(), time.Now().Add(time.Second), 2)
	f.probes = []linuxCensusErrno{linuxESRCH}
	close(p.done)
	close(s.finished)
	close(s.stdoutDone)
	close(s.stderrDone)
	o := s.reconcile(context.Background())
	if errors.Is(o.Death.Reap.Err, errLinuxExportV1) || !e.used[0] || e.used[1] || e.absence != int(linuxTerminal) || f.calls[fProbe] != 1 || f.calls[fDir] != 0 {
		t.Error("ASSERT_LINUX_PHASE_CENSUS_REACHED")
	}
	t.Logf("phases census=%v history=%v", f.calls, s.used)
	if !s.used[0] || !s.used[1] || o.Death.Reap.Kind != ReapComplete {
		t.Fatalf("ASSERT_LINUX_PHASE_ORDER: %+v", o)
	}
	calls := f.calls
	f.now = f.now.Add(time.Hour)
	cached := s.teardown(context.Background())
	if errors.Is(cached.Death.Reap.Err, errLinuxExportV1) || cached.Death.Reap.Kind != ReapComplete || p.privateWindow.exports.next != 2 {
		t.Fatal("ASSERT_LINUX_CACHED_HISTORY_NOT_DENIAL")
	}
	if f.calls != calls {
		t.Fatal("ASSERT_LINUX_CACHED_HISTORY_NO_IO")
	}
}
