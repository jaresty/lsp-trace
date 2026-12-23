// Package managedprocess owns fail-closed child process construction and cleanup.
// Its observations are local process-management evidence, never native containment
// or Stage 2 readiness evidence.
package managedprocess

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"lsp-trace/internal/containment"
)

const (
	ForegroundChildOnly        = "FOREGROUND_DIRECT_CHILD_ONLY"
	foregroundLimitations      = "direct child and parent-owned readers only; no descendant containment or parent-crash cleanup"
	localEvidence              = "hermetic process-management observation only"
	LocalDarwinSupervisionOnly = ForegroundChildOnly // Deprecated compatibility spelling.
)

type Options struct {
	StderrLimit int
	GracePeriod time.Duration
}

type Spec struct {
	Path string
	Args []string
	Dir  string
	Env  []string
}

type StartKind string

const (
	StartUnavailable StartKind = "UNAVAILABLE"
	StartFailed      StartKind = "FAILED"
	StartStarted     StartKind = "STARTED"
)

type StartObservation struct {
	Kind        StartKind
	Reason      string
	Err         error
	Evidence    string
	Limitations string
}

type DeathKind string

const (
	DeathExited   DeathKind = "EXITED"
	DeathSignaled DeathKind = "SIGNALED"
	DeathUnknown  DeathKind = "UNKNOWN"
)

type StderrObservation struct {
	Bytes     []byte
	Truncated bool
}

type ReapKind string

const (
	ReapComplete ReapKind = "COMPLETE"
	ReapFailed   ReapKind = "FAILED"
)

type ReapObservation struct {
	Kind     ReapKind
	Err      error
	Evidence string
}

type StreamDeliveryObservation struct {
	// PrivateStderrCause is producer evidence, not a classification of joined teardown errors.
	PrivateStderrCause string `json:"-"`
	Err                error
	Category           string
}

type DeathObservation struct {
	Kind           DeathKind
	ExitCode       int
	Err            error
	StdoutDelivery StreamDeliveryObservation
	StderrDelivery StreamDeliveryObservation
	Stderr         StderrObservation
	Reap           ReapObservation
	Evidence       string
}

type SurvivorKind string

const (
	SurvivorRunning SurvivorKind = "RUNNING"
	SurvivorDead    SurvivorKind = "DEAD"
)

type SurvivorObservation struct {
	Kind     SurvivorKind
	Evidence string
}

type ResourceKind string

const (
	ResourcesClosed      ResourceKind = "CLOSED"
	ResourcesCloseFailed ResourceKind = "CLOSE_FAILED"
)

type ResourceObservation struct {
	Kind     ResourceKind
	Err      error
	Evidence string
}

type TeardownPhase string

const (
	PhaseCloseInput TeardownPhase = "CLOSE_STDIN"
	PhaseInterrupt  TeardownPhase = "INTERRUPT" // Historical record vocabulary only.
	PhaseWait       TeardownPhase = "WAIT"
	PhaseKill       TeardownPhase = "KILL"
	PhaseReap       TeardownPhase = "REAP"
)

type GroupCensusObservation struct {
	NotChecked     bool // direct-child cleanup only; never evidence of an empty group
	ProcessGroupID int
	Members        int
	Limit          int
	Bounded        bool
	Truncated      bool
	Err            error
	Evidence       string
}

type TeardownObservation struct {
	// NoOSProcessJoined is reserved for explicit in-memory/nonprocess fixtures.
	NoOSProcessJoined           bool
	StderrJoined                bool
	DirectChildJoined           bool
	Forced                      bool
	PreparedDirectTrigger       string
	PrivateStderrCloseInitiated bool
	Phases                      []TeardownPhase
	Death                       DeathObservation
	Census                      GroupCensusObservation
}

type commandFactory func(context.Context, Spec) (*exec.Cmd, error)

type Manager struct {
	available      bool
	foreground     bool
	linuxCandidate bool // legacy V1 accounting fixture; no current constructor sets it
	ordinaryLinux  bool // legacy V1 accounting fixture, not platform admission
	ordinaryMu     sync.Mutex
	ordinaryWindow *privateProviderWindow
	options        Options
	factory        commandFactory
	pipe           func() (*os.File, *os.File, error)
}

// New consumes only the sealed production gate. Current containment gates are
// unavailable, so Start returns before command construction or pipe creation.
func New(gate containment.RuntimeGate, options Options) *Manager {
	return &Manager{
		available: gate.Snapshot().Classification != containment.Unavailable,
		options:   normalizedOptions(options),
		factory:   commandFromSpec,
	}
}

// NewForegroundSupervisor admits the cooperative foreground contract, not containment.
func NewForegroundSupervisor(options Options) (*Manager, error) {
	return &Manager{available: true, foreground: true, options: normalizedOptions(options), factory: commandFromSpec}, nil
}

// newHermeticManager exercises process mechanics without representing a
// production containment authorization path.
func newHermeticManager(options Options) *Manager {
	return &Manager{available: true, foreground: true, options: normalizedOptions(options), factory: commandFromSpec}
}

func normalizedOptions(options Options) Options {
	if options.StderrLimit < 0 {
		options.StderrLimit = 0
	}
	if options.GracePeriod <= 0 {
		options.GracePeriod = 100 * time.Millisecond
	}
	return options
}

func commandFromSpec(ctx context.Context, spec Spec) (*exec.Cmd, error) {
	if spec.Path == "" {
		return nil, errors.New("managedprocess: empty command path")
	}
	path := spec.Path
	if path == "__managedprocess_helper__" {
		path = os.Args[0]
	}
	cmd := exec.CommandContext(ctx, path, spec.Args...)
	cmd.Dir = spec.Dir
	if spec.Env != nil {
		cmd.Env = make([]string, len(spec.Env))
		copy(cmd.Env, spec.Env)
	}
	return cmd, nil
}

func (m *Manager) Start(ctx context.Context, spec Spec) (*Process, StartObservation) {
	return m.start(ctx, spec, nil)
}

// StartWithStdout assigns stdout before starting the command. exec.Cmd.Wait
// therefore joins its internal delivery goroutine before Process.Wait returns.
func (m *Manager) StartWithStdout(ctx context.Context, spec Spec, stdout io.Writer) (*Process, StartObservation) {
	if stdout == nil {
		return nil, StartObservation{Kind: StartFailed, Reason: "stdout writer unavailable", Err: errors.New("managedprocess: nil stdout writer"), Evidence: localEvidence}
	}
	return m.start(ctx, spec, stdout)
}

func (m *Manager) start(ctx context.Context, spec Spec, stdoutWriter io.Writer) (*Process, StartObservation) {
	evidence := ForegroundChildOnly
	fail := func(reason string, err error) (*Process, StartObservation) {
		return nil, StartObservation{Kind: StartFailed, Reason: reason, Err: err, Evidence: evidence, Limitations: foregroundLimitations}
	}
	if m == nil || !m.available {
		return nil, StartObservation{Kind: StartUnavailable, Reason: "containment unavailable", Evidence: evidence, Limitations: foregroundLimitations}
	}
	if ctx == nil {
		return fail("context required", errors.New("nil context"))
	}
	if err := ctx.Err(); err != nil {
		return fail("context canceled", err)
	}
	if m.factory == nil {
		return fail("command factory unavailable", errors.New("nil factory"))
	}
	if m.ordinaryLinux && stdoutWriter != nil {
		return fail("legacy prepaid contract requires direct stdout", ErrPrivateProviderWindow)
	}
	window := privateProviderWindowFrom(ctx)
	if window != nil && !window.valid(m) {
		return fail("private provider window unavailable", ErrPrivateProviderWindow)
	}
	cmd, err := m.factory(ctx, spec)
	if err != nil {
		return fail("command construction failed", err)
	}
	if cmd == nil {
		return fail("command construction failed", errors.New("nil command"))
	}
	if cmd.Stdin != nil || cmd.Stdout != nil || cmd.Stderr != nil {
		return fail("command IO already configured", errors.New("managedprocess requires owned stdio"))
	}
	pipe := m.pipe
	if pipe == nil {
		pipe = os.Pipe
	}
	childStdin, stdin, err := pipe()
	if err != nil {
		return fail("stdin pipe failed", err)
	}
	cmd.Stdin = childStdin
	var stdout io.ReadCloser
	var childStdout *os.File
	var stdoutDelivery *deliveryWriter
	if stdoutWriter == nil {
		var read *os.File
		read, childStdout, err = pipe()
		if err != nil {
			return fail("stdout pipe failed", errors.Join(err, childStdin.Close(), stdin.Close()))
		}
		stdout = read
		cmd.Stdout = childStdout
	} else {
		stdoutDelivery = &deliveryWriter{writer: stdoutWriter}
		cmd.Stdout = stdoutDelivery
	}
	stderrRead, stderrWrite, err := pipe()
	if err != nil {
		errs := appendIf(appendIf([]error{err}, childStdin.Close()), stdin.Close())
		if stdout != nil {
			errs = appendIf(errs, stdout.Close())
			errs = appendIf(errs, childStdout.Close())
		}
		return fail("stderr pipe failed", errors.Join(errs...))
	}
	stderr := &boundedBuffer{limit: m.options.StderrLimit}
	stderrDelivery := &deliveryWriter{writer: stderr}
	cmd.Stderr = stderrWrite
	p := &Process{cmd: cmd, stdin: stdin, stdout: stdout, stdoutDelivery: stdoutDelivery, stderr: stderr, stderrDelivery: stderrDelivery, gracePeriod: m.options.GracePeriod, done: make(chan struct{}), evidence: evidence, foreground: true, privateWindow: window, privateStderr: stderrRead, privateStderrDone: make(chan struct{})}
	// WaitDelay uses the established teardown grace, not an operation deadline.
	// It bounds exec-owned pipe draining; it does not supervise descendants or
	// preempt a caller-provided Writer blocked inside its own Write method.
	cmd.WaitDelay = m.options.GracePeriod
	cmd.Cancel = func() error { return p.force() }
	if err = cmd.Start(); err != nil {
		errs := appendIf(appendIf([]error{err}, childStdin.Close()), stdin.Close())
		if stdout != nil {
			errs = appendIf(errs, stdout.Close())
			errs = appendIf(errs, childStdout.Close())
		}
		errs = appendIf(errs, stderrRead.Close())
		errs = appendIf(errs, stderrWrite.Close())
		return fail("process start failed", errors.Join(errs...))
	}
	closeErr := errors.Join(childStdin.Close(), stderrWrite.Close())
	if childStdout != nil {
		closeErr = errors.Join(closeErr, childStdout.Close())
	}
	go func() {
		defer close(p.privateStderrDone)
		var err error
		var cause string
		owned := ownedStderrReader{Reader: stderrRead, close: p.closeStderr}
		if window != nil {
			err = window.copyStderrObserved(owned, stderrDelivery, &cause)
		} else {
			_, err = io.Copy(stderrDelivery, owned)
			err = errors.Join(err, owned.Close())
		}
		stderrDelivery.mu.Lock()
		stderrDelivery.privateStderrCause = cause
		stderrDelivery.err = errors.Join(stderrDelivery.err, err)
		stderrDelivery.mu.Unlock()
	}()
	go p.reap()
	if closeErr != nil {
		_ = p.force()
		_ = p.Wait()
		_ = p.Close()
		return fail("parent pipe close failed", closeErr)
	}
	return p, StartObservation{Kind: StartStarted, Evidence: evidence, Limitations: foregroundLimitations}
}

// ownedLinuxLifecycle is retained only as the V1 accounting/export test seam.
// No current constructor installs a platform lifecycle implementation.
type ownedLinuxLifecycle interface {
	wait(context.Context) DeathObservation
	observe() SurvivorObservation
	teardown(context.Context) TeardownObservation
	reconcile(context.Context) TeardownObservation
	close() ResourceObservation
}

type Process struct {
	forceOnce       sync.Once
	forceErr        error
	pipeCloseOnce   sync.Once
	pipeCloseErr    error
	stderrCloseOnce sync.Once
	stderrCloseErr  error
	forced          atomic.Bool
	teardownOnce    sync.Once
	teardown        TeardownObservation
	linux           ownedLinuxLifecycle
	cmd             *exec.Cmd
	stdin           io.WriteCloser
	stdout          io.ReadCloser
	stdoutDelivery  *deliveryWriter
	stderr          *boundedBuffer
	stderrDelivery  *deliveryWriter
	gracePeriod     time.Duration
	done            chan struct{}
	evidence        string
	foreground      bool

	privateWindow     *privateProviderWindow
	privateStderr     io.ReadCloser
	privateStderrDone chan struct{}
	privateStdinOnce  sync.Once
	privateStdinErr   error
	death             DeathObservation
	closeOnce         sync.Once
	resources         ResourceObservation
}

func (p *Process) Stdin() io.WriteCloser { return p.stdin }
func (p *Process) Stdout() io.ReadCloser { return p.stdout }

func (p *Process) reap() {
	err := p.cmd.Wait()
	// Wait is owned exactly once; final diagnostics are joined separately.
	<-p.privateStderrDone
	p.death = deathFromWait(p.cmd, err, p.stderr.snapshot())
	p.death.Evidence = p.evidence
	p.death.Reap.Evidence = p.evidence
	p.death.StdoutDelivery = p.stdoutDelivery.snapshot()
	p.death.StderrDelivery = p.stderrDelivery.snapshot()
	close(p.done)
}
func (p *Process) force() error {
	p.forceOnce.Do(func() {
		p.forced.Store(true)
		p.forceErr = p.cmd.Process.Kill()
		p.closeOwnedPipes()
	})
	return errors.Join(p.forceErr, p.pipeCloseErr)
}
func (p *Process) Wait() DeathObservation { <-p.done; return p.death }
func (p *Process) Observe() SurvivorObservation {
	select {
	case <-p.done:
		return SurvivorObservation{Kind: SurvivorDead, Evidence: p.evidence}
	default:
		return SurvivorObservation{Kind: SurvivorRunning, Evidence: p.evidence}
	}
}

// ReconcileReap never substitutes a PID lookup for the owned Wait.
func (p *Process) ReconcileReap(ctx context.Context) TeardownObservation {
	o := TeardownObservation{Phases: []TeardownPhase{PhaseWait}, Census: GroupCensusObservation{NotChecked: true, Evidence: foregroundLimitations}}
	select {
	case <-p.done:
		o.Death = p.death
		o.Phases = append(o.Phases, PhaseReap)
		o.DirectChildJoined = true
		o.Forced = p.forced.Load()
		o.StderrJoined = true
	case <-ctx.Done():
		o.Death = DeathObservation{Kind: DeathUnknown, Reap: ReapObservation{Kind: ReapFailed, Err: ctx.Err(), Evidence: p.evidence}}
	}
	return o
}

// No group observation is performed. This compatibility query never establishes
// absence of descendants; callers must use the direct-child observation.
func (p *Process) KnownGroupSurvivor() bool { return false }
func (p *Process) TeardownPreparedDirect(ctx context.Context) TeardownObservation {
	o := TeardownObservation{Phases: []TeardownPhase{PhaseWait}, Census: GroupCensusObservation{NotChecked: true}}
	if ctx.Err() != nil {
		o.PreparedDirectTrigger = "context_done"
	} else {
		select {
		case <-p.done:
		case <-ctx.Done():
			o.PreparedDirectTrigger = "context_done"
		}
	}
	if o.PreparedDirectTrigger != "" {
		o.Phases = append(o.Phases, PhaseKill)
		_ = p.force()
		o.PrivateStderrCloseInitiated = true
	}
	<-p.done
	o.Death = p.death
	o.Phases = append(o.Phases, PhaseReap)
	o.DirectChildJoined = true
	o.StderrJoined = true
	o.Forced = p.forced.Load()
	return o
}
func (p *Process) Teardown(ctx context.Context) TeardownObservation {
	p.teardownOnce.Do(func() {
		o := TeardownObservation{Phases: []TeardownPhase{PhaseCloseInput, PhaseWait}, Census: GroupCensusObservation{NotChecked: true, Evidence: foregroundLimitations}}
		p.ClosePreparedDirectStdin()
		timer := time.NewTimer(p.gracePeriod)
		defer timer.Stop()
		select {
		case <-p.done:
		case <-ctx.Done():
			o.PreparedDirectTrigger = "context_done"
			o.Phases = append(o.Phases, PhaseKill)
			_ = p.force()
		case <-timer.C:
			o.PreparedDirectTrigger = "grace_expired"
			o.Phases = append(o.Phases, PhaseKill)
			_ = p.force()
		}
		<-p.done
		o.Death = p.death
		o.Phases = append(o.Phases, PhaseReap)
		o.DirectChildJoined = true
		o.Forced = p.forced.Load()
		o.PrivateStderrCloseInitiated = o.Forced
		o.StderrJoined = true
		p.teardown = o
	})
	return p.teardown
}
func (p *Process) ClosePreparedDirectStdin() (attempted, succeeded bool) {
	p.privateStdinOnce.Do(func() {
		attempted = true
		if p.stdin != nil {
			p.privateStdinErr = p.stdin.Close()
		}
		succeeded = p.privateStdinErr == nil || errors.Is(p.privateStdinErr, os.ErrClosed)
	})
	return
}
func (p *Process) Close() ResourceObservation {
	p.closeOnce.Do(func() {
		// Resource closure includes the direct-child and reader joins, even if the
		// caller did not invoke Teardown first.
		if p.cmd != nil {
			// Close is the immediate resource-retirement path. Protocol grace belongs
			// to Teardown; canceled transport must not start another grace interval.
			select {
			case <-p.done:
			default:
				_ = p.force()
			}
			<-p.done
		}
		p.closeOwnedPipes()
		p.resources = ResourceObservation{Kind: ResourcesClosed, Evidence: p.evidence}
		if err := p.pipeCloseErr; err != nil {
			p.resources.Kind = ResourcesCloseFailed
			p.resources.Err = err
		}
	})
	return p.resources
}

type ownedStderrReader struct {
	io.Reader
	close func() error
}

func (r ownedStderrReader) Close() error { return r.close() }
func (p *Process) closeStderr() error {
	p.stderrCloseOnce.Do(func() {
		if p.privateStderr != nil {
			p.stderrCloseErr = errors.Join(appendIf(nil, p.privateStderr.Close())...)
		}
	})
	return p.stderrCloseErr
}
func (p *Process) closeOwnedPipes() {
	p.pipeCloseOnce.Do(func() {
		p.ClosePreparedDirectStdin()
		errs := appendIf(nil, p.privateStdinErr)
		if p.stdout != nil {
			errs = appendIf(errs, p.stdout.Close())
		}
		if p.privateStderr != nil {
			errs = appendIf(errs, p.closeStderr())
		}
		p.pipeCloseErr = errors.Join(errs...)
	})
}

func appendIf(errs []error, err error) []error {
	if err != nil && !errors.Is(err, os.ErrClosed) {
		return append(errs, err)
	}
	return errs
}

func deathFromWait(cmd *exec.Cmd, err error, stderr StderrObservation) DeathObservation {
	observation := DeathObservation{Kind: DeathUnknown, ExitCode: -1, Err: err, Stderr: stderr, Evidence: localEvidence}
	observation.Reap = ReapObservation{Kind: ReapComplete, Evidence: localEvidence}
	if cmd.ProcessState != nil {
		observation.ExitCode = cmd.ProcessState.ExitCode()
		if observation.ExitCode >= 0 {
			observation.Kind = DeathExited
		} else {
			observation.Kind = DeathSignaled
		}
	} else {
		observation.Reap = ReapObservation{Kind: ReapFailed, Err: err, Evidence: localEvidence}
	}
	return observation
}

type deliveryWriter struct {
	privateStderrCause string
	mu                 sync.Mutex
	writer             io.Writer
	err                error
}

func (w *deliveryWriter) Write(p []byte) (int, error) {
	n, err := w.writer.Write(p)
	if err == nil && n != len(p) {
		err = io.ErrShortWrite
	}
	if err != nil {
		w.mu.Lock()
		if w.err == nil {
			w.err = err
		}
		w.mu.Unlock()
	}
	return n, err
}

func (w *deliveryWriter) snapshot() StreamDeliveryObservation {
	if w == nil {
		return StreamDeliveryObservation{}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.err == nil {
		return StreamDeliveryObservation{}
	}
	category := "WRITE_ERROR"
	if errors.Is(w.err, os.ErrClosed) || errors.Is(w.err, io.ErrClosedPipe) {
		category = "CLOSED"
	}
	return StreamDeliveryObservation{Err: w.err, Category: category, PrivateStderrCause: w.privateStderrCause}
}

type boundedBuffer struct {
	mu        sync.Mutex
	limit     int
	bytes     []byte
	truncated bool
}

// prepareOwnedLinuxStart contains only the candidate's existing pre-effect
// checks and command factory. Keeping this seam platform-independent permits
// pure factory-spy tests; it never starts a command or grants Linux admission.
func prepareOwnedLinuxStart(m *Manager, ctx context.Context, spec Spec) (*privateProviderWindow, *boundedBuffer, *exec.Cmd, error) {
	b := privateProviderWindowFrom(ctx)
	if ctx == nil || ctx.Err() != nil || b == nil || !b.valid(m) || !m.linuxCandidate {
		return nil, nil, nil, ErrPrivateProviderWindow
	}
	if m.ordinaryLinux && (!b.exports.configured || b.ordinaryQuote.Request.Version != OrdinaryLinuxPolicyV1 || spec.Env == nil) {
		return nil, nil, nil, ErrPrivateProviderWindow
	}
	stderr, err := newFixedBoundedBuffer(b.profile.StderrRetention)
	if err != nil {
		return nil, nil, nil, err
	}
	cmd, err := m.factory(ctx, spec)
	if err != nil {
		return nil, nil, nil, err
	}
	// No inherited factory authority, namespace/ptrace flags, extra descriptors,
	// prestarted commands, custom stdio or custom wait watcher can enter this path.
	if cmd == nil || m.ordinaryLinux && (spec.Env == nil || cmd.Env == nil || !slices.Equal(spec.Env, cmd.Env)) || cmd.SysProcAttr != nil || cmd.Process != nil || cmd.ProcessState != nil || len(cmd.ExtraFiles) != 0 || cmd.Stdin != nil || cmd.Stdout != nil || cmd.Stderr != nil {
		return nil, nil, nil, ErrPrivateProviderWindow
	}
	return b, stderr, cmd, nil
}

// newFixedBoundedBuffer is private to the unadmitted Linux candidate. Configured
// retention has no upper admission cap. Actual window constructors initialize
// the total stderr read allowance to PrivateProviderStderrReadLimit; readStderr
// reserves before reading and never refunds, and Linux copyOutput routes every
// stderr write through copyStderr. Thus no reachable stream exceeds that total.
// Clipping the effective buffer limit preserves reachable bytes and truncation
// without changing the configured manager/window profile. A future read-budget
// increase or bypass must revisit this bound, not silently reuse this constructor.
func newFixedBoundedBuffer(limit int) (*boundedBuffer, error) {
	if limit < 0 {
		return nil, ErrPrivateProviderWindow
	}
	limit = min(limit, PrivateProviderStderrReadLimit)
	// Write appends at most limit-len(bytes), so this backing array never grows,
	// even for artificial direct writes beyond the production read allowance.
	// snapshot still allocates a detached copy; this bounds retention only.
	return &boundedBuffer{limit: limit, bytes: make([]byte, 0, limit)}, nil
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	remaining := b.limit - len(b.bytes)
	if remaining > 0 {
		n := len(p)
		if n > remaining {
			n = remaining
		}
		b.bytes = append(b.bytes, p[:n]...)
	}
	if len(p) > remaining {
		b.truncated = true
	}
	return len(p), nil
}

// boundedBufferPrefix contains no borrowed bytes. Retained bytes are append-only,
// so a captured prefix stays valid even while later writes change truncation.
// A prefix belongs only to the buffer that captured it.
type boundedBufferPrefix struct {
	length    int
	truncated bool
}

func (b *boundedBuffer) capturePrefix() boundedBufferPrefix {
	b.mu.Lock()
	defer b.mu.Unlock()
	return boundedBufferPrefix{length: len(b.bytes), truncated: b.truncated}
}

func (b *boundedBuffer) exportPrefix(prefix boundedBufferPrefix) StderrObservation {
	b.mu.Lock()
	defer b.mu.Unlock()
	return StderrObservation{Bytes: append([]byte(nil), b.bytes[:prefix.length]...), Truncated: prefix.truncated}
}

func (b *boundedBuffer) snapshot() StderrObservation {
	b.mu.Lock()
	defer b.mu.Unlock()
	return StderrObservation{Bytes: append([]byte(nil), b.bytes...), Truncated: b.truncated}
}
