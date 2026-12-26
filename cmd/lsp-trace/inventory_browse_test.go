package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"

	inv "lsp-trace/inventory"
)

type inventoryBrowseNoInput struct{}

func (inventoryBrowseNoInput) Read([]byte) (int, error) { panic("browse accessed stdin") }

func inventoryBrowseStart(t *testing.T) (string, inv.RunID) {
	t.Helper()
	directory, v := inventoryCanonicalFixture(t)
	return directory, v.Run
}

func TestInventoryBrowseEmpty(t *testing.T) {
	path, run := inventoryBrowseStart(t)
	var out, diagnostic bytes.Buffer
	code := runInventory(t.Context(), []string{"browse", path, string(run)}, inventoryBrowseNoInput{}, &out, &diagnostic)
	if code != 0 {
		t.Fatalf("browse failed: %s", &diagnostic)
	}
	for _, want := range []string{"LastApprovedGrouping: null", "RowsFetched: 0", "Total: 0", "PROVISIONAL", "NOT DELIVERED", "Pending: true"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q: %s", want, &out)
		}
	}
	inventoryExpectReleased(t, filepath.Join(path, "inventory.json"))
}

func TestInventoryBrowseParser(t *testing.T) {
	base := []string{"browse", "snapshot", "run"}
	for _, tail := range [][]string{nil, {"list"}, {"--size", "20"}, {"list", "--after", "opaque", "--size", "0"}, {"show", " evidence ", " candidate ", "18446744073709551615"}} {
		args := append(append([]string{}, base...), tail...)
		run, s, err := parseInventoryBrowse(args)
		if err != nil || run != "run" {
			t.Fatalf("valid arguments rejected: %v: %v", args, err)
		}
		if s.Grouping || s.Index != nil || len(s.Evidence) != 0 || (s.Reviewed == nil) == (s.GroupIndex == nil) {
			t.Fatalf("selector leakage: %+v", s)
		}
		if s.Reviewed != nil && (s.Reviewed.Evidence != " evidence " || s.Reviewed.Candidate != " candidate ") {
			t.Fatal("binding was normalized")
		}
		if len(tail) == 0 && s.GroupIndex.Size != 20 {
			t.Fatal("default page size")
		}
		if len(tail) == 5 && tail[0] == "list" && (s.GroupIndex.Size != 0 || s.GroupIndex.After != "opaque") {
			t.Fatal("explicit zero or exact cursor changed")
		}
	}
	bad := [][]string{{}, {"browse"}, {"browse", "", "run"}, {"browse", "snapshot", "\xff"}}
	for _, tail := range [][]string{{"other"}, {"--group", "g"}, {"list", "extra"}, {"--size"}, {"--size", "-1"}, {"--size", "1.5"}, {"--size", "18446744073709551616"}, {"--size", "1", "--size", "2"}, {"--after", ""}, {"--after", "\xff"}, {"--after", "x", "--after", "y"}, {"show", "e", "c"}, {"show", "e", "c", "0"}, {"show", "e", "c", "-1"}, {"show", "e", "c", "18446744073709551616"}, {"show", " ", "c", "1"}, {"show", "e", "\xff", "1"}, {"show", "e", "c", "1", "--size", "1"}} {
		bad = append(bad, append(append([]string{}, base...), tail...))
	}
	// An occupied snapshot would return busy if a malformed request reached admission.
	path := t.TempDir()
	if err := os.WriteFile(filepath.Join(path, "inventory.json.inventory-writer"), []byte("occupied"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range bad {
		if _, _, err := parseInventoryBrowse(args); !errors.Is(err, inv.ErrInvalid) {
			t.Errorf("accepted %q", args)
		}
		if len(args) >= 3 && args[1] != "" {
			args[1] = path
			var out, diagnostic bytes.Buffer
			if runInventory(t.Context(), args, inventoryBrowseNoInput{}, &out, &diagnostic) == 0 || !strings.Contains(diagnostic.String(), "invalid") || strings.Contains(diagnostic.String(), "busy") || out.Len() != 0 {
				t.Errorf("admission before parsing: %q %s", args, &diagnostic)
			}
		}
	}
}

func inventoryBrowseOwner(t *testing.T, path string) *inv.Owner {
	t.Helper()
	return inventoryCanonicalOwner(t, path)
}
func inventoryBrowseRead(t *testing.T, o *inv.Owner, run inv.RunID, s inv.Selection) inv.View {
	t.Helper()
	v, err := o.Read(run, s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
func inventoryBrowseSubmit(t *testing.T, o *inv.Owner, run inv.RunID, task inv.Task, a inv.Answer) {
	t.Helper()
	if _, err := o.Submit(t.Context(), run, task.ID, task.Revision, a); err != nil {
		t.Fatal(err)
	}
}
func inventoryBrowseApproved(t *testing.T) (string, inv.RunID, []inv.ReviewedRequest, []byte) {
	t.Helper()
	path, run := inventoryBrowseStart(t)
	o := inventoryBrowseOwner(t, path)
	index := inventoryBrowseRead(t, o, run, inv.Selection{Index: &inv.PageRequest{Size: 2}})
	if len(index.Index) != 2 {
		t.Fatal("fixture must supply two records")
	}
	var bindings []inv.ReviewedRequest
	var description []byte
	for i, entry := range index.Index {
		a := inventoryProcessAnswer(fmt.Sprintf("DESCRIPTION_SENTINEL_%d 雪", i))
		a.Actor = "author"
		a.Description = append(append([]byte(" \n\t"), a.Description...), '\n', ' ')
		inventoryBrowseSubmit(t, o, run, entry.Task, a)
		it := inventoryBrowseRead(t, o, run, inv.Selection{Evidence: []inv.EvidenceRef{entry.Evidence}}).Items[0]
		c := it.Candidate
		inventoryBrowseSubmit(t, o, run, it.Task, inv.Answer{Actor: "reviewer", Review: &inv.Decision{Candidate: c.ID, Approve: true, Reason: "REVIEW_SENTINEL"}})
		bindings = append(bindings, inv.ReviewedRequest{Evidence: entry.Evidence, Candidate: c.ID, Revision: c.Revision})
		if i == 0 {
			description = a.Description
		}
	}
	groups := []inv.Group{}
	for i, q := range bindings {
		groups = append(groups, inv.Group{ID: fmt.Sprintf("group-%d", i), Label: "Duplicate label 雪", Reason: "REASON_SENTINEL", Members: []string{q.Candidate}})
	}
	raw, err := json.Marshal(inv.GroupProposal{Groups: groups, RejectionConditions: []string{"PROPOSAL_SENTINEL"}, Uncertainty: "unknown"})
	if err != nil {
		t.Fatal(err)
	}
	g := inventoryBrowseRead(t, o, run, inv.Selection{Grouping: true}).Grouping
	inventoryBrowseSubmit(t, o, run, g.Task, inv.Answer{Actor: "author", Grouping: raw})
	g = inventoryBrowseRead(t, o, run, inv.Selection{Grouping: true}).Grouping
	inventoryBrowseSubmit(t, o, run, g.Task, inv.Answer{Actor: "reviewer", Review: &inv.Decision{Candidate: g.Candidate.ID, Approve: true, Reason: "GROUP_REVIEW_SENTINEL"}})
	return path, run, bindings, description
}
func inventoryBrowseShowArgs(path string, run inv.RunID, q inv.ReviewedRequest) []string {
	return []string{"browse", path, string(run), "show", string(q.Evidence), q.Candidate, strconv.FormatUint(uint64(q.Revision), 10)}
}

func TestInventoryBrowsePagesAndCorrections(t *testing.T) {
	path, run, bindings, description := inventoryBrowseApproved(t)
	o := inventoryBrowseOwner(t, path)
	firstView := inventoryBrowseRead(t, o, run, inv.Selection{GroupIndex: &inv.PageRequest{Size: 1}})
	list := []string{"browse", path, string(run), "list", "--size", "1"}
	first := inventoryExpectSuccess(t, inventoryStartProcess(t, "", nil, list...))
	approved := firstView.GroupIndex.LastApprovedGrouping
	for _, exact := range []string{
		fmt.Sprintf("LastApprovedGrouping: Candidate=%s Revision=%d", inventoryBrowseQuote(approved.Candidate), approved.Revision),
		"Qualification: " + inventoryBrowseQuote(firstView.GroupIndex.Qualification),
		"Delivery: " + inventoryBrowseQuote(firstView.GroupIndex.Delivery),
		"Page.Revision: " + inventoryBrowseQuote(firstView.Page.Revision),
	} {
		if !strings.Contains(first, exact) {
			t.Errorf("missing exact disclosure %q", exact)
		}
	}
	for _, want := range []string{"RowsFetched: 1", "Total: 4", `Kind="group"`, `GroupID="group-0"`, inventoryBrowseQuote("Duplicate label 雪"), firstView.Page.Next} {
		if !strings.Contains(first, want) {
			t.Errorf("missing %q: %s", want, first)
		}
	}
	for _, forbidden := range []string{"DESCRIPTION_SENTINEL", "REASON_SENTINEL", "PROPOSAL_SENTINEL", "REVIEW_SENTINEL", `Kind="member"`, "OriginalDescription", `GroupID="group-1"`} {
		if strings.Contains(first, forbidden) {
			t.Errorf("list overread %s", forbidden)
		}
	}
	memberArgs := append(append([]string{}, list...), "--after", firstView.Page.Next)
	member := inventoryExpectSuccess(t, inventoryStartProcess(t, "", nil, memberArgs...))
	if !strings.Contains(member, `Kind="member" GroupID="group-0"`) || !strings.Contains(member, bindings[0].Candidate) || strings.Contains(member, "Duplicate label") || strings.Contains(member, "Label=") {
		t.Fatalf("member page enriched or binding lost: %s", member)
	}
	all := inventoryExpectSuccess(t, inventoryStartProcess(t, "", nil, "browse", path, string(run)))
	if strings.Count(all, `Label=`) != 2 || !strings.Contains(all, `GroupID="group-1"`) || !strings.Contains(all, "RowsFetched: 4") {
		t.Fatal("duplicate labels collapsed", all)
	}
	show := func() string {
		return inventoryExpectSuccess(t, inventoryStartProcess(t, "", nil, inventoryBrowseShowArgs(path, run, bindings[0])...))
	}
	initial := show()
	exactReviewed := inventoryBrowseRead(t, o, run, inv.Selection{Reviewed: &bindings[0]}).Reviewed
	for _, exact := range []string{
		"Qualification: " + inventoryBrowseQuote(exactReviewed.Qualification),
		"Delivery: " + inventoryBrowseQuote(exactReviewed.Delivery),
		"OriginalDescription.SHA256: " + inventoryBrowseQuote(exactReviewed.SHA256),
		fmt.Sprintf("OriginalDescription.Bytes: %d", len(description)),
	} {
		if !strings.Contains(initial, exact) {
			t.Errorf("missing exact show metadata %q", exact)
		}
	}
	if !strings.Contains(initial, inventoryBrowseBody(string(description))) || !strings.Contains(initial, "AuthoredRevision: 1") || !strings.Contains(initial, "not current group membership") {
		t.Fatal("show changed exact description or qualification", initial)
	}
	// A pending correction retains the exact old approval, but invalidates cursors.
	it := inventoryBrowseRead(t, o, run, inv.Selection{Evidence: []inv.EvidenceRef{bindings[0].Evidence}}).Items[0]
	a := inventoryProcessAnswer("CORRECTION_SENTINEL")
	a.Actor = "author"
	inventoryBrowseSubmit(t, o, run, it.Task, a)
	pending := show()
	if !strings.Contains(pending, "Pending: true") || !strings.Contains(pending, `Kind="review"`) || strings.Contains(pending, "CORRECTION_SENTINEL") {
		t.Fatal("pending correction replaced approval", pending)
	}
	code, _, diagnostic := inventoryStartProcess(t, "", nil, memberArgs...).finish()
	if code == 0 || !strings.Contains(diagnostic, "stale") {
		t.Fatal("stale cursor followed", diagnostic)
	}
	it = inventoryBrowseRead(t, o, run, inv.Selection{Evidence: []inv.EvidenceRef{bindings[0].Evidence}}).Items[0]
	inventoryBrowseSubmit(t, o, run, it.Task, inv.Answer{Actor: "reviewer", Review: &inv.Decision{Candidate: it.Candidate.ID, Approve: false, Reason: "REJECTION_SENTINEL"}})
	rejected := show()
	if !strings.Contains(rejected, "Pending: true") || !strings.Contains(rejected, inventoryBrowseBody(string(description))) || strings.Contains(rejected, "REJECTION_SENTINEL") {
		t.Fatal("rejection leaked or replaced approval", rejected)
	}
	it = inventoryBrowseRead(t, o, run, inv.Selection{Evidence: []inv.EvidenceRef{bindings[0].Evidence}}).Items[0]
	inventoryBrowseSubmit(t, o, run, it.Task, a)
	it = inventoryBrowseRead(t, o, run, inv.Selection{Evidence: []inv.EvidenceRef{bindings[0].Evidence}}).Items[0]
	replacement := inv.ReviewedRequest{Evidence: it.Evidence.Ref, Candidate: it.Candidate.ID, Revision: it.Candidate.Revision}
	inventoryBrowseSubmit(t, o, run, it.Task, inv.Answer{Actor: "reviewer", Review: &inv.Decision{Candidate: it.Candidate.ID, Approve: true, Reason: "corrected"}})
	code, _, diagnostic = inventoryStartProcess(t, "", nil, inventoryBrowseShowArgs(path, run, bindings[0])...).finish()
	if code == 0 || !strings.Contains(diagnostic, "stale") {
		t.Fatal("old approval fell back", diagnostic)
	}
	stale := inventoryExpectSuccess(t, inventoryStartProcess(t, "", nil, "browse", path, string(run)))
	if !strings.Contains(stale, "Stale: true") || strings.Contains(stale, `Kind="group"`) || !strings.Contains(stale, `Kind="unassigned"`) {
		t.Fatal("stale membership exposed", stale)
	}
	if err := o.Cancel(run); err != nil {
		t.Fatal(err)
	}
	canceled := inventoryExpectSuccess(t, inventoryStartProcess(t, "", nil, inventoryBrowseShowArgs(path, run, replacement)...))
	if !strings.Contains(canceled, `Status: "canceled"`) || !strings.Contains(canceled, "Next: null") || !strings.Contains(canceled, "CORRECTION_SENTINEL") {
		t.Fatal("canceled show", canceled)
	}
	canceledList := inventoryExpectSuccess(t, inventoryStartProcess(t, "", nil, "browse", path, string(run)))
	if !strings.Contains(canceledList, `Status: "canceled"`) {
		t.Fatal(canceledList)
	}
	for _, tail := range [][]string{{"list", "--after", "invalid"}, {"show", "unknown", "candidate", "1"}} {
		code, out, diagnostic := inventoryStartProcess(t, "", nil, append([]string{"browse", path, string(run)}, tail...)...).finish()
		if code == 0 || out != "" || !strings.Contains(diagnostic, "invalid") {
			t.Fatal("invalid binding accepted", diagnostic)
		}
	}
	inventoryExpectReleased(t, filepath.Join(path, "inventory.json"))
}

func TestInventoryBrowseDisplay(t *testing.T) {
	unsafe := "prefix\\literal\x1b\r\x00\u202e\u2066\u2028\u2029\n\t雪"
	quoted := inventoryBrowseQuote(unsafe)
	if strings.ContainsAny(quoted, "\x1b\r\x00\u202e\u2066\u2028\u2029\n\t") {
		t.Fatal("unsafe metadata", quoted)
	}
	if decoded, err := strconv.Unquote(quoted); err != nil || decoded != unsafe {
		t.Fatal("metadata not reversibly quoted")
	}
	body := " \n\t\\u001b\x1b\r\u202e\u2028\u2029 雪\t\n "
	want := " \n\t\\\\u001b\\u001b\\u000d\\u202e\\u2028\\u2029 雪\t\n "
	if got := inventoryBrowseBody(body); got != want {
		t.Fatalf("body display changed: %q != %q", got, want)
	}
	r := &inv.ReviewedView{Evidence: inv.EvidenceRef(unsafe), Candidate: unsafe, Revision: 7, Description: []byte(body), Bytes: len(body), SHA256: unsafe, Disposition: unsafe, Qualification: unsafe, Delivery: unsafe}
	// Populate every string source locator field and verify every field is displayed.
	source := reflect.ValueOf(&r.Source).Elem()
	for i := 0; i < source.NumField(); i++ {
		if source.Field(i).Kind() == reflect.String {
			source.Field(i).SetString(unsafe)
		}
	}
	r.Task = inv.Task{ID: inv.TaskID(unsafe), Kind: unsafe, Evidence: inv.EvidenceRef(unsafe), Revision: 8}
	v := inv.View{Run: inv.RunID(unsafe), Status: unsafe, Failure: unsafe, Reviewed: r, Next: &r.Task}
	// Deliberately contaminate unrelated View modes: the presenter must never
	// serialize or inspect these even if a caller supplies them accidentally.
	v.Items = []inv.Item{{Evidence: inv.Evidence{Unit: inv.SourceUnit{Body: "SOURCE_BODY_SENTINEL"}, Trace: []byte("TRACE_SENTINEL")}, Candidate: &inv.Candidate{Description: []byte("UNAPPROVED_SENTINEL")}}}
	v.Structure = &inv.StructuralEvidence{Native: []byte("NATIVE_SENTINEL"), Proposal: json.RawMessage(`"STRUCTURE_SENTINEL"`)}
	v.Grouping = &inv.GroupingView{History: []inv.GroupRevision{{Candidate: inv.Candidate{Description: []byte("HISTORY_SENTINEL")}}}, Feedback: &inv.Decision{Reason: "FEEDBACK_SENTINEL"}}
	var out bytes.Buffer
	if err := renderInventoryBrowse(&out, unsafe, inv.Selection{Reviewed: &inv.ReviewedRequest{}}, v); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if !strings.Contains(text, "Source.RangeConvention: retained Line/Character coordinates, unchanged; no editor-line conversion applied.") {
		t.Fatal("range convention disclosure missing")
	}
	if strings.Contains(text, "SENTINEL") {
		t.Fatal("show leaked an unrelated payload", text)
	}
	for i := 0; i < source.NumField(); i++ {
		if !strings.Contains(text, "Source."+source.Type().Field(i).Name+":") {
			t.Errorf("locator omitted %s", source.Type().Field(i).Name)
		}
	}
	if !strings.Contains(text, "\n"+want+"\n--- END") || !strings.Contains(text, fmt.Sprintf("OriginalDescription.Bytes: %d", len(body))) {
		t.Fatal("body whitespace/length changed", text)
	}
	if strings.ContainsAny(text, "\x1b\r\x00\u202e\u2066\u2028\u2029") {
		t.Fatal("unsafe show metadata", text)
	}
	g := &inv.GroupIndexView{LastApprovedGrouping: &inv.ApprovedGrouping{Candidate: unsafe, Revision: 7}, Qualification: unsafe, Delivery: unsafe, Rows: []inv.GroupIndexRow{{Kind: "group", GroupID: unsafe, Label: unsafe}, {Kind: "member", GroupID: unsafe, Reviewed: &inv.ReviewedRequest{Evidence: inv.EvidenceRef(unsafe), Candidate: unsafe, Revision: 7}}}}
	out.Reset()
	v.GroupIndex, v.Page = g, &inv.PageInfo{Revision: unsafe, Next: unsafe, Total: 50}
	if err := renderInventoryBrowse(&out, unsafe, inv.Selection{GroupIndex: &inv.PageRequest{Size: 2}}, v); err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(out.String(), "\x1b\r\x00\u202e\u2066\u2028\u2029") || !strings.Contains(out.String(), "Total: 50\nRowsFetched: 2") {
		t.Fatal("unsafe list metadata", out.String())
	}
	if strings.Contains(out.String(), "SENTINEL") {
		t.Fatal("list leaked an unrelated payload", out.String())
	}
}

type inventoryBrowseWriteFunc func([]byte) (int, error)

func (f inventoryBrowseWriteFunc) Write(b []byte) (int, error) { return f(b) }

func TestInventoryBrowseGuardAndErrors(t *testing.T) {
	path, run, bindings, _ := inventoryBrowseApproved(t)
	for _, args := range [][]string{{"browse", path, string(run)}, inventoryBrowseShowArgs(path, run, bindings[0])} {
		// Hold the actual directory snapshot guard across a separate CLI
		// process, without the unrelated loopback TCP output barrier.
		_, release, err := inventoryAdmit(filepath.Join(path, "inventory.json"))
		if err != nil {
			t.Fatal(err)
		}
		inventoryExpectBusy(t, inventoryStartProcess(t, "", nil, args...))
		if err := release(); err != nil {
			t.Fatal(err)
		}
		inventoryExpectSuccess(t, inventoryStartProcess(t, "", nil, args...))
		inventoryExpectReleased(t, filepath.Join(path, "inventory.json"))
		for _, failAt := range []int{1, 8} {
			var diagnostic bytes.Buffer
			calls := 0
			writer := inventoryBrowseWriteFunc(func(b []byte) (int, error) {
				calls++
				if _, err := os.Stat(filepath.Join(path, "inventory.json.inventory-writer")); err != nil {
					t.Fatal("guard released during output", err)
				}
				if calls == failAt {
					return 0, errors.New("output\x1b\u202e\n\\bad")
				}
				return len(b), nil
			})
			if runInventory(t.Context(), args, inventoryBrowseNoInput{}, writer, &diagnostic) == 0 || calls != failAt || strings.ContainsAny(diagnostic.String(), "\x1b\u202e") || strings.Count(diagnostic.String(), "\n") != 1 {
				t.Fatal("output failure handling", &diagnostic, calls)
			}
			inventoryExpectReleased(t, filepath.Join(path, "inventory.json"))
		}
	}
	// Arbitrary path text in an admission/Reopen error is escaped, not emitted raw.
	strangeRoot := t.TempDir()
	strange := filepath.Join(strangeRoot, "missing\x1b\u202e\n\\path")
	var diagnostic bytes.Buffer
	if runInventory(t.Context(), []string{"browse", strange, string(run)}, inventoryBrowseNoInput{}, io.Discard, &diagnostic) == 0 || strings.ContainsAny(diagnostic.String(), "\x1b\u202e") || strings.Count(diagnostic.String(), "\n") != 1 {
		t.Fatal("unsafe path diagnostic", &diagnostic)
	}
	// Windows rejects this name before a guard can be created, so Stat on the
	// name cannot establish cleanup. Inspect the valid parent on every platform.
	entries, err := os.ReadDir(strangeRoot)
	if err != nil || len(entries) != 0 {
		t.Fatalf("admission failure left files: %v %v", entries, err)
	}
	// Force release failure without a production hook. Unix permits unlinking
	// the open guard; Windows holds a second handle across release so deletion
	// fails. Both exercise the same escaped release diagnostic.
	renamedName := "run\x1b\u202e\n\\path"
	if runtime.GOOS == "windows" {
		renamedName = "run\u202epath" // Windows forbids control characters in file names.
	}
	renamed := filepath.Join(t.TempDir(), renamedName)
	if err := os.Rename(path, renamed); err != nil {
		t.Fatal(err)
	}
	removed := false
	var held *os.File
	t.Cleanup(func() {
		if held != nil {
			_ = held.Close()
			_ = os.Remove(filepath.Join(renamed, "inventory.json.inventory-writer"))
		}
	})
	writer := inventoryBrowseWriteFunc(func(b []byte) (int, error) {
		if !removed {
			removed = true
			if runtime.GOOS == "windows" {
				var err error
				held, err = os.Open(filepath.Join(renamed, "inventory.json.inventory-writer"))
				if err != nil {
					t.Fatal(err)
				}
			} else if err := os.Remove(filepath.Join(renamed, "inventory.json.inventory-writer")); err != nil {
				t.Fatal(err)
			}
		}
		return len(b), nil
	})
	diagnostic.Reset()
	if runInventory(t.Context(), []string{"browse", renamed, string(run)}, inventoryBrowseNoInput{}, writer, &diagnostic) == 0 || !strings.Contains(diagnostic.String(), "writer guard release failed") || strings.ContainsAny(diagnostic.String(), "\x1b\u202e") || strings.Count(diagnostic.String(), "\n") != 1 {
		t.Fatal("release diagnostic unsafe", &diagnostic)
	}
	if held != nil {
		if err := held.Close(); err != nil {
			t.Fatal(err)
		}
		held = nil
		if err := os.Remove(filepath.Join(renamed, "inventory.json.inventory-writer")); err != nil {
			t.Fatal(err)
		}
	}
	inventoryExpectReleased(t, filepath.Join(renamed, "inventory.json"))
}

func TestInventoryBrowseProductionBinary(t *testing.T) {
	path, run, bindings, description := inventoryBrowseApproved(t)
	binary := filepath.Join(t.TempDir(), "lsp-trace")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	build := exec.Command("go", "build", "-buildvcs=false", "-o", binary, ".")
	build.Env = append(os.Environ(), "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local", "GOWORK=off", "GOTELEMETRY=off")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, output)
	}
	call := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(binary, append([]string{"inventory"}, args...)...)
		cmd.Env = append(os.Environ(), "PATH="+t.TempDir()) // No provider/model executable is available.
		cmd.Stdin = strings.NewReader("NOT JSON; browse must not read an answer")
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("production browse: %v %s", err, output)
		}
		return string(output)
	}
	before, err := os.ReadFile(filepath.Join(path, "inventory.json"))
	if err != nil {
		t.Fatal(err)
	}
	list := call("browse", path, string(run), "list", "--size", "1")
	if !strings.Contains(list, "RowsFetched: 1") || strings.Contains(list, bindings[0].Candidate) || strings.Contains(list, "DESCRIPTION_SENTINEL") {
		t.Fatal("production list overread", list)
	}
	show := call(inventoryBrowseShowArgs(path, run, bindings[0])...)
	if !strings.Contains(show, inventoryBrowseBody(string(description))) {
		t.Fatal("production description changed", show)
	}
	var machine inv.View
	if err := json.Unmarshal([]byte(call("read", path, string(run))), &machine); err != nil || machine.Grouping == nil {
		t.Fatal("existing JSON default changed", err)
	}
	after, err := os.ReadFile(filepath.Join(path, "inventory.json"))
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("ready snapshot unexpectedly changed", err)
	}
	inventoryExpectReleased(t, filepath.Join(path, "inventory.json"))
}
