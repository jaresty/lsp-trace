package inventory

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	dr "lsp-trace/internal/describerequest"
	reading "lsp-trace/internal/inventoryreading"
	rc "lsp-trace/internal/retainedcontext"
)

func retainedRead(t *testing.T, o *Owner, run RunID, q PacketRequest) Packet {
	t.Helper()
	var out Packet
	for {
		v, err := o.Read(run, Selection{Packet: &q})
		if err != nil {
			t.Fatal(err)
		}
		if len(v.Packet.Parts) != 1 || len(v.Items) != 0 {
			t.Fatal("bounded packet response")
		}
		if q.Page.After == "" {
			out = *v.Packet
			out.Parts = nil
		}
		out.Parts = append(out.Parts, v.Packet.Parts...)
		q.Page.After = v.Page.Next
		if q.Page.After == "" {
			return out
		}
	}
}
func retainedTask(t *testing.T, o *Owner, run RunID) Task {
	t.Helper()
	v, e := o.Read(run, Selection{})
	if e != nil || len(v.Index) != 1 || len(v.Items) != 0 {
		t.Fatal("metadata-only index", e)
	}
	return v.Index[0].Task
}
func retainedJourney(t *testing.T, o *Owner, run RunID, version string, e Evidence) {
	t.Helper()
	task := retainedTask(t, o, run)
	q := PacketRequest{Task: task, Members: []string{"helper"}, Sections: []PacketSelection{{Section: "relations", MemberID: "helper"}, {Section: "facets", MemberID: "-"}}}
	p := retainedRead(t, o, run, q)
	parts := packetSections(p)
	prefix := dr.VariantEPromptPrefix + dr.RetainedReferenceInstructions
	if version == dr.RetainedDescribeContractV4 {
		prefix = dr.VariantEPromptPrefix + dr.RetainedReferenceInstructionsV4
	}
	if !bytes.Equal(parts["instructions:"], []byte(prefix)) || prefix+string(e.Trace) != e.Request.Envelope.Prompt {
		t.Fatal("original versioned instructions not exact")
	}
	if !reflect.DeepEqual(p.Members, []string{"root", "helper", "missing", "empty"}) || len(parts["member:helper"]) == 0 {
		t.Fatal("original member order/selection")
	}
	if _, ok := parts["member:missing"]; ok {
		t.Fatal("V4 selective request delivered unrelated member")
	}
	if version == dr.RetainedDescribeContractV4 && strings.Contains(p.Coverage, "requires the complete shared context") {
		t.Fatal("V4 upgraded to whole-context obligation")
	}
	if version != "RETAINED_WORKSPACE_REFERENCE_V3" && !strings.Contains(p.Coverage, "V4 requires claim-critical") {
		t.Fatal("V4 coverage missing")
	}
	m, s, _, err := retainedInput(e)
	if err != nil {
		t.Fatal(err)
	}
	for _, sel := range []PacketSelection{{Section: "member", MemberID: "helper"}, {Section: "member-info", MemberID: "helper"}, {Section: "relations", MemberID: "helper"}, {Section: "facets", MemberID: "-"}} {
		content, _, _, id, err := reading.RetainedContent(m, s, sel.Section, sel.MemberID)
		if err != nil || string(parts[sel.Section+":"+id]) != content {
			t.Fatal("shared legacy source/status projection", sel, err)
		}
	}
	var deps reading.DependenciesContent
	if json.Unmarshal(parts["dependencies:root"], &deps) != nil || len(deps.Relations) != 1 || deps.Relations[0].Target.NodeID != "helper" {
		t.Fatal("exact dependency navigation")
	}
	nav := deps.Relations[0].Target.Operations["record_member_info"]
	if !reflect.DeepEqual(nav, []string{"member-info", "helper"}) {
		t.Fatal("dependency read correspondence")
	}
	additional := retainedRead(t, o, run, PacketRequest{Task: task, Members: []string{"missing", "empty"}, Sections: []PacketSelection{{Section: "shared-context", MemberID: "-"}, {Section: "shared-index", MemberID: "-"}}})
	statuses := map[string]string{}
	for _, p := range additional.Parts {
		if p.Section == "member" {
			statuses[p.MemberID] = p.Status
		}
	}
	if statuses["missing"] != "SOURCE_CONTEXT_UNAVAILABLE" || statuses["empty"] != "RETAINED" {
		t.Fatal("unavailable versus observed empty collapsed", statuses)
	}
	raw := packetSections(additional)
	if !bytes.Equal(raw["shared-context:root"], e.Retained.SharedContext) || !bytes.Equal(raw["shared-index:root"], e.Retained.SharedIndex) {
		t.Fatal("V3 complete backing route or exact index changed")
	}
	if _, err := o.Read(run, Selection{Packet: &PacketRequest{Task: task, Members: []string{"file:///arbitrary.go"}}}); err == nil {
		t.Fatal("arbitrary file became assignment")
	}
	first, err := o.Read(run, Selection{Packet: &q})
	if err != nil {
		t.Fatal(err)
	}
	other := q
	other.Members = []string{"empty"}
	other.Page.After = first.Page.Next
	if _, err = o.Read(run, Selection{Packet: &other}); !errors.Is(err, ErrStale) {
		t.Fatal("selection cursor not bound", err)
	}
	path := o.path
	reopened, err := Reopen(path)
	if err != nil {
		t.Fatal(err)
	}
	o = reopened
	if retainedTask(t, o, run) != task || !reflect.DeepEqual(retainedRead(t, o, run, q), p) {
		t.Fatal("RunID-only reopen lost original inputs/packets")
	}
	answer := description("retained controlled author")
	answer.Description = append([]byte(" \n"), answer.Description...)
	for revision := 1; revision <= 2; revision++ {
		author := retainedTask(t, o, run)
		if author.Kind != "describe" || author.Revision != Revision(revision) {
			t.Fatal("fresh correction task")
		}
		if _, err = o.Submit(t.Context(), run, author.ID, author.Revision, answer); err != nil {
			t.Fatal(err)
		}
		if _, err = o.Read(run, Selection{Packet: &PacketRequest{Task: author}}); !errors.Is(err, ErrStale) {
			t.Fatal("stale author packet", err)
		}
		review := retainedTask(t, o, run)
		rq := q
		rq.Task = review
		if version == "RETAINED_WORKSPACE_REFERENCE_V3" {
			rq.Sections = append(rq.Sections, PacketSelection{Section: "shared-context", MemberID: "-"})
		}
		rp := retainedRead(t, o, run, rq)
		rs := packetSections(rp)
		if rp.Candidate == nil || rp.Candidate.Revision != author.Revision || !bytes.Equal(rs["candidate:"], answer.Description) || !bytes.HasPrefix(rs["review-instructions:"], []byte(reading.ExactCandidateReviewInstructions)) {
			t.Fatal("exact review revision/candidate")
		}
		if len(rs["instructions:"]) != 0 || !bytes.Equal(rs["member:helper"], parts["member:helper"]) {
			t.Fatal("review evidence or author contamination")
		}
		// Host launches a distinct process with only the review packet, not author
		// history, prior feedback, or a desired semantic verdict.
		decision := retainedReviewer(t, rp, e)
		if _, err = o.Submit(t.Context(), run, review.ID, review.Revision, decision); err != nil {
			t.Fatal(err)
		}
		if _, err = o.Read(run, Selection{Packet: &rq}); !errors.Is(err, ErrStale) {
			t.Fatal("obsolete review packet", err)
		}
		if revision == 1 {
			answer.Description = description("corrected retained author").Description
		}
	}
	current := retainedTask(t, o, run)
	q.Task = current
	want := retainedRead(t, o, run, q)
	o, err = Reopen(path)
	if err != nil {
		t.Fatal(err)
	}
	if retainedTask(t, o, run) != current || !reflect.DeepEqual(retainedRead(t, o, run, q), want) {
		t.Fatal("review/correction reopen")
	}
	if err = o.Cancel(run); err != nil {
		t.Fatal(err)
	}
	if _, err = o.Read(run, Selection{Packet: &q}); !errors.Is(err, ErrCanceled) {
		t.Fatal("canceled packet", err)
	}
	t.Log("retained version, selective reading, original bindings, process-isolated protocol review, correction and reopen verified; no semantic acceptance")
}

type reviewProcessInput struct {
	Packet   Packet
	Original Evidence // trusted host fixture, not derived from the packet being checked
}

func retainedReviewProcess(p Packet, original Evidence) ([]byte, int, error) {
	raw, _ := json.Marshal(reviewProcessInput{p, original})
	cmd := exec.Command(os.Args[0], "-test.run=^TestRetainedReviewerProcess$")
	cmd.Env = append(os.Environ(), "LSP_TRACE_CONTROLLED_REVIEW_PACKET=1")
	cmd.Stdin = bytes.NewReader(raw)
	out, err := cmd.Output()
	pid := 0
	if cmd.ProcessState != nil {
		pid = cmd.ProcessState.Pid()
	}
	return out, pid, err
}
func retainedReviewer(t *testing.T, p Packet, original Evidence) Answer {
	t.Helper()
	out, pid, err := retainedReviewProcess(p, original)
	if err != nil {
		t.Fatal("controlled reviewer process", err)
	}
	var d Decision
	if json.Unmarshal(out, &d) != nil {
		t.Fatalf("review process output %q", out)
	}
	return Answer{Actor: fmt.Sprintf("controlled-review-process-%d", pid), Review: &d}
}
func TestRetainedReviewerProcess(t *testing.T) {
	if os.Getenv("LSP_TRACE_CONTROLLED_REVIEW_PACKET") != "1" {
		return
	}
	var input reviewProcessInput
	if json.NewDecoder(os.Stdin).Decode(&input) != nil {
		os.Exit(2)
	}
	p, original := input.Packet, input.Original
	if !reviewSelectedOriginals(p, original) {
		os.Exit(4)
	}
	s := packetSections(p)
	if p.Task.Kind != "review" || p.Candidate == nil || p.Candidate.Revision != p.Task.Revision || p.Candidate.Bytes != len(s["candidate:"]) || p.RejectionReading != nil || digest(s["candidate:"]) != p.Candidate.SHA256 || !bytes.HasPrefix(s["review-instructions:"], []byte(reading.ExactCandidateReviewInstructions)) || len(s["instructions:"]) != 0 {
		os.Exit(3)
	}
	_ = json.NewEncoder(os.Stdout).Encode(Decision{Candidate: p.Candidate.ID, Approve: true, Reason: "controlled separate-process protocol witness only; not semantic acceptance"})
	os.Exit(0)
}
func TestRetainedInputRefusals(t *testing.T) {
	for _, version := range []string{"RETAINED_WORKSPACE_REFERENCE_V3", dr.RetainedDescribeContractV4} {
		for _, which := range []string{"manifest", "context", "index", "request", "source", "trace", "missing", "version", "chunk"} {
			t.Run(version+"/"+which, func(t *testing.T) {
				b, _, _ := retainedSample(t, version)
				e := &b.Evidence[0]
				switch which {
				case "manifest":
					e.Retained.Manifest = append(e.Retained.Manifest, ' ')
				case "context":
					e.Retained.SharedContext = append(e.Retained.SharedContext, ' ')
				case "index":
					e.Retained.SharedIndex = append(e.Retained.SharedIndex, ' ')
				case "request":
					e.Request.Envelope.Prompt += " "
				case "source":
					e.Unit.Body = "wrong source"
				case "trace":
					e.Trace = []byte(`{}`)
				case "missing":
					e.Retained = nil
				case "version":
					var m rc.RetainedWorkspaceRootManifestV3
					_ = json.Unmarshal(e.Trace, &m)
					m.Version = "unsupported"
					rebindRetained(t, e, m, nil, version)
				case "chunk":
					var m rc.RetainedWorkspaceRootManifestV3
					_ = json.Unmarshal(e.Trace, &m)
					var index rc.RetainedWorkspaceSharedIndexV3
					_ = json.Unmarshal(e.Retained.SharedIndex, &index)
					index.Chunks[0].ID = strings.Repeat("e", 64)
					raw, _ := json.Marshal(index)
					m.SharedIndex.ID = strings.TrimPrefix(digest(raw), "sha256:")
					m.SharedIndex.Bytes = len(raw)
					rebindRetained(t, e, m, raw, version)
				}
				if err := validateBatch(b); err == nil {
					t.Fatal("altered retained binding accepted")
				} else if which == "version" && !errors.Is(err, ErrUnsupported) {
					t.Fatal("unsupported version not explicit", err)
				}
				// Even a freshly recomputed outer snapshot digest cannot admit altered
				// adapter bindings on reopen; no host-memory manifest is consulted.
				owner := &Owner{path: filepath.Join(t.TempDir(), "altered.json")}
				state := snapshot{Version: 1, Run: RunID(strings.Repeat("a", 32)), Scope: Scope{Roots: []string{"controlled"}}, Status: "ready", Batch: b}
				if err := owner.save(t.Context(), state); err != nil {
					t.Fatal(err)
				}
				if _, err := Reopen(owner.path); err == nil {
					t.Fatal("reopen accepted altered retained binding")
				}

			})
		}
	}
}
func rebindRetained(t *testing.T, e *Evidence, m rc.RetainedWorkspaceRootManifestV3, index []byte, version string) {
	t.Helper()
	e.Trace, _ = json.Marshal(m)
	e.Retained.Manifest = e.Trace
	if index != nil {
		e.Retained.SharedIndex = index
	}
	e.Unit.ID = digest(e.Trace)
	e.Ref = EvidenceRef(e.Unit.ID)
	format := dr.FormatRetainedWorkspaceReferenceRequest
	if version == dr.RetainedDescribeContractV4 {
		format = dr.FormatRetainedWorkspaceReferenceRequestV4
	}
	var err error
	e.Request, err = format(e.Unit, e.Trace, 1000, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
}
