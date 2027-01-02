package testgit

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The bounded watchdog also catches a polling loop that
// ignores/replaces its supplied deadline. No global clock or reader is changed.
func TestReadyPolling(t *testing.T) {
	cause := errors.New("read temporarily unavailable")
	wrapped := &os.PathError{Op: "open", Path: "controlled-ready", Err: cause}
	permission := &os.PathError{Op: "open", Path: "controlled-ready", Err: os.ErrPermission}
	type step struct {
		raw string
		err error
	}
	cases := []struct {
		name      string
		steps     []step
		wantPID   int
		wantText  string
		wantCause error
	}{
		{name: "positive", steps: []step{{raw: "123"}}, wantPID: 123},
		{name: "transient", steps: []step{{err: wrapped}, {raw: "123"}}, wantPID: 123},
		{name: "permission-transient", steps: []step{{err: permission}, {raw: "123"}}, wantPID: 123},
		{name: "missing-transient", steps: []step{{err: os.ErrNotExist}, {raw: "123"}}, wantPID: 123},
		{name: "persistent", steps: []step{{err: wrapped}, {err: permission}}, wantText: "last read error", wantCause: os.ErrPermission},
		{name: "absent", steps: []step{{err: os.ErrNotExist}, {err: os.ErrNotExist}}, wantText: "last read error", wantCause: os.ErrNotExist},
		{name: "never-polled", wantText: "no read completed"},
		{name: "error-then-broken", steps: []step{{err: wrapped}, {raw: "broken"}, {raw: "123"}}, wantText: `invalid ready PID "broken"`},
		{name: "empty", steps: []step{{raw: ""}, {raw: "123"}}, wantText: `invalid ready PID ""`},
		{name: "zero", steps: []step{{raw: "0"}, {raw: "123"}}, wantText: `invalid ready PID "0"`},
		{name: "negative", steps: []step{{raw: "-1"}, {raw: "123"}}, wantText: `invalid ready PID "-1"`},
		{name: "malformed", steps: []step{{raw: "12x"}, {raw: "123"}}, wantText: `invalid ready PID "12x"`},
		{name: "newline", steps: []step{{raw: "123\n"}, {raw: "123"}}, wantText: `invalid ready PID "123\n"`},
		{name: "overflow", steps: []step{{raw: "999999999999999999999999999999"}, {raw: "123"}}, wantText: "invalid ready PID"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			deadline := make(chan time.Time)
			ticks := make(chan time.Time, 1)
			reads := 0
			if len(tc.steps) == 0 {
				close(deadline)
			} else {
				ticks <- time.Time{}
			}
			read := func(path string) ([]byte, error) {
				if path != "controlled-ready" {
					return nil, fmt.Errorf("wrong path %q", path)
				}
				s := tc.steps[reads]
				reads++
				// Schedule the next observation, but successful malformed data must
				// be rejected before that next, valid publication can be observed.
				if reads < len(tc.steps) {
					ticks <- time.Time{}
				} else {
					close(deadline)
				}
				return []byte(s.raw), s.err
			}
			type result struct {
				pid int
				err error
			}
			done := make(chan result, 1)
			go func() { p, e := readyPID("controlled-ready", read, deadline, ticks); done <- result{p, e} }()
			select {
			case got := <-done:
				if got.pid != tc.wantPID {
					t.Fatalf("PID=%d want %d; error=%v", got.pid, tc.wantPID, got.err)
				}
				if tc.wantText == "" {
					if got.err != nil {
						t.Fatal(got.err)
					}
				} else if got.err == nil || !strings.Contains(got.err.Error(), tc.wantText) {
					t.Fatalf("error=%v want %q", got.err, tc.wantText)
				}
				if tc.wantCause != nil && !errors.Is(got.err, tc.wantCause) {
					t.Fatalf("lost last cause: %v", got.err)
				}
				if tc.wantCause != nil && !strings.Contains(got.err.Error(), "controlled-ready") {
					t.Fatalf("lost path: %v", got.err)
				}
				wantReads := len(tc.steps)
				if strings.HasPrefix(tc.wantText, "invalid ready PID") {
					wantReads--
				}
				if reads != wantReads {
					t.Fatalf("reads=%d want %d (malformed bytes must fail immediately)", reads, wantReads)
				}
			case <-time.After(time.Second):
				t.Fatal("polling ignored the original deadline")
			}
		})
	}
}

func TestReadyPublishedPID(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ready")
	if err := os.WriteFile(path, []byte("123"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := Ready(t, path); got != 123 {
		t.Fatalf("PID=%d", got)
	}
}
