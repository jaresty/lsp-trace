package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"lsp-trace/internal/capturegit"
	"lsp-trace/internal/fileuri"
	inv "lsp-trace/inventory"
	"lsp-trace/structure"
)

// These leaves qualify ordinary native captured continuation, not semantic
// independence or all-revision browsing. Snapshot access is a test oracle only.
func TestCaptureInventoryCorrectionProcesses(t *testing.T) {
	for _, name := range []string{"community-approved", "subject-approved", "rejected-resubmission", "inflight-group-review"} {
		t.Run(name, func(t *testing.T) { testCaptureCorrection(t, name) })
	}
}

type correctionProcess struct {
	t                    *testing.T
	binary               string
	prefix               []string
	dir, workspace, logs string
	run                  inv.RunID
	sequence             int
	expected             map[string][]byte
	history              []json.RawMessage
}

func correctionDigest(b []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(b)) }
func (p *correctionProcess) file(path string) []byte {
	p.t.Helper()
	b, e := os.ReadFile(path)
	if e != nil {
		p.t.Fatal(e)
	}
	return b
}
func (p *correctionProcess) save(name string, b []byte) {
	p.t.Helper()
	if p.logs != "" {
		if e := os.WriteFile(filepath.Join(p.logs, name), b, 0600); e != nil {
			p.t.Fatal(e)
		}
	}
}
func (p *correctionProcess) marshal(v any) []byte {
	p.t.Helper()
	b, e := json.Marshal(v)
	if e != nil {
		p.t.Fatal(e)
	}
	return b
}
func (p *correctionProcess) decode(b []byte, v any) {
	p.t.Helper()
	if e := json.Unmarshal(b, v); e != nil {
		p.t.Fatalf("decode %v: %s", e, b)
	}
}
func (p *correctionProcess) command(want string, args ...string) []byte {
	p.t.Helper()
	p.sequence++
	// This control read never supplies evidence to a worker or native command.
	before, readErr := os.ReadFile(filepath.Join(p.dir, "inventory.json"))
	if readErr != nil && !os.IsNotExist(readErr) {
		p.t.Fatal(readErr)
	}
	c := exec.Command(p.binary, append(append([]string{}, p.prefix...), args...)...)
	c.Env = append(os.Environ(), "CAPTURE_INVENTORY_CHILD=1")
	var out, stderr bytes.Buffer
	c.Stdout = &out
	c.Stderr = &stderr
	e := c.Run()
	exit := -1
	if c.ProcessState != nil {
		exit = c.ProcessState.ExitCode()
	}
	after, afterErr := os.ReadFile(filepath.Join(p.dir, "inventory.json"))
	if afterErr != nil && !os.IsNotExist(afterErr) {
		p.t.Fatal(afterErr)
	}
	p.save(fmt.Sprintf("cli-%03d.json", p.sequence), p.marshal(struct {
		Argv                                  []string
		Stdout, Stderr, Error, ExpectedDomain string
		Exit                                  int
		BeforeSHA256, AfterSHA256             string
		BeforeExists, AfterExists             bool
	}{c.Args, out.String(), stderr.String(), fmt.Sprint(e), want, exit,
		correctionDigest(before), correctionDigest(after), readErr == nil, afterErr == nil}))
	if want == "" {
		if e != nil {
			p.t.Fatalf("%v: %v\n%s\n%s", c.Args, e, stderr.String(), out.String())
		}
	} else if e == nil {
		p.t.Fatalf("expected refusal: %v", c.Args)
	} else if err := captureReviewRefusal(exit, stderr.String(), want); err != nil {
		p.t.Fatal(err)
	}
	if before != nil {
		after := p.file(filepath.Join(p.dir, "inventory.json"))
		if err := correctionTransitionHistory(before, after); err != nil {
			p.t.Fatal(err)
		}
	}
	return out.Bytes()
}
func (p *correctionProcess) view(s inv.Selection) inv.View {
	p.t.Helper()
	var v inv.View
	p.decode(p.command("", "inventory", "read", p.dir, string(p.marshal(s))), &v)
	return v
}
func (p *correctionProcess) acquire(worker, request string, target *inv.Task) inventoryWorkResult {
	p.t.Helper()
	args := p.claimArgs(worker, request, target)
	var w inventoryWorkResult
	p.decode(p.command("", args...), &w)
	return w
}
func (p *correctionProcess) claimArgs(worker, request string, target *inv.Task) []string {
	// Force paging for the selected revision1/revision2 review candidates; avoid
	// redundant continuation processes for supporting author/group setup.
	size := "1000"
	if request == "review-one-0" || request == "correction-review" {
		size = "2"
	}
	args := []string{"inventory", "read", p.dir, "--worker", worker, "--request", request, "--size", size}
	if target != nil {
		args = append(args, "--task", string(p.marshal(target)))
	}
	return args
}
func (p *correctionProcess) input(b []byte) string {
	p.t.Helper()
	f := filepath.Join(p.t.TempDir(), "input")
	if e := os.WriteFile(f, b, 0600); e != nil {
		p.t.Fatal(e)
	}
	p.save(fmt.Sprintf("input-%03d", p.sequence+1), b)
	return f
}
func (p *correctionProcess) response(w inventoryWorkResult, verb, candidate string, body []byte) []string {
	p.t.Helper()
	if w.Assignment == nil {
		p.t.Fatal("missing assignment", w)
	}
	a := w.Assignment
	args := []string{"inventory", "respond", p.dir, string(p.run), string(a.Task.ID), fmt.Sprint(a.Task.Revision), a.Worker, verb}
	if candidate != "" {
		args = append(args, candidate)
	}
	return append(args, p.input(body), "--assignment", a.ID)
}
func (p *correctionProcess) submit(args []string, delta int) inventorySubmissionResult {
	p.t.Helper()
	var r inventorySubmissionResult
	p.decode(p.command("", args...), &r)
	if !r.Accepted || r.Receipt.Duplicate || r.Receipt.Assignment == "" {
		p.t.Fatal("not newly accepted", r)
	}
	p.checkHistory(delta)
	return r
}
func (p *correctionProcess) refuse(want string, args ...string) {
	p.t.Helper()
	before := p.file(filepath.Join(p.dir, "inventory.json"))
	raw := p.command(want, args...)
	if !bytes.Equal(before, p.file(filepath.Join(p.dir, "inventory.json"))) {
		p.t.Fatal("refusal changed snapshot")
	}
	if len(raw) > 0 {
		var r inventorySubmissionResult
		p.decode(raw, &r)
		if r.Accepted {
			p.t.Fatal("refusal reports acceptance")
		}
	}
}
func correctionSubmissions(raw []byte) ([]json.RawMessage, error) {
	var s struct {
		State struct{ Submissions []json.RawMessage }
	}
	if e := json.Unmarshal(raw, &s); e != nil {
		return nil, e
	}
	return s.State.Submissions, nil
}
func correctionPrefix(before, after []json.RawMessage, delta int) error {
	if len(before) == 0 || len(after) != len(before)+delta {
		return fmt.Errorf("nonempty prefix/count: before=%d after=%d delta=%d", len(before), len(after), delta)
	}
	for i := range before {
		if !bytes.Equal(before[i], after[i]) {
			return fmt.Errorf("immutable submission %d changed", i)
		}
	}
	return nil
}

// Every operation preserves the complete immutable assignment/submission prefix.
// Disposition is mutable by contract; no other assignment field is normalized.
func correctionTransitionHistory(before, after []byte) error {
	type state struct {
		State struct {
			Submissions []json.RawMessage
			Assignments []inv.Assignment
		}
	}
	var a, b state
	if err := json.Unmarshal(before, &a); err != nil {
		return err
	}
	if err := json.Unmarshal(after, &b); err != nil {
		return err
	}
	delta := len(b.State.Submissions) - len(a.State.Submissions)
	if delta < 0 || delta > 1 {
		return fmt.Errorf("unexpected submission count transition")
	}
	if len(a.State.Submissions) > 0 {
		if err := correctionPrefix(a.State.Submissions, b.State.Submissions, delta); err != nil {
			return err
		}
	}
	if len(b.State.Assignments) < len(a.State.Assignments) {
		return fmt.Errorf("assignment prefix truncated")
	}
	for i, old := range a.State.Assignments {
		next := b.State.Assignments[i]
		if old.ID == "" || old.Worker == "" || old.Request == "" {
			return fmt.Errorf("empty assignment history")
		}
		if old.Disposition != next.Disposition && (old.Disposition != "active" || (next.Disposition != "completed" && next.Disposition != "superseded")) {
			return fmt.Errorf("unexpected assignment disposition transition")
		}
		next.Disposition = old.Disposition
		if !reflect.DeepEqual(old, next) {
			return fmt.Errorf("immutable assignment %d changed", i)
		}
	}
	return nil
}

func (p *correctionProcess) checkHistory(delta int) {
	p.t.Helper()
	raw := p.file(filepath.Join(p.dir, "inventory.json"))
	next, e := correctionSubmissions(raw)
	if e != nil {
		p.t.Fatal(e)
	}
	if p.history == nil {
		if len(next) != 1 || delta != 1 {
			p.t.Fatal("initial submission count", len(next), delta)
		}
	} else if e := correctionPrefix(p.history, next, delta); e != nil {
		p.t.Fatal(e)
	}
	p.history = next
	p.save(fmt.Sprintf("snapshot-%03d.json", p.sequence), raw)
}
func (p *correctionProcess) exactSubmission(w inventoryWorkResult, description []byte, decision *inv.Decision) {
	p.t.Helper()
	matches := 0
	for _, raw := range p.history {
		var s struct {
			Task     inv.TaskID
			Revision inv.Revision
			Answer   inv.Answer
		}
		p.decode(raw, &s)
		if s.Task != w.Assignment.Task.ID || s.Revision != w.Assignment.Task.Revision {
			continue
		}
		matches++
		if s.Answer.Assignment != w.Assignment.ID || s.Answer.Actor != w.Assignment.Worker || !bytes.Equal(s.Answer.Description, description) || !reflect.DeepEqual(s.Answer.Review, decision) {
			p.t.Fatal("retained submission lost exact answer", s)
		}
	}
	if matches != 1 {
		p.t.Fatal("exact submission matches", matches)
	}
}
func (p *correctionProcess) current(e inv.EvidenceRef) inv.IndexEntry {
	p.t.Helper()
	v := p.view(inv.Selection{Index: &inv.PageRequest{Size: 1000}})
	if v.Page == nil || v.Page.Next != "" || v.Page.Total != len(v.Index) {
		p.t.Fatal("incomplete fixture index", v.Page)
	}
	for _, it := range v.Index {
		if it.Evidence == e {
			return it
		}
	}
	p.t.Fatal("missing current evidence", e)
	return inv.IndexEntry{}
}
func (p *correctionProcess) reviewed(e inv.EvidenceRef, id string, rev inv.Revision, body []byte, pending bool) {
	p.t.Helper()
	v := p.view(inv.Selection{Reviewed: &inv.ReviewedRequest{Evidence: e, Candidate: id, Revision: rev}})
	r := v.Reviewed
	if r == nil || r.Evidence != e || r.Candidate != id || r.Revision != rev || r.Bytes != len(body) || r.SHA256 != correctionDigest(body) || !bytes.Equal(r.Description, body) || r.Pending != pending {
		p.t.Fatal("last approval not exact", r)
	}
}
func (p *correctionProcess) readPacket(w inventoryWorkResult, body []byte, candidate string) {
	p.t.Helper()
	if w.Assignment == nil || w.View == nil || w.View.Packet == nil || w.Selection == nil || w.Selection.Packet == nil || w.View.Page == nil {
		p.t.Fatal("missing native packet", w)
	}
	v := *w.View
	parts := append([]inv.PacketPart(nil), v.Packet.Parts...)
	page := v.Page
	sel := *w.Selection
	req := *sel.Packet
	sel.Packet = &req
	for page.Next != "" {
		sel.Packet.Page = inv.PageRequest{Size: 1000, After: page.Next}
		n := p.view(sel)
		if n.Packet == nil || n.Page == nil || n.Page.Revision != v.Page.Revision || n.Page.Total != v.Page.Total || !reflect.DeepEqual(n.Packet.Candidate, v.Packet.Candidate) || !reflect.DeepEqual(n.Packet.Members, v.Packet.Members) {
			p.t.Fatal("unstable native packet continuation")
		}
		parts = append(parts, n.Packet.Parts...)
		page = n.Page
	}
	if len(parts) != page.Total {
		p.t.Fatal("incomplete native packet", len(parts), page.Total)
	}
	expected := map[string][]byte{}
	for _, id := range v.Packet.Members {
		b, ok := p.expected[id]
		if !ok {
			p.t.Fatal("member lacks fixture oracle", id)
		}
		expected[id] = b
	}
	if _, e := captureReviewSources(parts, expected); e != nil {
		p.t.Fatal(e)
	}
	if body == nil {
		if v.Packet.Candidate != nil {
			p.t.Fatal("describe unexpectedly has review candidate")
		}
		return
	}
	c := v.Packet.Candidate
	if c == nil || c.ID != candidate || c.Revision != w.Assignment.Task.Revision || c.SHA256 != correctionDigest(body) || c.Bytes != len(body) {
		p.t.Fatal("candidate identity/digest/length", c)
	}
	var got []byte
	fragments := 0
	for _, part := range parts {
		if part.Section != "candidate" {
			continue
		}
		fragments++
		if part.Offset != len(got) || part.Total != len(body) || part.SHA256 != correctionDigest(body) {
			p.t.Fatal("candidate fragment correspondence")
		}
		got = append(got, part.Content...)
	}
	if fragments < 2 || !bytes.Equal(got, body) {
		p.t.Fatal("incomplete exact candidate", fragments, len(got))
	}
	p.t.Logf("read candidate %s revision %d: %d bytes; %d fixture member bodies; global evidence not claimed", candidate, c.Revision, len(got), len(expected))
}

func newCorrectionProcess(t *testing.T, subject bool) *correctionProcess {
	t.Helper()
	cd, ref, workspace, manifest := projectionFixture(t, projectionOptions{noUnits: subject})
	fixtureConfig(t, "artifact_store = "+strconv.Quote(cd.Artifacts.Path())+"\n")
	p := &correctionProcess{t: t, binary: os.Getenv("CAPTURE_INVENTORY_BINARY"), dir: filepath.Join(t.TempDir(), "inventory"), workspace: workspace, expected: map[string][]byte{}}
	if p.binary == "" {
		var e error
		p.binary, e = os.Executable()
		if e != nil {
			t.Fatal(e)
		}
		p.prefix = []string{"-test.run=^TestCaptureInventoryCLIChild$", "--"}
	}
	if root := os.Getenv("CAPTURE_INVENTORY_LOG_DIR"); root != "" {
		p.logs = filepath.Join(root, strings.ReplaceAll(t.Name(), "/", "-"))
		if e := os.MkdirAll(p.logs, 0700); e != nil {
			t.Fatal(e)
		}
	}
	hash := correctionDigest(p.file(p.binary))
	t.Logf("binary=%s before=%s ordinary=%t", p.binary, hash, len(p.prefix) == 0)
	t.Cleanup(func() {
		after := correctionDigest(p.file(p.binary))
		p.save("binary.json", p.marshal(map[string]string{"binary": p.binary, "before": hash, "after": after}))
		if hash != after {
			t.Error("binary changed")
		}
	})
	projection, e := structure.DeriveCapture(context.Background(), ref, cd, structure.CaptureRequest{})
	if e != nil {
		t.Fatal(e)
	}
	known := map[string]struct {
		file string
		line int
		text string
	}{"a": {"x.go", 1, "func a() {}"}, "b": {"x.go", 2, "func b() {}"}, "c": {"x.go", 3, "func c() {}"}, "extra": {"x.go", 4, "func extra() {}"}, "e": {"y.go", 1, "func e() {}"}, "f": {"y.go", 2, "func f() {}"}, "g": {"y.go", 3, "func g() {}"}}
	token := ""
	for _, o := range projection.Occurrences {
		s := o.Symbol
		if !s.Readable {
			continue
		}
		k, ok := known[s.Name]
		if !ok || s.Range == nil || s.URI != fileuri.FromPath(filepath.Join(workspace, k.file)) || int(s.Range.Start.Line) != k.line || int(s.Range.End.Line) != k.line || s.Range.Start.Character != 0 || int(s.Range.End.Character) != len(k.text) {
			t.Fatal("fixture extent changed", s)
		}
		p.expected[s.Subject] = []byte(k.text)
		if s.Name == "a" && o.SelectedFile {
			token = s.Occurrence
		}
	}
	args := []string{"inventory", "start", filepath.Dir(manifest), p.dir}
	if subject {
		if token == "" {
			t.Fatal("no fixture subject")
		}
		args = append(args, "--subject", token)
	}
	var v inv.View
	p.decode(p.command("", args...), &v)
	if v.Status != "ready" {
		t.Fatal("start not ready", v.Status, v.Failure)
	}
	p.run = v.Run
	for _, name := range []string{"x.go", "y.go"} {
		if e := os.Remove(filepath.Join(workspace, name)); e != nil {
			t.Fatal(e)
		}
	}
	return p
}

func correctionDescription(version string) []byte {
	return []byte(`{"verdict":"COMPLETE","target_role":"Controlled correction ` + version + `","consumer_need":{"status":"UNRESOLVED","value":""},"provided_behavior":{"value":"Controlled behavior ` + version + `","consumer_relative":false},"boundary_contribution":"Controlled boundary","limitations":["Protocol fixture, not semantic acceptance","` + strings.Repeat("unread global context λ; ", 900) + `"]}` + "\n ")
}

func testCaptureCorrection(t *testing.T, name string) {
	subject := name == "subject-approved" || name == "rejected-resubmission"
	rejected := name == "rejected-resubmission"
	inflight := name == "inflight-group-review"
	p := newCorrectionProcess(t, subject)
	first := correctionDescription("one")
	second := correctionDescription("two materially changed")
	reason := []byte("Controlled selected-evidence review; not semantic acceptance.\n")
	initial := p.view(inv.Selection{Index: &inv.PageRequest{Size: 1000}})
	if len(initial.Index) == 0 || initial.Page == nil || initial.Page.Next != "" || initial.Page.Total != len(initial.Index) {
		t.Fatal("initial nonempty complete index required")
	}
	if subject && len(initial.Index) != 1 {
		t.Fatal("subject fabricated multiple tasks")
	}
	var review1 inventoryWorkResult
	var candidate1 string
	var evidence inv.EvidenceRef
	var oldReviewArgs []string
	var approvedHistory []correctionDescriptionTuple
	// Community grouping requires all current record work approved. Each approval
	// uses native targeted claims and complete fixture-bounded packet reading.
	for i, it := range initial.Index {
		a := p.acquire("author-one", fmt.Sprintf("describe-one-%d", i), &it.Task)
		p.readPacket(a, nil, "")
		r := p.submit(p.response(a, "describe", "", first), 1)
		p.exactSubmission(a, first, nil)
		if r.Receipt.Current == nil || !r.Receipt.Current.Pending || r.Receipt.Current.Task.Kind != "review" || r.Receipt.Current.Task.Revision != 1 {
			t.Fatal("revision1 pending", r)
		}
		task := r.Receipt.Current.Task
		id := r.Receipt.Current.CandidateID
		b := p.acquire("reviewer-one", fmt.Sprintf("review-one-%d", i), &task)
		p.readPacket(b, first, id)
		verb := "approve"
		if rejected {
			verb = "revise"
		}
		args := p.response(b, verb, id, reason)
		r = p.submit(args, 1)
		p.exactSubmission(b, nil, &inv.Decision{Candidate: id, Approve: !rejected, Reason: string(reason)})
		if i == 0 {
			review1, candidate1, evidence, oldReviewArgs = b, id, it.Evidence, args
		}
		if rejected {
			v := p.view(inv.Selection{Rejection: &it.Evidence})
			if v.Rejection == nil || v.Rejection.Candidate.ID != id || !bytes.Equal(v.Rejection.Candidate.Description, first) {
				t.Fatal("rejection lost candidate")
			}
		} else {
			p.reviewed(it.Evidence, id, 1, first, false)
			if name == "community-approved" {
				// Bind expectations at approval, independently of grouping output.
				approvedHistory = append(approvedHistory, correctionDescriptionTuple{it.Evidence, id, task.Revision, bytes.Clone(first)})
			}
		}
	}
	var groupHistory []inv.GroupRevision
	var oldGroup inventoryWorkResult
	var proposal inv.Candidate
	if !subject {
		g := p.view(inv.Selection{Grouping: true}).Grouping
		if g == nil || len(g.Unassigned) != len(initial.Index) {
			t.Fatal("missing approved grouping inputs", g)
		}
		members := []string{}
		for _, d := range g.Unassigned {
			if !bytes.Equal(d.Description, first) || d.Revision != 1 || d.Candidate == "" {
				t.Fatal("group input bytes", d)
			}
			members = append(members, d.Candidate)
		}
		raw := p.marshal(map[string]any{"Groups": []any{map[string]any{"id": "controlled", "label": "controlled", "reason": "controlled membership", "members": members}}, "RejectionConditions": []string{"candidate changes"}, "Uncertainty": "Controlled fixture, not semantic acceptance"})
		a := p.acquire("grouper", "group-proposal", &g.Task)
		answer := inv.Answer{Actor: a.Assignment.Worker, Assignment: a.Assignment.ID, Grouping: raw}
		args := []string{"inventory", "submit", p.dir, string(p.run), string(a.Assignment.Task.ID), fmt.Sprint(a.Assignment.Task.Revision), a.Assignment.Worker, p.input(p.marshal(answer))}
		p.submit(args, 1)
		g = p.view(inv.Selection{Grouping: true}).Grouping
		if g == nil || g.Candidate == nil || !bytes.Equal(g.Candidate.Description, raw) {
			t.Fatal("group proposal not exact", g)
		}
		proposal = *g.Candidate
		oldGroup = p.acquire("group-reviewer", "group-review", &g.Task)
		if oldGroup.View == nil || oldGroup.View.Grouping == nil || !reflect.DeepEqual(oldGroup.View.Grouping.Candidate, g.Candidate) {
			t.Fatal("group review not exact")
		}
		if !inflight {
			p.submit(p.response(oldGroup, "approve", proposal.ID, reason), 1)
			g = p.view(inv.Selection{Grouping: true}).Grouping
			if g == nil || g.Stale || len(g.Groups) != 1 || len(g.History) != 1 || len(g.History[0].Descriptions) != len(initial.Index) {
				t.Fatal("missing approved group/history", g)
			}
			h := g.History[0]
			if !reflect.DeepEqual(h.Candidate, proposal) || h.Reviewer != "group-reviewer" || h.Decision != (inv.Decision{Candidate: proposal.ID, Approve: true, Reason: string(reason)}) || len(h.Groups) != 1 || !reflect.DeepEqual(h.Groups[0].Members, members) {
				t.Fatal("historical group candidate/decision/membership not exact", h)
			}
			if err := correctionGroupDescriptions(h, approvedHistory); err != nil {
				t.Fatal(err)
			}
			groupHistory = g.History
		}
	}
	target := p.current(evidence).Task
	if target.ID == "" || target.Kind != "describe" || target.Revision != 2 || target.Evidence != evidence {
		t.Fatal("missing current full correction task", target)
	}
	var correction inventoryWorkResult
	if rejected {
		correction = p.acquire("corrector", "correction", nil)
	} else {
		correction = p.acquire("corrector", "correction", &target)
	}
	if correction.Assignment == nil || correction.Assignment.Task != target {
		t.Fatal("wrong correction acquisition", correction)
	}
	p.readPacket(correction, nil, "")
	if !subject {
		g := p.view(inv.Selection{Grouping: true}).Grouping
		if g.Stale || (!inflight && !reflect.DeepEqual(g.History, groupHistory)) || (inflight && !reflect.DeepEqual(g.Candidate, &proposal)) {
			t.Fatal("claim alone invalidated grouping", g)
		}
	}
	args := p.response(correction, "describe", "", second)
	// Exactly one correction-specific missing-source boundary across the matrix.
	// Fresh capture admission can fail before submission validation is reached.
	if name == "subject-approved" {
		c := exec.Command("git", "-C", p.workspace, "rev-parse", "HEAD:x.go")
		c.Env = capturegit.Environment()
		b, e := c.Output()
		if e != nil {
			t.Fatal(e)
		}
		id := strings.TrimSpace(string(b))
		if len(id) < 3 {
			t.Fatal("invalid fixture blob")
		}
		path := filepath.Join(p.workspace, ".git", "objects", id[:2], id[2:])
		original := p.file(path)
		hidden := path + "-slice09-hidden"
		if e := os.Rename(path, hidden); e != nil {
			t.Fatal(e)
		}
		restored := false
		defer func() {
			if !restored {
				if e := os.Rename(hidden, path); e != nil {
					t.Error(e)
				}
			}
		}()
		p.refuse(inv.ErrInvalid.Error()+": structure capture: explicit occurrence requires a readable selected-source shared subject", args...)
		if e := os.Rename(hidden, path); e != nil {
			t.Fatal(e)
		}
		restored = true
		if !bytes.Equal(original, p.file(path)) {
			t.Fatal("restored blob changed")
		}
	}
	var changed inventorySubmissionResult
	if name == "subject-approved" {
		p.command("", args...) // Deliberately withhold/decode no first acknowledgement.
		p.checkHistory(1)
		before := p.file(filepath.Join(p.dir, "inventory.json"))
		p.decode(p.command("", args...), &changed)
		if !changed.Accepted || !changed.Receipt.Duplicate || changed.Receipt.Assignment != correction.Assignment.ID || changed.Receipt.Task != target.ID || changed.Receipt.Revision != 2 || !bytes.Equal(before, p.file(filepath.Join(p.dir, "inventory.json"))) {
			t.Fatal("correction exact retry", changed)
		}
		p.refuse("inventory: submission failed: "+inv.ErrStale.Error(), p.response(correction, "describe", "", append(bytes.Clone(second), ' '))...)
	} else {
		changed = p.submit(args, 1)
	}
	p.exactSubmission(correction, second, nil)
	pending := changed.Receipt.Current
	if pending == nil || !pending.Pending || pending.Task.Kind != "review" || pending.Task.Revision != 2 || pending.Evidence != evidence || pending.CandidateID == "" || pending.CandidateID == candidate1 || pending.ReviewedRevision != map[bool]inv.Revision{true: 0, false: 1}[rejected] {
		t.Fatal("correction reused approval/candidate", pending)
	}
	if p.current(evidence) != *pending {
		t.Fatal("fresh pending projection differs")
	}
	if !rejected {
		p.reviewed(evidence, candidate1, 1, first, true)
	}
	if !subject {
		g := p.view(inv.Selection{Grouping: true}).Grouping
		if g == nil || len(g.Groups) != 0 {
			t.Fatal("old group still current", g)
		}
		if inflight {
			if len(g.Superseded) != 1 || !reflect.DeepEqual(g.Superseded[0], proposal) || g.Candidate != nil {
				t.Fatal("superseded proposal history", g)
			}
			w := p.acquire("group-reviewer", "group-review", &oldGroup.Assignment.Task)
			if w.Disposition != "superseded" || w.Assignment == nil || w.Assignment.ID != oldGroup.Assignment.ID || w.Assignment.Task != oldGroup.Assignment.Task || w.View != nil || w.Selection != nil {
				t.Fatal("group assignment not superseded", w)
			}
			p.refuse("inventory: submission failed: "+inv.ErrStale.Error(), p.response(oldGroup, "approve", proposal.ID, reason)...)
		} else if !g.Stale || len(g.History) != 1 || !reflect.DeepEqual(g.History, groupHistory) {
			t.Fatal("approved group history changed", g)
		}
	}
	fresh := p.acquire("reviewer-two", "correction-review", &pending.Task)
	p.readPacket(fresh, second, pending.CandidateID)
	if fresh.View.Packet.Candidate.Author != "corrector" {
		t.Fatal("correction candidate author")
	}
	if name == "subject-approved" {
		p.refuse("inventory: submission failed: "+inv.ErrInvalid.Error(), p.response(fresh, "approve", candidate1, reason)...)
		before := p.file(filepath.Join(p.dir, "inventory.json"))
		var duplicate inventorySubmissionResult
		p.decode(p.command("", oldReviewArgs...), &duplicate)
		if !duplicate.Accepted || !duplicate.Receipt.Duplicate || duplicate.Receipt.Current == nil || *duplicate.Receipt.Current != *pending || !bytes.Equal(before, p.file(filepath.Join(p.dir, "inventory.json"))) {
			t.Fatal("old accepted review duplicate must return current pending state", duplicate)
		}
		p.refuse("inventory: submission failed: "+inv.ErrStale.Error(), p.response(review1, "approve", candidate1, []byte("changed old reason"))...)
	}
	final := p.submit(p.response(fresh, "approve", pending.CandidateID, reason), 1)
	p.exactSubmission(fresh, nil, &inv.Decision{Candidate: pending.CandidateID, Approve: true, Reason: string(reason)})
	if final.Receipt.Current == nil || final.Receipt.Current.Pending || final.Receipt.Current.ReviewedRevision != 2 || final.Receipt.Current.Task.Kind != "describe" || final.Receipt.Current.Task.Revision != 3 || final.Receipt.Current.CandidateID != "" || p.current(evidence) != *final.Receipt.Current {
		t.Fatal("fresh corrected approval projection", final)
	}
	p.reviewed(evidence, pending.CandidateID, 2, second, false)
	if !rejected {
		p.refuse(inv.ErrStale.Error(), "inventory", "read", p.dir, string(p.marshal(inv.Selection{Reviewed: &inv.ReviewedRequest{Evidence: evidence, Candidate: candidate1, Revision: 1}})))
	}
	if name == "subject-approved" {
		w := p.acquire("corrector", "correction", &target)
		if w.Disposition != "completed" || w.Assignment == nil || w.Assignment.ID != correction.Assignment.ID || w.View != nil || w.Selection != nil {
			t.Fatal("completed correction replay invented packet", w)
		}
		p.refuse(inv.ErrStale.Error(), p.claimArgs("corrector", "old-target-new-request", &target)...)
	}
	if name == "community-approved" {
		g := p.view(inv.Selection{Grouping: true}).Grouping
		if !g.Stale || len(g.Groups) != 0 || !reflect.DeepEqual(g.History, groupHistory) {
			t.Fatal("replacement approval revived old group", g)
		}
	}
	p.checkHistory(0)
	p.exactSubmission(review1, nil, &inv.Decision{Candidate: candidate1, Approve: !rejected, Reason: string(reason)})
	p.save("final-snapshot.json", p.file(filepath.Join(p.dir, "inventory.json")))
}

// Only exact semantic bytes and their approval identities belong to this oracle.
// Content is the readable JSON projection, not a byte-preserving transport.
type correctionDescriptionTuple struct {
	Evidence    inv.EvidenceRef
	Candidate   string
	Revision    inv.Revision
	Description []byte
}

func correctionGroupDescriptions(h inv.GroupRevision, expected []correctionDescriptionTuple) error {
	if len(expected) == 0 || len(h.Descriptions) != len(expected) || len(h.Groups) == 0 {
		return fmt.Errorf("historical description oracle requires complete nonempty inputs")
	}
	byCandidate := make(map[string]correctionDescriptionTuple, len(expected))
	evidence := make(map[inv.EvidenceRef]bool, len(expected))
	for _, want := range expected {
		if want.Candidate == "" || want.Evidence == "" || want.Revision == 0 || len(want.Description) == 0 || evidence[want.Evidence] {
			return fmt.Errorf("invalid expected approval tuple")
		}
		if _, duplicate := byCandidate[want.Candidate]; duplicate {
			return fmt.Errorf("duplicate expected candidate")
		}
		byCandidate[want.Candidate], evidence[want.Evidence] = want, true
	}
	matches := func(got inv.ReviewedDescription, want correctionDescriptionTuple) bool {
		return got.Evidence == want.Evidence && got.Candidate == want.Candidate && got.Revision == want.Revision && bytes.Equal(got.Description, want.Description)
	}
	seen := make(map[string]bool, len(expected))
	for _, got := range h.Descriptions {
		want, ok := byCandidate[got.Candidate]
		if !ok || seen[got.Candidate] || !matches(got, want) {
			return fmt.Errorf("historical top-level description is not an exact approval bijection: %q", got.Candidate)
		}
		seen[got.Candidate] = true
	}
	// Equal cardinality plus unique exact expected candidates establishes both
	// directions of the top-level bijection, without depending on row order.
	for _, group := range h.Groups {
		if len(group.Members) == 0 || len(group.Descriptions) != len(group.Members) {
			return fmt.Errorf("historical rendered descriptions missing for group %q", group.ID)
		}
		for i, id := range group.Members {
			want, ok := byCandidate[id]
			if !ok || !matches(group.Descriptions[i], want) {
				return fmt.Errorf("historical rendered description does not match member %q", id)
			}
		}
	}
	return nil
}

func TestCaptureInventoryCorrectionGroupHistoryOracle(t *testing.T) {
	expected := []correctionDescriptionTuple{
		{"evidence-a", "candidate-a", 1, []byte(`{"description":"a"}`)},
		{"evidence-b", "candidate-b", 2, []byte(`{"description":"b"}`)},
	}
	for _, fault := range []string{"valid", "reordered-top-level", "missing-rendered-description", "wrong-rendered-binding", "duplicate-top-level", "missing-top-level", "substituted-top-level", "wrong-top-level-binding", "wrong-revision", "wrong-bytes", "self-consistent-wrong-mapping", "empty-expected"} {
		t.Run(fault, func(t *testing.T) {
			rows := make([]inv.ReviewedDescription, len(expected))
			for i, want := range expected {
				rows[i] = inv.ReviewedDescription{Evidence: want.Evidence, Candidate: want.Candidate, Revision: want.Revision, Description: bytes.Clone(want.Description)}
			}
			h := inv.GroupRevision{Descriptions: rows, Groups: []inv.ReadableGroup{{Group: inv.Group{ID: "controlled", Members: []string{"candidate-a", "candidate-b"}}, Descriptions: append([]inv.ReviewedDescription(nil), rows...)}}}
			want := expected
			switch fault {
			case "reordered-top-level":
				h.Descriptions[0], h.Descriptions[1] = h.Descriptions[1], h.Descriptions[0]
			case "missing-rendered-description":
				h.Groups[0].Descriptions = nil
			case "wrong-rendered-binding":
				h.Groups[0].Descriptions[0], h.Groups[0].Descriptions[1] = h.Groups[0].Descriptions[1], h.Groups[0].Descriptions[0]
			case "duplicate-top-level":
				h.Descriptions[1] = h.Descriptions[0]
			case "missing-top-level":
				h.Descriptions = h.Descriptions[:1]
			case "substituted-top-level":
				h.Descriptions[0].Candidate = "unapproved-candidate"
			case "wrong-top-level-binding":
				h.Descriptions[0].Evidence = "evidence-b"
			case "wrong-revision":
				h.Descriptions[0].Revision++
			case "wrong-bytes":
				h.Descriptions[0].Description = []byte(`{"description":"wrong"}`)
			case "self-consistent-wrong-mapping":
				// Both projections agree with each other but contradict approvals.
				h.Descriptions[0].Evidence, h.Descriptions[1].Evidence = h.Descriptions[1].Evidence, h.Descriptions[0].Evidence
				h.Groups[0].Descriptions = append([]inv.ReviewedDescription(nil), h.Descriptions...)
			case "empty-expected":
				want = nil
			}
			err := correctionGroupDescriptions(h, want)
			valid := fault == "valid" || fault == "reordered-top-level"
			if (err == nil) != valid {
				t.Fatalf("group history oracle %s: %v", fault, err)
			}
			t.Logf("%s: accepted=%t diagnostic=%v", fault, err == nil, err)
		})
	}
}

func TestCaptureInventoryCorrectionAssignmentOracle(t *testing.T) {
	original := inv.Assignment{ID: "claim", Worker: "worker", Request: "request", Task: inv.Task{ID: "task", Kind: "describe", Revision: 2, Evidence: "evidence"}, Outcome: "assignment", Disposition: "active", At: 2}
	encode := func(a []inv.Assignment) []byte {
		b, e := json.Marshal(map[string]any{"State": map[string]any{"Assignments": a}})
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	before := encode([]inv.Assignment{original})
	for _, fault := range []string{"unchanged", "completed", "superseded", "changed-worker", "changed-task", "lost", "reordered", "invalid-disposition"} {
		t.Run(fault, func(t *testing.T) {
			a := original
			all := []inv.Assignment{a}
			valid := false
			switch fault {
			case "unchanged":
				valid = true
			case "completed", "superseded":
				a.Disposition = fault
				all[0] = a
				valid = true
			case "changed-worker":
				all[0].Worker = "other"
			case "changed-task":
				all[0].Task.Revision++
			case "lost":
				all = nil
			case "reordered":
				all = append([]inv.Assignment{{ID: "other", Worker: "other", Request: "other"}}, all...)
			case "invalid-disposition":
				all[0].Disposition = "active-again"
			}
			if e := correctionTransitionHistory(before, encode(all)); (e == nil) != valid {
				t.Fatalf("assignment sensitivity %s: %v", fault, e)
			}
		})
	}
}

func TestCaptureInventoryCorrectionPrefixOracle(t *testing.T) {
	original := []json.RawMessage{json.RawMessage(`{"Task":"one","Answer":{"Description":"YWJj"}}`)}
	for _, tc := range []struct {
		name          string
		before, after []json.RawMessage
		delta         int
		valid         bool
	}{
		{"preserved", original, append(append([]json.RawMessage{}, original...), json.RawMessage(`{"Task":"two"}`)), 1, true},
		{"unchanged", original, original, 0, true},
		{"empty", nil, nil, 0, false},
		{"missing-entry", original, nil, 0, false},
		{"wrong-count", original, original, 1, false},
		{"changed-bytes", original, []json.RawMessage{json.RawMessage(`{"Task":"one","Answer":{"Description":"YWJk"}}`)}, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := correctionPrefix(tc.before, tc.after, tc.delta)
			if (e == nil) != tc.valid {
				t.Fatalf("prefix sensitivity %s: %v", tc.name, e)
			}
		})
	}
}
