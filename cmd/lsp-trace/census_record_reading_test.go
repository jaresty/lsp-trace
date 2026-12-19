//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	ai "lsp-trace/internal/applicationinventory"
	dr "lsp-trace/internal/describerequest"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	"lsp-trace/internal/publication"
)

type readingFixture struct {
	*consumerNativeFixture
	descriptor, candidate, rejected []byte
	artifactReads, taskCalls        int
	readErr                         error
	pageErr                         error
	taskHook                        func(int)
	pageHook                        func(*ai.RecordReferencePage)
	artifactHook                    func(*sc.DurableDescribePageV1)
}

func (f *readingFixture) Task(ctx context.Context, run, task string) (ai.DurableTask, error) {
	f.taskCalls++
	if f.taskHook != nil {
		f.taskHook(f.taskCalls)
	}
	return f.current, ctx.Err()
}
func (f *readingFixture) RecordRead(ctx context.Context, task string, b ai.RecordBinding, a string, o, n int) (ai.RecordReferencePage, error) {
	if f.readErr != nil {
		return ai.RecordReferencePage{}, f.readErr
	}
	var p ai.RecordReferencePage
	if a == "rejected-candidate" {
		f.reads++
		end := min(o+n, len(f.rejected))
		descriptor, _ := json.Marshal(f.work.Records[0].RejectedCandidate)
		p = ai.RecordReferencePage{TaskID: task, Binding: b, Artifact: a, Offset: o, Next: end, Total: len(f.rejected), Index: publication.StoredObject{ID: strings.TrimPrefix(censusReadingDigest(descriptor), "sha256:"), Bytes: len(descriptor)}, Original: f.work.Records[0].RejectedCandidate.Raw, Data: f.rejected[o:end]}
	} else {
		p, _ = f.consumerNativeFixture.RecordRead(ctx, task, b, a, o, n)
	}
	if f.pageHook != nil {
		f.pageHook(&p)
	}
	return p, errors.Join(f.pageErr, ctx.Err())
}
func (f *readingFixture) Read(ctx context.Context, run, task, a string, o, n int) (sc.DurableDescribePageV1, error) {
	f.artifactReads++
	if f.readErr != nil {
		return sc.DurableDescribePageV1{}, f.readErr
	}
	raw := f.descriptor
	if a == "candidate" {
		raw = f.candidate
	}
	p := sc.DurableDescribePageV1{RunID: run, TaskID: task, ArtifactID: a, Offset: o, Total: len(raw), Data: raw[o:min(o+n, len(raw))]}
	if f.artifactHook != nil {
		f.artifactHook(&p)
	}
	return p, ctx.Err()
}
func readingTestFixture(t *testing.T, review bool, source ...string) (*readingFixture, censusReadingRequest, string, string) {
	t.Helper()
	f := &readingFixture{consumerNativeFixture: consumerNative(t, sc.RetainedWorkspaceEvidenceVersionV4, source...)}
	task := f.work.Task
	task.Phase = "Describe"
	task.Status = "PENDING"
	task.Role = "interpreter"
	task.Actor = "synthetic-author"
	task.Prompt = "original task prompt"
	task.Schema = "lsp-trace.durable-inventory-task.v1"
	task.Contract.RetainedDescribeContract = dr.RetainedDescribeContractV4
	f.work.Records[0].Status = "PENDING"
	if review {
		f.candidate = []byte("{ \n  \"verdict\" : \"COMPLETE\"  \n}\n")
		c := &ai.DescriptionCandidate{Version: ai.DescriptionReviewExactCandidateV1, ID: strings.Repeat("d", 64), AuthorTask: strings.Repeat("d", 64), Binding: f.packet.Binding, Raw: publication.StoredObject{ID: strings.TrimPrefix(censusReadingDigest(f.candidate), "sha256:"), Bytes: len(f.candidate)}, Description: publication.StoredObject{ID: strings.Repeat("e", 64), Bytes: 1}}
		f.descriptor, _ = json.Marshal(c)
		task.DescriptionCandidate = c
		task.DescriptionReview = ai.DescriptionReviewExactCandidateV1
		task.Phase = "DescriptionReview"
		task.Role = "reviewer"
		task.Actor = "synthetic-reviewer"
		task.InputSHA256 = censusReadingDigest(f.descriptor)
		task.Artifacts = []sc.DurableDescribeArtifactV1{{ID: "input", Bytes: len(f.descriptor)}, {ID: "candidate", Bytes: len(f.candidate)}}
		// Native DescriptionReview has its own contract, not the author-only V4 marker.
		task.Contract = ai.TaskContract{Rules: "original review contract", Operations: map[string][]string{
			"record_packet": {"lsp-trace", "census", "durable", "record-packet", task.RunID, "0"},
		}}
		f.work.Records[0].Status = "AWAITING_REVIEW"
	}
	f.work.Task = task
	f.current = task
	q := censusReadingRequest{TaskID: task.TaskID, Binding: f.packet.Binding, Members: []string{}, MaxFileBytes: 32768, MaxFileLines: 1400, MaxTotalBytes: 8 << 20, MaxFiles: 4096}
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	parent := filepath.Join(base, "private")
	store := filepath.Join(base, "store")
	for _, p := range []string{parent, store} {
		if e := os.Mkdir(p, 0700); e != nil {
			t.Fatal(e)
		}
	}
	return f, q, store, parent
}
func readingRun(t *testing.T, f *readingFixture, q censusReadingRequest, store, parent string) (censusReadingReceipt, error) {
	t.Helper()
	return censusRecordReading(context.Background(), f, store, parent, q.Binding.RunID, q.Binding.Index, q)
}
func readingContents(t *testing.T, r censusReadingReceipt) (censusReadingManifest, map[string][]byte) {
	t.Helper()
	raw, e := os.ReadFile(filepath.Join(r.Directory, r.Manifest))
	if e != nil {
		t.Fatal(e)
	}
	if censusReadingDigest(raw) != r.SHA256 {
		t.Fatal("P5 manifest identity")
	}
	var m censusReadingManifest
	if e = json.Unmarshal(raw, &m); e != nil {
		t.Fatal(e)
	}
	out := map[string][]byte{}
	for _, s := range m.Sections {
		var joined []byte
		for _, p := range s.Parts {
			b, e := os.ReadFile(filepath.Join(r.Directory, p.File))
			if e != nil {
				t.Fatal(e)
			}
			if p.Offset != len(joined) || p.Bytes != len(b) || p.SHA256 != censusReadingDigest(b) || !utf8.Valid(b) {
				t.Fatal("P5 part identity")
			}
			info, e := os.Stat(filepath.Join(r.Directory, p.File))
			if e != nil || info.Mode().Perm() != 0600 {
				t.Fatal("P5 private file")
			}
			joined = append(joined, b...)
		}
		if len(joined) != s.Bytes || censusReadingDigest(joined) != s.SHA256 {
			t.Fatal("P5 section identity")
		}
		out[s.Section+":"+s.MemberID] = joined
	}
	return m, out
}

// Shared by the fixture-gated CLI scenarios too: consume the new file handoff,
// never ask the CLI for an obsolete raw packet. No fixture is opened here.
func readingAssignmentForTest(t *testing.T, receipt censusReadingReceipt) censusRecordPacket {
	t.Helper()
	_, sections := readingContents(t, receipt)
	var a censusRecordAssignment
	if err := json.Unmarshal(sections["assignment:"], &a); err != nil {
		t.Fatal(err)
	}
	return censusRecordPacket{RecordEvidencePacket: ai.RecordEvidencePacket{Binding: receipt.Binding}, Assignment: a}
}
func readingRequestForTest(t *testing.T, task string, binding ai.RecordBinding) ([]byte, string) {
	t.Helper()
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(parent, 0700); err != nil {
		t.Fatal(err)
	}
	q := censusReadingRequest{TaskID: task, Binding: binding, Members: []string{}, MaxFileBytes: 32768, MaxFileLines: 1400, MaxTotalBytes: 8 << 20, MaxFiles: 4096}
	raw, err := json.Marshal(q)
	if err != nil {
		t.Fatal(err)
	}
	return raw, parent
}

func readingNoCompletion(t *testing.T, parent string) {
	t.Helper()
	_ = filepath.WalkDir(parent, func(p string, d os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.Name() == "completion.json" {
			t.Error("P5 failure emitted completion")
		}
		return nil
	})
}

func TestRecordReadingAuthor(t *testing.T) {
	f, q, store, parent := readingTestFixture(t, false)
	q.Members = []string{"root"}
	q.Sections = []censusReadingSelection{{"members", "-"}, {"facets", "-"}, {"partition", "-"}, {"relations", "root"}, {"all-relations", "-"}}
	r, e := readingRun(t, f, q, store, parent)
	if e != nil {
		t.Fatal(e)
	}
	m, got := readingContents(t, r)
	if m.BackingReadCalls != f.reads || f.reads != (len(f.backing)+sc.RetainedWorkspaceChunkBytesV3-1)/sc.RetainedWorkspaceChunkBytesV3 || m.BackingDecodedBytes != len(f.backing) {
		t.Fatal("P2 one accounted pass")
	}
	shared, e := censusViewShared(f.backing, f.manifest)
	if e != nil {
		t.Fatal(e)
	}
	for _, sel := range append([]censusReadingSelection{{"root", "-"}, {"manifest", "-"}, {"member", "root"}, {"member-info", "root"}}, q.Sections...) {
		want, _, _, id, e := censusViewContent(f.manifest, shared, sel.Section, sel.MemberID)
		if e != nil || string(got[sel.Section+":"+id]) != want {
			t.Fatal("P6 existing projection equivalence", sel, e)
		}
	}
	want, _, _, id, e := censusViewDependencies(f.manifest, shared, q.Binding, q.TaskID, store, "json")
	if e != nil || string(got["dependencies:"+id]) != want {
		t.Fatal("P6 dependencies")
	}
	var a censusRecordAssignment
	if json.Unmarshal(got["assignment:"], &a) != nil || a.RetainedInstructions == "" || a.Rules != censusRecordReturnRules || a.ResponseTemplate == nil {
		t.Fatal("P3 complete author assignment")
	}
	for _, argv := range a.Operations {
		if len(argv) < 2 || argv[len(argv)-2] != "--store" || argv[len(argv)-1] != store {
			t.Fatal("P6 actual store pin", argv)
		}
	}
	if len(m.Sections) != 11 || !strings.Contains(m.Coverage, "unread scope") {
		t.Fatal("P6 explicit scope", len(m.Sections))
	}
}
func TestRecordReadingReviewer(t *testing.T) {
	f, q, store, parent := readingTestFixture(t, true)
	r, e := readingRun(t, f, q, store, parent)
	if e != nil {
		t.Fatal(e)
	}
	m, got := readingContents(t, r)
	if !bytes.Equal(got["candidate:"], f.candidate) || !bytes.Equal(got["candidate-descriptor:"], f.descriptor) || m.Candidate.ID != f.current.DescriptionCandidate.ID {
		t.Fatal("P3 original candidate identity")
	}
	instructions := string(got["review-instructions:"])
	for _, forbidden := range []string{censusRecordReturnRules, "ResponseTemplate", "RevisionFeedback", "RejectedCandidate", "record_answer"} {
		if strings.Contains(instructions, forbidden) {
			t.Fatal("P3 author leakage", forbidden)
		}
	}
	if !strings.Contains(instructions, "original review contract") || !strings.Contains(instructions, "RetainedInstructions") || f.artifactReads != 2 {
		t.Fatal("P3 original reviewer instructions")
	}
}
func TestRecordReadingRejectedAuthor(t *testing.T) {
	f, q, store, parent := readingTestFixture(t, false)
	f.rejected = []byte("{ \"prior\": true }\n")
	c := &ai.DescriptionCandidate{Binding: q.Binding, ID: "prior-attempt", AuthorTask: "prior-attempt", Raw: publication.StoredObject{ID: strings.TrimPrefix(censusReadingDigest(f.rejected), "sha256:"), Bytes: len(f.rejected)}}
	f.work.Task.DescriptionReview = ai.DescriptionReviewExactCandidateV1
	f.current = f.work.Task
	f.work.Records[0].RejectedCandidate = c
	f.work.Records[0].RevisionFeedback = &ai.DescriptionReviewDecision{CandidateID: c.ID, Reason: "original feedback"}
	r, e := readingRun(t, f, q, store, parent)
	if e != nil {
		t.Fatal(e)
	}
	_, got := readingContents(t, r)
	if !bytes.Equal(got["rejected-candidate:"], f.rejected) || !bytes.Contains(got["assignment:"], []byte("original feedback")) {
		t.Fatal("P3 rejected original")
	}
}
func TestRecordReadingLimitDefaults(t *testing.T) {
	_, q, _, _ := readingTestFixture(t, false)
	raw, _ := json.Marshal(q)
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	limits := []string{"MaxFileBytes", "MaxFileLines", "MaxTotalBytes", "MaxFiles"}
	for _, name := range limits {
		delete(fields, name)
	}
	minimal, _ := json.Marshal(fields)
	got, err := censusParseReading(bytes.NewReader(minimal))
	if err != nil || got.MaxFileBytes != 32768 || got.MaxFileLines != 1400 || got.MaxTotalBytes != 8<<20 || got.MaxFiles != 4096 {
		t.Fatal("L1 omitted limits must use conservative defaults", err)
	}
	for _, name := range limits {
		for _, value := range []string{"null", "0", "-1", "999999999", "true", "1.5", `"1"`} {
			fields[name] = json.RawMessage(value)
			input, _ := json.Marshal(fields)
			if _, err = censusParseReading(bytes.NewReader(input)); err == nil {
				t.Fatal("L2 explicit invalid limit accepted", name, value)
			}
		}
		fields[name] = json.RawMessage("1")
		input, _ := json.Marshal(fields)
		if _, err = censusParseReading(bytes.NewReader(input)); err != nil {
			t.Fatal("L2 valid override rejected", name, err)
		}
		delete(fields, name)
	}
	for _, name := range []string{"TaskID", "Binding", "Members"} {
		original := fields[name]
		delete(fields, name)
		input, _ := json.Marshal(fields)
		if _, err = censusParseReading(bytes.NewReader(input)); err == nil {
			t.Fatal("L3 required identity/selection defaulted", name)
		}
		fields[name] = original
	}
}

func TestRecordReadingStrictRequest(t *testing.T) {
	_, q, _, _ := readingTestFixture(t, false)
	raw, _ := json.Marshal(q)
	cases := map[string]string{"valid": string(raw), "duplicate": strings.Replace(string(raw), `"TaskID":`, `"TaskID":"other","TaskID":`, 1), "alias": strings.Replace(string(raw), `"TaskID"`, `"taskID"`, 1), "null": strings.Replace(string(raw), `"Members":[]`, `"Members":null`, 1), "unknown": strings.Replace(string(raw), `"TaskID":`, `"Unknown":1,"TaskID":`, 1), "trailing": string(raw) + ` {}`, "binding-alias": strings.Replace(string(raw), `"RunID"`, `"runID"`, 1), "oversize": strings.Repeat(" ", 65537)}
	for name, s := range cases {
		t.Run(name, func(t *testing.T) {
			_, e := censusParseReading(strings.NewReader(s))
			if (e == nil) != (name == "valid") {
				t.Fatal("P1 strict request", e)
			}
		})
	}
}
func TestRecordReadingAdmissionBeforeReads(t *testing.T) {
	for _, name := range []string{"schema", "status", "role", "binding", "packet-binding", "packet-hash", "task", "duplicate-member", "duplicate-section", "section", "null-member", "missing-members", "limit", "review-index", "review-attempt", "review-empty-attempt"} {
		t.Run(name, func(t *testing.T) {
			review := strings.HasPrefix(name, "review")
			f, q, store, parent := readingTestFixture(t, review)
			switch name {
			case "schema":
				old := consumerNative(t, sc.RetainedWorkspaceEvidenceVersionV3)
				f.packet = old.packet
				f.work.Records[0].Binding = old.packet.Binding
				q.Binding = old.packet.Binding
			case "status":
				f.work.Task.Status = "EXPIRED"
			case "role":
				f.work.Task.Role = "reviewer"
			case "binding":
				q.Binding.Bytes++
			case "packet-binding":
				f.packet.Binding.Index++
			case "packet-hash":
				f.packet.Evidence[0] = '['
			case "task":
				q.TaskID = "wrong"
			case "duplicate-member":
				q.Members = []string{"root", "root"}
			case "duplicate-section":
				q.Sections = []censusReadingSelection{{"facets", "-"}, {"facets", "-"}}
			case "section":
				q.Sections = []censusReadingSelection{{"root", "-"}}
			case "null-member":
				q.Members = []string{""}
			case "missing-members":
				q.Members = nil
			case "limit":
				q.MaxFiles = 0
			case "review-index":
				q.Binding.Index = 1
			case "review-attempt":
				f.work.Task.DescriptionCandidate.AuthorTask = "wrong"
			case "review-empty-attempt":
				f.work.Task.DescriptionCandidate.ID = ""
				f.work.Task.DescriptionCandidate.AuthorTask = ""
			}
			if _, e := readingRun(t, f, q, store, parent); e == nil {
				t.Fatal("P1 admitted invalid request")
			}
			if f.reads != 0 || f.artifactReads != 0 {
				t.Fatal("P1 spent before admission")
			}
			readingNoCompletion(t, parent)
		})
	}
}
func TestRecordReadingFaultGuards(t *testing.T) {
	for _, name := range []string{"page-identity", "page-offset", "page-original", "page-data", "read-error", "accounting-error", "candidate-data", "candidate-task", "descriptor-attempt", "stale-before-write", "stale-after-write", "stale-after-marker"} {
		t.Run(name, func(t *testing.T) {
			f, q, store, parent := readingTestFixture(t, strings.HasPrefix(name, "candidate") || strings.HasPrefix(name, "descriptor"))
			switch name {
			case "page-identity":
				f.pageHook = func(p *ai.RecordReferencePage) { p.TaskID = "wrong" }
			case "page-offset":
				f.pageHook = func(p *ai.RecordReferencePage) { p.Offset++ }
			case "page-original":
				f.pageHook = func(p *ai.RecordReferencePage) { p.Original.ID = "wrong" }
			case "page-data":
				f.pageHook = func(p *ai.RecordReferencePage) { p.Data = append([]byte(nil), p.Data...); p.Data[0] = '[' }
			case "read-error":
				f.readErr = errors.New("synthetic accounting STOP")
			case "accounting-error":
				f.pageErr = errors.New("synthetic reservation failed despite page bytes")
			case "candidate-data":
				f.artifactHook = func(p *sc.DurableDescribePageV1) {
					if p.ArtifactID == "candidate" {
						p.Data = append([]byte(nil), p.Data...)
						p.Data[0] = '['
					}
				}
			case "candidate-task":
				f.artifactHook = func(p *sc.DurableDescribePageV1) {
					if p.ArtifactID == "candidate" {
						p.TaskID = "wrong"
					}
				}
			case "descriptor-attempt":
				var c ai.DescriptionCandidate
				_ = json.Unmarshal(f.descriptor, &c)
				c.ID = "other-attempt"
				f.descriptor, _ = json.Marshal(c)
				f.work.Task.InputSHA256 = censusReadingDigest(f.descriptor)
				f.work.Task.Artifacts[0].Bytes = len(f.descriptor)
				f.current = f.work.Task
			case "stale-before-write", "stale-after-write", "stale-after-marker":
				at := 1
				if name == "stale-after-write" {
					at = 2
				}
				if name == "stale-after-marker" {
					at = 3
				}
				f.taskHook = func(n int) {
					if n == at {
						f.current.Prompt = "changed"
					}
				}
			}
			if _, e := readingRun(t, f, q, store, parent); e == nil {
				t.Fatal("P2/P3/P4 invalid delivery accepted")
			}
			readingNoCompletion(t, parent)
		})
	}
}
func TestRecordReadingLimitsAndFilesystem(t *testing.T) {
	for _, name := range []string{"total", "files", "metadata", "alias", "relative", "parent-public", "store-overlap", "workspace-overlap", "missing-parent", "write-failure"} {
		t.Run(name, func(t *testing.T) {
			f, q, store, parent := readingTestFixture(t, false)
			switch name {
			case "total":
				q.MaxTotalBytes = 1
			case "files":
				q.MaxFiles = 1
			case "metadata":
				q.MaxFileBytes = 512
			case "alias":
				alias := filepath.Join(filepath.Dir(parent), "alias")
				if e := os.Symlink(parent, alias); e != nil {
					t.Fatal(e)
				}
				parent = alias
			case "relative":
				parent = "relative"
			case "parent-public":
				if e := os.Chmod(parent, 0755); e != nil {
					t.Fatal(e)
				}
			case "store-overlap":
				parent = store
			case "workspace-overlap":
				root, e := censusReadingParent(parent, store, "file://"+parent)
				if e == nil {
					root.Close()
					t.Fatal("P5 workspace overlap")
				}
				return
			case "missing-parent":
				parent = filepath.Join(parent, "missing")
			case "write-failure":
				f.taskHook = func(n int) {
					if n == 1 {
						_ = os.Remove(parent)
					}
				}
			}
			if _, e := readingRun(t, f, q, store, parent); e == nil {
				t.Fatal("P5 invalid materialization accepted")
			}
			readingNoCompletion(t, parent)
		})
	}
}
func TestRecordReadingCancellationAndCounters(t *testing.T) {
	f, q, store, parent := readingTestFixture(t, false)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e := censusRecordReading(ctx, f, store, parent, q.Binding.RunID, 0, q); !errors.Is(e, context.Canceled) || f.reads != 0 {
		t.Fatal("P4 cancellation", e)
	}
	f.taskHook = func(n int) {
		f.current.Used++
		f.current.Work++
		f.current.Packets++
		f.current.RequiredInputNextOffset++
	}
	if _, e := readingRun(t, f, q, store, parent); e != nil {
		t.Fatal("P4 accounting may advance", e)
	}
}
func TestRecordReadingUTF8AndLines(t *testing.T) {
	q := censusReadingRequest{MaxFileBytes: 13, MaxFileLines: 2}
	raw := []byte("αβ\x00\x1b\t\n🙂longlonglongline\n\n尾\nlast")
	parts, e := censusReadingSplit(raw, q)
	if e != nil {
		t.Fatal(e)
	}
	var joined []byte
	for _, p := range parts {
		if !utf8.Valid(p) || len(p) > q.MaxFileBytes || censusReadingLines(p) > q.MaxFileLines {
			t.Fatal("P5 split bound")
		}
		joined = append(joined, p...)
	}
	if !bytes.Equal(raw, joined) {
		t.Fatal("P5 exact concatenation")
	}
	empty, e := censusReadingSplit(nil, q)
	if e != nil || len(empty) != 1 || len(empty[0]) != 0 {
		t.Fatal("P5 empty representation")
	}
}
func TestRecordReadingMultichunkAndCancellation(t *testing.T) {
	body := strings.Repeat("αβ\x00\x1b\t🙂line\n", 4000)
	f, q, store, parent := readingTestFixture(t, false, body)
	q.Members = []string{"root"}
	q.MaxFileLines = 100
	r, e := readingRun(t, f, q, store, parent)
	if e != nil {
		t.Fatal(e)
	}
	m, got := readingContents(t, r)
	if string(got["root:root"]) != body || string(got["member:root"]) != body || m.BackingReadCalls < 2 || m.BackingReadCalls != f.reads {
		t.Fatal("P2/P5 full single multi-chunk pass")
	}
	for _, s := range m.Sections {
		for _, p := range s.Parts {
			if p.Lines > q.MaxFileLines || p.Bytes > q.MaxFileBytes {
				t.Fatal("P5 materialized limits")
			}
		}
	}
	for _, at := range []int{0, 2} {
		f, q, store, parent = readingTestFixture(t, false)
		ctx, cancel := context.WithCancel(context.Background())
		if at == 0 {
			f.pageHook = func(*ai.RecordReferencePage) { cancel() }
		} else {
			f.taskHook = func(n int) {
				if n == at {
					cancel()
				}
			}
		}
		_, e = censusRecordReading(ctx, f, store, parent, q.Binding.RunID, 0, q)
		cancel()
		if e == nil {
			t.Fatal("P4 mid-delivery cancellation")
		}
		readingNoCompletion(t, parent)
	}
}

func TestRecordReadingDefaultDispatch(t *testing.T) {
	f, q, store, parent := readingTestFixture(t, false)
	args := []string{"record-packet", q.Binding.RunID, "0"}
	value, err := censusRecordPacketDelivery(context.Background(), f, store, args, strings.NewReader("invalid ignored stdin"))
	if err == nil || value != nil || f.reads != 0 {
		t.Fatal("P6 missing destination must refuse without raw fallback or spending")
	}
	raw, _ := json.Marshal(map[string]any{"TaskID": q.TaskID, "Binding": q.Binding, "Members": q.Members})
	value, err = censusRecordPacketDelivery(context.Background(), f, store, append(args, "--reading-dir", parent), bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := value.(censusReadingReceipt); !ok {
		t.Fatal("P6 reading dispatch")
	}
	before := f.reads
	for _, extra := range [][]string{{"--reading-dir"}, {"--reading-dir=alias"}, {"--reading-dir", parent, "--reading-dir", parent}} {
		if _, err = censusRecordPacketDelivery(context.Background(), f, store, append(append([]string{}, args...), extra...), bytes.NewReader(raw)); err == nil {
			t.Fatal("P1 invalid CLI shape")
		}
	}
	if f.reads != before {
		t.Fatal("P1 invalid CLI spent reads")
	}
}

func TestRecordReadingDefaultAdvertisements(t *testing.T) {
	for _, review := range []bool{false, true} {
		f, q, store, _ := readingTestFixture(t, review)
		task := censusOwnerTask(f.work.Task, store)
		argv := task.Contract.Operations["record_packet"]
		if !strings.Contains(strings.Join(argv, " "), "--reading-dir PRIVATE_PARENT") || !strings.Contains(task.Contract.Rules, "ReadingRequest on stdin") || !strings.Contains(task.Contract.Rules, "spends native reads") {
			t.Fatal("P7 default task route missing request/filesystem contract")
		}
		r := censusAdvertiseReadingRecord(f.work.Task, f.work.Records[0])
		if !strings.Contains(strings.Join(r.Operations["record_packet"], " "), "--reading-dir PRIVATE_PARENT") {
			t.Fatal("P7 default record route")
		}
		a, e := censusAssignRecord(f.work.Task, f.work.Records[0], f.packet)
		if e != nil || a.Assignment.Operations["record_packet"] == nil || a.Assignment.Operations["record_reading"] != nil {
			t.Fatal("P7 one default assignment route", e)
		}
		if !review {
			f.work.Task.Contract.RetainedDescribeContract = ""
			if censusAdvertiseReadingRecord(f.work.Task, r).Operations["record_packet"] != nil || censusAdvertiseReading(f.work.Task).Contract.Operations["record_packet"] != nil {
				t.Fatal("P7 unsupported author schema advertised")
			}
		}
		_ = q
	}
}

func TestRecordReadingReviewerAdvertisements(t *testing.T) {
	for _, surface := range []string{"owner-task", "publication-task", "work", "review-instructions"} {
		t.Run(surface, func(t *testing.T) {
			f, q, store, parent := readingTestFixture(t, true)
			if f.work.Task.Contract.RetainedDescribeContract != "" {
				t.Fatal("R1 reviewer fixture carries author marker")
			}
			// Non-cursor candidate index must survive every presentation path.
			r := f.work.Records[0]
			r.Index = 3
			r.Binding.Index = 3
			q.Binding = r.Binding
			f.packet.Binding = r.Binding
			f.work.Records = make([]ai.RecordWork, 4)
			f.work.Records[3] = r
			c := *f.work.Task.DescriptionCandidate
			c.Binding = r.Binding
			f.work.Task.DescriptionCandidate = &c
			f.descriptor, _ = json.Marshal(c)
			f.work.Task.InputSHA256 = censusReadingDigest(f.descriptor)
			f.work.Task.Artifacts[0].Bytes = len(f.descriptor)
			f.current = f.work.Task
			want := []string{"lsp-trace", "census", "durable", "record-packet", q.Binding.RunID, "3", "--reading-dir", "PRIVATE_PARENT"}
			var got []string
			switch surface {
			case "owner-task":
				got = censusOwnerTask(f.current, store).Contract.Operations["record_packet"]
				want = censusPinOperation(want, "--store", store)
			case "publication-task":
				root := filepath.Dir(store)
				got = censusTaskStoreContext(f.current, root).Contract.Operations["record_packet"]
				want = censusPinOperation(want, "--publication-root", root)
			case "work":
				got = censusAdvertiseReadingRecord(f.current, r).Operations["record_packet"]
			case "review-instructions":
				receipt, e := readingRun(t, f, q, store, parent)
				if e != nil {
					t.Fatal(e)
				}
				_, sections := readingContents(t, receipt)
				var instructions struct{ Task ai.DurableTask }
				if e = json.Unmarshal(sections["review-instructions:"], &instructions); e != nil {
					t.Fatal(e)
				}
				if instructions.Task.Contract.RetainedDescribeContract != "" {
					t.Fatal("R1 reviewer was given author marker")
				}
				got = instructions.Task.Contract.Operations["record_packet"]
				want = censusPinOperation(want, "--store", store)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("R1 exact marker-free reviewer advertisement: got %v want %v", got, want)
			}
		})
	}
}

func TestRecordReadingReviewerAdvertisementRefusals(t *testing.T) {
	for _, name := range []string{"mode", "status", "phase", "role", "actor", "task", "candidate", "version", "id", "author-task", "raw", "description", "binding-version", "binding-run", "binding-index", "binding-hash", "binding-bytes", "binding-lead"} {
		t.Run(name, func(t *testing.T) {
			f, _, store, _ := readingTestFixture(t, true)
			task := f.current
			c := task.DescriptionCandidate
			switch name {
			case "mode":
				task.DescriptionReview = "unsupported"
			case "status":
				task.Status = "EXPIRED"
			case "phase":
				task.Phase = "Reviewer"
			case "role":
				task.Role = "interpreter"
			case "actor":
				task.Actor = ""
			case "task":
				task.TaskID = ""
			case "candidate":
				task.DescriptionCandidate = nil
			case "version":
				c.Version = "unsupported"
			case "id":
				c.ID = "invalid"
				c.AuthorTask = "invalid"
			case "author-task":
				c.AuthorTask = strings.Repeat("e", 64)
			case "raw":
				c.Raw.Bytes = 0
			case "description":
				c.Description.ID = "invalid"
			case "binding-version":
				c.Binding.Version = "unsupported"
			case "binding-run":
				c.Binding.RunID = strings.Repeat("f", 64)
			case "binding-index":
				c.Binding.Index = -1
			case "binding-hash":
				c.Binding.SHA256 = "invalid"
			case "binding-bytes":
				c.Binding.Bytes = 0
			case "binding-lead":
				c.Binding.LeadID = ""
			}
			if censusOwnerTask(task, store).Contract.Operations["record_packet"] != nil || censusTaskStoreContext(task, filepath.Dir(store)).Contract.Operations["record_packet"] != nil || censusAdvertiseReadingRecord(task, f.work.Records[0]).Operations["record_packet"] != nil {
				t.Fatal("R2 invalid reviewer advertised")
			}
		})
	}
	for _, name := range []string{"record-binding", "record-run", "record-index", "record-lead", "record-status"} {
		t.Run(name, func(t *testing.T) {
			f, _, _, _ := readingTestFixture(t, true)
			r := f.work.Records[0]
			switch name {
			case "record-binding":
				r.Binding.Index++
			case "record-run":
				r.Binding.RunID = strings.Repeat("f", 64)
			case "record-index":
				r.Index++
			case "record-lead":
				r.LeadID = "other"
			case "record-status":
				r.Status = "PENDING"
			}
			if censusAdvertiseReading(f.current).Contract.Operations["record_packet"] == nil {
				t.Fatal("R1 valid task lost because unrelated record exists")
			}
			if censusAdvertiseReadingRecord(f.current, r).Operations["record_packet"] != nil || censusReadingEligible(f.current, r, r.Binding) {
				t.Fatal("R2 wrong record advertised or eligible")
			}
		})
	}
}

func TestRecordReadingMissingInputsBeforeStore(t *testing.T) {
	base, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	store := filepath.Join(base, "must-not-create-store")
	for _, extra := range [][]string{nil, {"--reading-dir", base}} {
		var out, diag bytes.Buffer
		args := append([]string{"record-packet", strings.Repeat("b", 64), "0"}, extra...)
		args = append(args, "--store", store)
		if runCensusDurable(args, strings.NewReader(""), &out, &diag) == 0 || out.Len() != 0 || !strings.Contains(diag.String(), "requires RUN INDEX") {
			t.Fatal("P6 missing input must clearly fail", diag.String())
		}
		if _, e := os.Stat(store); !errors.Is(e, os.ErrNotExist) {
			t.Fatal("P6 missing input opened store", e)
		}
	}
}

func TestRecordReadingTaskStability(t *testing.T) {
	f, _, _, _ := readingTestFixture(t, true)
	baseline := f.current
	for _, name := range []string{"run", "task", "phase", "status", "role", "actor", "input", "deadline", "prompt", "contract", "candidate"} {
		t.Run(name, func(t *testing.T) {
			v := baseline
			switch name {
			case "run":
				v.RunID = "x"
			case "task":
				v.TaskID = "x"
			case "phase":
				v.Phase = "x"
			case "status":
				v.Status = "x"
			case "role":
				v.Role = "x"
			case "actor":
				v.Actor = "x"
			case "input":
				v.InputSHA256 = "x"
			case "deadline":
				v.DeadlineUnixNano++
			case "prompt":
				v.Prompt = "x"
			case "contract":
				v.Contract.Rules = "x"
			case "candidate":
				c := *v.DescriptionCandidate
				c.ID = "x"
				v.DescriptionCandidate = &c
			}
			if censusReadingStable(baseline, v) {
				t.Fatal("P4 unstable accepted")
			}
		})
	}
}
