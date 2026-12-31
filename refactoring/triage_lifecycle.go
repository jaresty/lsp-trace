package refactoring

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"path/filepath"

	"lsp-trace/internal/workcoordination"
)

// These projections are derived solely from immutable pair bindings and submissions.
type TriageContribution struct{ Disposition, Rationale string }
type TriageDecision struct{ Candidate, Disposition, Rationale string }
type TriageContent struct {
	JSON, Digest string
	Bytes        int
}
type TriageCandidate struct {
	ID, Author, Assignment string
	Task                   TriageTask
	Content                TriageContent
}
type TriageHistory struct {
	Task                    TriageTask
	Actor, Assignment, Kind string
	Content                 TriageContent
	Candidate               string
}
type TriageSelectors struct {
	Task                                      TriageTask
	PendingCandidate, LatestApprovedCandidate string
}

func triageSelectors(s TriageState) TriageSelectors {
	v := TriageSelectors{Task: s.Task}
	if s.Pending != nil {
		v.PendingCandidate = s.Pending.ID
	}
	if s.LatestApproved != nil {
		v.LatestApprovedCandidate = s.LatestApproved.ID
	}
	return v
}

type TriageState struct {
	Task           TriageTask
	Pending        *TriageCandidate
	LatestApproved *TriageCandidate
	Feedback       *TriageDecision
	History        []TriageHistory
	NeedsAuthor    bool
}

func triageHex(s string) bool {
	b, e := hex.DecodeString(s)
	return e == nil && len(b) == 32 && hex.EncodeToString(b) == s
}
func validTriageTask(t TriageTask) bool {
	return triageHex(t.ID) && triageHex(t.Revision) && t.Report.Valid() && triageHex(t.Report.ID) && t.Pair >= 0 && t.Generation > 0 && triageText(t.Left) && triageText(t.Right) && t.Left != t.Right && ((t.Kind == "pair-triage" && t.Candidate == "") || (t.Kind == "pair-review" && triageHex(t.Candidate))) && triageStage(t, t.Kind, t.Generation, t.Candidate) == t
}
func triageContent(raw []byte) TriageContent {
	return TriageContent{string(raw), triageDigest(raw), len(raw)}
}
func triagePayload(a TriageAnswer) (TriageContribution, TriageDecision, error) {
	var c TriageContribution
	var d TriageDecision
	if !triageText(a.Actor) || !triageHex(a.Assignment) || !validTriageTask(a.Task) || (a.Contribution == nil) == (a.Decision == nil) {
		return c, d, ErrTriage
	}
	raw := a.Contribution
	required := []string{"Disposition", "Rationale"}
	var target any = &c
	if a.Decision != nil {
		raw = a.Decision
		required = append(required, "Candidate")
		target = &d
	}
	if _, e := triageBindingObject(raw, required...); e != nil {
		return c, d, e
	}
	if e := triageStrict(raw, target); e != nil {
		return c, d, e
	}
	if a.Contribution != nil {
		if a.Task.Kind != "pair-triage" || !triageText(c.Rationale) || (c.Disposition != "investigate-further" && c.Disposition != "insufficient-evidence") {
			return c, d, ErrTriage
		}
	} else if a.Task.Kind != "pair-review" || !triageText(d.Rationale) || !triageHex(d.Candidate) || (d.Disposition != "approve" && d.Disposition != "revise") {
		return c, d, ErrTriage
	}
	return c, d, nil
}
func validTriageAnswer(a TriageAnswer) bool { _, _, e := triagePayload(a); return e == nil }

// Wire envelopes contain JSON objects; snapshots contain base64-encoded exact bytes.
// No custom MarshalJSON is used on persisted answers, preventing JSON compaction.
func DecodeTriageAnswer(raw []byte) (TriageAnswer, error) {
	var wire struct {
		Actor, Assignment      string
		Task                   TriageTask
		Contribution, Decision json.RawMessage
	}
	fields, e := triageBindingObject(raw, "Actor", "Assignment", "Task")
	if e != nil {
		return TriageAnswer{}, e
	}
	if e = triageTaskBindings(fields["Task"]); e != nil {
		return TriageAnswer{}, e
	}
	if e = triageStrict(raw, &wire); e != nil {
		return TriageAnswer{}, e
	}
	_, c := fields["Contribution"]
	_, d := fields["Decision"]
	if c == d {
		return TriageAnswer{}, ErrTriage
	}
	a := TriageAnswer{Actor: wire.Actor, Assignment: wire.Assignment, Task: wire.Task}
	if c {
		a.Contribution = append([]byte(nil), wire.Contribution...)
	} else {
		a.Decision = append([]byte(nil), wire.Decision...)
	}
	if !validTriageAnswer(a) {
		return a, ErrTriage
	}
	return a, nil
}

// TriageAnswerExample is presentation only, never used for persistence or identity.
func TriageAnswerExample(a *TriageAnswer) any {
	if a == nil {
		return nil
	}
	m := map[string]any{"Actor": a.Actor, "Assignment": a.Assignment, "Task": a.Task}
	if a.Contribution != nil {
		m["Contribution"] = json.RawMessage(a.Contribution)
	}
	if a.Decision != nil {
		m["Decision"] = json.RawMessage(a.Decision)
	}
	return m
}
func triageCandidate(run string, a TriageAnswer) TriageCandidate {
	c := triageContent(a.Contribution)
	id := triageIdentity(struct {
		Domain, Run               string
		Task                      TriageTask
		Actor, Assignment, Digest string
		Bytes                     int
	}{"triage-candidate-v3", run, a.Task, a.Actor, a.Assignment, c.Digest, c.Bytes})
	return TriageCandidate{id, a.Actor, a.Assignment, a.Task, c}
}
func applyTriage(run string, s *TriageState, a TriageAnswer) error {
	_, d, e := triagePayload(a)
	if e != nil || a.Task != s.Task {
		return ErrTriage
	}
	h := TriageHistory{Task: a.Task, Actor: a.Actor, Assignment: a.Assignment, Kind: a.Task.Kind}
	if a.Contribution != nil {
		if s.Pending != nil {
			return ErrTriage
		}
		c := triageCandidate(run, a)
		s.Pending = &c
		s.Task = triageStage(s.Task, "pair-review", s.Task.Generation, c.ID)
		s.NeedsAuthor = false
		h.Content = c.Content
		h.Candidate = c.ID
	} else {
		if s.Pending == nil || s.Pending.ID != d.Candidate || s.Pending.Author == a.Actor || a.Task.Candidate != d.Candidate {
			return ErrTriage
		}
		h.Content = triageContent(a.Decision)
		h.Candidate = d.Candidate
		if d.Disposition == "approve" {
			c := *s.Pending
			s.LatestApproved = &c
		}
		s.Pending = nil
		s.Feedback = &d
		s.NeedsAuthor = d.Disposition == "revise"
		s.Task = triageStage(s.Task, "pair-triage", s.Task.Generation+1, "")
	}
	s.History = append(s.History, h)
	return nil
}
func replayTriage(s triageSnapshot) ([]TriageState, error) {
	states := make([]TriageState, len(s.Tasks))
	for i, t := range s.Tasks {
		states[i] = TriageState{Task: t, NeedsAuthor: true}
	}
	for _, a := range s.Answers {
		found := false
		for i := range states {
			if states[i].Task.Pair == a.Task.Pair {
				if e := applyTriage(s.Run, &states[i], a); e != nil {
					return nil, e
				}
				found = true
				break
			}
		}
		if !found {
			return nil, ErrTriage
		}
	}
	return states, nil
}
func triageStateFor(states []TriageState, t TriageTask) (TriageState, error) {
	for _, s := range states {
		if s.Task.Pair == t.Pair && s.Task.Report == t.Report && s.Task.Left == t.Left && s.Task.Right == t.Right {
			return s, nil
		}
	}
	return TriageState{}, ErrTriage
}
func validateTriageHistory(s triageSnapshot) error {
	states, e := replayTriage(s)
	if e != nil {
		return e
	}
	ids, requests, active := map[string]bool{}, map[string]bool{}, map[TriageTask]bool{}
	answered := map[string]int{}
	for n, a := range s.Answers {
		if _, ok := answered[a.Assignment]; ok {
			return ErrTriage
		}
		answered[a.Assignment] = n
	}
	previousAt := 0
	for index, a := range s.Assignments {
		if !triageText(a.Worker) || !triageText(a.Request) || ids[a.ID] || requests[a.Request] || a.ID != triageAssignmentID(s.Run, a) || a.At < previousAt || a.At > len(s.Answers) {
			return ErrTriage
		}
		previousAt = a.At
		ids[a.ID] = true
		requests[a.Request] = true
		prefix := s
		prefix.Answers = s.Answers[:a.At]
		prefix.Assignments = append([]TriageAssignment(nil), s.Assignments[:index]...)
		for k := range prefix.Assignments {
			prior := &prefix.Assignments[k]
			if prior.Outcome == "assignment" {
				prior.Disposition = "active"
				if n, ok := answered[prior.ID]; ok && n < a.At {
					prior.Disposition = "completed"
				}
				if prior.ReleasedAfter > 0 && prior.ReleasedAfter <= index {
					prior.Disposition = "released"
				}
			}
		}
		wantTask, wantOutcome, e := selectTriage(prefix, a.Worker, a.Target)
		if e != nil || wantTask != a.Task || wantOutcome != a.Outcome {
			return ErrTriage
		}
		if a.Disposition == "released" {
			if a.ReleasedAfter < index+1 || a.ReleasedAfter > len(s.Assignments) {
				return ErrTriage
			}
		} else if a.ReleasedAfter != 0 {
			return ErrTriage
		}
		historical, e := replayTriage(prefix)
		if e != nil {
			return e
		}
		if a.Target != nil {
			if !validTriageTask(*a.Target) {
				return ErrTriage
			}
			st, e := triageStateFor(historical, *a.Target)
			if e != nil || st.Task != *a.Target {
				return ErrTriage
			}
		}
		n, accepted := answered[a.ID]
		switch a.Outcome {
		case "assignment":
			st, e := triageStateFor(historical, a.Task)
			if e != nil || st.Task != a.Task || (a.Target != nil && *a.Target != a.Task) || (a.Target == nil && st.Pending == nil && !st.NeedsAuthor) || (st.Pending != nil && st.Pending.Author == a.Worker) {
				return ErrTriage
			}
			switch a.Disposition {
			case "active", "released", "completed":
			default:
				return ErrTriage
			}
			if (a.Disposition == "completed") != accepted {
				return ErrTriage
			}
			if accepted {
				ans := s.Answers[n]
				if n < a.At || ans.Actor != a.Worker || ans.Task != a.Task {
					return ErrTriage
				}
			}
			if a.Disposition == "active" {
				st, e = triageStateFor(states, a.Task)
				if e != nil || st.Task != a.Task || active[a.Task] {
					return ErrTriage
				}
				active[a.Task] = true
			}
		case "blocked", "waiting", "complete":
			if a.Disposition != a.Outcome || a.Task != (TriageTask{}) || accepted {
				return ErrTriage
			}
			if a.Outcome == "blocked" {
				blocked := false
				for _, st := range historical {
					if (a.Target == nil || *a.Target == st.Task) && st.Pending != nil && st.Pending.Author == a.Worker {
						blocked = true
					}
				}
				if !blocked {
					return ErrTriage
				}
			}
		default:
			return ErrTriage
		}
	}
	for _, a := range s.Answers {
		if !ids[a.Assignment] {
			return ErrTriage
		}
	}
	return nil
}

func (j *TriageJob) Current(task TriageTask) (TriageState, error) {
	states, e := replayTriage(j.state)
	if e != nil {
		return TriageState{}, e
	}
	return triageStateFor(states, task)
}
func (j *TriageJob) ResolveTask(id, revision, kind string) (TriageTask, error) {
	states, e := replayTriage(j.state)
	if e != nil {
		return TriageTask{}, e
	}
	var tasks []TriageTask
	for _, s := range states {
		tasks = append(tasks, s.Task)
		for _, h := range s.History {
			tasks = append(tasks, h.Task)
		}
	}
	for _, t := range tasks {
		if t.ID == id && t.Revision == revision && t.Kind == kind {
			return t, nil
		}
	}
	return TriageTask{}, ErrTriage
}
func (j *TriageJob) work(a TriageAssignment) TriageWork {
	if a.Target != nil {
		copy := *a.Target
		a.Target = &copy
	}
	w := TriageWork{Version: TriageVersion, Qualification: TriageCeiling, Run: j.state.Run, Disposition: a.Disposition, Assignment: a}
	if a.Disposition == "active" {
		example := TriageAnswer{Actor: a.Worker, Assignment: a.ID, Task: a.Task}
		if a.Task.Kind == "pair-review" {
			example.Decision, _ = json.Marshal(TriageDecision{a.Task.Candidate, "REPLACE with approve or revise", "REPLACE with evidence-grounded rationale"})
		} else {
			example.Contribution, _ = json.Marshal(TriageContribution{"REPLACE with investigate-further or insufficient-evidence", "REPLACE with evidence-grounded rationale"})
		}
		w.Example = &example
	}
	return w
}
func (j *TriageJob) Claim(ctx context.Context, worker, request string) (TriageWork, error) {
	return j.claim(ctx, worker, request, nil)
}
func (j *TriageJob) ClaimTask(ctx context.Context, worker, request string, target TriageTask) (TriageWork, error) {
	if !validTriageTask(target) {
		return TriageWork{}, ErrTriage
	}
	return j.claim(ctx, worker, request, &target)
}
func (j *TriageJob) claim(ctx context.Context, worker, request string, target *TriageTask) (TriageWork, error) {
	if ctx == nil || !triageText(worker) || !triageText(request) {
		return TriageWork{}, ErrTriage
	}
	if e := ctx.Err(); e != nil {
		return TriageWork{}, e
	}
	claims := j.claims()
	if i, e := workcoordination.Replay(claims, worker, request, target); e != nil {
		return TriageWork{}, e
	} else if i >= 0 {
		return j.work(j.state.Assignments[i]), nil
	}
	task, outcome, e := selectTriage(j.state, worker, target)
	if e != nil {
		return TriageWork{}, e
	}
	a := TriageAssignment{Worker: worker, Request: request, Task: task, Outcome: outcome, At: len(j.state.Answers), Target: target}
	a.Disposition = a.Outcome
	if a.Outcome == "assignment" {
		a.Disposition = "active"
	}
	a.ID = triageAssignmentID(j.state.Run, a)
	s := j.state
	s.Assignments = append(append([]TriageAssignment(nil), s.Assignments...), a)
	if e = j.save(ctx, s); e != nil {
		return TriageWork{}, e
	}
	j.state = s
	return j.work(a), nil
}
func (j *TriageJob) Release(ctx context.Context, id, worker string) (TriageWork, error) {
	if ctx == nil {
		return TriageWork{}, ErrTriage
	}
	if e := ctx.Err(); e != nil {
		return TriageWork{}, e
	}
	i, e := workcoordination.Release(j.claims(), id, worker)
	if e != nil {
		return TriageWork{}, e
	}
	s := j.state
	s.Assignments = append([]TriageAssignment(nil), s.Assignments...)
	s.Assignments[i].Disposition = "released"
	s.Assignments[i].ReleasedAfter = len(s.Assignments)
	if e = j.save(ctx, s); e != nil {
		return TriageWork{}, e
	}
	j.state = s
	return j.work(s.Assignments[i]), nil
}
func (j *TriageJob) Submit(ctx context.Context, a TriageAnswer) (TriageReceipt, error) {
	r := TriageReceipt{Version: TriageVersion, Qualification: TriageCeiling, Run: j.state.Run, Response: a}
	if ctx == nil || !validTriageAnswer(a) {
		return r, ErrTriage
	}
	if e := ctx.Err(); e != nil {
		return r, e
	}
	duplicate, e := workcoordination.Retry(j.state.Answers, a, func(a, b TriageAnswer) bool { return a.Task.ID == b.Task.ID })
	if e != nil {
		return r, e
	}
	if duplicate {
		r.Current, e = j.Current(a.Task)
		r.Accepted = e == nil
		r.Duplicate = true
		return r, e
	}
	i, e := workcoordination.Fence(j.claims(), a.Assignment, a.Actor, a.Task)
	if e != nil {
		return r, e
	}
	current, e := j.Current(a.Task)
	if e != nil {
		return r, e
	}
	if e = applyTriage(j.state.Run, &current, a); e != nil {
		return r, e
	}
	if _, e = j.Read(ctx, a.Task.ID, "", 1); e != nil {
		return r, e
	}
	// Clone external byte slices before adopting them as immutable history.
	a.Contribution = bytes.Clone(a.Contribution)
	a.Decision = bytes.Clone(a.Decision)
	s := j.state
	s.Answers = append(append([]TriageAnswer(nil), s.Answers...), a)
	s.Assignments = append([]TriageAssignment(nil), s.Assignments...)
	s.Assignments[i].Disposition = "completed"
	if e = j.save(ctx, s); e != nil {
		return r, e
	}
	j.state = s
	r.Current = current
	r.Accepted = true
	return r, nil
}
func (j *TriageJob) reportLocator() string {
	return filepath.Join(j.directory, triagePrefix+j.state.Report.ID+".json")
}

// Keep errors tied to the selected task, never to a weaker pair-only identity.
func triageSamePair(a, b TriageTask) bool {
	return a.Report == b.Report && a.Pair == b.Pair && a.Left == b.Left && a.Right == b.Right
}
