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

// v3 admits only the replayed review/correction history; older jobs are not migrated.
const TriageVersion = "lsp-trace.pair-triage.v3"
const TriageCeiling = "Report-content triage only; authority=0; accepted=false; completeness=UNKNOWN; absence=PROHIBITED; ANALYZED_VERSION_UNVERIFIED. No independent validation of producer observations, source correspondence, Score or Admitted; no equivalence, refactoring approval, code-change authority or reading credit."
const triagePrefix = "triage-report-"

var ErrTriage = errors.New("pair triage: invalid, stale or unavailable binding")

type TriageTask struct {
	ID, Revision, Kind string
	Report             publication.StoredObject
	Pair               int
	Left, Right        string
	Generation         int
	Candidate          string
}
type TriageAssignment struct {
	ID, Worker, Request, Disposition string
	Task                             TriageTask
	Target                           *TriageTask
	At                               int
	Outcome                          string
	// ReleasedAfter records the assignment-history boundary of an explicit release.
	// It is mutable disposition metadata, not part of acquisition identity.
	ReleasedAfter int
}

// Payloads are exact nested JSON spans. []byte preserves whitespace through persistence.
type TriageAnswer struct {
	Actor, Assignment      string
	Task                   TriageTask
	Contribution, Decision []byte
}
type TriageReceipt struct {
	Version, Qualification, Run string
	Accepted, Duplicate         bool
	Response                    TriageAnswer
	Current                     TriageState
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
	t := TriageTask{Kind: "pair-triage", Report: report, Pair: index, Left: pair.Left.ID, Right: pair.Right.ID, Generation: 1}
	return triageStage(t, "pair-triage", 1, "")
}

func triageStage(t TriageTask, kind string, generation int, candidate string) TriageTask {
	t.ID, t.Revision = "", ""
	t.Kind, t.Generation, t.Candidate = kind, generation, candidate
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
	if e := ctx.Err(); e != nil {
		return nil, e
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
	fields, e := triageBindingObject(raw, "ID", "Revision", "Kind", "Report", "Pair", "Left", "Right", "Generation", "Candidate")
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
				fields, e := triageBindingObject(row, "ID", "Worker", "Request", "Disposition", "Task", "At", "Outcome", "ReleasedAfter")
				if e != nil {
					return e
				}
				if target, ok := fields["Target"]; !ok {
					return ErrTriage
				} else if !bytes.Equal(bytes.TrimSpace(target), []byte("null")) {
					if e := triageTaskBindings(target); e != nil {
						return e
					}
				}
				task = fields["Task"]
			case "Answers":
				fields, e := triageBindingObject(row, "Actor", "Assignment", "Task")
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
	pairs := map[int]bool{}
	for _, t := range s.Tasks {
		if tasks[t] || pairs[t.Pair] || !validTriageTask(t) || t.Report != s.Report || t.Kind != "pair-triage" || t.Pair < 0 || !triageText(t.Left) || !triageText(t.Right) {
			return nil, ErrTriage
		}
		want := triageTask(s.Report, t.Pair, Pair{Left: Symbol{ID: t.Left}, Right: Symbol{ID: t.Right}})
		if want != t {
			return nil, ErrTriage
		}
		tasks[t] = true
		pairs[t.Pair] = true
	}
	if e := validateTriageHistory(s); e != nil {
		return nil, e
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
	a.ReleasedAfter = 0
	return triageIdentity(struct {
		Run        string
		Assignment TriageAssignment
	}{run, a})
}
func (j *TriageJob) claims() []workcoordination.Claim[TriageTask] {
	out := make([]workcoordination.Claim[TriageTask], len(j.state.Assignments))
	for i, a := range j.state.Assignments {
		out[i] = workcoordination.Claim[TriageTask]{ID: a.ID, Worker: a.Worker, Request: a.Request, Task: a.Task, Disposition: a.Disposition, Target: a.Target}
	}
	return out
}

type TriagePart struct {
	Offset, Bytes int
	Digest, Text  string
}
type TriagePage struct {
	Version, Qualification, Run       string
	Task                              TriageTask
	Current                           TriageSelectors
	ReportLocator                     string
	Occurrences                       []string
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
	states, e := replayTriage(j.state)
	if e != nil {
		return page, e
	}
	for _, st := range states {
		if st.Task.ID == id {
			task = st.Task
		}
		for _, h := range st.History {
			if h.Task.ID == id {
				task = h.Task
			}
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
	if !triageSamePair(triageTask(j.state.Report, task.Pair, report.Pairs[task.Pair]), task) {
		return page, ErrTriage
	}
	type record struct {
		Path  string
		Value json.RawMessage
	}
	current, e := j.Current(task)
	if e != nil {
		return page, e
	}
	projection := struct {
		Current            TriageState
		ReportLocator      string
		Qualification      string
		Report             publication.StoredObject
		Pair               record
		Candidates         []record
		Header             map[string]json.RawMessage
		OmittedCollections []string
	}{Current: current, ReportLocator: j.reportLocator(), Qualification: TriageCeiling, Report: j.state.Report, Header: header, Pair: record{fmt.Sprintf("/Pairs/%d", task.Pair), pairs[task.Pair]}}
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
	page = TriagePage{Version: TriageVersion, Qualification: TriageCeiling, Run: j.state.Run, Task: task, Current: triageSelectors(current), ReportLocator: j.reportLocator(), Format: readablejson.ReadingFormat, Grammar: readablejson.Grammar, Revision: revision, Digest: triageDigest(content), Bytes: len(content), Total: len(parts), Offset: offset, End: end == len(parts)}
	seenOccurrences := map[string]bool{}
	for _, c := range report.Candidates {
		if c.Symbol.ID != task.Left && c.Symbol.ID != task.Right {
			continue
		}
		for _, symbol := range append([]Symbol{c.Symbol}, c.Neighbors...) {
			for _, occurrence := range symbol.Occurrences {
				if occurrence.Occurrence != "" && !seenOccurrences[occurrence.Occurrence] {
					page.Occurrences = append(page.Occurrences, occurrence.Occurrence)
					seenOccurrences[occurrence.Occurrence] = true
				}
			}
		}
	}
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
