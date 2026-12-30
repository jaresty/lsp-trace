package inventory

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/workcoordination"
	"strings"
	"unicode/utf8"
)

// Assignment is one successful acquisition request's canonical history record.
// No-work outcomes have a zero Task and are not presented as execution claims.
// All fields except Disposition are immutable and bound into ID. This is data
// consistency, not authentication against wholesale history replacement.
type Assignment struct {
	ID          string
	Nonce       string
	Request     string
	Worker      string
	Task        Task
	Target      *Task  // nil for ordinary pending acquisition; exact requested Task otherwise
	Outcome     string // original outcome: assignment, waiting, blocked, complete
	Reason      string
	Disposition string // active, completed, released, canceled, superseded; or Outcome for no-work
	At          int    // number of accepted submissions when the request was recorded
}

type Work struct {
	Worker      string
	Request     string
	Disposition string
	Reason      string      `json:",omitempty"`
	Assignment  *Assignment `json:",omitempty"`
	Selection   *Selection  `json:",omitempty"`
}

func assignmentID(run RunID, a Assignment) string {
	raw, _ := json.Marshal(struct {
		Domain                 string
		Run                    RunID
		Nonce, Request, Worker string
		Task                   Task
		Target                 *Task
		At                     int
		Outcome, Reason        string
	}{"inventory-assignment-v1", run, a.Nonce, a.Request, a.Worker, a.Task, a.Target, a.At, a.Outcome, a.Reason})
	return digest(raw)
}

func workFor(a Assignment) Work {
	// Returned optional target metadata must not alias canonical history.
	a = clone(a)
	w := Work{Worker: a.Worker, Request: a.Request, Disposition: a.Disposition, Reason: a.Reason}
	if a.Outcome != "assignment" {
		return w
	}
	w.Assignment = &a
	if a.Disposition == "active" {
		w.Disposition = "assignment"
		s := Selection{Grouping: true}
		if a.Task.Kind == "describe" || a.Task.Kind == "review" {
			s = Selection{Packet: &PacketRequest{Task: a.Task}}
		}
		w.Selection = &s
	}
	return w
}

func identity(s string) bool { return strings.TrimSpace(s) != "" && utf8.ValidString(s) }

type availableTask struct {
	task   Task
	author string
}

func coordinationClaims(s snapshot) []workcoordination.Claim[Task] {
	claims := make([]workcoordination.Claim[Task], len(s.Assignments))
	for i, a := range s.Assignments {
		claims[i] = workcoordination.Claim[Task]{ID: a.ID, Worker: a.Worker, Request: a.Request, Disposition: a.Disposition, Task: a.Task, Target: a.Target}
	}
	return claims
}

func activeTask(s snapshot, task Task) bool {
	return workcoordination.Claimed(coordinationClaims(s), task)
}

func pendingTasks(s snapshot) ([]availableTask, error) {
	items, groups, err := replayWithGroups(s)
	if err != nil {
		return nil, err
	}
	var tasks []availableTask
	for _, it := range items {
		// A deliberately claimed approved-record correction is unfinished work, but
		// unclaimed approved records are never reopened by ordinary acquisition.
		if pending(it) || activeTask(s, it.Task) {
			t := availableTask{task: it.Task}
			if it.Candidate != nil {
				t.author = it.Candidate.Author
			}
			tasks = append(tasks, t)
		}
	}
	if len(tasks) == 0 && groupPending(groups) {
		t := availableTask{task: groups.Task}
		if groups.Candidate != nil {
			t.author = groups.Candidate.Author
		}
		tasks = append(tasks, t)
	}
	return tasks, nil
}

// Record targets include the next describe revision retained after approval.
// Grouping targets must be exactly eligible under the ordinary pending-stage
// rules. Use the supplied snapshot: admission also calls this on historical prefixes.
func targetedTask(s snapshot, target Task) (availableTask, error) {
	if target.Kind == "group-propose" || target.Kind == "group-review" {
		tasks, err := pendingTasks(s)
		if err != nil {
			return availableTask{}, err
		}
		for _, t := range tasks {
			if t.task == target {
				return t, nil
			}
		}
		return availableTask{}, ErrStale
	}
	items, _, err := replayWithGroups(s)
	if err != nil {
		return availableTask{}, err
	}
	for _, it := range items {
		if it.Task == target {
			t := availableTask{task: it.Task}
			if it.Candidate != nil {
				t.author = it.Candidate.Author
			}
			return t, nil
		}
	}
	return availableTask{}, ErrStale
}

func validTarget(t Task) bool {
	return validDigest(string(t.ID)) && t.Revision > 0 && identity(string(t.Evidence)) && (t.Kind == "describe" || t.Kind == "review" || t.Kind == "group-propose" || t.Kind == "group-review")
}

// AcquireWork must be called under the host's exclusive directory guard. The
// Owner lock spans selection/commit; persisted claims cover worker execution.
func (o *Owner) AcquireWork(ctx context.Context, run RunID, worker, request string) (Work, error) {
	return o.acquireWork(ctx, run, worker, request, nil)
}

// AcquireTask deliberately selects an exact record or eligible grouping task.
// Unlike the default allocator it can claim an approved record's next describe
// revision; it does not reopen approved grouping or bypass pending record work.
func (o *Owner) AcquireTask(ctx context.Context, run RunID, worker, request string, target Task) (Work, error) {
	if !validTarget(target) {
		return Work{}, ErrInvalid
	}
	return o.acquireWork(ctx, run, worker, request, &target)
}

func (o *Owner) acquireWork(ctx context.Context, run RunID, worker, request string, target *Task) (Work, error) {
	if ctx == nil || !identity(worker) || !identity(request) {
		return Work{}, ErrInvalid
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return Work{}, err
	}
	if run == "" || run != o.state.Run {
		return Work{}, ErrInvalid
	}
	if i, err := workcoordination.Replay(coordinationClaims(o.state), worker, request, target); err != nil {
		return Work{}, ErrStale
	} else if i >= 0 {
		return workFor(o.state.Assignments[i]), nil
	}
	if o.state.Status != "ready" {
		return o.recordWork(ctx, worker, request, target, Task{}, "blocked", o.state.Status+": "+o.state.Failure)
	}
	var tasks []availableTask
	var err error
	if target != nil {
		var t availableTask
		t, err = targetedTask(o.state, *target)
		if err == nil {
			tasks = []availableTask{t}
		}
	} else {
		tasks, err = pendingTasks(o.state)
	}
	if err != nil {
		return Work{}, err
	}
	if len(tasks) == 0 {
		return o.recordWork(ctx, worker, request, target, Task{}, "complete", "")
	}
	inFlight := 0
	for _, t := range tasks {
		if activeTask(o.state, t.task) {
			inFlight++
			continue
		}
		if t.author == worker {
			continue
		}
		return o.recordWork(ctx, worker, request, target, t.task, "assignment", "")
	}
	if inFlight == len(tasks) {
		return o.recordWork(ctx, worker, request, target, Task{}, "waiting", "all selected unfinished tasks are actively assigned")
	}
	return o.recordWork(ctx, worker, request, target, Task{}, "blocked", "remaining unclaimed reviews require a worker distinct from their candidate author")
}

// Called with Owner.mu held. No successful disposition escapes before save.
func (o *Owner) recordWork(ctx context.Context, worker, request string, target *Task, task Task, outcome, reason string) (Work, error) {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return Work{}, err
	}
	a := Assignment{Nonce: hex.EncodeToString(nonce[:]), Request: request, Worker: worker, Task: task, Target: clone(target), Outcome: outcome, Reason: reason, Disposition: outcome, At: len(o.state.Submissions)}
	if outcome == "assignment" {
		a.Disposition = "active"
	}
	a.ID = assignmentID(o.state.Run, a)
	s := clone(o.state)
	s.Assignments = append(s.Assignments, a)
	if err := o.save(ctx, s); err != nil {
		return Work{}, err
	}
	o.state = s
	return workFor(a), nil
}

func (o *Owner) ReleaseWork(ctx context.Context, run RunID, id, worker string) (Work, error) {
	if ctx == nil || !identity(id) || !identity(worker) {
		return Work{}, ErrInvalid
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return Work{}, err
	}
	if run == "" || run != o.state.Run {
		return Work{}, ErrInvalid
	}
	i, err := workcoordination.Release(coordinationClaims(o.state), id, worker)
	if err != nil {
		return Work{}, ErrStale
	}
	s := clone(o.state)
	s.Assignments[i].Disposition = "released"
	if err := o.save(ctx, s); err != nil {
		return Work{}, err
	}
	o.state = s
	return workFor(s.Assignments[i]), nil
}

func currentClaimTask(s snapshot, a Assignment) bool {
	items, groups, err := replayWithGroups(s)
	if err != nil {
		return false
	}
	for _, it := range items {
		if it.Task == a.Task {
			return pending(it) || a.Target != nil
		}
	}
	return groups.Task == a.Task && groupPending(groups)
}

func validateAssignments(s snapshot) error {
	ids, requests, active := map[string]bool{}, map[string]bool{}, map[TaskID]bool{}
	completed := map[string]bool{}
	for _, r := range s.Submissions {
		if r.Answer.Assignment == "" || completed[r.Answer.Assignment] {
			return ErrInvalid
		}
		completed[r.Answer.Assignment] = true
	}
	for _, a := range s.Assignments {
		nonce, err := hex.DecodeString(a.Nonce)
		if err != nil || len(nonce) != 16 || hex.EncodeToString(nonce) != a.Nonce || a.ID != assignmentID(s.Run, a) || ids[a.ID] || requests[a.Request] || !identity(a.Worker) || !identity(a.Request) || a.At < 0 || a.At > len(s.Submissions) || a.Target != nil && !validTarget(*a.Target) {
			return ErrInvalid
		}
		ids[a.ID], requests[a.Request] = true, true
		if a.Outcome != "assignment" {
			if (a.Outcome != "waiting" && a.Outcome != "blocked" && a.Outcome != "complete") || a.Disposition != a.Outcome || a.Task != (Task{}) || completed[a.ID] || !utf8.ValidString(a.Reason) {
				return ErrInvalid
			}
			continue
		}
		if a.Reason != "" || a.Target != nil && *a.Target != a.Task {
			return ErrInvalid
		}
		before := s
		before.Submissions = s.Submissions[:a.At]
		before.Assignments = nil
		eligible, err := pendingTasks(before)
		if a.Target != nil {
			var t availableTask
			t, err = targetedTask(before, *a.Target)
			eligible = []availableTask{t}
		}
		if err != nil {
			return err
		}
		found := false
		for _, t := range eligible {
			if t.task == a.Task && t.author != a.Worker {
				found = true
			}
		}
		if !found {
			return fmt.Errorf("%w: assignment was not eligible", ErrInvalid)
		}
		switch a.Disposition {
		case "active":
			if s.Status != "ready" || active[a.Task.ID] || completed[a.ID] || !currentClaimTask(s, a) {
				return ErrInvalid
			}
			active[a.Task.ID] = true
		case "completed":
			found = false
			for i, r := range s.Submissions {
				if r.Answer.Assignment == a.ID {
					found = i >= a.At && r.Task == a.Task.ID && r.Revision == a.Task.Revision && r.Answer.Actor == a.Worker
				}
			}
			if !found {
				return ErrInvalid
			}
			delete(completed, a.ID)
		case "released", "canceled":
			if completed[a.ID] || a.Disposition == "canceled" && s.Status != "canceled" {
				return ErrInvalid
			}
		case "superseded":
			if completed[a.ID] || (a.Task.Kind != "group-propose" && a.Task.Kind != "group-review") || currentClaimTask(s, a) {
				return ErrInvalid
			}
		default:
			return ErrInvalid
		}
	}
	if len(completed) != 0 {
		return ErrInvalid
	}
	return nil
}
