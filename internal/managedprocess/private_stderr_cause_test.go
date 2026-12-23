package managedprocess

import (
	"context"
	"io"
	"os"
	"testing"
	"time"
)

type stderrFixtureRead struct {
	n   int
	err error
}

func (r stderrFixtureRead) Read([]byte) (int, error) { return r.n, r.err }

type stderrFixtureSink struct{}

func (stderrFixtureSink) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestPrivateStderrCause(t *testing.T) {
	for _, tc := range []struct {
		name    string
		n       int
		read    error
		sink    io.Writer
		expired bool
		cause   string
	}{
		{"closed reader", 0, os.ErrClosed, io.Discard, false, "reader_closed"},
		{"closed sink wins", 1, os.ErrClosed, stderrFixtureSink{}, false, "unknown"},
		{"invalid read wins", 9, os.ErrClosed, io.Discard, false, "unknown"},
		{"expired", 0, os.ErrClosed, io.Discard, true, "unknown"},
		{"deadline read", 0, os.ErrDeadlineExceeded, io.Discard, false, "unknown"},
		{"retention only", 1, io.EOF, &boundedBuffer{limit: 0}, false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			deadline := time.Now().Add(time.Minute)
			if tc.expired {
				deadline = time.Now().Add(-time.Second)
			}
			w := &privateProviderWindow{ctx: context.Background(), deadline: deadline, stderr: 8}
			var cause string
			err := w.copyStderrObserved(io.NopCloser(stderrFixtureRead{tc.n, tc.read}), tc.sink, &cause)
			if (err != nil) != (tc.cause != "") || cause != tc.cause {
				t.Fatalf("cause=%q failed=%t", cause, err != nil)
			}
		})
	}
}
