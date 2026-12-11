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
	localEvidence              = "hermetic process-management observation only"
	LocalDarwinSupervisionOnly = "LOCAL_DARWIN_SUPERVISION_ONLY"
	localDarwinLimitations     = "local Darwin process-group supervision does not prove anti-escape, owner-death cleanup, descendant containment, or VERIFIED"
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
	PhaseInterrupt TeardownPhase = "INTERRUPT"
	PhaseWait      TeardownPhase = "WAIT"
	PhaseKill      TeardownPhase = "KILL"
	PhaseReap      TeardownPhase = "REAP"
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
	PreparedDirectTrigger       string
	PrivateStderrCloseInitiated bool
	Phases                      []TeardownPhase
	Death                       DeathObservation
	Census                      GroupCensusObservation
}

type commandFactory func(context.Context, Spec) (*exec.Cmd, error)

type Manager struct {
	available      bool
	localDarwin    bool
	linuxCandidate bool // exact owned-group lifecycle, never a containment grant
	ordinaryLinux  bool // only qualified-target constructor plus prepaid context
	ordinaryMu     sync.Mutex
	ordinaryWindow *privateProviderWindow
	options        Options
	factory        commandFactory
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

// NewLocalDarwinSupervisor explicitly opts into local process-group supervision.
// It is not a containment gate and cannot make production startup available.
func NewLocalDarwinSupervisor(options Options) (*Manager, error) {
	if !localDarwinSupported() {
		return nil, errors.New("managedprocess: local Darwin supervision unavailable")
	}
	return &Manager{available: true, localDarwin: true, options: normalizedOptions(options), factory: commandFromSpec}, nil
}

// newHermeticManager exercises process mechanics without representing a
// production containment authorization path.
func newHermeticManager(options Options) *Manager {
	return &Manager{available: true, localDarwin: localDarwinSupported(), options: normalizedOptions(options), factory: commandFromSpec}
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
	evidence := localEvidence
	limitations := ""
	if m != nil && m.localDarwin {
		evidence = LocalDarwinSupervisionOnly
		limitations = localDarwinLimitations
	}
	if m == nil || !m.available {
		return nil, StartObservation{Kind: StartUnavailable, Reason: "containment unavailable", Evidence: evidence, Limitations: limitations}
	}
	if m.factory == nil {
		return nil, StartObservation{Kind: StartFailed, Reason: "command factory unavailable", Evidence: evidence, Limitations: limitations}
	}
	window := privateProviderWindowFrom(ctx)
	if window != nil && !window.valid(m) {
		return nil, StartObservation{Kind: StartUnavailable, Reason: "private provider window unavailable", Evidence: evidence, Limitations: limitations}
	}
	if m.ordinaryLinux && stdoutWriter != nil {
		return nil, StartObservation{Kind: StartUnavailable, Reason: "ordinary Linux requires direct stdout"}
	}
	if m.linuxCandidate {
		return startOwnedLinux(m, ctx, spec, stdoutWriter)
	}
	cmd, err := m.factory(ctx, spec)
	if err != nil {
		return nil, StartObservation{Kind: StartFailed, Reason: "command construction failed", Err: err, Evidence: evidence, Limitations: limitations}
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, StartObservation{Kind: StartFailed, Reason: "stdin pipe failed", Err: err, Evidence: evidence, Limitations: limitations}
	}
	var stdout io.ReadCloser
	var stdoutDelivery *deliveryWriter
	if stdoutWriter == nil {
		stdout, err = cmd.StdoutPipe()
		if err != nil {
			_ = stdin.Close()
			return nil, StartObservation{Kind: StartFailed, Reason: "stdout pipe failed", Err: err, Evidence: evidence, Limitations: limitations}
		}
	} else {
		stdoutDelivery = &deliveryWriter{writer: stdoutWriter}
		cmd.Stdout = stdoutDelivery
	}
	stderr := &boundedBuffer{limit: m.options.StderrLimit}
	stderrDelivery := &deliveryWriter{writer: stderr}
	var stderrPipe io.ReadCloser
	if window == nil {
		cmd.Stderr = stderrDelivery
	} else {
		stderrPipe, err = cmd.StderrPipe()
		if err != nil {
			_ = stdin.Close()
			if stdout != nil {
				_ = stdout.Close()
			}
			return nil, StartObservation{Kind: StartFailed, Reason: "stderr pipe failed", Err: err, Evidence: evidence}
		}
	}
	if m.localDarwin {
		if err := configureLocalDarwin(cmd); err != nil {
			_ = stdin.Close()
			if stdout != nil {
				_ = stdout.Close()
			}
			if stderrPipe != nil {
				_ = stderrPipe.Close()
			}
			return nil, StartObservation{Kind: StartUnavailable, Reason: "local Darwin supervision unavailable", Err: err, Evidence: LocalDarwinSupervisionOnly, Limitations: localDarwinLimitations}
		}
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		if stdout != nil {
			_ = stdout.Close()
		}
		if stderrPipe != nil {
			_ = stderrPipe.Close()
		}
		return nil, StartObservation{Kind: StartFailed, Reason: "process start failed", Err: err, Evidence: evidence, Limitations: limitations}
	}
	p := &Process{cmd: cmd, stdin: stdin, stdout: stdout, stdoutDelivery: stdoutDelivery, stderr: stderr, stderrDelivery: stderrDelivery, gracePeriod: m.options.GracePeriod, done: make(chan struct{}), evidence: evidence, localDarwin: m.localDarwin}
	p.privateWindow = window
	p.privateStderr = stderrPipe
	if stderrPipe != nil {
		p.privateStderrDone = make(chan struct{})
		go func() {
			var cause string
			err := window.copyStderrObserved(stderrPipe, stderrDelivery, &cause)
			stderrDelivery.mu.Lock()
			stderrDelivery.privateStderrCause = cause
			stderrDelivery.err = errors.Join(stderrDelivery.err, err)
			stderrDelivery.mu.Unlock()
			close(p.privateStderrDone)
		}()
	}
	go p.reap()
	return p, StartObservation{Kind: StartStarted, Evidence: evidence, Limitations: limitations}
}

// ownedLinuxLifecycle keeps platform dispatch private without changing Darwin.
type ownedLinuxLifecycle interface {
	wait(context.Context) DeathObservation
	observe() SurvivorObservation
	teardown(context.Context) TeardownObservation
	reconcile(context.Context) TeardownObservation
	close() ResourceObservation
}

type Process struct {
	linux          ownedLinuxLifecycle
	cmd            *exec.Cmd
	stdin          io.WriteCloser
	stdout         io.ReadCloser
	stdoutDelivery *deliveryWriter
	stderr         *boundedBuffer
	stderrDelivery *deliveryWriter
	gracePeriod    time.Duration
	done           chan struct{}
	evidence       string
	localDarwin    bool

	knownGroupSurvivor atomic.Bool
	privateWindow      *privateProviderWindow
	privateStderr      io.ReadCloser
	privateStderrDone  chan struct{}
	privateStdinOnce   sync.Once
	privateStdinErr    error
	waitOnce           sync.Once
	death              DeathObservation
	closeOnce          sync.Once
	resources          ResourceObservation
}

func (p *Process) Stdin() io.WriteCloser { return p.stdin }
func (p *Process) Stdout() io.ReadCloser { return p.stdout }

func (p *Process) reap() {
	// The private reader owns stderr; join it before cmd.Wait can close its
	// descriptor. Cancellation/teardown still belongs to this exact Process.
	if p.privateStderrDone != nil {
		<-p.privateStderrDone
	}
	err := p.cmd.Wait()
	p.death = deathFromWait(p.cmd, err, p.stderr.snapshot())
	p.death.StdoutDelivery = p.stdoutDelivery.snapshot()
	p.death.StderrDelivery = p.stderrDelivery.snapshot()
	if p.localDarwin {
		p.death.Evidence = p.evidence
		p.death.Reap.Evidence = p.evidence
	}
	close(p.done)
}

func (p *Process) Wait() DeathObservation {
	if p.linux != nil {
		return p.linux.wait(context.Background())
	}
	<-p.done
	return p.death
}

// ReconcileReap joins only the wait already owned by this exact Process. It
// never signals, kills, or looks up a PID as a substitute for wait completion.
// Direct reap is not evidence that the original group is empty.
func (p *Process) ReconcileReap(ctx context.Context) TeardownObservation {
	if p.linux != nil {
		return p.linux.reconcile(ctx)
	}
	observation := TeardownObservation{Phases: []TeardownPhase{PhaseWait}}
	select {
	case <-p.done:
		observation.Phases = append(observation.Phases, PhaseReap)
		observation.Death = p.death
	case <-ctx.Done():
		observation.Death = DeathObservation{Kind: DeathUnknown, Reap: ReapObservation{Kind: ReapFailed, Err: ctx.Err(), Evidence: p.evidence}, Evidence: p.evidence}
		return observation
	}
	if p.localDarwin {
		observation.Census = p.censusPrivateWindow()
		if observation.Census.Members > 0 {
			// The direct child has already been reaped, so any positive
			// member observation is independently obtained survivor evidence.
			p.knownGroupSurvivor.Store(true)
		}
	}
	return observation
}

func (p *Process) Observe() SurvivorObservation {
	if p.linux != nil {
		return p.linux.observe()
	}
	select {
	case <-p.done:
		return SurvivorObservation{Kind: SurvivorDead, Evidence: localEvidence}
	default:
		return SurvivorObservation{Kind: SurvivorRunning, Evidence: localEvidence}
	}
}

// KnownGroupSurvivor reports only previously obtained positive evidence. It
// does not inspect the OS and false does not mean the group is empty.
func (p *Process) KnownGroupSurvivor() bool { return p.knownGroupSurvivor.Load() }

// TeardownPreparedDirect joins only the owned Darwin discovery child. It never
// inspects or signals the group. A forced path closes the owned stderr pipe to
// release its reader even if a helper inherited the write end; that path is not
// eligible for continuation.
func (p *Process) TeardownPreparedDirect(ctx context.Context) TeardownObservation {
	o := TeardownObservation{Census: GroupCensusObservation{NotChecked: true}}
	if !p.localDarwin || p.privateWindow == nil || p.privateStderr == nil {
		return o
	}
	o.Phases = []TeardownPhase{PhaseWait}
	timer := time.NewTimer(p.gracePeriod)
	defer timer.Stop()
	select {
	case <-p.done:
		o.Death = p.death
		o.Phases = append(o.Phases, PhaseReap)
		return o
	case <-timer.C:
		o.PreparedDirectTrigger = "grace_timer"
	case <-ctx.Done():
		o.PreparedDirectTrigger = "context_done"
	}
	o.Phases = append(o.Phases, PhaseKill)
	killErr := p.cmd.Process.Kill()
	o.PrivateStderrCloseInitiated = true
	closeErr := p.privateStderr.Close()
	<-p.done
	o.Death = p.death
	o.Phases = append(o.Phases, PhaseReap)
	o.Death.StderrDelivery.Err = errors.Join(o.Death.StderrDelivery.Err, killErr, closeErr, errors.New("prepared peer did not complete direct cleanup without force"))
	return o
}

func (p *Process) Teardown(ctx context.Context) TeardownObservation {
	if p.linux != nil {
		return p.linux.teardown(ctx)
	}
	phases := []TeardownPhase{PhaseInterrupt}
	census := GroupCensusObservation{}
	if p.localDarwin {
		census = p.censusPrivateWindow()
	}
	select {
	case <-p.done:
		phases = append(phases, PhaseReap)
		return TeardownObservation{Phases: phases, Death: p.death, Census: census}
	default:
	}
	if p.localDarwin {
		_ = signalLocalDarwinGroup(p.cmd.Process.Pid, os.Interrupt)
	} else {
		_ = p.cmd.Process.Signal(os.Interrupt)
	}
	phases = append(phases, PhaseWait)
	timer := time.NewTimer(p.gracePeriod)
	defer timer.Stop()
	select {
	case <-p.done:
	case <-ctx.Done():
		phases = append(phases, PhaseKill)
		if p.localDarwin {
			_ = signalLocalDarwinGroup(p.cmd.Process.Pid, os.Kill)
		} else {
			_ = p.cmd.Process.Kill()
		}
		<-p.done
	case <-timer.C:
		phases = append(phases, PhaseKill)
		if p.localDarwin {
			_ = signalLocalDarwinGroup(p.cmd.Process.Pid, os.Kill)
		} else {
			_ = p.cmd.Process.Kill()
		}
		<-p.done
	}
	phases = append(phases, PhaseReap)
	if p.privateWindow != nil && p.localDarwin {
		census = p.censusPrivateWindow()
	}
	return TeardownObservation{Phases: phases, Death: p.death, Census: census}
}

// ClosePreparedDirectStdin releases only the owned input pipe. Close reports
// its cached result at the resource boundary; this does not observe peer EOF.
func (p *Process) ClosePreparedDirectStdin() (attempted, succeeded bool) {
	if p.localDarwin && p.privateWindow != nil && p.stdin != nil {
		p.privateStdinOnce.Do(func() {
			p.privateStdinErr = p.stdin.Close()
			attempted, succeeded = true, p.privateStdinErr == nil
		})
	}
	return
}

func (p *Process) Close() ResourceObservation {
	if p.linux != nil {
		return p.linux.close()
	}
	p.closeOnce.Do(func() {
		var errs []error
		if p.localDarwin && p.privateWindow != nil {
			p.ClosePreparedDirectStdin()
			errs = appendIf(errs, p.privateStdinErr)
		} else if p.stdin != nil {
			errs = appendIf(errs, p.stdin.Close())
		}
		if p.stdout != nil {
			errs = appendIf(errs, p.stdout.Close())
		}
		if err := errors.Join(errs...); err != nil {
			p.resources = ResourceObservation{Kind: ResourcesCloseFailed, Err: err, Evidence: p.evidence}
		} else {
			p.resources = ResourceObservation{Kind: ResourcesClosed, Evidence: p.evidence}
		}
	})
	return p.resources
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
