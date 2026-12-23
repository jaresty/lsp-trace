package acquisition

import (
	"context"
	"errors"

	"lsp-trace/internal/retainedpath"
)

// replayPathAccounting operates only on freshly reconstructed views. The sole
// external path fact is an optional unfinished-search work prefix. Endpoints,
// connection reports, witnesses and shared usage are derived, never supplied.
func replayPathAccounting(r *Result, cancelled bool, stop *PathInterruption) error {
	nodes, edges := PathInput(r.Graph, r.Request.Context.ID)
	budget := &retainedpath.Budget{Context: context.Background(), Left: r.Request.Limits.MaxPathWork}
	if cancelled {
		budget.Reason = "CANCELLED"
	}
	used := false
	root := r.Targets[0]
	for i := 1; i < len(r.Targets); i++ {
		t := &r.Targets[i]
		if root.Admission != Admitted || t.Admission != Admitted {
			continue
		}
		from, to := root.Resolution.Identity.ID, t.Resolution.Identity.ID
		if r.Request.Mode == Incoming {
			from, to = to, from
		}
		before := budget.Left
		var result retainedpath.Result
		if stop != nil && stop.TargetID == t.Requested.ID {
			if used || stop.Work < 0 || stop.Work > budget.Left {
				return errors.New("path interruption work outside remaining budget")
			}
			prefix := &retainedpath.Budget{Context: context.Background(), Left: stop.Work, Reason: budget.Reason}
			probe, err := retainedpath.Search(nodes, edges, from, to, prefix)
			if err != nil {
				return err
			}
			if probe.Status != "INCOMPLETE" || prefix.Left != 0 {
				return errors.New("cancellation is not an unfinished search prefix")
			}
			budget.Left -= stop.Work
			budget.Reason = "CANCELLED"
			result = retainedpath.Result{Status: "INCOMPLETE", Reason: "CANCELLED", Path: emptyPath()}
			used = true
		} else {
			var err error
			result, err = retainedpath.Search(nodes, edges, from, to, budget)
			if err != nil {
				return err
			}
		}
		t.Connection = Connection{From: from, To: to, Direction: "CALLER_TO_CALLEE", Status: result.Status, Reason: result.Reason, Path: result.Path, Work: before - budget.Left}
	}
	if stop != nil && !used {
		return errors.New("unconsumed path interruption coordinate")
	}
	r.Usage.PathWork = r.Request.Limits.MaxPathWork - budget.Left
	return nil
}

func cancellationReason(s string) bool {
	return s == context.Canceled.Error() || s == context.DeadlineExceeded.Error()
}
