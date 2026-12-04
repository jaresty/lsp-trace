//go:build darwin || linux

package main

import (
	"context"
	"errors"
	ai "lsp-trace/internal/applicationinventory"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/publication"
	"strings"
	"testing"
	"time"
)

// Trace owner requests, not successful writes or provider debits.
type finishProbe struct {
	t        *testing.T
	ctx      context.Context
	calls    []string
	fail     string
	cause    error
	retained uint64
}

func (p *finishProbe) record(ctx context.Context, run, op, head string) error {
	p.t.Helper()
	if ctx != p.ctx || run != "run" {
		p.t.Fatal("lost acquisition context or run")
	}
	p.calls = append(p.calls, op+":"+head)
	if op == p.fail {
		return p.cause
	}
	return nil
}
func (p *finishProbe) CompleteRetainedAcquisition(ctx context.Context, run, head string, _ is.InventoryRetainedResultV1) (ai.InventoryJobStatus, error) {
	return ai.InventoryJobStatus{Head: "completed", Acquisition: &ai.InventoryRetainedAcquisition{Retained: p.retained}}, p.record(ctx, run, "complete", head)
}
func (p *finishProbe) StageMixedPreparerInput(ctx context.Context, run, head string, _ is.InventoryRetainedResultV1) (publication.StoredObject, error) {
	return publication.StoredObject{}, p.record(ctx, run, "mixed", head)
}
func (p *finishProbe) StageRetainedPreparerInput(ctx context.Context, run, head string, _ is.InventoryRetainedResultV1) (publication.StoredObject, error) {
	return publication.StoredObject{}, p.record(ctx, run, "ordinary", head)
}
func (p *finishProbe) JobStatus(ctx context.Context, run string) (ai.InventoryJobStatus, error) {
	return ai.InventoryJobStatus{Head: "ready"}, p.record(ctx, run, "status", "")
}
func (p *finishProbe) Seal(ctx context.Context, run, head string) (ai.DurableTask, error) {
	return ai.DurableTask{}, p.record(ctx, run, "seal", head)
}
func TestCensusFinishRetained(t *testing.T) {
	const c = "complete:paid-head"
	const m = c + ",mixed:completed"
	const o = c + ",ordinary:completed"
	const status = m + ",status:"
	const seal = status + ",seal:ready"
	for _, tc := range []struct {
		name, fail      string
		mixed, ordinary bool
		n               uint64
		calls           string
		stage           censusRetainedAcquireStage
	}{
		{"completion-failure", "complete", true, true, 2, c, censusAcquireCompleteRetained},
		{"ineligible", "", false, false, 1, c, 0}, {"ordinary", "", false, true, 2, o, 0}, {"mixed-no-seal", "", true, true, 1, m, 0}, {"mixed-seal", "", true, true, 2, seal, 0},
		{"ordinary-failure", "ordinary", false, true, 2, o, censusAcquirePrepareRetained}, {"mixed-failure", "mixed", true, true, 2, m, censusAcquirePrepareRetained}, {"status-failure", "status", true, true, 2, status, censusAcquirePrepareRetained}, {"seal-failure", "seal", true, true, 2, seal, censusAcquirePrepareRetained},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			p := &finishProbe{t: t, ctx: ctx, cause: errors.New("injected owner failure"), fail: tc.fail, retained: tc.n}
			err := censusFinishRetained(ctx, p, "run", "paid-head", is.InventoryRetainedResultV1{}, func() bool {
				if tc.fail == "complete" {
					t.Fatal("eligibility checked after failed completion")
				}
				return tc.mixed
			}, func() bool {
				if tc.fail == "complete" || tc.mixed {
					t.Fatal("ordinary eligibility checked out of order")
				}
				return tc.ordinary
			})
			if got := strings.Join(p.calls, ","); got != tc.calls {
				t.Fatalf("owner calls = %s; want %s", got, tc.calls)
			}
			if tc.fail == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			var classified *censusRetainedAcquireError
			if !errors.As(err, &classified) || classified.stage != tc.stage {
				t.Fatalf("%s stage: got %v, want %v", tc.fail, err, censusRetainedAcquireFailure(tc.stage, p.cause))
			}
			if errors.Unwrap(err) != p.cause {
				t.Fatal("lost owner cause")
			}
		})
	}
}
