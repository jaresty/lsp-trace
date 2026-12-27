package acquisition

import (
	sort "sort"
)

// CompletionStatus describes requested work, never provider-universe coverage.
type CompletionStatus string

const (
	CompletionComplete     CompletionStatus = "COMPLETE"
	CompletionPartial      CompletionStatus = "PARTIAL"
	CompletionNotRequested CompletionStatus = "NOT_REQUESTED"
)

// CallCandidates counts distinct valid non-self endpoints in a complete CALLS
// observation, not rows or call sites. Nil means unknown/not observed. Cached
// uses reference the same observation; consumers must not sum reused counts.
type CallCandidates struct {
	Observed        int `json:"observed"`
	Admitted        int `json:"admitted"`
	OmittedMaxNodes int `json:"omitted_max_nodes"`
}

type CompletionBlocker struct {
	Code      string `json:"code"`
	NodeID    string `json:"node_id,omitempty"`
	RequestID string `json:"request_id,omitempty"`
	Method    string `json:"method,omitempty"`
}

type CompletionBoundary struct {
	Cause  string `json:"cause"`
	NodeID string `json:"node_id"`
	Depth  int    `json:"depth"`
}

type CompletionObservation struct {
	// CALLS evidence disposition is separate from endpoint admission loss.
	CallsEvidence ExpansionStatus `json:"calls_evidence"`
	NodeID        string          `json:"node_id"`
	RequestID     string          `json:"request_id"`
	Reused        bool            `json:"reused"`
	Candidates    *CallCandidates `json:"candidates,omitempty"`
}

type DirectionCompletion struct {
	Status       CompletionStatus        `json:"status"`
	Blockers     []CompletionBlocker     `json:"blockers"`
	Boundaries   []CompletionBoundary    `json:"boundaries"`
	Observations []CompletionObservation `json:"observations"`
}

type TargetCompletion struct {
	TargetID   string              `json:"target_id"`
	Resolution CompletionStatus    `json:"resolution"`
	Outgoing   DirectionCompletion `json:"outgoing"`
	Incoming   DirectionCompletion `json:"incoming"`
	Connection CompletionStatus    `json:"connection"`
	Blockers   []CompletionBlocker `json:"blockers"`
}

// RequestCompletion is derived by the scheduler and each replay owner, after
// path accounting. Native carriers persist intent and observations, not this report.
type RequestCompletion struct {
	Policy           CompletionPolicy    `json:"policy"`
	Status           CompletionStatus    `json:"status"`
	Targets          []TargetCompletion  `json:"targets"`
	Blockers         []CompletionBlocker `json:"blockers"`
	DepthBoundaryIDs []string            `json:"depth_boundary_ids"`
}

// Public codes are bounded classifications, never provider Reason text. Detailed
// causes remain in original observations addressed by evidence coordinates.
func completionCause(code string) string {
	switch code {
	case "MAX_NODES", "MAX_REQUESTS", "MAX_EVIDENCE_BYTES", "MAX_PATH_WORK", "PATH_BUDGET", "CANCELLED", "CANCELED", "TIMED_OUT", "TIMEOUT", "RESPONSE_LIMIT", "MESSAGE_LIMIT":
		return code
	default:
		return "REQUIRED_WORK_UNAVAILABLE"
	}
}

func completionMethodCode(status ExpansionStatus, reason string) string {
	switch status {
	case Failed:
		return "REQUEST_FAILED"
	case Canceled, TimedOut, Unsupported, Unavailable:
		return string(status)
	case BudgetBlocked:
		return completionCause(reason)
	case Partial:
		return "PARTIAL_OBSERVATION"
	case Frontier:
		return "NOT_OBSERVED"
	default:
		return "REQUIRED_WORK_UNAVAILABLE"
	}
}

func completedExpansion(s ExpansionStatus) bool { return s == SuccessEmpty || s == SuccessNonempty }

func completionDirection(t TargetResult, d DirectionResult, depth int) DirectionCompletion {
	out := DirectionCompletion{Status: CompletionComplete, Blockers: []CompletionBlocker{}, Boundaries: []CompletionBoundary{}, Observations: []CompletionObservation{}}
	if depth == 0 {
		out.Status = CompletionNotRequested
		return out
	}
	if t.Resolution.Status != Resolved || t.Admission != Admitted {
		out.Status = CompletionPartial
		out.Blockers = append(out.Blockers, CompletionBlocker{Code: "ROOT_UNAVAILABLE"})
		return out
	}
	if len(d.Expansions) == 0 {
		out.Blockers = append(out.Blockers, CompletionBlocker{Code: "NOT_OBSERVED"})
	}
	for _, e := range d.Expansions {
		if e.Status == Frontier && e.Reason == "" && e.Depth == depth {
			out.Boundaries = append(out.Boundaries, CompletionBoundary{Cause: "DEPTH_BOUNDARY", NodeID: e.NodeID, Depth: e.Depth})
			continue
		}
		if e.RequestID != "" {
			var counts *CallCandidates
			if e.completionCandidates != nil {
				copy := *e.completionCandidates
				counts = &copy
			}
			evidence := e.Status
			for _, method := range e.Methods {
				if method.RequestID == e.RequestID {
					evidence = method.Status
				}
			}
			if counts != nil && counts.OmittedMaxNodes > 0 {
				onlyAdmissionLoss := len(e.completionCauses) > 0
				for _, cause := range e.completionCauses {
					if cause != "MAX_NODES" {
						onlyAdmissionLoss = false
					}
				}
				if onlyAdmissionLoss {
					evidence = SuccessNonempty
				}
			}
			out.Observations = append(out.Observations, CompletionObservation{CallsEvidence: evidence, NodeID: e.NodeID, RequestID: e.RequestID, Reused: e.Cached, Candidates: counts})
		}
		seen := map[string]bool{}
		block := func(code, request, method string) {
			if code == "" {
				code = string(e.Status)
			}
			key := code + "\x00" + request + "\x00" + method
			if seen[key] {
				return
			}
			seen[key] = true
			out.Blockers = append(out.Blockers, CompletionBlocker{Code: code, NodeID: e.NodeID, RequestID: request, Method: method})
		}
		for _, m := range e.Methods {
			if !completedExpansion(m.Status) {
				block(completionMethodCode(m.Status, m.Reason), m.RequestID, m.Method)
			}
		}
		for _, cause := range e.completionCauses {
			code := completionMethodCode(e.Status, "")
			if cause == "MAX_NODES" && e.completionCandidates != nil && e.completionCandidates.OmittedMaxNodes > 0 {
				code = "MAX_NODES"
			} else if e.Status == BudgetBlocked {
				code = completionCause(cause)
			}
			block(code, e.RequestID, "")
		}
		if !completedExpansion(e.Status) && len(seen) == 0 {
			block(completionMethodCode(e.Status, e.Reason), e.RequestID, "")
		}
	}
	if len(out.Blockers) > 0 {
		out.Status = CompletionPartial
	}
	return out
}

// finalizeRequestCompletion is the single completion rule. Call only after
// connect/replayPathAccounting; legacy AcquisitionComplete remains unchanged.
func (r *Result) finalizeRequestCompletion() {
	r.RequestCompletion = nil
	if r.Request.CompletionPolicy != RequestScopeV1 {
		return
	}
	report := &RequestCompletion{Policy: RequestScopeV1, Status: CompletionComplete, Targets: []TargetCompletion{}, Blockers: []CompletionBlocker{}, DepthBoundaryIDs: []string{}}
	boundaries := map[string]bool{}
	for i, t := range r.Targets {
		row := TargetCompletion{TargetID: t.Requested.ID, Resolution: CompletionComplete, Connection: CompletionNotRequested, Blockers: []CompletionBlocker{}}
		if t.Resolution.Status != Resolved || t.Admission != Admitted {
			row.Resolution = CompletionPartial
			code := "RESOLUTION_UNAVAILABLE"
			switch t.Resolution.Status {
			case Missing, Ambiguous, ResolutionFailed, ResolutionUnsupported:
				code = "RESOLUTION_" + string(t.Resolution.Status)
			case ResolutionBlocked:
				code = completionCause(t.Resolution.Reason)
			}
			if t.Admission == AdmissionBlocked {
				code = "MAX_NODES"
			}
			row.Blockers = append(row.Blockers, CompletionBlocker{Code: code})
		}
		row.Outgoing = completionDirection(t, t.Outgoing, t.Requested.DownDepth)
		row.Incoming = completionDirection(t, t.Incoming, t.Requested.UpDepth)
		if i > 0 {
			row.Connection = CompletionComplete
			switch t.Connection.Status {
			case "FOUND", "NOT_FOUND_IN_RETAINED_GRAPH":
			default:
				row.Connection = CompletionPartial
				code := completionCause(t.Connection.Reason)
				row.Blockers = append(row.Blockers, CompletionBlocker{Code: code, Method: "retainedGraph/connection"})
			}
		}
		if row.Resolution == CompletionPartial || row.Outgoing.Status == CompletionPartial || row.Incoming.Status == CompletionPartial || row.Connection == CompletionPartial {
			report.Status = CompletionPartial
		}
		for _, d := range []DirectionCompletion{row.Outgoing, row.Incoming} {
			for _, b := range d.Boundaries {
				boundaries[b.NodeID] = true
			}
		}
		report.Targets = append(report.Targets, row)
	}
	// Binding/sibling omissions may arise outside CALLS expansion accounting.
	for _, g := range r.DefinitionGaps {
		report.Blockers = append(report.Blockers, CompletionBlocker{Code: "DEFINITION_UNAVAILABLE", RequestID: g.RequestID, Method: "textDocument/definition"})
	}
	for _, ref := range r.References {
		if ref.Gap != "" {
			report.Blockers = append(report.Blockers, CompletionBlocker{Code: "REFERENCES_UNAVAILABLE", RequestID: ref.RequestID, Method: "textDocument/references"})
		}
	}
	for _, o := range r.Omissions {
		code := "OMISSION_UNAVAILABLE"
		switch o.Reason {
		case OmissionNoMatch, OmissionAmbiguousMatch, OmissionNodeAdmissionBlocked, OmissionInvalidDeclaration, OmissionRequestFailed, OmissionPreparationFailed, OmissionRequestBudgetBlocked:
			code = string(o.Reason)
		}
		report.Blockers = append(report.Blockers, CompletionBlocker{Code: code, NodeID: o.NodeID, RequestID: o.RequestID})
	}
	if len(report.Blockers) > 0 {
		report.Status = CompletionPartial
	}
	for id := range boundaries {
		report.DepthBoundaryIDs = append(report.DepthBoundaryIDs, id)
	}
	sort.Strings(report.DepthBoundaryIDs)
	r.RequestCompletion = report
}
