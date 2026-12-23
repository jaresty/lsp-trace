package acquisition

import "lsp-trace/internal/graph"

// ReplayInput is an in-memory observation boundary, not a serialized carrier.
// Records are actual ordered operation observations with their original evidence
// charges. Cache use and interruption declarations never create request records.
// Source/body de-embedding and live recording of declarations are later slices.
type ReplayInput struct {
	Request    Request
	Policy     string
	Records    []RequestRecord
	CacheStops []CacheQueryStop
	PathStop   *PathInterruption
}

// CacheQueryStop identifies a query scheduling coordinate. Visit is zero-based
// within target/direction and excludes frontier-only visits, which never query.
// It declares cancellation at an existing cache use, not a provider invocation.
type CacheQueryStop struct {
	TargetID  string
	Direction Direction
	Visit     int
	NodeID    string
	Reason    string
}

// PathInterruption declares an unfinished search prefix for one target. Work is
// the work consumed in that search (not cumulative work). Endpoints are derived
// from admitted resolutions. Cancellation stays sticky for following targets.
type PathInterruption struct {
	TargetID string
	Work     int
}

// ReplayedAcquisition exposes derived views only. Siblings retain declarations
// that native V3 serialization omits; they are not inferred from prepared ranges.
type ReplayedAcquisition struct {
	Result   Result
	Siblings []graph.SiblingCandidate
}

// legacyReplayInput is a transitional adapter, not an occurrence recorder.
// It extracts only declared interruption facts from reports. A future native
// writer must record these boundaries where they occur, rather than copy reports.
func legacyReplayInput(r Result) ReplayInput {
	in := ReplayInput{Request: r.Request, Policy: r.Policy, Records: r.Requests}
	cancelled := false
	for _, rec := range r.Requests {
		if rec.Outcome == "BUDGET_BLOCKED" && cancellationReason(rec.Reason) {
			cancelled = true
		}
	}
	for _, target := range r.Targets {
		for _, d := range []Direction{Outgoing, IncomingDirection} {
			direction := target.Outgoing
			if d == IncomingDirection {
				direction = target.Incoming
			}
			visit := 0
			for _, e := range direction.Expansions {
				if e.Status == Frontier {
					continue
				}
				if e.Cached && e.Status == BudgetBlocked && cancellationReason(e.Reason) {
					in.CacheStops = append(in.CacheStops, CacheQueryStop{TargetID: target.Requested.ID, Direction: d, Visit: visit, NodeID: e.NodeID, Reason: e.Reason})
					cancelled = true
				}
				visit++
			}
		}
	}
	// Acquisition cancellation already determines all subsequent path stops.
	// Otherwise only the first cancelled search needs a prefix declaration;
	// later cancelled connections are derived from sticky state.
	if !cancelled {
		for _, target := range r.Targets {
			if target.Connection.Status == "INCOMPLETE" && target.Connection.Reason == "CANCELLED" {
				in.PathStop = &PathInterruption{TargetID: target.Requested.ID, Work: target.Connection.Work}
				break
			}
		}
	}
	return in
}
