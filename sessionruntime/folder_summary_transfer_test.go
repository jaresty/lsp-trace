package sessionruntime

import (
	"context"
	"strconv"
	"testing"
	"time"

	"lsp-trace/internal/acquisition"
)

func TestFolderSummaryFundedTransfer(t *testing.T) {
	const count = 115
	const payment = 512 + 1024*count
	for _, tc := range []struct {
		name           string
		work, retained uint64
		want           bool
	}{{"exact", payment, payment, true}, {"work-short", payment - 1, payment, false}, {"retained-short", payment, payment - 1, false}} {
		t.Run(tc.name, func(t *testing.T) {
			r := &acquisition.Result{Targets: make([]acquisition.TargetResult, count)}
			for i := range r.Targets {
				r.Targets[i].Requested.ID = strconv.Itoa(i)
			}
			w := privateDiscoveryWindow{ctx: context.Background(), remaining: PrivateDiscoveryLimits{Work: tc.work, RetainedBytes: tc.retained}, ownedMethods: &privateDiscoveryOwnedMethods{mixed: r, deadline: time.Now().Add(time.Minute)}}
			o := w.takeOwnedMethods(false)
			s, ok := o.FolderSummary()
			if ok != tc.want || (o.state != nil) != tc.want {
				t.Fatalf("summary transfer: got %v, want %v", ok, tc.want)
			}
			if !ok {
				if w.remaining.Work != tc.work || w.remaining.RetainedBytes != tc.retained {
					t.Fatal("partial charge")
				}
				return
			}
			if s.Count() != count || w.remaining.Work != 0 || w.remaining.RetainedBytes != 0 {
				t.Fatal("wrong count or debit")
			}
			for i := range r.Targets {
				if s.ID(i) != r.Targets[i].Requested.ID {
					t.Fatalf("wrong summary ID at %d", i)
				}
			}
			if w.takeOwnedMethods(false).state != nil {
				t.Fatal("owner transferred twice")
			}
		})
	}
}
