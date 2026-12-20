//go:build darwin || linux

package applicationinventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"lsp-trace/internal/publication"
)

func TestReviewerRecoveryMissingDependency(t *testing.T) {
	for _, kind := range []string{"state", "proposal-view", "description", "candidate", "decision", "raw-candidate", "corrected"} {
		t.Run(kind, func(t *testing.T) {
			s, q, h := reviewerRecoveryFixture(t)
			b, e := recoveryBudget(context.Background())
			if e != nil {
				t.Fatal(e)
			}
			v, e := s.state(context.Background(), h, b)
			if e != nil {
				t.Fatal(e)
			}
			prefix, ref := "inventory-state-", h.State
			switch kind {
			case "proposal-view":
				prefix, ref = "inventory-proposal-view-", v.ProposalView.View
			case "description":
				prefix, ref = "inventory-description-", v.Descriptions[0]
			case "candidate":
				prefix, ref = descriptionCandidatePrefix, v.DescriptionHistory[0].Candidate
			case "decision":
				prefix, ref = descriptionDecisionPrefix, v.DescriptionHistory[0].Decision
			case "raw-candidate":
				raw, e := publication.ReadObject(s.Root, descriptionCandidatePrefix, v.DescriptionHistory[0].Candidate)
				if e != nil {
					t.Fatal(e)
				}
				var c DescriptionCandidate
				if json.Unmarshal(raw, &c) != nil {
					t.Fatal("candidate")
				}
				prefix, ref = descriptionRawPrefix, c.Raw
			case "corrected":
				prefix, ref = "inventory-catalog-", q.Corrected
			}
			if e = os.Remove(filepath.Join(s.Directory, prefix+ref.ID+".json")); e != nil {
				t.Fatal(e)
			}
			before := recoveryFiles(t, s.Directory)
			if _, e = s.RecoverReviewerPublication(context.Background(), q); e == nil {
				t.Fatal("P1 missing dependency accepted")
			}
			assertRecoveryRefusalOnlyAccounting(t, s, q.Binding.RunID, before)
		})
	}
}

func TestReviewerRecoveryLedgerTailMissing(t *testing.T) {
	s, q, _ := reviewerRecoveryFixture(t)
	task, e := s.RecoverReviewerPublication(context.Background(), q)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.Result(context.Background(), task.RunID, task.TaskID); e != nil {
		t.Fatal(e)
	}
	if e = os.Remove(filepath.Join(s.Directory, recoveryName(task.RunID, "debit-002"))); e != nil {
		t.Fatal(e)
	}
	before := recoveryFiles(t, s.Directory)
	if _, e = s.Result(context.Background(), task.RunID, task.TaskID); e == nil {
		t.Fatal("P2 deleted debit refunded spend")
	}
	if !reflect.DeepEqual(before, recoveryFiles(t, s.Directory)) {
		t.Fatal("P2 corrupt ledger mutated")
	}
}

func TestReviewerRecoveryUnsupportedProfile(t *testing.T) {
	for _, kind := range []string{"stream", "commitment", "ordinary", "not-exact", "prepared-owner"} {
		t.Run(kind, func(t *testing.T) {
			s, q, h := reviewerRecoveryFixture(t)
			switch kind {
			case "stream":
				h.Completion.StreamUpper = 1
			case "commitment":
				h.Completion.CommitmentReview = true
			case "ordinary":
				h.Completion.OrdinaryV1Upper = 1
			case "not-exact":
				h.DescriptionReview = ""
			case "prepared-owner":
				h.PreparedPartitionOwner = strings.Repeat("b", 64)
			}
			if recoveryProfile(h) {
				t.Fatal("P1 unsupported profile admitted")
			}
			// A substituted raw head is never authenticated as an alternate profile.
			raw, e := encodeInventoryHead(h)
			if e != nil {
				t.Fatal(e)
			}
			b, e := recoveryBudget(context.Background())
			if e != nil {
				t.Fatal(e)
			}
			before := recoveryFiles(t, s.Directory)
			if _, _, _, e = s.validateReviewerRecovery(context.Background(), q, h, raw, b); e == nil {
				t.Fatal("P1 unsupported head validated")
			}
			if !reflect.DeepEqual(before, recoveryFiles(t, s.Directory)) {
				t.Fatal("P1 unsupported validation mutated")
			}
		})
	}
}

func TestReviewerRecoveryCandidateReceiptGuard(t *testing.T) {
	for _, kind := range []string{"candidate-only", "wrong-candidate", "wrong-receipt"} {
		t.Run(kind, func(t *testing.T) {
			s, q, _ := reviewerRecoveryFixture(t)
			stop := errors.New("stop")
			_, err := s.recoverReviewerPublication(context.Background(), q, func(stage string) error {
				if stage == "head-CAS" {
					return stop
				}
				return nil
			})
			if !errors.Is(err, stop) {
				t.Fatal(err)
			}
			_, plan, err := s.loadRecovery(q.Binding.RunID)
			if err != nil {
				t.Fatal(err)
			}
			name := plan.Head.Acceptance
			binding := inventoryAcceptance(plan.Head)
			candidate := binding
			if kind == "wrong-candidate" {
				candidate = []byte("wrong candidate")
			}
			install := func(selector string, raw []byte) {
				t.Helper()
				r, e := publication.CompareAndReplaceBoundFile(context.Background(), s.Root, selector, publication.BoundFilePredecessor{Absent: true}, raw, func(got []byte) error {
					if !bytes.Equal(got, raw) {
						return ErrReviewerRecoveryBinding
					}
					return nil
				})
				if e != nil || r == nil || !r.Committed {
					t.Fatal("candidate fixture", e)
				}
			}
			install(name, candidate)
			if kind == "wrong-receipt" {
				install(name+".receipt", []byte("wrong receipt"))
			}
			if s.accepted(plan.Head) == nil {
				t.Fatal("P6 unverified candidate accepted")
			}
			before := recoveryFiles(t, s.Directory)
			if _, err = s.Result(context.Background(), q.Binding.RunID, plan.Head.TaskID); err == nil {
				t.Fatal("P6 candidate-only Result accepted")
			}
			if !reflect.DeepEqual(before, recoveryFiles(t, s.Directory)) {
				t.Fatal("P6 unaccepted Result changed store")
			}
			task, err := s.RecoverReviewerPublication(context.Background(), q)
			if kind == "candidate-only" {
				if err != nil || task.TaskID != plan.Head.TaskID {
					t.Fatal("P7 exact candidate failed to resume", err)
				}
				if _, err = s.Result(context.Background(), task.RunID, task.TaskID); err != nil {
					t.Fatal("P6 resumed candidate Result", err)
				}
			} else {
				if err == nil {
					t.Fatal("P6 wrong acceptance material accepted")
				}
				got, e := publication.ReadVerifiedBoundFileChecked(s.Root, name, int64(len(candidate)))
				if e != nil || !bytes.Equal(got, candidate) {
					t.Fatal("P6 wrong candidate changed", e)
				}
				if kind == "wrong-receipt" {
					got, e = publication.ReadVerifiedBoundFileChecked(s.Root, name+".receipt", 4096)
					if e != nil || string(got) != "wrong receipt" {
						t.Fatal("P6 wrong receipt changed", e)
					}
				}
			}
		})
	}
}

func TestReviewerRecoveryChangedIntent(t *testing.T) {
	s, q, _ := reviewerRecoveryFixture(t)
	if _, err := s.RecoverReviewerPublication(context.Background(), q); err != nil {
		t.Fatal(err)
	}
	id, err := newDurableID()
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*ReviewerRecoveryRequest){func(x *ReviewerRecoveryRequest) { x.RecoveryID = id }, func(x *ReviewerRecoveryRequest) { x.Reason = "different reason" }, func(x *ReviewerRecoveryRequest) { x.AnswerSHA256 = "changed" }} {
		bad := q
		change(&bad)
		before := recoveryFiles(t, s.Directory)
		if _, err := s.RecoverReviewerPublication(context.Background(), bad); err == nil {
			t.Fatal("P1 changed intent accepted")
		}
		if !reflect.DeepEqual(before, recoveryFiles(t, s.Directory)) {
			t.Fatal("P1 changed intent mutated store")
		}
	}
}

func TestReviewerRecoveryPlanTampering(t *testing.T) {
	for _, kind := range []string{"head", "report", "manifest", "artifact", "state"} {
		t.Run(kind, func(t *testing.T) {
			s, q, _ := reviewerRecoveryFixture(t)
			stop := errors.New("stop")
			_, e := s.recoverReviewerPublication(context.Background(), q, func(stage string) error {
				if stage == "plan" {
					return stop
				}
				return nil
			})
			if !errors.Is(e, stop) {
				t.Fatal(e)
			}
			_, plan, e := s.loadRecovery(q.Binding.RunID)
			if e != nil {
				t.Fatal(e)
			}
			_, headBefore, e := s.head(q.Binding.RunID)
			if e != nil {
				t.Fatal(e)
			}
			switch kind {
			case "head":
				plan.Head.Used++
			case "report":
				plan.Report.CallerBytes++
				changed, _ := json.Marshal(plan.Report)
				if e = os.WriteFile(filepath.Join(s.Directory, "inventory-report-"+plan.Head.Report.ID+".json"), changed, 0600); e != nil {
					t.Fatal(e)
				}
			case "manifest":
				plan.Manifest = append(plan.Manifest, ' ')
				if e = os.WriteFile(filepath.Join(s.Directory, "inventory-publication-manifest-"+plan.Head.Manifest.ID+".json"), plan.Manifest, 0600); e != nil {
					t.Fatal(e)
				}
			case "artifact":
				if e = os.WriteFile(filepath.Join(s.Directory, recoveryArtifactPrefixes[4]+plan.ArtifactRefs[4].Object.ID+".json"), []byte(`{}`), 0600); e != nil {
					t.Fatal(e)
				}
			case "state":
				plan.Head.State.Bytes++
			}
			raw, _ := json.Marshal(plan)
			if e = os.WriteFile(filepath.Join(s.Directory, recoveryName(q.Binding.RunID, "plan")), raw, 0600); e != nil {
				t.Fatal(e)
			}
			if _, e = s.RecoverReviewerPublication(context.Background(), q); e == nil {
				t.Fatal("P3 modified frozen plan accepted")
			}
			_, headAfter, e := s.head(q.Binding.RunID)
			if e != nil || !reflect.DeepEqual(headBefore, headAfter) {
				t.Fatal("P3 plan refusal changed original head", e)
			}
			if _, e = os.Lstat(filepath.Join(s.Directory, "inventory-output-"+q.Binding.RunID)); !errors.Is(e, os.ErrNotExist) {
				t.Fatal("P3 plan refusal published", e)
			}
		})
	}
}

func TestReviewerRecoveryClosedRequest(t *testing.T) {
	s, q, _ := reviewerRecoveryFixture(t)
	raw, e := json.Marshal(q)
	if e != nil {
		t.Fatal(e)
	}
	got, e := DecodeReviewerRecoveryRequest(raw)
	if e != nil || !reflect.DeepEqual(got, q) {
		t.Fatal("P1 closed request roundtrip", e)
	}
	for _, bad := range [][]byte{append(append([]byte(nil), raw[:len(raw)-1]...), []byte(`,"Unknown":true}`)...), append(append([]byte(nil), raw...), []byte(` {}`)...), []byte(`null`)} {
		before := recoveryFiles(t, s.Directory)
		invalid, decodeErr := DecodeReviewerRecoveryRequest(bad)
		if decodeErr == nil || !reflect.DeepEqual(invalid, ReviewerRecoveryRequest{}) {
			t.Fatal("P1 open request accepted or partially decoded request exposed")
		}
		if !reflect.DeepEqual(before, recoveryFiles(t, s.Directory)) {
			t.Fatal("P1 decoder mutated store")
		}
	}
}

func TestReviewerRecoveryAbruptPublication(t *testing.T) {
	for _, cut := range []string{"publication:write:manifest.json", "published", "head-CAS"} {
		t.Run(cut, func(t *testing.T) {
			s, q, _ := reviewerRecoveryFixture(t)
			dir := t.TempDir()
			if e := os.Chmod(dir, 0700); e != nil {
				t.Fatal(e)
			}
			request := filepath.Join(dir, "request.json")
			raw, _ := json.Marshal(q)
			if e := os.WriteFile(request, raw, 0600); e != nil {
				t.Fatal(e)
			}
			exe, e := os.Executable()
			if e != nil {
				t.Fatal(e)
			}
			cmd := exec.Command(exe, "-test.run=^TestReviewerRecoveryProcessConcurrency$", "-test.count=1")
			cmd.Env = append(os.Environ(), "REVIEWER_OWNER_TEST_STORE="+s.Directory, "REVIEWER_OWNER_TEST_REQUEST="+request, "REVIEWER_OWNER_TEST_CUT="+cut)
			output, e := cmd.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(e, &exit) || exit.ExitCode() != 73 {
				t.Fatalf("P7 abrupt cut %v %s", e, output)
			}
			_, plan, e := s.loadRecovery(q.Binding.RunID)
			if e != nil {
				t.Fatal(e)
			}
			dest := filepath.Join(s.Directory, "inventory-output-"+q.Binding.RunID)
			before := recoveryFiles(t, dest)
			dirBefore, statErr := os.Lstat(dest)
			if statErr != nil {
				t.Fatal(statErr)
			}
			task, e := s.RecoverReviewerPublication(context.Background(), q)
			if cut == "publication:write:manifest.json" {
				if !errors.Is(e, ErrReviewerRecoveryOutput) || !reflect.DeepEqual(before, recoveryFiles(t, dest)) {
					t.Fatal("P5 abrupt partial adopted or modified", e)
				}
				return
			}
			if e != nil || task.TaskID != plan.Head.TaskID {
				t.Fatal("P7 abrupt complete output did not converge", e)
			}
			dirAfter, statErr := os.Lstat(dest)
			if statErr != nil || !os.SameFile(dirBefore, dirAfter) || !reflect.DeepEqual(before, recoveryFiles(t, dest)) {
				t.Fatal("P5 exact output republished instead of adopted")
			}

			if _, e = s.Result(context.Background(), task.RunID, task.TaskID); e != nil {
				t.Fatal("P6 abrupt result", e)
			}
		})
	}
}

func TestReviewerRecoveryConcurrentCalls(t *testing.T) {
	s, q, _ := reviewerRecoveryFixture(t)
	type outcome struct {
		task DurableTask
		err  error
	}
	start := make(chan struct{})
	results := make(chan outcome, 6)
	for n := 0; n < 6; n++ {
		go func() {
			<-start
			task, err := s.RecoverReviewerPublication(context.Background(), q)
			results <- outcome{task, err}
		}()
	}
	close(start)
	all := make([]outcome, 6)
	for n := range all {
		all[n] = <-results
	}
	var successor string
	for _, r := range all {
		if errors.Is(r.err, publication.ErrBoundFileBusy) {
			continue
		}
		if r.err != nil {
			t.Fatal("P4 concurrent owner", r.err)
		}
		if successor != "" && successor != r.task.TaskID {
			t.Fatal("P7 concurrent successors diverged")
		}
		successor = r.task.TaskID
	}
	if successor == "" {
		t.Fatal("P4 no owner completed")
	}
	if _, err := s.Result(context.Background(), q.Binding.RunID, successor); err != nil {
		t.Fatal("P6 concurrent Result", err)
	}
}

func TestReviewerRecoveryProcessConcurrency(t *testing.T) {
	if dir := os.Getenv("REVIEWER_OWNER_TEST_STORE"); dir != "" {
		raw, e := os.ReadFile(os.Getenv("REVIEWER_OWNER_TEST_REQUEST"))
		if e != nil {
			t.Fatal(e)
		}
		var q ReviewerRecoveryRequest
		if json.Unmarshal(raw, &q) != nil {
			t.Fatal("request")
		}
		root, e := publication.OpenRoot(dir)
		if e != nil {
			t.Fatal(e)
		}
		defer root.Close()
		store := DurableStore{Root: root, Directory: dir}
		var task DurableTask
		if cut := os.Getenv("REVIEWER_OWNER_TEST_CUT"); cut != "" {
			task, e = store.recoverReviewerPublication(context.Background(), q, func(stage string) error {
				if stage == cut {
					os.Exit(73)
				}
				return nil
			})
		} else {
			task, e = store.RecoverReviewerPublication(context.Background(), q)
		}
		if errors.Is(e, publication.ErrBoundFileBusy) {
			t.Log("P4 concurrent owner busy; no replay")
			return
		}
		if e != nil {
			t.Fatal("P4 process recovery", e)
		}
		fmt.Println("RECOVERED", task.TaskID)
		return
	}
	s, q, _ := reviewerRecoveryFixture(t)
	dir := t.TempDir()
	if e := os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	request := filepath.Join(dir, "request.json")
	raw, _ := json.Marshal(q)
	if e := os.WriteFile(request, raw, 0600); e != nil {
		t.Fatal(e)
	}
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	commands := make([]*exec.Cmd, 2)
	for i := range commands {
		commands[i] = exec.Command(exe, "-test.run=^TestReviewerRecoveryProcessConcurrency$", "-test.count=1")
		commands[i].Env = append(os.Environ(), "REVIEWER_OWNER_TEST_STORE="+s.Directory, "REVIEWER_OWNER_TEST_REQUEST="+request)
	}
	results := make(chan error, 2)
	for _, command := range commands {
		go func(c *exec.Cmd) {
			out, e := c.CombinedOutput()
			if e != nil {
				results <- fmt.Errorf("%w: %s", e, out)
			} else {
				results <- nil
			}
		}(command)
	}
	for range commands {
		if e := <-results; e != nil {
			t.Fatal(e)
		}
	}
	task, e := s.RecoverReviewerPublication(context.Background(), q)
	if e != nil {
		t.Fatal("P4 converged recovery", e)
	}
	_, plan, e := s.loadRecovery(q.Binding.RunID)
	if e != nil || plan.Head.TaskID != task.TaskID {
		t.Fatal("P7 process convergence", e)
	}
	if _, e = s.Result(context.Background(), task.RunID, task.TaskID); e != nil {
		t.Fatal("P6 process result", e)
	}
}
