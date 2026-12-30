package refactoring

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"unicode/utf8"

	"lsp-trace/internal/inventoryreading"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/readablejson"
	"lsp-trace/internal/strictjson"
	"lsp-trace/internal/workcoordination"
)

// The v2 marker admits only v2 report jobs. Existing v1 jobs fail the existing
// OpenTriage version gate before Claim/Submit can mutate their history.
const TriageVersion = "lsp-trace.pair-triage.v2"
const TriageCeiling = "Report-content triage only; authority=0; accepted=false; completeness=UNKNOWN; absence=PROHIBITED; ANALYZED_VERSION_UNVERIFIED. No independent validation of producer observations, source correspondence, Score or Admitted; no equivalence, refactoring approval, code-change authority or reading credit."
const triagePrefix = "triage-report-"

var ErrTriage = errors.New("pair triage: invalid, stale or unavailable binding")

type TriageTask struct {
	ID, Revision, Kind string
	Report             publication.StoredObject
	Pair               int
	Left, Right        string
}
type TriageAssignment struct {
	ID, Worker, Request, Disposition string
	Task                             TriageTask
}
type TriageAnswer struct {
	Actor, Assignment      string
	Task                   TriageTask
	Disposition, Rationale string
}
type TriageReceipt struct {
	Version, Qualification, Run string
	Accepted, Duplicate         bool
	Response                    TriageAnswer
}
type TriageWork struct {
	Version, Qualification, Run, Disposition string
	Assignment                               TriageAssignment
	Example                                  *TriageAnswer `json:",omitempty"`
	Reading                                  *TriagePage   `json:",omitempty"`
	PostAssignmentError                      string        `json:",omitempty"`
}
type triageSnapshot struct {
	Version, Qualification, Run string
	Report                      publication.StoredObject
	Tasks                       []TriageTask
	Assignments                 []TriageAssignment
	Answers                     []TriageAnswer
}
type triageEnvelope struct {
	Digest string
	State  triageSnapshot
}

// TriageJob mutations require an exclusive host guard spanning Open through return.
// There is no secondary coordination store and no automatic lease recovery.
type TriageJob struct {
	directory string
	state     triageSnapshot
}

func triageDigest(raw []byte) string { h := sha256.Sum256(raw); return hex.EncodeToString(h[:]) }
func triageIdentity(v any) string    { raw, _ := json.Marshal(v); return triageDigest(raw) }
func triageText(v string) bool       { return utf8.ValidString(v) && strings.TrimSpace(v) != "" }
func triageStrict(raw []byte, v any) error {
	if !utf8.Valid(raw) {
		return ErrTriage
	}
	if e := strictjson.RejectDuplicates(raw); e != nil {
		return e
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if e := d.Decode(v); e != nil {
		return e
	}
	if e := triageKeys(raw, reflect.TypeOf(v)); e != nil {
		return e
	}
	if d.Decode(new(any)) != io.EOF {
		return ErrTriage
	}
	return nil
}

// encoding/json accepts case-folded struct keys. The retained v1 schema does not.
func triageKeys(raw []byte, typ reflect.Type) error {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil
	}
	for typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	switch typ.Kind() {
	case reflect.Struct:
		var fields map[string]json.RawMessage
		if e := json.Unmarshal(raw, &fields); e != nil {
			return e
		}
		known := map[string]reflect.Type{}
		for i := 0; i < typ.NumField(); i++ {
			f := typ.Field(i)
			if f.PkgPath != "" {
				continue
			}
			name := strings.Split(f.Tag.Get("json"), ",")[0]
			if name == "-" {
				continue
			}
			if name == "" {
				name = f.Name
			}
			known[name] = f.Type
		}
		for name, value := range fields {
			field, ok := known[name]
			if !ok {
				return ErrTriage
			}
			if e := triageKeys(value, field); e != nil {
				return e
			}
		}
	case reflect.Slice, reflect.Array:
		if typ.Elem().Kind() == reflect.Uint8 {
			return nil
		}
		var values []json.RawMessage
		if e := json.Unmarshal(raw, &values); e != nil {
			return e
		}
		for _, value := range values {
			if e := triageKeys(value, typ.Elem()); e != nil {
				return e
			}
		}
	}
	return nil
}

// The producer deduplicates reported neighbors and always counts that collection.
// Only observed-empty/nonempty assert completeness; other states may retain
// observed neighbors without becoming complete or being coerced to empty.
func triageCandidateConsistent(c Candidate) bool {
	if c.ObservedNeighborCount != len(c.Neighbors) {
		return false
	}
	ids := make(map[string]bool, len(c.Neighbors))
	for _, neighbor := range c.Neighbors {
		if ids[neighbor.ID] {
			return false
		}
		ids[neighbor.ID] = true
	}
	switch c.State {
	case "OBSERVED_EMPTY":
		return len(c.Neighbors) == 0
	case "OBSERVED_NONEMPTY":
		return len(c.Neighbors) != 0
	default:
		return true
	}
}

func triageTask(report publication.StoredObject, index int, pair Pair) TriageTask {
	t := TriageTask{Kind: "pair-triage", Report: report, Pair: index, Left: pair.Left.ID, Right: pair.Right.ID}
	t.ID = triageIdentity(struct {
		Version string
		Task    TriageTask
	}{TriageVersion, t})
	t.Revision = triageIdentity(struct{ ID, Version string }{t.ID, TriageVersion})
	return t
}

// Decode once per use, never project all pairs into the reading document.
// Raw selected records retain nulls, missing members and producer numeric values.
func triageSelection(ctx context.Context, raw []byte, indices []int) (Report, map[int]json.RawMessage, []json.RawMessage, map[string]json.RawMessage, error) {
	var report Report
	if e := ctx.Err(); e != nil {
		return report, nil, nil, nil, e
	}
	decoded, decodeErr := DecodeReport(raw)
	if decodeErr != nil {
		return report, nil, nil, nil, decodeErr
	}
	report = decoded
	if report.CensusStatus != "completed" {
		return report, nil, nil, nil, ErrTriage
	}
	if report.Version != Version || report.Policy != Policy || report.Qualification != Qualification || report.Authority != 0 || report.Accepted || report.Completeness != "UNKNOWN" || report.Absence != "PROHIBITED" || report.SourceCeiling != "ANALYZED_VERSION_UNVERIFIED" || (report.Direction != "incoming" && report.Direction != "outgoing") || report.PairCount != len(report.Pairs) {
		return report, nil, nil, nil, ErrTriage
	}
	if report.Scope != "ALL_ELIGIBLE_PAIRS" && report.Scope != "CROSS_COMMUNITY" {
		return report, nil, nil, nil, ErrTriage
	}
	if report.PositionEncoding != "utf-8" && report.PositionEncoding != "utf-16" && report.PositionEncoding != "utf-32" {
		return report, nil, nil, nil, ErrTriage
	}
	var fields map[string]json.RawMessage
	if e := json.Unmarshal(raw, &fields); e != nil {
		return report, nil, nil, nil, e
	}
	for _, key := range []string{"Version", "Policy", "Qualification", "Authority", "Accepted", "Completeness", "Absence", "SourceCeiling", "PairCount", "Candidates", "Pairs"} {
		if value, ok := fields[key]; !ok || bytes.Equal(value, []byte("null")) {
			return report, nil, nil, nil, ErrTriage
		}
	}
	var pairs, candidates []json.RawMessage
	if e := json.Unmarshal(fields["Pairs"], &pairs); e != nil {
		return report, nil, nil, nil, e
	}
	if e := json.Unmarshal(fields["Candidates"], &candidates); e != nil {
		return report, nil, nil, nil, e
	}
	selected := map[int]json.RawMessage{}
	for _, index := range indices {
		if index < 0 || index >= len(report.Pairs) || selected[index] != nil {
			return report, nil, nil, nil, ErrTriage
		}
		p := report.Pairs[index]
		if !triageText(p.Left.ID) || !triageText(p.Right.ID) || p.Left.ID == p.Right.ID {
			return report, nil, nil, nil, ErrTriage
		}
		var endpoints []Candidate
		for _, endpoint := range []struct {
			symbol Symbol
			state  string
		}{{p.Left, p.LeftState}, {p.Right, p.RightState}} {
			matches := 0
			for _, c := range report.Candidates {
				if c.Symbol.ID == endpoint.symbol.ID {
					matches++
					endpoints = append(endpoints, c)
					if !triageCandidateConsistent(c) || !reflect.DeepEqual(c.Symbol, endpoint.symbol) || c.State != endpoint.state {
						return report, nil, nil, nil, ErrTriage
					}
				}
			}
			if matches != 1 {
				return report, nil, nil, nil, ErrTriage
			}
		}
		if p.SharedCount != nil && *p.SharedCount != len(p.Shared) || p.UnionCount != nil && (*p.UnionCount < len(p.Shared) || *p.UnionCount < 0) || p.Score != nil && (*p.Score < 0 || *p.Score > 1) {
			return report, nil, nil, nil, ErrTriage
		}
		if p.Admitted != (p.State == "ADMITTED") {
			return report, nil, nil, nil, ErrTriage
		}
		if p.Score != nil && (p.SharedCount == nil || p.UnionCount == nil || *p.UnionCount <= 0 || *p.Score != float64(*p.SharedCount)/float64(*p.UnionCount)) {
			return report, nil, nil, nil, ErrTriage
		}
		if p.State == "ADMITTED" && (p.Score == nil || p.SharedCount == nil || *p.Score < 0.5 || *p.SharedCount < 2) {
			return report, nil, nil, nil, ErrTriage
		}
		switch p.State {
		case "ADMITTED", "BELOW_RULE":
			if p.Score == nil || p.SharedCount == nil || p.Admitted != (*p.SharedCount >= 2 && *p.Score >= 0.5) {
				return report, nil, nil, nil, ErrTriage
			}
		case "OBSERVED_EMPTY_UNION":
			if p.SharedCount == nil || p.UnionCount == nil || *p.SharedCount != 0 || *p.UnionCount != 0 || p.Score != nil {
				return report, nil, nil, nil, ErrTriage
			}
		case "UNASSESSED", "NOT_COMPARED":
			if p.SharedCount != nil || p.UnionCount != nil || p.Score != nil || len(p.Shared) != 0 {
				return report, nil, nil, nil, ErrTriage
			}
		default:
			return report, nil, nil, nil, ErrTriage
		}
		shared := map[string]bool{}
		for _, symbol := range p.Shared {
			if symbol.ID == "" || shared[symbol.ID] {
				return report, nil, nil, nil, ErrTriage
			}
			shared[symbol.ID] = true
		}
		sameCommunity := report.Scope == "CROSS_COMMUNITY" && endpoints[0].Community == endpoints[1].Community
		assessable := report.CensusStatus == "completed" && known(endpoints[0].State) && known(endpoints[1].State)
		if sameCommunity != (p.State == "NOT_COMPARED") || !sameCommunity && assessable == (p.State == "UNASSESSED") {
			return report, nil, nil, nil, ErrTriage
		}
		if !sameCommunity && assessable {
			left, right := map[string]Symbol{}, map[string]Symbol{}
			for side, candidate := range endpoints {
				target := left
				if side == 1 {
					target = right
				}
				for _, symbol := range candidate.Neighbors {
					if symbol.ID == "" {
						return report, nil, nil, nil, ErrTriage
					}
					if _, exists := target[symbol.ID]; exists {
						return report, nil, nil, nil, ErrTriage
					}
					target[symbol.ID] = symbol
				}
			}
			common := map[string]Symbol{}
			union := len(left)
			for id, symbol := range right {
				if l, ok := left[id]; ok {
					if !reflect.DeepEqual(l, symbol) {
						return report, nil, nil, nil, ErrTriage
					}
					common[id] = symbol
				} else {
					union++
				}
			}
			if p.SharedCount == nil || p.UnionCount == nil || *p.SharedCount != len(common) || *p.UnionCount != union || len(p.Shared) != len(common) {
				return report, nil, nil, nil, ErrTriage
			}
			for _, symbol := range p.Shared {
				if want, ok := common[symbol.ID]; !ok || !reflect.DeepEqual(want, symbol) {
					return report, nil, nil, nil, ErrTriage
				}
			}
		}
		selected[index] = pairs[index]
	}
	delete(fields, "Pairs")
	delete(fields, "Candidates")
	delete(fields, "Families")
	delete(fields, "Excluded")
	// Numerical structure is reported provenance, not another task inventory.
	if value, ok := fields["Structure"]; ok && !bytes.Equal(value, []byte("null")) {
		var metadata map[string]json.RawMessage
		if e := json.Unmarshal(value, &metadata); e != nil {
			return report, nil, nil, nil, e
		}
		delete(metadata, "Roots")
		delete(metadata, "Communities")
		delete(metadata, "Members")
		fields["Structure"], _ = json.Marshal(metadata)
	}
	return report, selected, candidates, fields, ctx.Err()
}

func StartTriage(ctx context.Context, reportPath, directory string, indices []int) (*TriageJob, error) {
	if ctx == nil || len(indices) == 0 {
		return nil, ErrTriage
	}
	raw, e := os.ReadFile(reportPath)
	if e != nil {
		return nil, e
	}
	report, _, _, _, e := triageSelection(ctx, raw, indices)
	if e != nil {
		return nil, e
	}
	directory, e = filepath.Abs(directory)
	if e != nil {
		return nil, e
	}
	if e = os.Mkdir(directory, 0700); e != nil {
		return nil, e
	}
	root, e := publication.OpenRoot(directory)
	if e != nil {
		return nil, e
	}
	ref, e := publication.StoreObjectContext(ctx, root, triagePrefix, raw)
	e = errors.Join(e, root.Close())
	if e != nil {
		return nil, e
	}
	s := triageSnapshot{Version: TriageVersion, Qualification: TriageCeiling, Report: ref}
	for _, index := range indices {
		s.Tasks = append(s.Tasks, triageTask(ref, index, report.Pairs[index]))
	}
	s.Run = triageIdentity(struct {
		Version string
		Report  publication.StoredObject
		Tasks   []TriageTask
	}{TriageVersion, ref, s.Tasks})
	job := &TriageJob{directory: directory, state: s}
	if e = job.save(ctx, s); e != nil {
		return nil, e
	}
	return job, nil
}

// Persisted bindings are required even when their explicit value is zero (for
// example pair zero, or the zero Task in a no-work disposition). This raw schema
// preflight precedes typed decoding: a normalized digest cannot distinguish a
// missing/null primitive from its decoded zero. It does not change the digest
// contract or authenticate a snapshot, and does not govern report optionality.
func triageBindingObject(raw []byte, required ...string) (map[string]json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if e := json.Unmarshal(raw, &fields); e != nil {
		return nil, e
	}
	for _, key := range required {
		value, ok := fields[key]
		if !ok || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return nil, ErrTriage
		}
	}
	return fields, nil
}

func triageTaskBindings(raw []byte) error {
	fields, e := triageBindingObject(raw, "ID", "Revision", "Kind", "Report", "Pair", "Left", "Right")
	if e != nil {
		return e
	}
	_, e = triageBindingObject(fields["Report"], "ID", "Bytes")
	return e
}

func triageSnapshotBindings(raw []byte) error {
	envelope, e := triageBindingObject(raw, "Digest", "State")
	if e != nil {
		return e
	}
	state, e := triageBindingObject(envelope["State"], "Version", "Qualification", "Run", "Report", "Tasks")
	if e != nil {
		return e
	}
	if _, e = triageBindingObject(state["Report"], "ID", "Bytes"); e != nil {
		return e
	}
	for _, collection := range []string{"Tasks", "Assignments", "Answers"} {
		value, present := state[collection]
		if !present {
			return ErrTriage
		}
		// Nil histories are emitted as null. Preserve those, while rejecting null
		// entries or absent/null bindings inside any actual history record.
		var rows []json.RawMessage
		if e = json.Unmarshal(value, &rows); e != nil {
			return e
		}
		for _, row := range rows {
			task := row
			switch collection {
			case "Assignments":
				fields, e := triageBindingObject(row, "ID", "Worker", "Request", "Disposition", "Task")
				if e != nil {
					return e
				}
				task = fields["Task"]
			case "Answers":
				fields, e := triageBindingObject(row, "Actor", "Assignment", "Task", "Disposition", "Rationale")
				if e != nil {
					return e
				}
				task = fields["Task"]
			}
			if e = triageTaskBindings(task); e != nil {
				return e
			}
		}
	}
	return nil
}

func OpenTriage(directory string) (*TriageJob, error) {
	directory, e := filepath.Abs(directory)
	if e != nil {
		return nil, e
	}
	raw, e := os.ReadFile(filepath.Join(directory, "triage.json"))
	if e != nil {
		return nil, e
	}
	if e = triageSnapshotBindings(raw); e != nil {
		return nil, e
	}
	var envelope triageEnvelope
	if e = triageStrict(raw, &envelope); e != nil {
		return nil, e
	}
	s := envelope.State
	if envelope.Digest != triageIdentity(s) || s.Version != TriageVersion || s.Qualification != TriageCeiling || !s.Report.Valid() || len(s.Tasks) == 0 || s.Run != triageIdentity(struct {
		Version string
		Report  publication.StoredObject
		Tasks   []TriageTask
	}{TriageVersion, s.Report, s.Tasks}) {
		return nil, ErrTriage
	}
	tasks := map[TriageTask]bool{}
	for _, t := range s.Tasks {
		if tasks[t] || t.Report != s.Report || t.Kind != "pair-triage" || t.Pair < 0 || !triageText(t.Left) || !triageText(t.Right) {
			return nil, ErrTriage
		}
		want := triageTask(s.Report, t.Pair, Pair{Left: Symbol{ID: t.Left}, Right: Symbol{ID: t.Right}})
		if want != t {
			return nil, ErrTriage
		}
		tasks[t] = true
	}
	ids, requests, active, completed := map[string]bool{}, map[string]bool{}, map[TriageTask]bool{}, map[string]bool{}
	for _, a := range s.Assignments {
		if !triageText(a.Worker) || !triageText(a.Request) || ids[a.ID] || requests[a.Request] || a.ID != triageAssignmentID(s.Run, a) {
			return nil, ErrTriage
		}
		ids[a.ID], requests[a.Request] = true, true
		switch a.Disposition {
		case "active", "released", "completed":
			if !tasks[a.Task] {
				return nil, ErrTriage
			}
		case "waiting", "complete":
			if a.Task != (TriageTask{}) {
				return nil, ErrTriage
			}
		default:
			return nil, ErrTriage
		}
		if a.Disposition == "active" {
			if active[a.Task] {
				return nil, ErrTriage
			}
			active[a.Task] = true
		}
	}
	answered := map[TriageTask]bool{}
	for _, answer := range s.Answers {
		if !validTriageAnswer(answer) || answered[answer.Task] {
			return nil, ErrTriage
		}
		found := false
		for _, a := range s.Assignments {
			if a.ID == answer.Assignment && a.Worker == answer.Actor && a.Task == answer.Task && a.Disposition == "completed" {
				found = true
			}
		}
		if !found {
			return nil, ErrTriage
		}
		answered[answer.Task] = true
		completed[answer.Assignment] = true
	}
	for _, a := range s.Assignments {
		if (a.Disposition == "completed") != completed[a.ID] || a.Disposition == "active" && answered[a.Task] {
			return nil, ErrTriage
		}
	}
	return &TriageJob{directory: directory, state: s}, nil
}
func (j *TriageJob) save(ctx context.Context, s triageSnapshot) (err error) {
	if err = ctx.Err(); err != nil {
		return err
	}
	raw, err := json.Marshal(triageEnvelope{triageIdentity(s), s})
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(j.directory, ".triage-")
	if err != nil {
		return err
	}
	name := f.Name()
	installed := false
	defer func() {
		if !installed {
			err = errors.Join(err, os.Remove(name))
		}
	}()
	_, writeErr := f.Write(raw)
	err = errors.Join(writeErr, f.Close())
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	err = os.Rename(name, filepath.Join(j.directory, "triage.json"))
	installed = err == nil
	return err
}
func triageAssignmentID(run string, a TriageAssignment) string {
	a.ID = ""
	a.Disposition = ""
	return triageIdentity(struct {
		Run        string
		Assignment TriageAssignment
	}{run, a})
}
func (j *TriageJob) claims() []workcoordination.Claim[TriageTask] {
	out := make([]workcoordination.Claim[TriageTask], len(j.state.Assignments))
	for i, a := range j.state.Assignments {
		out[i] = workcoordination.Claim[TriageTask]{ID: a.ID, Worker: a.Worker, Request: a.Request, Task: a.Task, Disposition: a.Disposition}
	}
	return out
}
func (j *TriageJob) work(a TriageAssignment) TriageWork {
	w := TriageWork{Version: TriageVersion, Qualification: TriageCeiling, Run: j.state.Run, Disposition: a.Disposition, Assignment: a}
	if a.Disposition == "active" {
		w.Example = &TriageAnswer{Actor: a.Worker, Assignment: a.ID, Task: a.Task, Disposition: "REPLACE with investigate-further or insufficient-evidence after reading", Rationale: "REPLACE with your nonblank evidence-grounded rationale"}
	}
	return w
}
func (j *TriageJob) Claim(ctx context.Context, worker, request string) (TriageWork, error) {
	if ctx == nil || !triageText(worker) || !triageText(request) {
		return TriageWork{}, ErrTriage
	}
	if e := ctx.Err(); e != nil {
		return TriageWork{}, e
	}
	claims := j.claims()
	if i, e := workcoordination.Replay(claims, worker, request, nil); e != nil {
		return TriageWork{}, e
	} else if i >= 0 {
		return j.work(j.state.Assignments[i]), nil
	}
	a := TriageAssignment{Worker: worker, Request: request, Disposition: "complete"}
	for _, task := range j.state.Tasks {
		answered := false
		for _, answer := range j.state.Answers {
			if answer.Task == task {
				answered = true
				break
			}
		}
		if answered {
			continue
		}
		if workcoordination.Claimed(claims, task) {
			a.Disposition = "waiting"
			continue
		}
		a.Task = task
		a.Disposition = "active"
		break
	}
	a.ID = triageAssignmentID(j.state.Run, a)
	s := j.state
	s.Assignments = append(append([]TriageAssignment(nil), s.Assignments...), a)
	if e := j.save(ctx, s); e != nil {
		return TriageWork{}, e
	}
	j.state = s
	return j.work(a), nil
}
func (j *TriageJob) Release(ctx context.Context, id, worker string) (TriageWork, error) {
	if ctx == nil {
		return TriageWork{}, ErrTriage
	}
	i, e := workcoordination.Release(j.claims(), id, worker)
	if e != nil {
		return TriageWork{}, e
	}
	s := j.state
	s.Assignments = append([]TriageAssignment(nil), s.Assignments...)
	s.Assignments[i].Disposition = "released"
	if e = j.save(ctx, s); e != nil {
		return TriageWork{}, e
	}
	j.state = s
	return j.work(s.Assignments[i]), nil
}
func validTriageAnswer(a TriageAnswer) bool {
	return triageText(a.Actor) && triageText(a.Assignment) && triageText(a.Rationale) && (a.Disposition == "investigate-further" || a.Disposition == "insufficient-evidence")
}
func DecodeTriageAnswer(raw []byte) (TriageAnswer, error) {
	var fields map[string]json.RawMessage
	if e := json.Unmarshal(raw, &fields); e != nil {
		return TriageAnswer{}, e
	}
	for _, key := range []string{"Actor", "Assignment", "Task", "Disposition", "Rationale"} {
		if v, ok := fields[key]; !ok || bytes.Equal(v, []byte("null")) {
			return TriageAnswer{}, ErrTriage
		}
	}
	var taskFields map[string]json.RawMessage
	if e := json.Unmarshal(fields["Task"], &taskFields); e != nil {
		return TriageAnswer{}, e
	}
	for _, key := range []string{"ID", "Revision", "Kind", "Report", "Pair", "Left", "Right"} {
		if v, ok := taskFields[key]; !ok || bytes.Equal(v, []byte("null")) {
			return TriageAnswer{}, ErrTriage
		}
	}
	var a TriageAnswer
	if e := triageStrict(raw, &a); e != nil {
		return a, e
	}
	if !validTriageAnswer(a) {
		return a, ErrTriage
	}
	return a, nil
}
func (j *TriageJob) Submit(ctx context.Context, a TriageAnswer) (TriageReceipt, error) {
	receipt := TriageReceipt{Version: TriageVersion, Qualification: TriageCeiling, Run: j.state.Run, Response: a}
	if ctx == nil || !validTriageAnswer(a) {
		return receipt, ErrTriage
	}
	if e := ctx.Err(); e != nil {
		return receipt, e
	}
	duplicate, e := workcoordination.Retry(j.state.Answers, a, func(a, b TriageAnswer) bool { return a.Task.ID == b.Task.ID })
	if e != nil {
		return receipt, e
	}
	if duplicate {
		receipt.Accepted = true
		receipt.Duplicate = true
		return receipt, nil
	}
	i, e := workcoordination.Fence(j.claims(), a.Assignment, a.Actor, a.Task)
	if e != nil {
		return receipt, e
	}
	if _, e = j.Read(ctx, a.Task.ID, "", 1); e != nil {
		return receipt, e
	}
	s := j.state
	s.Answers = append(append([]TriageAnswer(nil), s.Answers...), a)
	s.Assignments = append([]TriageAssignment(nil), s.Assignments...)
	s.Assignments[i].Disposition = "completed"
	if e = j.save(ctx, s); e != nil {
		return receipt, e
	}
	j.state = s
	receipt.Accepted = true
	return receipt, nil
}

type TriagePart struct {
	Offset, Bytes int
	Digest, Text  string
}
type TriagePage struct {
	Version, Qualification, Run       string
	Task                              TriageTask
	Format, Grammar, Revision, Digest string
	Bytes, Total, Offset              int
	Parts                             []TriagePart
	Replay, Next                      string
	End                               bool
	Records                           []readablejson.Record
}
type triageCursor struct {
	Version, Run, Task, Revision string
	Offset                       int
}

func triageToken(c triageCursor) string {
	raw, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(raw)
}
func (j *TriageJob) Read(ctx context.Context, id, after string, size int) (TriagePage, error) {
	var page TriagePage
	if ctx == nil || size < 1 {
		return page, ErrTriage
	}
	if e := ctx.Err(); e != nil {
		return page, e
	}
	var task TriageTask
	for _, t := range j.state.Tasks {
		if t.ID == id {
			task = t
		}
	}
	if task.ID == "" {
		return page, ErrTriage
	}
	root, e := publication.OpenRoot(j.directory)
	if e != nil {
		return page, e
	}
	raw, e := publication.ReadObjectExactContext(ctx, root, triagePrefix, j.state.Report)
	e = errors.Join(e, root.Close())
	if e != nil {
		return page, e
	}
	report, pairs, candidates, header, e := triageSelection(ctx, raw, []int{task.Pair})
	if e != nil {
		return page, e
	}
	if triageTask(j.state.Report, task.Pair, report.Pairs[task.Pair]) != task {
		return page, ErrTriage
	}
	type record struct {
		Path  string
		Value json.RawMessage
	}
	projection := struct {
		Qualification      string
		Report             publication.StoredObject
		Pair               record
		Candidates         []record
		Header             map[string]json.RawMessage
		OmittedCollections []string
	}{Qualification: TriageCeiling, Report: j.state.Report, Header: header, Pair: record{fmt.Sprintf("/Pairs/%d", task.Pair), pairs[task.Pair]}}
	projection.OmittedCollections = []string{"/Pairs except selected index", "/Candidates except selected endpoints", "/Families", "/Excluded", "/Structure/Roots", "/Structure/Communities", "/Structure/Members"}
	for i, c := range report.Candidates {
		if c.Symbol.ID == task.Left || c.Symbol.ID == task.Right {
			projection.Candidates = append(projection.Candidates, record{fmt.Sprintf("/Candidates/%d", i), candidates[i]})
		}
	}
	selected, e := json.Marshal(projection)
	if e != nil {
		return page, e
	}
	formatted, e := readablejson.Build(ctx, selected)
	if e != nil {
		return page, e
	}
	content, records, e := readablejson.Reading(ctx, formatted)
	if e != nil {
		return page, e
	}
	parts, e := inventoryreading.SplitRecords(content, records, 16384, 1000)
	if e != nil {
		return page, e
	}
	revision := triageIdentity(struct {
		Task                    TriageTask
		Format, Grammar, Digest string
		Bytes                   int
	}{task, readablejson.ReadingFormat, readablejson.Grammar, triageDigest(content), len(content)})
	offset := 0
	if after != "" {
		var cursor triageCursor
		b, e := base64.RawURLEncoding.DecodeString(after)
		if e != nil {
			return page, ErrTriage
		}
		if e = triageStrict(b, &cursor); e != nil {
			return page, e
		}
		if triageToken(cursor) != after || cursor.Version != TriageVersion || cursor.Run != j.state.Run || cursor.Task != id || cursor.Revision != revision || cursor.Offset < 0 || cursor.Offset >= len(parts) {
			return page, ErrTriage
		}
		offset = cursor.Offset
	}
	end := offset + min(size, len(parts)-offset)
	page = TriagePage{Version: TriageVersion, Qualification: TriageCeiling, Run: j.state.Run, Task: task, Format: readablejson.ReadingFormat, Grammar: readablejson.Grammar, Revision: revision, Digest: triageDigest(content), Bytes: len(content), Total: len(parts), Offset: offset, End: end == len(parts)}
	cursor := triageCursor{TriageVersion, j.state.Run, id, revision, offset}
	page.Replay = triageToken(cursor)
	byteOffset := 0
	for i, part := range parts {
		if i >= offset && i < end {
			page.Parts = append(page.Parts, TriagePart{byteOffset, len(part), triageDigest(part), string(part)})
		}
		byteOffset += len(part)
	}
	low, high := 0, 0
	for i, part := range parts {
		if i < offset {
			low += len(part)
		}
		if i < end {
			high += len(part)
		}
	}
	for _, record := range records {
		if record.Start < high && record.End > low {
			page.Records = append(page.Records, record)
		}
	}
	if !page.End {
		cursor.Offset = end
		page.Next = triageToken(cursor)
	}
	return page, ctx.Err()
}
