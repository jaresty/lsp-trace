package applicationinventory

import (
	"context"
	"testing"
	"time"
)

func TestOperationOnlyPreparedHeadRequiresPositiveEvidence(t *testing.T) {
	base := time.Unix(2000000000, 0)
	after := base.Add(time.Hour)
	h := nativePrepHead{OperationOnly: true, InitialClaimDeadline: base.UnixNano(), OperationWindow: 15 * time.Second}
	if !h.liveAt(after) || !h.operationEnd(context.Background(), after).Equal(after.Add(15*time.Second)) {
		t.Fatal("old job age became an operation cutoff")
	}
	caller, cancel := context.WithDeadline(context.Background(), after.Add(time.Second))
	defer cancel()
	if !h.operationEnd(caller, after).Equal(after.Add(time.Second)) {
		t.Fatal("overrode caller")
	}
	for _, bad := range []nativePrepHead{{}, {OperationOnly: true}, {InitialClaimDeadline: h.InitialClaimDeadline, OperationWindow: h.OperationWindow}, {OperationOnly: true, InitialClaimDeadline: h.InitialClaimDeadline, OperationWindow: h.OperationWindow, Deadline: base.UnixNano()}} {
		if bad.liveAt(after) || !bad.operationEnd(caller, after).Equal(after) {
			t.Fatal("ambiguous deadline accepted", bad)
		}
	}
}

func TestFreshPreparedOperationDeadline(t *testing.T) {
	base := time.Unix(2000000000, 0)
	at := func(s int) time.Time { return base.Add(time.Duration(s) * time.Second) }
	for _, tc := range []struct {
		name                                    string
		initial, job, window, now, caller, want int
	}{
		{"first_request_expired", 15, 180, 15, 16, 1000, 31}, {"earlier_caller", 15, 180, 15, 16, 18, 18}, {"short_explicit_job", 3, 3, 15, 2, 1000, 3}, {"job_expired", 15, 180, 15, 181, 1000, 180}, {"legacy_never_renews", 0, 15, 0, 16, 1000, 15}, {"invalid_partial_record", 0, 180, 15, 16, 1000, 16},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := nativePrepHead{Deadline: at(tc.job).UnixNano(), OperationWindow: time.Duration(tc.window) * time.Second}
			if tc.initial != 0 {
				x.InitialClaimDeadline = at(tc.initial).UnixNano()
			}
			caller, cancel := context.WithDeadline(context.Background(), at(tc.caller))
			defer cancel()
			if got := x.operationEnd(caller, at(tc.now)); !got.Equal(at(tc.want)) {
				t.Fatal(got, at(tc.want))
			}
			if x.Deadline != at(tc.job).UnixNano() {
				t.Fatal("job extended")
			}
		})
	}
}
