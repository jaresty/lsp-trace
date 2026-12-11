package managedprocess

import (
	"errors"
	"io"
	"testing"
)

type failingPreparedInput struct {
	io.Writer
	calls int
	err   error
}

func (w *failingPreparedInput) Close() error { w.calls++; return w.err }

func TestPreparedStdinFirstCloseError(t *testing.T) {
	w := &failingPreparedInput{Writer: io.Discard, err: errors.New("injected close error")}
	p := &Process{stdin: w, localDarwin: true, privateWindow: &privateProviderWindow{}}
	p.ClosePreparedDirectStdin()
	if w.calls != 1 {
		t.Fatalf("early close calls = %d", w.calls)
	}
	p.ClosePreparedDirectStdin()
	for range 2 {
		got := p.Close()
		if got.Kind != ResourcesCloseFailed || !errors.Is(got.Err, w.err) || w.calls != 1 {
			t.Fatalf("close = %+v, calls = %d", got, w.calls)
		}
	}
}
