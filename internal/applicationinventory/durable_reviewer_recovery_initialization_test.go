//go:build darwin || linux

package applicationinventory

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestReviewerRecoveryV3IntentRefused(t *testing.T) {
	s, q, h := reviewerRecoveryFixture(t)
	q.Binding.Version = "lsp-trace.reviewer-publication-recovery.v3"
	raw, _ := json.Marshal(q)
	if _, e := DecodeReviewerRecoveryRequest(raw); e == nil {
		t.Fatal("P4 v3 request accepted")
	}
	head, _ := encodeInventoryHead(h)
	old := reviewerRecoveryIntent{"lsp-trace.reviewer-publication-recovery.v3", q, head, h.State, "UNKNOWN"}
	raw, _ = json.Marshal(old)
	path := filepath.Join(s.Directory, recoveryName(h.RunID, "intent"))
	if e := os.WriteFile(path, raw, 0600); e != nil {
		t.Fatal(e)
	}
	q.Binding.Version = ReviewerRecoveryVersion
	if _, e := s.RecoverReviewerPublication(context.Background(), q); e == nil {
		t.Fatal("P4 v3 intent reinterpreted")
	}
	got, _ := os.ReadFile(path)
	if string(got) != string(raw) {
		t.Fatal("P4 v3 artifact modified")
	}
}

func TestReviewerRecoveryInitializationCorruption(t *testing.T) {
	for _, kind := range []string{"begin", "tip", "admission", "lost-admitted-tip"} {
		t.Run(kind, func(t *testing.T) {
			s, q, _ := reviewerRecoveryFixture(t)
			stop := errors.New("initialization stop")
			_, e := s.recoverReviewerPublication(context.Background(), q, func(at string) error {
				if at == "initial-admitted" {
					return stop
				}
				return nil
			})
			if !errors.Is(e, stop) {
				t.Fatal(e)
			}
			name := recoveryAttemptName(q.Binding.RunID, 1)
			switch kind {
			case "tip", "lost-admitted-tip":
				name = recoveryName(q.Binding.RunID, "ledger-tip")
			case "admission":
				name = recoveryName(q.Binding.RunID, "admitted")
			}
			if kind == "lost-admitted-tip" {
				e = os.Remove(filepath.Join(s.Directory, name))
			} else {
				e = os.WriteFile(filepath.Join(s.Directory, name), []byte(`{}`), 0600)
			}
			if e != nil {
				t.Fatal(e)
			}
			before := recoveryFiles(t, s.Directory)
			if _, e = s.RecoverReviewerPublication(context.Background(), q); e == nil {
				t.Fatal("P1 acknowledged initialization corruption accepted")
			}
			after := recoveryFiles(t, s.Directory)
			if len(after) != len(before) {
				t.Fatal("P1 accounting loss repaired")
			}
			for k, v := range before {
				if string(after[k]) != string(v) {
					t.Fatal("P1 accounting loss changed", k)
				}
			}
		})
	}
}

func TestReviewerRecoveryInitializationCanceled(t *testing.T) {
	s, q, _ := reviewerRecoveryFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	_, e := s.recoverReviewerPublication(ctx, q, func(at string) error {
		if at == "initial-intent" {
			cancel()
			return ctx.Err()
		}
		return nil
	})
	cancel()
	if !errors.Is(e, context.Canceled) {
		t.Fatal("P1 cancellation cut", e)
	}
	task, e := s.RecoverReviewerPublication(context.Background(), q)
	if e != nil {
		t.Fatal(e)
	}
	r, e := s.Result(context.Background(), task.RunID, task.TaskID)
	if e != nil || r.ReviewerRecovery.UnobservedOperations != 1 {
		t.Fatal("P1 canceled initialization not retained", e)
	}
}

func TestReviewerRecoveryInitializationCuts(t *testing.T) {
	for _, cut := range []string{"initial-intent", "initial-begin", "initial-tip", "initial-admitted"} {
		t.Run(cut, func(t *testing.T) {
			s, q, h := reviewerRecoveryFixture(t)
			raw, _ := json.Marshal(q)
			request := filepath.Join(t.TempDir(), "request.json")
			if e := os.WriteFile(request, raw, 0600); e != nil {
				t.Fatal(e)
			}
			exe, e := os.Executable()
			if e != nil {
				t.Fatal(e)
			}
			cmd := exec.Command(exe, "-test.run=^TestReviewerRecoveryProcessConcurrency$", "-test.count=1")
			cmd.Env = append(os.Environ(), "REVIEWER_OWNER_TEST_STORE="+s.Directory, "REVIEWER_OWNER_TEST_REQUEST="+request, "REVIEWER_OWNER_TEST_CUT="+cut)
			out, e := cmd.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(e, &exit) || exit.ExitCode() != 73 {
				t.Fatalf("P1 missing actual initialization cut: %v %s", e, out)
			}
			before, e := os.ReadFile(filepath.Join(s.Directory, recoveryName(h.RunID, "intent")))
			if e != nil {
				t.Fatal(e)
			}
			task, e := s.RecoverReviewerPublication(context.Background(), q)
			if e != nil {
				t.Fatal("P1 initialization did not resume", e)
			}
			after, _ := os.ReadFile(filepath.Join(s.Directory, recoveryName(h.RunID, "intent")))
			if string(before) != string(after) {
				t.Fatal("P1 intent changed")
			}
			report, e := s.Result(context.Background(), task.RunID, task.TaskID)
			if e != nil {
				t.Fatal(e)
			}
			a := report.ReviewerRecovery
			if task.Sequence != h.Sequence+1 || task.PreviousTaskID != h.TaskID || a.Operations != 3 || a.ObservedOperations != 2 || a.UnobservedOperations != 1 || a.ObservedBytes == 0 {
				t.Fatal("P1 interrupted initialization was erased", a)
			}
			if e = os.Remove(filepath.Join(s.Directory, recoveryName(h.RunID, "ledger-tip"))); e != nil {
				t.Fatal(e)
			}
			if _, e = s.RecoverReviewerPublication(context.Background(), q); !errors.Is(e, ErrReviewerRecoveryAccounting) {
				t.Fatal("P1 acknowledged ledger loss reinitialized", e)
			}
		})
	}
}
