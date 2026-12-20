//go:build darwin || linux

package publication

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"time"
)

const recoveryCompletionVersion = "lsp-trace.recovery-completion.v1"
const recoveryCompletionLimit = 4 << 20

// RecoveryCompletionBinding identifies a new recovery transaction, not a renewed
// semantic lease. Intent is the immutable intent digest; Plan is the owner's
// immutable plan/control binding (for example, an acknowledgement that pins
// the exact plan payload and full successor head). This primitive does not
// infer or verify payload identity from those opaque digest fields.
type RecoveryCompletionBinding struct {
	Intent, Plan string
}

type recoveryCompletionReceipt struct {
	Version, Candidate, Digest string
	Bytes                      int
	Recovery                   RecoveryCompletionBinding
	VerifiedAt                 int64
}

func decodeRecoveryReceipt(raw []byte, receipt *recoveryCompletionReceipt) error {
	if json.Unmarshal(raw, receipt) != nil {
		return ErrTimedCompletion
	}
	canonical, err := json.Marshal(receipt)
	if err != nil || !bytes.Equal(canonical, raw) {
		return ErrTimedCompletion
	}
	return nil
}

func validRecoveryCompletion(name string, binding []byte, recovery RecoveryCompletionBinding) bool {
	if !strings.HasPrefix(name, "inventory-recovery-completion-") || len(name) > 240 || strings.ContainsAny(name, "/\\") || len(binding) == 0 || len(binding) > recoveryCompletionLimit {
		return false
	}
	for _, d := range []string{recovery.Intent, recovery.Plan} {
		if !strings.HasPrefix(d, "sha256:") {
			return false
		}
		raw, err := hex.DecodeString(strings.TrimPrefix(d, "sha256:"))
		if err != nil || len(raw) != 32 || "sha256:"+hex.EncodeToString(raw) != d {
			return false
		}
	}
	return true
}

// PublishRecoveryCompletion is a recovery-only acceptance primitive, not a
// fallback for PublishTimedCompletion. The owner must hold its stable operation
// lock, validate its immutable intent/plan and charge a bounded recovery ledger.
// verifyOutput must freshly verify ALL planned output, not just the catalog.
// This primitive grants no source authority and does not validate that plan.
//
// An exact candidate may survive interruption. It is never accepted without an
// independently stored receipt, created after fresh output and candidate
// verification. Existing wrong candidates/receipts are left untouched. Repeated
// calls reverify output but preserve the original recovery verification time.
func PublishRecoveryCompletion(ctx context.Context, root *Root, name string, binding []byte, recovery RecoveryCompletionBinding, verifyOutput func(context.Context) error) error {
	if ctx == nil || ctx.Err() != nil || root == nil || verifyOutput == nil || !validRecoveryCompletion(name, binding, recovery) {
		return ErrTimedCompletion
	}
	// Detach the binding before calling owner code.
	binding = append([]byte(nil), binding...)
	old, err := ReadVerifiedBoundFileCheckedContext(ctx, root, name+".receipt", 4096)
	exists := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return ErrTimedCompletion
	}
	if exists && verifyRecoveryReceipt(ctx, root, name, binding, recovery, old) != nil {
		return ErrTimedCompletion
	}
	if err := verifyOutput(ctx); err != nil {
		return errors.Join(ErrTimedCompletion, err)
	}
	if ctx.Err() != nil {
		return ErrTimedCompletion
	}
	got, err := ReadVerifiedBoundFileCheckedContext(ctx, root, name, int64(len(binding)))
	if errors.Is(err, os.ErrNotExist) {
		if err = prepareTimedCompletion(ctx, root, name, binding); err != nil {
			return err
		}
	} else if err != nil || !bytes.Equal(got, binding) {
		return ErrTimedCompletion
	}
	// Reopen even a just-created candidate. A previously written candidate is not
	// proof that output verification happened, nor does it carry an old deadline.
	got, err = ReadVerifiedBoundFileCheckedContext(ctx, root, name, int64(len(binding)))
	if err != nil || !bytes.Equal(got, binding) {
		return ErrTimedCompletion
	}
	synced, err := root.SyncDirectory()
	if err != nil || !synced || ctx.Err() != nil {
		return ErrTimedCompletion
	}
	if exists {
		return VerifyRecoveryCompletionContext(ctx, root, name, binding, recovery)
	}
	proof := recoveryCompletionReceipt{recoveryCompletionVersion, name, DigestForTest(binding), len(binding), recovery, time.Now().UTC().UnixNano()}
	raw, err := json.Marshal(proof)
	if err != nil {
		return ErrTimedCompletion
	}
	receipt, err := CompareAndReplaceBoundFile(ctx, root, name+".receipt", BoundFilePredecessor{Absent: true}, raw, func(got []byte) error {
		if !bytes.Equal(got, raw) {
			return ErrTimedCompletion
		}
		return ctx.Err()
	})
	if err != nil || receipt == nil || !receipt.Committed || receipt.Outcome != CASOutcomeCommitted || !receiptComplete(receipt.BoundFileReceipt) {
		return errors.Join(ErrTimedCompletion, err)
	}
	return VerifyRecoveryCompletionContext(ctx, root, name, binding, recovery)
}

// VerifyRecoveryCompletion verifies the recovery receipt and exact candidate.
// Its caller must additionally verify the bound plan and publication artifacts.
// Ordinary timed and untimed readers deliberately do not accept this format.
func VerifyRecoveryCompletion(root *Root, name string, binding []byte, recovery RecoveryCompletionBinding) error {
	return VerifyRecoveryCompletionContext(context.Background(), root, name, binding, recovery)
}

func VerifyRecoveryCompletionContext(ctx context.Context, root *Root, name string, binding []byte, recovery RecoveryCompletionBinding) error {
	if ctx == nil || ctx.Err() != nil || root == nil || !validRecoveryCompletion(name, binding, recovery) {
		return ErrTimedCompletion
	}
	raw, err := ReadVerifiedBoundFileCheckedContext(ctx, root, name+".receipt", 4096)
	if err != nil {
		return ErrTimedCompletion
	}
	return verifyRecoveryReceipt(ctx, root, name, binding, recovery, raw)
}

func verifyRecoveryReceipt(ctx context.Context, root *Root, name string, binding []byte, recovery RecoveryCompletionBinding, raw []byte) error {
	var proof recoveryCompletionReceipt
	if decodeRecoveryReceipt(raw, &proof) != nil || proof.Version != recoveryCompletionVersion || proof.Candidate != name || proof.Digest != DigestForTest(binding) || proof.Bytes != len(binding) || proof.Recovery != recovery || proof.VerifiedAt <= 0 {
		return ErrTimedCompletion
	}
	got, err := ReadVerifiedBoundFileCheckedContext(ctx, root, name, int64(len(binding)))
	if err != nil || !bytes.Equal(got, binding) {
		return ErrTimedCompletion
	}
	return nil
}
