//go:build darwin || linux

package publication

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func recoveryCompletionFixture(t *testing.T) (*Root, string, []byte, RecoveryCompletionBinding) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return root, "inventory-recovery-completion-test", []byte("exact planned successor"), RecoveryCompletionBinding{DigestForTest([]byte("intent")), DigestForTest([]byte("plan"))}
}

func TestRecoveryCompletionCandidateResume(t *testing.T) {
	root, name, binding, recovery := recoveryCompletionFixture(t)
	ctx := context.Background()
	if err := prepareTimedCompletion(ctx, root, name, binding); err != nil {
		t.Fatal(err)
	}
	if VerifyRecoveryCompletion(root, name, binding, recovery) == nil {
		t.Fatal("P6 candidate-only accepted")
	}
	calls := 0
	verify := func(context.Context) error { calls++; return nil }
	if err := PublishRecoveryCompletion(ctx, root, name, binding, recovery, verify); err != nil {
		t.Fatal("P6 interrupted candidate cannot complete after fresh verification:", err)
	}
	if calls != 1 {
		t.Fatal("P6 output not freshly verified")
	}
	if err := VerifyRecoveryCompletion(root, name, binding, recovery); err != nil {
		t.Fatal("P6 receipt rejected", err)
	}
	before, err := ReadVerifiedBoundFileChecked(root, name+".receipt", 4096)
	if err != nil {
		t.Fatal(err)
	}
	if err := PublishRecoveryCompletion(ctx, root, name, binding, recovery, verify); err != nil {
		t.Fatal(err)
	}
	after, err := ReadVerifiedBoundFileChecked(root, name+".receipt", 4096)
	if err != nil || !bytes.Equal(before, after) || calls != 2 {
		t.Fatal("P6 repeated receipt replaced or output not verified", err)
	}
	if VerifyTimedCompletion(root, name, binding, time.Now().Add(time.Minute)) == nil || VerifyUntimedCompletion(root, name, binding) == nil {
		t.Fatal("P6 recovery receipt admitted by ordinary acceptance")
	}
	t.Log("P6 recovery candidate resume and separate acceptance PASS")
}

func TestRecoveryCompletionRefusals(t *testing.T) {
	for _, kind := range []string{"output", "nil-verifier", "canceled", "candidate", "receipt", "ordinary-name", "intent", "plan", "oversize"} {
		t.Run(kind, func(t *testing.T) {
			root, name, binding, recovery := recoveryCompletionFixture(t)
			ctx := context.Background()
			verify := func(context.Context) error { return nil }
			switch kind {
			case "output":
				verify = func(context.Context) error { return errors.New("fixture verification failed") }
			case "nil-verifier":
				verify = nil
			case "canceled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			case "candidate":
				if err := prepareTimedCompletion(ctx, root, name, []byte("wrong")); err != nil {
					t.Fatal(err)
				}
			case "receipt":
				if _, err := PublishBoundFile(root, name+".receipt", []byte("wrong"), func([]byte) error { return nil }); err != nil {
					t.Fatal(err)
				}
			case "ordinary-name":
				name = "ordinary-completion"
			case "intent":
				recovery.Intent = "wrong"
			case "plan":
				recovery.Plan = "wrong"
			case "oversize":
				binding = make([]byte, (4<<20)+1)
			}
			if err := PublishRecoveryCompletion(ctx, root, name, binding, recovery, verify); err == nil {
				t.Fatal("P6 invalid recovery completion accepted", kind)
			}
			if VerifyRecoveryCompletion(root, name, binding, recovery) == nil {
				t.Fatal("P6 refusal accepted by readback", kind)
			}
			if kind == "candidate" {
				got, err := ReadVerifiedBoundFileChecked(root, name, 4096)
				if err != nil || string(got) != "wrong" {
					t.Fatal("P6 unknown candidate changed", err)
				}
			}
			if kind == "receipt" {
				got, err := ReadVerifiedBoundFileChecked(root, name+".receipt", 4096)
				if err != nil || string(got) != "wrong" {
					t.Fatal("P6 unknown receipt changed", err)
				}
			}
		})
	}
}

func TestRecoveryCompletionBindingAndTime(t *testing.T) {
	root, name, binding, recovery := recoveryCompletionFixture(t)
	ctx := context.Background()
	before := time.Now().UnixNano()
	if err := PublishRecoveryCompletion(ctx, root, name, binding, recovery, func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	raw, err := ReadVerifiedBoundFileChecked(root, name+".receipt", 4096)
	if err != nil {
		t.Fatal(err)
	}
	var receipt recoveryCompletionReceipt
	if decodeRecoveryReceipt(raw, &receipt) != nil || receipt.VerifiedAt < before || receipt.VerifiedAt > time.Now().UnixNano() {
		t.Fatal("P6 verification time is not current")
	}
	for _, wrong := range []RecoveryCompletionBinding{{DigestForTest([]byte("other")), recovery.Plan}, {recovery.Intent, DigestForTest([]byte("other"))}} {
		if VerifyRecoveryCompletion(root, name, binding, wrong) == nil {
			t.Fatal("P6 substituted recovery identity accepted")
		}
	}
	if VerifyRecoveryCompletion(root, name, []byte("other successor"), recovery) == nil {
		t.Fatal("P6 substituted successor accepted")
	}
	t.Log("P6 receipt exact binding and current verification time PASS")
}
