//go:build darwin

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	product "lsp-trace/internal/privatehostproductv3"
	"pgregory.net/rapid"
)

// None_Model; direct retained-core pause, actual CLI resume admission, new allowance.
func TestHostProductCLIResumeAdmissionFailureQualified(t *testing.T) {
	for _, mode := range []string{"source", "corrupt_ledger", "stale_tip", "bootstrap", "transfer", "runtime_grant"} {
		t.Run(mode, func(t *testing.T) { hostProductResumeRefusalFixture(t, mode, "") })
	}
}

func TestHostProductCLIPriorPublicationAdmission(t *testing.T) {
	// Each process control owns its command state. The store matrix shares only a paused history.
	tool := filepath.Join(t.TempDir(), "lsp-trace")
	buildHostProductResumeRefusalCLI(t, tool, "root-build")
	for _, mode := range []string{"partial", "lifecycle", "complete", "store_matrix"} {
		t.Run(mode, func(t *testing.T) { hostProductResumeRefusalFixture(t, "prior_"+mode, tool) })
	}
}

func priorCheckpointWork(t *testing.T, store, digest string) uint64 {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(store, "pages/state-*.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		var page struct{ LastCheckpoint []byte }
		if err := json.Unmarshal(raw, &page); err != nil {
			t.Fatal(err)
		}
		if fmt.Sprintf("sha256:%x", sha256.Sum256(page.LastCheckpoint)) != digest {
			continue
		}
		var checkpoint struct{ Charged struct{ Work uint64 } }
		if err := json.Unmarshal(page.LastCheckpoint, &checkpoint); err != nil {
			t.Fatal(err)
		}
		return checkpoint.Charged.Work
	}
	t.Fatal("no page with reported checkpoint")
	return 0
}

func replacePriorHumanField(t *testing.T, raw []byte, old, next string) []byte {
	t.Helper()
	if old == next || bytes.Count(raw, []byte(old)) != 1 {
		t.Fatal("missing or ambiguous rendered mutation precondition")
	}
	return bytes.Replace(raw, []byte(old), []byte(next), 1)
}

func buildHostProductResumeRefusalCLI(t *testing.T, tool, phase string) {
	t.Helper()
	started := time.Now()
	defer func() {
		t.Logf("HOST_PRODUCT_FIXTURE_TIMING phase=%s elapsed=%s", phase, time.Since(started))
	}()
	if raw, e := exec.Command("go", "build", "-o", tool, ".").CombinedOutput(); e != nil {
		t.Fatalf("build: %s %v", raw, e)
	}
}

func hostProductResumeRefusalFixture(t *testing.T, mode, tool string) {
	phase, started := "request-preparation", time.Now()
	// Log the active phase on Fatal as well as normal return. These are elapsed
	// durations, not CPU time; inclusive command phases include setup and cleanup.
	defer func() {
		if phase != "" {
			t.Logf("HOST_PRODUCT_FIXTURE_TIMING phase=%s elapsed=%s", phase, time.Since(started))
		}
	}()
	r, path, base := hostProductCLIRequestFixture(t)
	r.Configuration.MaxCalls = 2
	r.Configuration.ApprovalSHA256 = product.ConfigDigest(r.Configuration)
	r.RuntimeGrantSHA256 = hostProductRequestDigestV3(r)
	raw, _ := json.Marshal(r)
	if e := os.WriteFile(path, raw, 0600); e != nil {
		t.Fatal(e)
	}
	t.Logf("HOST_PRODUCT_FIXTURE_TIMING phase=%s elapsed=%s", phase, time.Since(started))
	phase = ""
	if tool == "" {
		tool = filepath.Join(base, "lsp-trace")
		buildHostProductResumeRefusalCLI(t, tool, "fixture-build")
	}
	// Includes setup, native acquisition, retained execution and joined cleanup.
	phase, started = "retained-core-inclusive", time.Now()
	first, e := runHostProductFixtureCommand(t, tool, "retained-core", path, r)
	t.Logf("HOST_PRODUCT_FIXTURE_TIMING phase=%s elapsed=%s", phase, time.Since(started))
	phase, started = "resume-preparation", time.Now()
	if e == nil || first.Status != "PAUSED_BUDGET" || first.Completed != 1 {
		t.Fatalf("pause prerequisite: %+v %v", first, e)
	}
	prior := map[string][]byte{}
	for _, paths := range [][2]string{first.MachinePaths, first.HumanPaths} {
		for _, p := range paths {
			b, e := os.ReadFile(filepath.Join(r.Configuration.Store, p))
			if e != nil {
				t.Fatal(e)
			}
			prior[p] = b
		}
	}
	claimPath := filepath.Join(r.Configuration.Store, "claim/claim-00000000.json")
	claim, e := os.ReadFile(claimPath)
	if e != nil {
		t.Fatal(e)
	}
	old := r.Configuration
	r.Configuration.StartBatch = first.NextBatch
	r.Configuration.AllowanceRevision++
	r.Configuration.PreviousConfigSHA256 = product.ConfigDigest(old)
	r.Configuration.MaxCalls = 40
	r.Configuration.ApprovalSHA256 = product.ConfigDigest(r.Configuration)
	if mode == "bootstrap" {
		r.BootstrapAllowance.LogicalBytes = 1
		r.BootstrapAllowance.ReadHashBytes = 1
		r.BootstrapAllowance.WriteBytes = 1
		r.BootstrapAllowance.Work = 1
	}
	r.RuntimeGrantSHA256 = hostProductRequestDigestV3(r)
	if mode == "runtime_grant" {
		r.RuntimeGrantSHA256 = "refused"
	}
	path = filepath.Join(base, "resume.json")
	raw, _ = json.Marshal(r)
	if e = os.WriteFile(path, raw, 0600); e != nil {
		t.Fatal(e)
	}
	sourcePath := filepath.Join(base, "source", "owned.go")
	source, e := os.ReadFile(sourcePath)
	if e != nil {
		t.Fatal(e)
	}
	original := prior
	observe := func(t *testing.T, mode string, trial int, direct bool) {
		prior := make(map[string][]byte, len(original)+4)
		for p, b := range original {
			prior[p] = b
		}
		expectedPrior := first
		if len(mode) > 6 && mode[:6] == "prior_" {
			fake := first
			fake.ReportRevision = 2
			fake.MachinePaths = [2]string{"result/report-00000003.json", "result/report-00000004.json"}
			fake.HumanPaths = [2]string{"result/inventory-00000003.md", "result/inventory-00000004.md"}
			switch mode {
			case "prior_candidate":
				fake.Candidates = append([]product.Candidate(nil), first.Candidates...)
				fake.Candidates[0].WorkingLabel = fmt.Sprintf("fabricated owner %d", trial)
			case "prior_lifecycle":
				// Progress binds observations, not the publication's path revision.
				// Both editions can cite the same genuine page. Check the actual
				// candidate revision and checkpoint, not just a page filename.
				pages, err := filepath.Glob(filepath.Join(old.Store, "pages/state-*.json"))
				if err != nil || len(pages) == 0 {
					t.Fatal("ASSERT_MATCHING_PROGRESS_PAGE", err)
				}
				body, err := os.ReadFile(pages[len(pages)-1])
				var page struct {
					Candidates                         []product.Candidate
					LastCheckpoint                     []byte
					Config                             product.Config
					LastStatus                         string
					Calls, RequestBytes, ResponseBytes int
				}
				if err != nil || json.Unmarshal(body, &page) != nil || len(page.Candidates) != 1 || len(page.LastCheckpoint) == 0 {
					t.Fatal("ASSERT_MATCHING_PROGRESS_PAGE")
				}
				matches := func(r product.Report) bool {
					return reflect.DeepEqual(page.Candidates, r.Candidates) &&
						fmt.Sprintf("sha256:%x", sha256.Sum256(page.LastCheckpoint)) == r.CheckpointSHA256 &&
						product.ConfigDigest(page.Config) == r.ConfigSHA256 && page.LastStatus == r.Status &&
						page.Calls == r.Spend.Calls && page.RequestBytes == r.Spend.RequestBytes && page.ResponseBytes == r.Spend.ResponseBytes
				}
				fake.Lifecycle.OriginalStopCalls = -1
				if !matches(fake) {
					t.Fatal("ASSERT_MATCHING_PROGRESS_SUCCESSOR")
				}
				wrong := fake
				wrong.Candidates = append([]product.Candidate(nil), fake.Candidates...)
				wrong.Candidates[0].Revision++
				if matches(wrong) {
					t.Fatal("ASSERT_PROGRESS_DISTINGUISHES_CANDIDATE_REVISION")
				}
				wrong = fake
				wrong.CheckpointSHA256 = ""
				if matches(wrong) {
					t.Fatal("ASSERT_PROGRESS_DISTINGUISHES_CHECKPOINT")
				}
			case "prior_checkpoint":
				fake.CheckpointSHA256 = fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(fmt.Sprint(trial))))
				// Keep the resume token coherent: the store must compare history,
				// not merely reject a stale self-reference.
				fake.Resume = fmt.Sprintf("%s:%d:%s", fake.Application, fake.Completed, fake.CheckpointSHA256)
				if first.CheckpointSHA256 == fake.CheckpointSHA256 {
					t.Fatal("checkpoint mutation absent")
				}
			case "prior_reservation":
				charged := priorCheckpointWork(t, old.Store, first.CheckpointSHA256)
				if charged == 0 || charged > fake.Spend.PolicyReservation.Work {
					t.Fatal("invalid checkpoint charge prerequisite")
				}
				fake.Spend.PolicyReservation.Work = uint64(trial) % charged
			case "prior_config":
				fake.ConfigSHA256 = fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(fmt.Sprint(trial))))
				if fake.ConfigSHA256 == first.ConfigSHA256 {
					t.Fatal("config mutation absent")
				}
			case "prior_status":
				fake.Status = "PROVISIONAL"
			}
			machine, _ := json.Marshal(fake)
			humanBytes := prior[first.HumanPaths[0]]
			if mode == "prior_candidate" {
				humanBytes = replacePriorHumanField(t, humanBytes, " | "+first.Candidates[0].WorkingLabel+": ", " | "+fake.Candidates[0].WorkingLabel+": ")
			}
			if mode == "prior_checkpoint" {
				humanBytes = replacePriorHumanField(t, humanBytes, "Checkpoint: `"+first.CheckpointSHA256+"`", "Checkpoint: `"+fake.CheckpointSHA256+"`")
			}
			if mode == "prior_status" {
				humanBytes = replacePriorHumanField(t, humanBytes, "inventory — PAUSED_BUDGET", "inventory — PROVISIONAL")
			}
			if mode == "prior_complete" {
				expectedPrior = fake
			}
			// Human views do not advertise their own paths; unchanged normal-report
			// fields regenerate identical bytes even in the higher namespace.
			for i, p := range []string{"result/report-00000003.json", "result/report-00000004.json", "result/inventory-00000003.md", "result/inventory-00000004.md"} {
				if mode == "prior_partial" && i > 0 {
					break
				}
				b := machine
				if i > 1 {
					b = humanBytes
				}
				if e = os.WriteFile(filepath.Join(r.Configuration.Store, p), b, 0600); e != nil {
					t.Fatal(e)
				}
				prior[p] = append([]byte(nil), b...)
			}
			if !direct {
				if e = os.WriteFile(sourcePath, append(source, []byte("// refused current source\n")...), 0600); e != nil {
					t.Fatal(e)
				}
			}
		}
		switch mode {
		case "source":
			if e = os.WriteFile(sourcePath, append(source, []byte("// changed pinned source\n")...), 0600); e != nil {
				t.Fatal(e)
			}
		case "corrupt_ledger":
			if e = os.WriteFile(filepath.Join(r.AuxiliaryRoot, "ledger", fmt.Sprintf("reservation-%020d.json", first.LedgerGeneration)), []byte("{}"), 0600); e != nil {
				t.Fatal(e)
			}
		case "stale_tip":
			if e = os.WriteFile(filepath.Join(r.AuxiliaryRoot, "ledger", fmt.Sprintf("reservation-%020d.json", first.LedgerGeneration+1)), []byte("{}"), 0600); e != nil {
				t.Fatal(e)
			}
		case "transfer":
			if e = os.Remove(filepath.Join(r.AuxiliaryRoot, "transfer.json")); e != nil {
				t.Fatal(e)
			}
		}
		t.Logf("HOST_PRODUCT_FIXTURE_TIMING phase=%s elapsed=%s", phase, time.Since(started))
		checkDelivery := func(t *testing.T, final product.Report) {
			t.Helper()
			if final.Profile != product.Profile || final.Status != "FAILED" || final.Failure == nil || final.Completed != first.Completed || final.Pending != first.Pending || final.Gaps != first.Gaps || !reflect.DeepEqual(final.Candidates, first.Candidates) {
				t.Fatalf("ASSERT_RESUME_ADMISSION_QUALIFIED_RETAINED_FAILURE: profile=%q status=%q completed=%d pending=%d failure=%+v", final.Profile, final.Status, final.Completed, final.Pending, final.Failure)
			}
			if final.Accepted || final.Authority != 0 || final.SourceCompleteness != "UNKNOWN" || final.FeatureIdentity != "UNRESOLVED" || final.AbsenceInference != "PROHIBITED" {
				t.Fatal("ASSERT_RESUME_NO_AUTHORITY_PROMOTION")
			}
			for p, before := range prior {
				after, e := os.ReadFile(filepath.Join(r.Configuration.Store, p))
				if e != nil || !bytes.Equal(before, after) {
					t.Fatal("ASSERT_RESUME_PRIOR_VIEWS_IMMUTABLE")
				}
			}
			after, e := os.ReadFile(claimPath)
			if e != nil || !bytes.Equal(claim, after) {
				t.Fatal("ASSERT_RESUME_NO_ORIGINAL_REPLAY")
			}
			for _, paths := range [][2]string{final.MachinePaths, final.HumanPaths} {
				if paths[0] == "" || paths[0] == first.MachinePaths[0] || paths[0] == first.HumanPaths[0] {
					t.Fatal("ASSERT_RESUME_NEW_IMMUTABLE_PAIR")
				}
				a, e := os.ReadFile(filepath.Join(r.Configuration.Store, paths[0]))
				if e != nil {
					t.Fatal(e)
				}
				b, e := os.ReadFile(filepath.Join(r.Configuration.Store, paths[1]))
				if e != nil || !bytes.Equal(a, b) {
					t.Fatal("ASSERT_RESUME_NEW_IMMUTABLE_PAIR")
				}
			}
			if final.LedgerTip != first.LedgerTip || final.LedgerGeneration != first.LedgerGeneration || final.Spend.Calls != first.Spend.Calls {
				t.Fatal("ASSERT_RESUME_PRIOR_LEDGER_OBSERVATION_NOT_RECOMPUTED")
			}
			// Inspect additive qualification via JSON so this regression compiles before repair.
			raw, _ = json.Marshal(final)
			var fields map[string]json.RawMessage
			json.Unmarshal(raw, &fields)
			var admission struct {
				CurrentValidation, LedgerValidation, SourceValidation, Coverage string
				PriorMachinePaths, PriorHumanPaths                              [2]string
			}
			if json.Unmarshal(fields["Admission"], &admission) != nil || admission.CurrentValidation != "FAILED" || admission.LedgerValidation != "UNKNOWN" || admission.SourceValidation != "UNKNOWN" || admission.Coverage != "PREVIOUS_REPORT_OBSERVATION" || admission.PriorMachinePaths != expectedPrior.MachinePaths || admission.PriorHumanPaths != expectedPrior.HumanPaths {
				t.Fatal("ASSERT_RESUME_PREVIOUS_NOT_CURRENT_VALIDATION")
			}
			if len(mode) > 6 && mode[:6] == "prior_" {
				var qualification struct{ PriorPublicationValidation string }
				if json.Unmarshal(fields["Admission"], &qualification) != nil || qualification.PriorPublicationValidation != map[bool]string{true: "LOCAL_CONSISTENCY_ONLY", false: "UNKNOWN"}[mode == "prior_complete"] {
					t.Fatal("ASSERT_INCOMPLETE_LATER_PUBLICATION_EXPLICIT_UNKNOWN")
				}
				for _, paths := range [][2]string{admission.PriorMachinePaths, admission.PriorHumanPaths} {
					a, err := os.ReadFile(filepath.Join(r.Configuration.Store, paths[0]))
					b, err2 := os.ReadFile(filepath.Join(r.Configuration.Store, paths[1]))
					if err != nil || err2 != nil || !bytes.Equal(a, b) {
						t.Fatal("ASSERT_ADMITTED_PRIOR_PATHS_EXIST_EXACT")
					}
				}
			}
		}
		if direct {
			got, err := product.DeliverEarlyFailure(r.Configuration, "CONTROLLED_EARLY_FAILURE", "RETAINED_ADMISSION_REFUSED")
			if err != nil || !reflect.DeepEqual(got.Spend, first.Spend) {
				t.Fatal("direct delivery/spend", err)
			}
			if got.Admission == nil || got.Admission.PriorMachinePaths != expectedPrior.MachinePaths || got.Admission.PriorHumanPaths != expectedPrior.HumanPaths {
				t.Fatalf("selected wrong quartet: want %v %v, got %+v", expectedPrior.MachinePaths, expectedPrior.HumanPaths, got.Admission)
			}
			checkDelivery(t, got)
			return
		}
		if mode == "prior_partial" || mode == "prior_complete" {
			if !t.Run("direct_delivery", func(t *testing.T) {
				forkHostProductResults(t, old.Store)
				got, err := product.DeliverEarlyFailure(r.Configuration, "CONTROLLED_EARLY_FAILURE", "RETAINED_ADMISSION_REFUSED")
				if err != nil {
					t.Fatalf("direct delivery: %v", err)
				}
				checkDelivery(t, got)
			}) {
				return
			}
		}
		phase, started = "resume-inclusive", time.Now()
		final, e := runHostProductFixtureCommand(t, tool, "resume", path, r)
		if exit, ok := e.(*exec.ExitError); !ok || exit.ExitCode() != 1 {
			t.Fatalf("expected resume exit 1: %v", e)
		}
		t.Logf("HOST_PRODUCT_FIXTURE_TIMING phase=%s elapsed=%s", phase, time.Since(started))
		phase = ""
		checkDelivery(t, final)
		if mode == "prior_lifecycle" {
			// Replay selection on the same genuine evidence, with a fresh result
			// directory. Preserve the entire negative CLI delivery untouched.
			started := time.Now()
			root := filepath.Join(old.Store, "result")
			if err := os.Rename(root, filepath.Join(base, "negative-result")); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(root, 0700); err != nil {
				t.Fatal(err)
			}
			valid := first
			valid.ReportRevision = 2
			valid.MachinePaths = [2]string{"result/report-00000003.json", "result/report-00000004.json"}
			valid.HumanPaths = [2]string{"result/inventory-00000003.md", "result/inventory-00000004.md"}
			for p, b := range prior {
				if p == valid.MachinePaths[0] || p == valid.MachinePaths[1] {
					b, e = json.Marshal(valid)
					if e != nil {
						t.Fatal(e)
					}
				}
				if err := os.WriteFile(filepath.Join(old.Store, p), b, 0600); err != nil {
					t.Fatal(err)
				}
			}
			positive, err := product.DeliverEarlyFailure(r.Configuration, "CONTROLLED_EARLY_FAILURE", "RETAINED_ADMISSION_REFUSED")
			if err != nil || positive.Admission == nil || positive.Admission.PriorPublicationValidation != "LOCAL_CONSISTENCY_ONLY" || positive.Admission.PriorMachinePaths != valid.MachinePaths || positive.Admission.PriorHumanPaths != valid.HumanPaths {
				t.Fatal("ASSERT_MATCHING_PROGRESS_VALID_SUCCESSOR_SELECTED", err)
			}
			t.Logf("HOST_PRODUCT_FIXTURE_TIMING phase=valid-selection-replay elapsed=%s", time.Since(started))
		}
		t.Log("ASSERT_RESUME_ADMISSION_QUALIFIED_RETAINED_FAILURE: PASS; controlled None_Model, no fresh source ownership")
	}
	if mode != "prior_store_matrix" {
		observe(t, mode, 0, false)
		return
	}
	// Fork only result bytes. Nothing below invokes a command, restores a grant,
	// or changes the source, claim, pages, or auxiliary ledger.
	for _, field := range []string{"candidate", "checkpoint", "reservation", "config", "status"} {
		for seed := 0; seed < 2; seed++ {
			// There is only one PAUSED_BUDGET -> PROVISIONAL status-only case.
			if field == "status" && seed != 0 {
				break
			}
			trial := rapid.IntRange(0, 1<<30).Example(seed + 1)
			if !t.Run(fmt.Sprintf("%s/%d/positive", field, trial), func(t *testing.T) {
				forkHostProductResults(t, old.Store)
				observe(t, "prior_complete", trial, true)
			}) {
				return
			}
			if !t.Run(fmt.Sprintf("%s/%d/mutation", field, trial), func(t *testing.T) {
				forkHostProductResults(t, old.Store)
				observe(t, "prior_"+field, trial, true)
			}) {
				return
			}
		}
	}
}
