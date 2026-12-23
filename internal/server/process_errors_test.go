package server

import (
	"errors"
	"io"
	"os"
	"testing"
	"time"
)

type sentinelPipe struct {
	readErr, closeErr error
	closes            int
}

func (p *sentinelPipe) Read([]byte) (int, error)    { return 0, p.readErr }
func (p *sentinelPipe) Write(b []byte) (int, error) { return len(b), nil }
func (p *sentinelPipe) Close() error {
	p.closes++
	if p.closes == 1 {
		return p.closeErr
	}
	return os.ErrClosed
}
func TestStopRetainsFirstOwnedErrors(t *testing.T) {
	inputErr := errors.New("stdin close")
	readErr := errors.New("stderr read")
	closeErr := errors.New("stderr close")
	killErr := errors.New("kill")
	in := &sentinelPipe{closeErr: inputErr}
	stderr := &sentinelPipe{readErr: readErr, closeErr: closeErr}
	p := &Process{Stdin: in, Stdout: io.NopCloser(&sentinelPipe{readErr: io.EOF}), stderrPipe: stderr, waitDone: make(chan struct{}), stderrDone: make(chan struct{}), killErr: killErr}
	close(p.waitDone)
	p.drainStderr()
	first := p.Stop(time.Hour)
	if first != p.Stop(0) {
		t.Fatal("unstable Stop result")
	}
	for _, want := range []error{inputErr, readErr, closeErr, killErr} {
		if !errors.Is(first, want) {
			t.Fatalf("lost %v: %v", want, first)
		}
	}
	if in.closes != 1 || stderr.closes != 1 {
		t.Fatal("first close retried", in.closes, stderr.closes)
	}
}
func TestBenignSentinelDoesNotHideJoinedFailure(t *testing.T) {
	sentinel := errors.New("other owned failure")
	for _, benign := range []error{os.ErrClosed, os.ErrProcessDone} {
		joined := errors.Join(benign, sentinel)
		if onlyOwnedError(joined, benign) {
			t.Fatal("joined failure discarded")
		}
	}
	if !errors.Is(processCloseError(errors.Join(os.ErrClosed, sentinel)), sentinel) {
		t.Fatal("close failure discarded")
	}
}

func TestStopOnlyNormalizesForcedClosedRead(t *testing.T) {
	for _, forced := range []bool{false, true} {
		p := &Process{Stdin: &sentinelPipe{}, Stdout: io.NopCloser(&sentinelPipe{}), stderrPipe: &sentinelPipe{readErr: os.ErrClosed}, waitDone: make(chan struct{}), stderrDone: make(chan struct{}), killErr: os.ErrProcessDone}
		p.forced.Store(forced)
		close(p.waitDone)
		p.drainStderr()
		err := p.Stop(time.Hour)
		if forced && err != nil || !forced && !errors.Is(err, os.ErrClosed) {
			t.Fatalf("forced=%v err=%v", forced, err)
		}
	}
}
