package managedprocess

import (
	"context"
	"os/exec"
	"testing"
	"time"
)

func TestDarwinPrivateHelperEvidence(t *testing.T) {
	for _, tc := range []struct {
		state, path, script string
		allowance           int
		duration            time.Duration
		members             int
	}{
		{"admission_refused", "", "", 0, time.Minute, 0}, {"deadline_refused", "", "", 1, -time.Minute, 0}, {"start_failed", "/nonexistent/controlled-helper", "", 1, time.Minute, 0}, {"inspection_failed", "/bin/sh", "exit 2", 1, time.Minute, 0}, {"empty", "/bin/sh", "exit 1", 1, time.Minute, 0}, {"nonempty", "/bin/sh", "printf '123\\n'", 1, time.Minute, 1}} {
		t.Run(tc.state, func(t *testing.T) {
			b := &privateProviderWindow{deadline: time.Now().Add(tc.duration), censusBytes: 100, censusInvocations: tc.allowance, censusLines: 20, censusMembers: 20}
			ctx := context.WithValue(context.Background(), privateProviderWindowKey{}, b)
			calls := 0
			r := censusDarwinPrivateCommand(23, b, func(ctx context.Context, path string, args ...string) *exec.Cmd {
				calls++
				if path != "/bin/ps" || tc.path == "" {
					t.Fatal("unexpected command")
				}
				return exec.CommandContext(ctx, tc.path, "-c", tc.script)
			})
			h := DarwinHelperSnapshot(ctx)
			if h.Disposition != tc.state || !h.DeadlineAvailable || (h.RemainingNS > 0) != (tc.duration > 0) || r.Members != tc.members || (calls == 0) != (tc.path == "") || (r.Err == nil) != (tc.state == "empty" || tc.state == "nonempty") {
				t.Fatalf("state=%+v calls=%d members=%d", h, calls, r.Members)
			}
		})
	}
}
