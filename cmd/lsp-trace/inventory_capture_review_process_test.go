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

// Each leaf is independently runnable under a five-minute test timeout. The
// supplied ordinary executable is the qualification target; re-exec is retained
// for normal test-suite use. Distinct actor labels are a procedural control, NOT
// proof of autonomous independent execution or semantic judgment.
func TestCaptureInventoryReviewProcesses(t *testing.T) {
	for _, mode := range []string{"community", "subject"} {
		for _, decision := range []string{"approve", "reject"} {
			t.Run(mode+"/"+decision, func(t *testing.T) {
				testCaptureInventoryReviewProcess(t, mode == "subject", decision == "approve")
			})
		}
	}
}

func testCaptureInventoryReviewProcess(t *testing.T, subject, approve bool) {
	t.Helper()
	cd, ref, workspace, manifest := projectionFixture(t, projectionOptions{noUnits: subject})
	fixtureConfig(t, "artifact_store = "+strconv.Quote(cd.Artifacts.Path())+"\n")
	binary := os.Getenv("CAPTURE_INVENTORY_BINARY")
	var prefix []string
	if binary == "" {
		var err error
		binary, err = os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		prefix = []string{"-test.run=^TestCaptureInventoryCLIChild$", "--"}
	}
	logdir := os.Getenv("CAPTURE_INVENTORY_LOG_DIR")
	if logdir != "" {
		logdir = filepath.Join(logdir, strings.ReplaceAll(t.Name(), "/", "-"))
		if err := os.MkdirAll(logdir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	sum := func(raw []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(raw)) }
	readFile := func(path string) []byte {
		t.Helper()
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	retain := func(name string, raw []byte) {
		t.Helper()
		if logdir != "" {
			if err := os.WriteFile(filepath.Join(logdir, name), raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	binaryBefore := sum(readFile(binary))
	t.Logf("binary=%s before=%s ordinary=%t", binary, binaryBefore, len(prefix) == 0)
	defer func() {
		after := sum(readFile(binary))
		if after != binaryBefore {
			t.Error("candidate binary changed")
		}
		raw, _ := json.MarshalIndent(map[string]string{"binary": binary, "before": binaryBefore, "after": after}, "", "  ")
		retain("binary.json", raw)
	}()
	sequence := 0
	lastStderr, lastExit := "", -1
	command := func(ok bool, args ...string) []byte {
		t.Helper()
		sequence++
		cmd := exec.Command(binary, append(append([]string{}, prefix...), args...)...)
		cmd.Env = append(os.Environ(), "CAPTURE_INVENTORY_CHILD=1")
		var out, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &stderr
		err := cmd.Run()
		lastStderr, lastExit = stderr.String(), -1
		if cmd.ProcessState != nil {
			lastExit = cmd.ProcessState.ExitCode()
		}
		raw, _ := json.MarshalIndent(struct {
			Argv                  []string
			Stdout, Stderr, Error string
			ExpectedSuccess       bool
		}{cmd.Args, out.String(), stderr.String(), fmt.Sprint(err), ok}, "", "  ")
		retain(fmt.Sprintf("cli-%02d.json", sequence), raw)
		if ok && err != nil || !ok && err == nil {
			t.Fatalf("command %v: %v\n%s\n%s", cmd.Args, err, stderr.String(), out.String())
		}
		if !ok && stderr.Len() == 0 {
			t.Fatalf("refusal lacked diagnostic: %v\n%s", args, out.String())
		}
		return out.Bytes()
	}
	decode := func(raw []byte, out any) {
		t.Helper()
		if err := json.Unmarshal(raw, out); err != nil {
			t.Fatalf("decode: %v\n%s", err, raw)
		}
	}
	dir := filepath.Join(t.TempDir(), "inventory")
	start := []string{"inventory", "start", filepath.Dir(manifest), dir}
	// Independent test oracle: fixture-defined names, files and extents bind
	// subject IDs before consuming any delivered packet body or body metadata.
	projection, err := structure.DeriveCapture(context.Background(), ref, cd, structure.CaptureRequest{})
	if err != nil {
		t.Fatal(err)
	}
	expectedByMember := map[string][]byte{}
	fixtureSymbols := map[string]struct {
		file string
		line int
		text string
	}{
		"a": {"x.go", 1, "func a() {}"}, "b": {"x.go", 2, "func b() {}"},
		"c": {"x.go", 3, "func c() {}"}, "extra": {"x.go", 4, "func extra() {}"},
		"e": {"y.go", 1, "func e() {}"}, "f": {"y.go", 2, "func f() {}"},
		"g": {"y.go", 3, "func g() {}"},
	}
	for _, occurrence := range projection.Occurrences {
		s := occurrence.Symbol
		if !s.Readable {
			continue
		}
		known, ok := fixtureSymbols[s.Name]
		if !ok || s.Range == nil || s.URI != fileuri.FromPath(filepath.Join(workspace, known.file)) || int(s.Range.Start.Line) != known.line || int(s.Range.End.Line) != known.line || s.Range.Start.Character != 0 || int(s.Range.End.Character) != len(known.text) {
			t.Fatalf("unexpected fixture occurrence extent: %+v", s)
		}
		expectedByMember[s.Subject] = []byte(known.text)
	}
	if subject {
		token := ""
		for _, occurrence := range projection.Occurrences {
			if occurrence.Symbol.Name == "a" && occurrence.SelectedFile && occurrence.Symbol.Readable {
				token = occurrence.Symbol.Occurrence
				break
			}
		}
		if token == "" {
			t.Fatal("fixture lacks selected subject")
		}
		start = append(start, "--subject", token)
	}
	var started inv.View
	decode(command(true, start...), &started)
	if started.Status != "ready" {
		t.Fatal("capture start not ready", started.Status, started.Failure)
	}
	snapshot := filepath.Join(dir, "inventory.json")
	readView := func(selection inv.Selection) inv.View {
		t.Helper()
		q, err := json.Marshal(selection)
		if err != nil {
			t.Fatal(err)
		}
		var v inv.View
		decode(command(true, "inventory", "read", dir, string(q)), &v)
		return v
	}
	var author inventoryWorkResult
	decode(command(true, "inventory", "read", dir, "--worker", "author-a", "--request", "describe", "--size", "1000"), &author)
	if author.Assignment == nil || author.View == nil || author.View.Packet == nil || author.Assignment.Task.Kind != "describe" {
		t.Fatal("missing author assignment")
	}
	task := author.Assignment.Task
	// Valid, intentionally large exact JSON (including Unicode and trailing
	// whitespace) forces native candidate fragmentation without changing schema.
	description := []byte(`{"verdict":"COMPLETE","target_role":"Controlled capture","consumer_need":{"status":"UNRESOLVED","value":""},"provided_behavior":{"value":"Controlled source behavior","consumer_relative":false},"boundary_contribution":"Controlled boundary","limitations":["Protocol fixture, not semantic acceptance","` + strings.Repeat("unread global context λ; ", 900) + `"]}` + "\n ")
	descriptionFile := filepath.Join(t.TempDir(), "description.json")
	if err := os.WriteFile(descriptionFile, description, 0600); err != nil {
		t.Fatal(err)
	}
	retain("description.json", description)
	var submitted inventorySubmissionResult
	decode(command(true, "inventory", "respond", dir, string(started.Run), string(task.ID), fmt.Sprint(task.Revision), "author-a", "describe", descriptionFile, "--assignment", author.Assignment.ID), &submitted)
	if !submitted.Accepted || submitted.Receipt.Duplicate || submitted.Receipt.Current == nil {
		t.Fatal("description not newly accepted", submitted)
	}
	pending := *submitted.Receipt.Current
	if !pending.Pending || pending.CandidateID == "" || pending.ReviewedRevision != 0 || pending.Task.Kind != "review" || pending.Task.Revision != 1 || pending.Evidence != task.Evidence {
		t.Fatal("description must be pending, not approved", pending)
	}
	retain("pending-snapshot.json", readFile(snapshot))
	target, err := json.Marshal(pending.Task)
	if err != nil {
		t.Fatal(err)
	}
	claim := func(worker, request string, size string) []string {
		return []string{"inventory", "read", dir, "--worker", worker, "--request", request, "--task", string(target), "--size", size}
	}
	selfArgs := claim("author-a", "self-review", "2")
	var self inventoryWorkResult
	decode(command(true, selfArgs...), &self)
	if self.Disposition != "blocked" || self.Assignment != nil || self.View != nil {
		t.Fatal("author self-review not blocked", self)
	}
	blockedSnapshot := readFile(snapshot)
	if err := captureReviewBlockedRecord(blockedSnapshot, pending.Task); err != nil {
		t.Fatal(err)
	}
	retain("blocked-self-review-snapshot.json", blockedSnapshot)
	var blockedAgain inventoryWorkResult
	decode(command(true, selfArgs...), &blockedAgain)
	if !reflect.DeepEqual(self, blockedAgain) || !bytes.Equal(blockedSnapshot, readFile(snapshot)) {
		t.Fatal("blocked claim was not durable exact replay")
	}
	reviewArgs := claim("reviewer-b", "review", "2")
	var review inventoryWorkResult
	decode(command(true, reviewArgs...), &review)
	assertReview := func(w inventoryWorkResult) {
		t.Helper()
		if w.Assignment == nil || w.Assignment.Task != pending.Task || w.Assignment.Worker != "reviewer-b" || w.View == nil || w.View.Packet == nil || w.View.Packet.Candidate == nil || w.Selection == nil || w.Selection.Packet == nil {
			t.Fatal("missing exact reviewer claim", w)
		}
		c := w.View.Packet.Candidate
		if c.ID != pending.CandidateID || c.Revision != 1 || c.Author != "author-a" || c.SHA256 != sum(description) || c.Bytes != len(description) {
			t.Fatal("candidate binding changed", c)
		}
	}
	assertReview(review)
	if review.View.Page == nil || review.View.Page.Next == "" {
		t.Fatal("large candidate did not require continuation")
	}
	parts := append([]inv.PacketPart(nil), review.View.Packet.Parts...)
	selection := *review.Selection
	packetRequest := *selection.Packet
	selection.Packet = &packetRequest
	page := review.View.Page
	for page.Next != "" {
		selection.Packet.Page = inv.PageRequest{Size: 1000, After: page.Next}
		v := readView(selection)
		if v.Packet == nil || v.Page == nil || v.Page.Revision != page.Revision || !reflect.DeepEqual(v.Packet.Candidate, review.View.Packet.Candidate) {
			t.Fatal("continuation changed packet identity")
		}
		parts = append(parts, v.Packet.Parts...)
		page = v.Page
	}
	var candidate []byte
	fragments := 0
	expectedSources := map[string][]byte{}
	if !reflect.DeepEqual(author.View.Packet.Members, review.View.Packet.Members) {
		t.Fatal("review selected membership changed")
	}
	for _, member := range author.View.Packet.Members {
		body, ok := expectedByMember[member]
		if !ok {
			t.Fatal("selected member lacks independent fixture extent", member)
		}
		expectedSources[member] = body
	}
	for _, part := range parts {
		switch part.Section {
		case "candidate":
			if part.Offset != len(candidate) || part.Total != len(description) || part.SHA256 != sum(description) {
				t.Fatal("candidate fragment offset/digest/length changed", part.Offset, part.Total, part.SHA256)
			}
			candidate = append(candidate, part.Content...)
			fragments++
		}
	}
	if fragments < 2 || !bytes.Equal(candidate, readFile(descriptionFile)) || len(parts) != page.Total {
		t.Fatal("incomplete exact native candidate/page reconstruction", fragments, len(parts), page.Total)
	}
	sourceBodies, err := captureReviewSources(parts, expectedSources)
	if err != nil {
		t.Fatal(err)
	}
	coverage := fmt.Sprintf("Read complete candidate (%d bytes, %d fragments) and %d native packet parts including %d member bodies. Global capture evidence, unrelated communities and other source context were not selected. Controlled protocol check, not semantic acceptance or proof of independent execution.", len(candidate), fragments, len(parts), len(sourceBodies))
	t.Log(coverage)
	retain("reading-scope.txt", []byte(coverage))
	// Test-control snapshot access is an assertion oracle, never worker evidence.
	refuse := func(label string, args []string) {
		t.Helper()
		before := readFile(snapshot)
		raw := command(false, args...)
		want := "inventory: submission failed: " + inv.ErrStale.Error()
		switch label {
		case "candidate":
			want = "inventory: submission failed: " + inv.ErrInvalid.Error()
		case "required Git blob missing after native reading":
			want = inv.ErrInvalid.Error() + ": structure capture: result differs from fresh exact-reference projection"
			if subject {
				want = inv.ErrInvalid.Error() + ": structure capture: explicit occurrence requires a readable selected-source shared subject"
			}
		case "rejected candidate is not reviewed":
			want = inv.ErrInvalid.Error()
		}
		if err := captureReviewRefusal(lastExit, lastStderr, want); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		var ack inventorySubmissionResult
		if len(raw) != 0 {
			decode(raw, &ack)
			if ack.Accepted {
				t.Fatal(label, "refused command reported acceptance")
			}
		}
		if !bytes.Equal(before, readFile(snapshot)) {
			t.Fatal(label, "refused decision changed durable snapshot")
		}
		t.Logf("refused %s; unchanged snapshot %s", label, sum(before))
	}
	reason := "Controlled review: " + coverage + "\n"
	reasonFile := filepath.Join(t.TempDir(), "reason.txt")
	if err := os.WriteFile(reasonFile, []byte(reason), 0600); err != nil {
		t.Fatal(err)
	}
	retain("reason.txt", []byte(reason))
	verb := "revise"
	if approve {
		verb = "approve"
	}
	respond := func(assignment string) []string {
		return []string{"inventory", "respond", dir, string(started.Run), string(pending.Task.ID), fmt.Sprint(pending.Task.Revision), "reviewer-b", verb, pending.CandidateID, reasonFile, "--assignment", assignment}
	}
	for _, fault := range []struct {
		name, value string
		index       int
	}{{"candidate", "wrong-candidate", 8}, {"revision", "2", 5}, {"actor", "wrong-actor", 6}} {
		args := respond(review.Assignment.ID)
		args[fault.index] = fault.value
		refuse(fault.name, args)
	}
	oldAssignment := review.Assignment.ID
	command(true, "inventory", "release", dir, string(started.Run), oldAssignment, "reviewer-b")
	refuse("released assignment", respond(oldAssignment))
	reviewArgs = claim("reviewer-b", "replacement-review", "2")
	decode(command(true, reviewArgs...), &review)
	assertReview(review)
	if review.Assignment.ID == oldAssignment {
		t.Fatal("replacement reused released fence")
	}
	refuse("replaced assignment", respond(oldAssignment))
	stillPending := readView(inv.Selection{Index: &inv.PageRequest{Size: 1000}})
	for _, entry := range stillPending.Index {
		if entry.Evidence == pending.Evidence && entry != pending {
			t.Fatal("refusals changed pending record", entry)
		}
	}
	// Hide only the required fixture blob, after the reviewer read it. No
	// workspace or engineering-repository deletion and no source fallback.
	git := exec.Command("git", "-C", workspace, "rev-parse", "HEAD:x.go")
	git.Env = capturegit.Environment()
	blobID, err := git.Output()
	if err != nil {
		t.Fatal(err)
	}
	blob := strings.TrimSpace(string(blobID))
	if len(blob) < 3 {
		t.Fatal("invalid fixture blob identity")
	}
	blobPath := filepath.Join(workspace, ".git", "objects", blob[:2], blob[2:])
	originalBlob := readFile(blobPath)
	hidden := blobPath + "-slice07-hidden"
	if err := os.Rename(blobPath, hidden); err != nil {
		t.Fatal(err)
	}
	restore := func() {
		t.Helper()
		if hidden != "" {
			if err := os.Rename(hidden, blobPath); err != nil {
				t.Fatal(err)
			}
			hidden = ""
		}
	}
	defer restore()
	faultArgs := respond(review.Assignment.ID)
	faultArgs[7] = "approve" // Both fixtures test that source failure cannot approve.
	refuse("required Git blob missing after native reading", faultArgs)
	restore()
	if !bytes.Equal(originalBlob, readFile(blobPath)) {
		t.Fatal("restored fixture blob bytes changed")
	}
	args := respond(review.Assignment.ID)
	command(true, args...) // Consumer deliberately withholds/parses no first ack.
	acceptedSnapshot := readFile(snapshot)
	var ack inventorySubmissionResult
	decode(command(true, args...), &ack)
	if !ack.Accepted || !ack.Receipt.Duplicate || ack.Receipt.Assignment != review.Assignment.ID || ack.Receipt.Task != pending.Task.ID || ack.Receipt.Revision != 1 || ack.Receipt.Current == nil || !bytes.Equal(acceptedSnapshot, readFile(snapshot)) {
		t.Fatal("exact review retry did not recover durable acceptance", ack)
	}
	changedReason := filepath.Join(t.TempDir(), "changed-reason.txt")
	if err := os.WriteFile(changedReason, []byte(reason+"changed"), 0600); err != nil {
		t.Fatal(err)
	}
	conflict := append([]string(nil), args...)
	conflict[9] = changedReason
	refuse("changed reason retry", conflict)
	conflict = append([]string(nil), args...)
	conflict[7] = "approve"
	if approve {
		conflict[7] = "revise"
	}
	refuse("changed decision retry", conflict)
	var completed inventoryWorkResult
	decode(command(true, reviewArgs...), &completed)
	if completed.Disposition != "completed" || completed.Assignment == nil || completed.Assignment.ID != review.Assignment.ID || completed.View != nil || completed.Selection != nil {
		t.Fatal("fresh process did not replay completed review", completed)
	}
	index := readView(inv.Selection{Index: &inv.PageRequest{Size: 1000}})
	found := false
	for _, entry := range index.Index {
		if entry.Evidence != pending.Evidence {
			continue
		}
		found = true
		if entry.Task.Kind != "describe" || entry.Task.Revision != 2 || entry.CandidateID != "" || entry.Pending == approve || entry.ReviewedRevision != map[bool]inv.Revision{true: 1, false: 0}[approve] || entry != *ack.Receipt.Current {
			t.Fatal("fresh index disposition differs", entry, ack.Receipt.Current)
		}
	}
	if !found {
		t.Fatal("fresh index lost reviewed evidence")
	}
	if approve {
		v := readView(inv.Selection{Reviewed: &inv.ReviewedRequest{Evidence: pending.Evidence, Candidate: pending.CandidateID, Revision: 1}})
		r := v.Reviewed
		if r == nil || r.Evidence != pending.Evidence || r.Candidate != pending.CandidateID || r.Revision != 1 || r.Bytes != len(description) || r.SHA256 != sum(description) || !bytes.Equal(r.Description, description) || r.Pending {
			t.Fatal("fresh exact Reviewed selector changed original candidate", r)
		}
		v = readView(inv.Selection{Rejection: &pending.Evidence})
		if v.Rejection != nil {
			t.Fatal("approval created rejection")
		}
	} else {
		v := readView(inv.Selection{Rejection: &pending.Evidence})
		r := v.Rejection
		if r == nil || r.Candidate.ID != pending.CandidateID || r.Candidate.Revision != 1 || r.Candidate.Author != "author-a" || !bytes.Equal(r.Candidate.Description, description) || r.Feedback != (inv.Decision{Candidate: pending.CandidateID, Approve: false, Reason: reason}) {
			t.Fatal("fresh rejection lost exact candidate or reason", r)
		}
		q, _ := json.Marshal(inv.Selection{Reviewed: &inv.ReviewedRequest{Evidence: pending.Evidence, Candidate: pending.CandidateID, Revision: 1}})
		refuse("rejected candidate is not reviewed", []string{"inventory", "read", dir, string(q)})
	}
	retain("final-snapshot.json", readFile(snapshot))
}

// These are test-control oracles, not production readers or worker fallback.
func captureReviewSources(parts []inv.PacketPart, expected map[string][]byte) (map[string][]byte, error) {
	type metadata struct {
		total  int
		digest string
	}
	meta := map[string]metadata{}
	bodies := map[string][]byte{}
	for _, part := range parts {
		if part.Section != "member" {
			continue
		}
		if _, ok := expected[part.MemberID]; !ok {
			return nil, fmt.Errorf("unexpected source member %q", part.MemberID)
		}
		current := metadata{part.Total, part.SHA256}
		if first, ok := meta[part.MemberID]; ok && first != current {
			return nil, fmt.Errorf("unstable source metadata for %s", part.MemberID)
		}
		meta[part.MemberID] = current
		if part.Offset != len(bodies[part.MemberID]) {
			return nil, fmt.Errorf("source offset for %s", part.MemberID)
		}
		bodies[part.MemberID] = append(bodies[part.MemberID], part.Content...)
	}
	if len(expected) == 0 {
		return nil, fmt.Errorf("no expected source members")
	}
	for member, want := range expected {
		m, ok := meta[member]
		got := bodies[member]
		if !ok || len(got) != m.total {
			return nil, fmt.Errorf("incomplete source member %s", member)
		}
		if m.digest != fmt.Sprintf("sha256:%x", sha256.Sum256(got)) {
			return nil, fmt.Errorf("source digest mismatch for %s", member)
		}
		if !bytes.Equal(got, want) {
			return nil, fmt.Errorf("source differs from fixture extent for %s", member)
		}
	}
	return bodies, nil
}

func captureReviewBlockedRecord(raw []byte, target inv.Task) error {
	var saved struct {
		State struct{ Assignments []inv.Assignment }
	}
	if err := json.Unmarshal(raw, &saved); err != nil {
		return err
	}
	matches := 0
	for _, a := range saved.State.Assignments {
		if a.Worker != "author-a" || a.Request != "self-review" {
			continue
		}
		matches++
		if a.ID == "" || a.Outcome != "blocked" || a.Disposition != "blocked" || a.Target == nil || *a.Target != target || a.Task != (inv.Task{}) || a.Reason == "" || a.At != 1 {
			return fmt.Errorf("invalid persisted blocked self-review record: %+v", a)
		}
	}
	if matches != 1 {
		return fmt.Errorf("persisted blocked self-review matches=%d, want 1", matches)
	}
	return nil
}

func captureReviewRefusal(exit int, diagnostic, want string) error {
	if exit != 1 || want == "" || !strings.HasPrefix(strings.TrimSpace(diagnostic), want) {
		return fmt.Errorf("unexpected refusal exit=%d diagnostic=%q; want exit1 domain %q", exit, diagnostic, want)
	}
	return nil
}

func TestCaptureInventoryReviewOracles(t *testing.T) {
	t.Run("source", func(t *testing.T) {
		body := []byte("func a() {}")
		sum := fmt.Sprintf("sha256:%x", sha256.Sum256(body))
		original := []inv.PacketPart{
			{Section: "member", MemberID: "a", Offset: 0, Total: len(body), SHA256: sum, Content: body[:4]},
			{Section: "member", MemberID: "a", Offset: 4, Total: len(body), SHA256: sum, Content: body[4:]},
		}
		expected := map[string][]byte{"a": body}
		for _, fault := range []string{"valid", "truncated", "corrupted", "changed-total", "changed-digest", "offset", "missing-member", "self-consistent-wrong-body"} {
			t.Run(fault, func(t *testing.T) {
				parts := append([]inv.PacketPart(nil), original...)
				for i := range parts {
					parts[i].Content = bytes.Clone(parts[i].Content)
				}
				switch fault {
				case "truncated":
					parts = parts[:1]
				case "corrupted":
					parts[1].Content[0] ^= 1
				case "changed-total":
					parts[1].Total++
				case "changed-digest":
					parts[1].SHA256 = "sha256:changed"
				case "offset":
					parts[1].Offset++
				case "missing-member":
					parts = nil
				case "self-consistent-wrong-body":
					wrong := []byte("func z() {}")
					parts = []inv.PacketPart{{Section: "member", MemberID: "a", Total: len(wrong), SHA256: fmt.Sprintf("sha256:%x", sha256.Sum256(wrong)), Content: wrong}}
				}
				got, err := captureReviewSources(parts, expected)
				if fault == "valid" {
					if err != nil || !bytes.Equal(got["a"], body) {
						t.Fatal("valid source rejected", err)
					}
				} else if err == nil {
					t.Fatal("invalid source oracle input accepted", fault)
				}
			})
		}
	})
	t.Run("blocked", func(t *testing.T) {
		target := inv.Task{ID: "review-task", Kind: "review", Revision: 1, Evidence: "evidence"}
		for _, fault := range []string{"valid", "missing", "duplicate", "wrong-target", "assigned-task", "wrong-worker", "wrong-request", "not-blocked"} {
			t.Run(fault, func(t *testing.T) {
				a := inv.Assignment{ID: "blocked-history", Worker: "author-a", Request: "self-review", Outcome: "blocked", Disposition: "blocked", Target: &target, Reason: "independent reviewer required", At: 1}
				switch fault {
				case "wrong-target":
					other := target
					other.Revision++
					a.Target = &other
				case "assigned-task":
					a.Task = target
				case "wrong-worker":
					a.Worker = "other"
				case "wrong-request":
					a.Request = "other"
				case "not-blocked":
					a.Disposition = "active"
				}
				assignments := []inv.Assignment{a}
				if fault == "missing" {
					assignments = nil
				}
				if fault == "duplicate" {
					assignments = append(assignments, a)
				}
				raw, err := json.Marshal(map[string]any{"State": map[string]any{"Assignments": assignments}})
				if err != nil {
					t.Fatal(err)
				}
				err = captureReviewBlockedRecord(raw, target)
				if (err == nil) != (fault == "valid") {
					t.Fatalf("blocked oracle %s: %v", fault, err)
				}
			})
		}
	})
	t.Run("refusal", func(t *testing.T) {
		want := "inventory: submission failed: " + inv.ErrStale.Error()
		for _, tc := range []struct {
			name   string
			exit   int
			stderr string
			valid  bool
		}{
			{"domain", 1, want + "\n", true},
			{"launch", -1, "executable not found", false},
			{"runtime", 2, "panic: failure", false},
			{"other-error", 1, "permission denied", false},
			{"wrong-domain", 1, "inventory: submission failed: " + inv.ErrInvalid.Error(), false},
			{"success", 0, want, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				err := captureReviewRefusal(tc.exit, tc.stderr, want)
				if (err == nil) != tc.valid {
					t.Fatalf("refusal oracle: %v", err)
				}
			})
		}
	})
}
