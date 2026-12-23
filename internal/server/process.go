package server

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"
)

// Process owns one foreground child, not a process tree. The provider must
// manage its descendants and must not daemonize. Stdout's consumer owns its
// reader goroutine; Stop closes that pipe so the consumer can join it.
type Process struct {
	Cmd             *exec.Cmd
	Stdin           io.WriteCloser
	Stdout          io.ReadCloser
	stderr          diagnosticBuffer
	stderrPipe      io.ReadCloser
	closeOnce       sync.Once
	killOnce        sync.Once
	waitDone        chan struct{}
	stderrDone      chan struct{}
	waitErr         error
	killErr         error
	closeErr        error
	forced          atomic.Bool
	stopOnce        sync.Once
	stopErr         error
	stdinOnce       sync.Once
	stdinErr        error
	stderrCloseOnce sync.Once
	stderrCloseErr  error
	stderrReadErr   error
}

func Start(ctx context.Context, command string, args []string, env []string) (*Process, error) {
	return startWithPipeFactory(ctx, command, args, env, os.Pipe)
}
func startWithPipeFactory(ctx context.Context, command string, args []string, env []string, pipe func() (*os.File, *os.File, error)) (*Process, error) {
	if ctx == nil {
		return nil, errors.New("server: context required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, command, args...)
	if len(env) > 0 {
		cmd.Env = append(cmd.Environ(), env...)
	}
	childStdin, stdin, err := pipe()
	if err != nil {
		return nil, err
	}
	cmd.Stdin = childStdin
	stdout, childStdout, err := pipe()
	if err != nil {
		return nil, errors.Join(err, closeEndpoints(childStdin, stdin))
	}
	cmd.Stdout = childStdout
	// An application-owned stderr pipe separates the single child Wait from the
	// diagnostic reader join. Forced cleanup can close it without a PID lookup.
	stderrRead, stderrWrite, err := pipe()
	if err != nil {
		return nil, errors.Join(err, closeEndpoints(childStdin, stdin, stdout, childStdout))
	}
	p := &Process{Cmd: cmd, Stdin: stdin, Stdout: stdout, stderrPipe: stderrRead, waitDone: make(chan struct{}), stderrDone: make(chan struct{})}
	cmd.Stderr = stderrWrite
	cmd.Cancel = func() error { return p.force() }
	if err = cmd.Start(); err != nil {
		return nil, errors.Join(err, closeEndpoints(childStdin, stdin, stdout, childStdout, stderrRead, stderrWrite))
	}
	// The child inherited its own write handle. The parent never retains one.
	if err = closeEndpoints(childStdin, stderrWrite, childStdout); err != nil {
		_ = p.force()
		_ = cmd.Wait()
		return nil, err
	}
	go p.drainStderr()
	go func() { p.waitErr = cmd.Wait(); close(p.waitDone) }()
	return p, nil
}
func (p *Process) Stderr() string { return p.stderr.String() }
func (p *Process) force() error {
	p.killOnce.Do(func() { p.forced.Store(true); p.killErr = p.Cmd.Process.Kill(); p.closePipes() })
	return p.killErr
}
func (p *Process) closePipes() {
	p.closeOnce.Do(func() {
		p.closeInput()
		p.closeStderr()
		p.closeErr = errors.Join(p.stdinErr, processCloseError(p.Stdout.Close()), p.stderrCloseErr)
	})
}

// Stop first closes stdin for cooperative foreground exit, then uses only the
// caller's grace interval before killing the exact owned child. It joins the
// single Wait and stderr reader on every return. It makes no descendant claim.
func (p *Process) Stop(grace time.Duration) error {
	p.stopOnce.Do(func() { p.stopErr = p.stop(grace) })
	return p.stopErr
}
func (p *Process) stop(grace time.Duration) error {
	p.closeInput()
	// This is the caller's explicit shutdown grace, not an operation deadline.
	// Preserve Stop(0)'s existing immediate-cleanup semantics.
	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case <-p.waitDone:
		select {
		case <-p.stderrDone:
		case <-timer.C:
			_ = p.force()
		}
	case <-timer.C:
		_ = p.force()
	}
	<-p.waitDone
	<-p.stderrDone
	p.closePipes()
	killErr := p.killErr
	if onlyOwnedError(killErr, os.ErrProcessDone) {
		killErr = nil
	}
	readErr := p.stderrReadErr
	// Forced descriptor closure is not a graceful drain. Forced() preserves that
	// disposition; only the precise close-induced read error is normalized.
	if p.Forced() && onlyOwnedError(readErr, os.ErrClosed) {
		readErr = nil
	}
	return errors.Join(p.waitErr, p.closeErr, readErr, killErr)
}

// Forced reports that cleanup needed direct kill/pipe closure, not tree cleanup.
func (p *Process) Forced() bool { return p.forced.Load() }
func (p *Process) closeInput() {
	p.stdinOnce.Do(func() { p.stdinErr = processCloseError(p.Stdin.Close()) })
}
func (p *Process) closeStderr() {
	p.stderrCloseOnce.Do(func() { p.stderrCloseErr = processCloseError(p.stderrPipe.Close()) })
}
func (p *Process) drainStderr() {
	defer close(p.stderrDone)
	_, p.stderrReadErr = io.Copy(&p.stderr, p.stderrPipe)
	p.closeStderr()
}
func closeEndpoints(endpoints ...io.Closer) error {
	var errs []error
	for _, p := range endpoints {
		errs = append(errs, processCloseError(p.Close()))
	}
	return errors.Join(errs...)
}

// A multi-error containing a benign sentinel may also contain a real failure.
// Normalize only a single wrapping chain ending at the known benign error.
func onlyOwnedError(err, target error) bool {
	if err == target {
		return true
	}
	if _, many := err.(interface{ Unwrap() []error }); many {
		return false
	}
	if one, ok := err.(interface{ Unwrap() error }); ok {
		return onlyOwnedError(one.Unwrap(), target)
	}
	return false
}
func processCloseError(err error) error {
	if onlyOwnedError(err, os.ErrClosed) {
		return nil
	}
	return err
}

// Diagnostic retention is bounded independently from process lifetime.
type diagnosticBuffer struct {
	mu   sync.Mutex
	data []byte
}

func (b *diagnosticBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := min(len(p), (64<<10)-len(b.data))
	b.data = append(b.data, p[:n]...)
	return len(p), nil
}
func (b *diagnosticBuffer) String() string { b.mu.Lock(); defer b.mu.Unlock(); return string(b.data) }
