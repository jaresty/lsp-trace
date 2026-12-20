//go:build darwin || linux

package applicationinventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"lsp-trace/internal/censusresult"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/schema"
)

// Always builds and executes the native CLI. There is no external fixture or
// optional environment prerequisite. Only the existing private test cutpoint
// creates the authored CLAIMED Reviewer and corrected object.
func TestReviewerRecoveryNativeCLI(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "lsp-trace")
	repo, e := filepath.Abs("../..")
	if e != nil {
		t.Fatal(e)
	}
	build := exec.Command("go", "build", "-o", binary, "./cmd/lsp-trace")
	build.Dir = repo
	build.Env = append(os.Environ(), "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local", "GOWORK=off", "GOTELEMETRY=off")
	if raw, e := build.CombinedOutput(); e != nil {
		t.Fatalf("native build: %v %s", e, raw)
	}
	s, q, original := reviewerRecoveryFixture(t)
	originals := recoveryFiles(t, s.Directory)
	call := func(argv []string, input []byte, wantOK bool) []byte {
		t.Helper()
		cmd := exec.Command(binary, append([]string{"census", "durable"}, argv...)...)
		cmd.Stdin = bytes.NewReader(input)
		var out, diag bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &diag
		e := cmd.Run()
		if wantOK {
			if e != nil || diag.Len() != 0 || !json.Valid(out.Bytes()) {
				t.Fatalf("CLI success: %v stdout=%s diagnostic=%s", e, out.Bytes(), diag.Bytes())
			}
			return out.Bytes()
		}
		if e == nil || out.Len() != 0 || !json.Valid(diag.Bytes()) || diag.Len() > 4096 || strings.Contains(diag.String(), s.Directory) || strings.Contains(diag.String(), "DO_NOT_LEAK") {
			t.Fatalf("CLI closed refusal: %v stdout=%s diagnostic=%s", e, out.Bytes(), diag.Bytes())
		}
		for i, arg := range argv {
			if arg == "--store" && i+1 < len(argv) && strings.Contains(diag.String(), argv[i+1]) {
				t.Fatal("P4 store path leaked")
			}
		}
		if argv[0] == "recover-review" || argv[0] == "recovery-binding" {
			if _, e := censusresult.DecodeReviewerRecoveryDiagnostic(diag.Bytes()); e != nil {
				t.Fatal("P4 native diagnostic schema", e)
			}
		}
		return diag.Bytes()
	}
	argv := func(op, task string) []string { return []string{op, q.Binding.RunID, task, "--store", s.Directory} }
	var binding struct {
		Schema     string
		Binding    ReviewerRecoveryBinding
		Operations map[string][]string
		Rules      string
	}
	if e = json.Unmarshal(call(argv("recovery-binding", q.Binding.SpentTaskID), nil, true), &binding); e != nil || binding.Binding != q.Binding {
		t.Fatal("P2 binding dispatch", e)
	}
	encodedBinding, _ := json.Marshal(binding)
	if _, e = schema.ValidateFor(encodedBinding, schema.FamilyReviewerRecoveryBinding, "v3"); e != nil {
		t.Fatal("P5 binding schema", e)
	}
	call(argv("recovery-binding", strings.Repeat("b", 64)), nil, false)
	q.Binding = binding.Binding
	var before DurableTask
	if e = json.Unmarshal(call([]string{"task", q.Binding.RunID, "--store", s.Directory}, nil, true), &before); e != nil {
		t.Fatal(e)
	}
	for _, name := range []string{"recovery_binding", "recover_review"} {
		a := before.Contract.Operations[name]
		if len(a) != 8 || a[5] != q.Binding.SpentTaskID || a[6] != "--store" || a[7] != s.Directory {
			t.Fatal("P3 missing explicit repair advertisement", name, a)
		}
	}
	raw, _ := json.Marshal(q)
	// Cheap rejections cannot establish an intent or spend the operation ledger.
	for _, kind := range []string{"unknown", "trailing", "oversize", "wrong-request-task", "wrong-head", "wrong-argv-task", "no-store", "parent-store", "env-only"} {
		t.Run(kind, func(t *testing.T) {
			input := append([]byte(nil), raw...)
			a := argv("recover-review", q.Binding.SpentTaskID)
			switch kind {
			case "unknown":
				input = append([]byte(`{"DO_NOT_LEAK":true,`), raw[1:]...)
			case "trailing":
				input = append(input, []byte(" {}")...)
			case "oversize":
				input = bytes.Repeat([]byte("x"), 128<<10+1)
			case "wrong-request-task":
				v := q
				v.Binding.SpentTaskID = strings.Repeat("b", 64)
				input, _ = json.Marshal(v)
			case "wrong-head":
				v := q
				v.Binding.HeadSHA256 = "sha256:" + strings.Repeat("b", 64)
				input, _ = json.Marshal(v)
			case "wrong-argv-task":
				a[2] = strings.Repeat("b", 64)
			case "no-store":
				a = a[:3]
			case "parent-store":
				a[3] = "--publication-root"
			case "env-only":
				t.Setenv("LSP_TRACE_CENSUS_STORE", s.Directory)
				a = a[:3]
			}
			call(a, input, false)
			if _, e := os.Lstat(filepath.Join(s.Directory, recoveryName(q.Binding.RunID, "intent"))); !os.IsNotExist(e) {
				t.Fatal("P1 refused input established intent", e)
			}
		})
	}
	lock, e := publication.LockReviewerOperation(context.Background(), s.Root, q.Binding.RunID)
	if e != nil {
		t.Fatal(e)
	}
	busy, e := censusresult.DecodeReviewerRecoveryDiagnostic(call(argv("recover-review", q.Binding.SpentTaskID), raw, false))
	if e != nil || busy.Cause != "BUSY" || busy.Action != "OBSERVE_CURRENT_TASK" {
		t.Fatal("P4 busy cause", e, busy)
	}
	if e = lock.Close(); e != nil {
		t.Fatal(e)
	}
	var published DurableTask
	if e = json.Unmarshal(call(before.Contract.Operations["recover_review"][3:], raw, true), &published); e != nil || published.Status != "PUBLISHED" || published.Sequence != original.Sequence+1 || published.PreviousTaskID != original.TaskID {
		t.Fatal("P2 published lineage", e, published.Status)
	}
	for _, name := range []string{"read", "submit", "packet", "answer", "packet_view", "aggregate_view", "record_packet"} {
		if len(published.Contract.Operations[name]) != 0 {
			t.Fatal("P3 recovered semantic IO advertised", name)
		}
	}
	var duplicate DurableTask
	json.Unmarshal(call(argv("recover-review", q.Binding.SpentTaskID), raw, true), &duplicate)
	if duplicate.TaskID != published.TaskID {
		t.Fatal("P2 duplicate successor")
	}
	var observed DurableTask
	json.Unmarshal(call(published.Contract.Operations["task"][3:], nil, true), &observed)
	if observed.Status != "PUBLISHED" || observed.TaskID != published.TaskID || len(observed.Contract.Operations["read"]) != 0 {
		t.Fatal("P3 task readback")
	}
	var report Report
	json.Unmarshal(call(published.Contract.Operations["result"][3:], nil, true), &report)
	if !report.Published || report.Authority != 0 || report.Accepted || report.Completeness != "UNKNOWN" || report.ReviewerRecovery == nil || report.ReviewerRecovery.Operations != 3 {
		t.Fatal("P2 separate Result ledger", report.ReviewerRecovery)
	}
	_, plan, e := s.loadRecovery(q.Binding.RunID)
	if e != nil {
		t.Fatal(e)
	}
	corrected, e := publication.ReadObject(s.Root, "inventory-catalog-", q.Corrected)
	if e != nil {
		t.Fatal(e)
	}
	output, e := os.ReadFile(filepath.Join(s.Directory, "inventory-output-"+q.Binding.RunID, "catalog-corrected.json"))
	if e != nil || !bytes.Equal(output, corrected) {
		t.Fatal("P2 exact corrected bytes", e)
	}
	final, _, e := s.head(q.Binding.RunID)
	if e != nil || final.Used != original.Used || final.Work != original.Work || final.Packets != original.Packets || final.SemanticNS != original.SemanticNS || !reflect.DeepEqual(final, plan.Head) {
		t.Fatal("P2 frozen original accounting", e)
	}
	bad := []string{"submit", q.Binding.RunID, original.TaskID, "reviewer", "--store", s.Directory}
	call(bad, q.Answer, false)
	call([]string{"read", q.Binding.RunID, published.TaskID, "input", "0", "32768", "--store", s.Directory}, nil, false)
	// Ordinary failure diagnostics remain decodable by their direct consumer.
	ordinary := call(bad, q.Answer, false)
	if _, e := censusresult.DecodeOperationDiagnostic(ordinary); e != nil {
		t.Fatal(e)
	}
	for name, want := range originals {
		base := filepath.Base(name)
		if strings.HasPrefix(base, "inventory-") && base != inventoryHeadName(q.Binding.RunID) {
			got, e := os.ReadFile(s.Directory + name)
			if e != nil || !bytes.Equal(got, want) {
				t.Fatal("P2 immutable lineage/evidence changed", base, e)
			}
		}
	}
	json.Unmarshal(call(published.Contract.Operations["result"][3:], nil, true), &report)
	if report.ReviewerRecovery == nil || report.ReviewerRecovery.Operations != 4 {
		t.Fatal("P2 second charged Result")
	}
	for n, args := range [][]string{{"--machine", "result", q.Binding.RunID, published.TaskID, "--store", s.Directory}, {"--store", s.Directory, "result", q.Binding.RunID, published.TaskID}} {
		if e = json.Unmarshal(call(args, nil, true), &report); e != nil || !report.Published || report.ReviewerRecovery == nil || report.ReviewerRecovery.Operations != 5+n {
			t.Fatal("P3 leading-flag recovered Result", e)
		}
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if e = os.Symlink(s.Directory, alias); e != nil {
		t.Fatal(e)
	}
	call([]string{"recover-review", q.Binding.RunID, q.Binding.SpentTaskID, "--store", alias}, raw, false)
	other := ownedTestStore(t)
	call([]string{"recover-review", q.Binding.RunID, q.Binding.SpentTaskID, "--store", other.Directory}, raw, false)
	for _, kind := range []string{"unsupported", "unknown-output", "repeated", "accounting-loss", "candidate-only"} {
		ss, qq, hh := reviewerRecoveryFixture(t)
		request, _ := json.Marshal(qq)
		a := []string{"recover-review", qq.Binding.RunID, qq.Binding.SpentTaskID, "--store", ss.Directory}
		switch kind {
		case "unsupported":
			hh.PreparedPartitionOwner = strings.Repeat("b", 64)
			head, _ := encodeInventoryHead(hh)
			if e = os.WriteFile(filepath.Join(ss.Directory, inventoryHeadName(hh.RunID)), head, 0600); e != nil {
				t.Fatal(e)
			}
			a[0] = "recovery-binding"
			d, e := censusresult.DecodeReviewerRecoveryDiagnostic(call(a, nil, false))
			if e != nil || d.Cause != "UNSUPPORTED" {
				t.Fatal("P4 unsupported cause", e, d)
			}
			if status, e := ss.ReviewerPublicationRecoveryTask(context.Background(), hh.RunID); e == nil || status.ReviewerRecovery != nil {
				t.Fatal("P3 unsupported status advertised repair")
			}
		case "unknown-output":
			dir := filepath.Join(ss.Directory, "inventory-output-"+hh.RunID)
			if e = os.Mkdir(dir, 0700); e != nil {
				t.Fatal(e)
			}
			if e = os.WriteFile(filepath.Join(dir, "foreign"), []byte("foreign"), 0600); e != nil {
				t.Fatal(e)
			}
			d, e := censusresult.DecodeReviewerRecoveryDiagnostic(call(a, request, false))
			if e != nil || d.Cause != "OUTPUT" || d.Action != "OBSERVE_CURRENT_TASK" {
				t.Fatal("P4 output cause", e, d)
			}
			var status DurableTask
			json.Unmarshal(call([]string{"task", hh.RunID, "--store", ss.Directory}, nil, true), &status)
			if status.Status != "UNCERTAIN_SPENT" || status.ReviewerRecovery == nil || status.ReviewerRecovery.Intent != "PRESENT" || len(status.Contract.Operations["submit"]) != 0 {
				t.Fatal("P3 failed operation observation")
			}
			foreign, e := os.ReadFile(filepath.Join(dir, "foreign"))
			if e != nil || string(foreign) != "foreign" {
				t.Fatal("P2 foreign output changed")
			}
		case "repeated":
			call(a, request, true)
			call(a, request, true)
			call([]string{"task", hh.RunID, "--store", ss.Directory}, nil, true)
		case "accounting-loss":
			var published DurableTask
			if e = json.Unmarshal(call(a, request, true), &published); e != nil {
				t.Fatal(e)
			}
			if e = os.Remove(filepath.Join(ss.Directory, recoveryAttemptName(hh.RunID, 1))); e != nil {
				t.Fatal(e)
			}
			d, e := censusresult.DecodeReviewerRecoveryDiagnostic(call([]string{"result", hh.RunID, published.TaskID, "--store", ss.Directory}, nil, false))
			if e != nil || d.Operation != "result" || d.Cause != "ACCOUNTING" {
				t.Fatal("P5 recovered Result accounting cause", d, e)
			}
		case "candidate-only":
			stop := errors.New("fixture stop")
			_, e = ss.recoverReviewerPublication(context.Background(), qq, func(stage string) error {
				if stage == "head-CAS" {
					return stop
				}
				return nil
			})
			if !errors.Is(e, stop) {
				t.Fatal(e)
			}
			_, plan, e := ss.loadRecovery(hh.RunID)
			if e != nil {
				t.Fatal(e)
			}
			candidate := inventoryAcceptance(plan.Head)
			if _, e = publication.CompareAndReplaceBoundFile(context.Background(), ss.Root, plan.Head.Acceptance, publication.BoundFilePredecessor{Absent: true}, candidate, func(got []byte) error {
				if !bytes.Equal(got, candidate) {
					return ErrDurableInventory
				}
				return nil
			}); e != nil {
				t.Fatal(e)
			}
			var status DurableTask
			json.Unmarshal(call([]string{"task", hh.RunID, "--store", ss.Directory}, nil, true), &status)
			if status.Status == "PUBLISHED" || status.ReviewerRecovery == nil || status.ReviewerRecovery.Receipt != "UNCONFIRMED" || len(status.Contract.Operations["result"]) != 0 || len(status.Contract.Operations["read"]) != 0 {
				t.Fatal("P3 candidate-only advertised acceptance")
			}
			json.Unmarshal(call(a, request, true), &status)
			if status.Status != "PUBLISHED" || status.TaskID != plan.Head.TaskID {
				t.Fatal("P2 candidate resumption")
			}
		}
	}
	t.Log("P1 admission; P2 native lifecycle; P3 decoration; P4 closed diagnostics: PASS")
}
