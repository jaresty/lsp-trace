//go:build darwin || linux

package main

import (
	"context"
	"encoding/hex"
	"errors"
	"io"
	"strings"

	ai "lsp-trace/internal/applicationinventory"
	"lsp-trace/internal/censusresult"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
)

const censusRecoveryGuidance = "Explicit publication repair, NOT Submit retry or a new Reviewer. Save the identical canonical recovery request before invoking recover-review; do not reconstruct its Answer, identity, corrected object from status. Task observes intent/receipt metadata only; Result separately records an attempt and verifies artifacts. Recovery v3 observes logical work without a byte or operation quota; interrupted observations remain unknown. Operator quiescence is an attestation, not authentication."

func censusRecoveryID(s string) bool {
	if len(s) != 64 {
		return false
	}
	b, e := hex.DecodeString(s)
	return e == nil && hex.EncodeToString(b) == s
}
func censusRecoveryOperation(s string) bool { return s == "recovery-binding" || s == "recover-review" }

func censusReadRecoveryRequest(ctx context.Context, input io.Reader, run, task string) (ai.ReviewerRecoveryRequest, error) {
	raw, e := readCensusDurableInputPolicy(ctx, input, 128<<10, false)
	if ctx != nil && ctx.Err() != nil {
		return ai.ReviewerRecoveryRequest{}, ctx.Err()
	}
	if e != nil || len(raw) > 128<<10 {
		return ai.ReviewerRecoveryRequest{}, ai.ErrReviewerRecoveryBinding
	}
	q, e := ai.DecodeReviewerRecoveryRequest(raw)
	if e != nil || q.Binding.RunID != run || q.Binding.SpentTaskID != task {
		return ai.ReviewerRecoveryRequest{}, ai.ErrReviewerRecoveryBinding
	}
	return q, nil
}

// Final fence is independent of task schema and decoration order. It cannot
// authorize repair; only owner-supplied supported-profile metadata can do so.
func censusRecoveryFence(t ai.DurableTask) ai.DurableTask {
	if t.ReviewerRecovery == nil {
		return t
	}
	ops := map[string][]string{}
	for _, name := range []string{"task", "current_task", "exact_task"} {
		if a := t.Contract.Operations[name]; len(a) > 0 {
			ops[name] = a
		}
	}
	if t.Status == "PUBLISHED" {
		if a := t.Contract.Operations["result"]; len(a) > 0 {
			ops["result"] = a
		}
	}
	if t.ReviewerRecovery.Eligible && t.Status == "UNCERTAIN_SPENT" {
		for _, name := range []string{"recovery_binding", "recover_review"} {
			if a := t.Contract.Operations[name]; len(a) > 0 {
				ops[name] = a
			}
		}
	}
	t.Contract.Operations = ops
	return t
}
func censusRecoveryTask(t ai.DurableTask, store string) ai.DurableTask {
	t = censusRecoveryFence(t)
	t.Contract.Operations = map[string][]string{"task": censusOwnerArgv(store, "task", t.RunID), "current_task": censusOwnerArgv(store, "task", t.RunID), "exact_task": censusOwnerArgv(store, "task", t.RunID, t.TaskID)}
	if t.Status == "PUBLISHED" {
		t.Contract.Operations["result"] = censusOwnerArgv(store, "result", t.RunID, t.TaskID)
	}
	if t.ReviewerRecovery.Eligible && t.Status == "UNCERTAIN_SPENT" && t.ReviewerRecovery.SpentTaskID == t.TaskID {
		t.Contract.Operations["recovery_binding"] = censusOwnerArgv(store, "recovery-binding", t.RunID, t.TaskID)
		t.Contract.Operations["recover_review"] = censusOwnerArgv(store, "recover-review", t.RunID, t.TaskID)
	}
	if !strings.Contains(t.Contract.Rules, censusRecoveryGuidance) {
		t.Contract.Rules += " " + censusRecoveryGuidance
	}
	return censusRecoveryFence(t)
}

type censusRecoveryBindingDocument struct {
	Schema     string
	Binding    ai.ReviewerRecoveryBinding
	Operations map[string][]string
	Rules      string
}

func censusRecoveryBinding(ctx context.Context, s ai.DurableStore, run, task, dir string) (censusRecoveryBindingDocument, error) {
	b, e := s.ReviewerPublicationRecoveryBinding(ctx, run)
	if e != nil {
		return censusRecoveryBindingDocument{}, e
	}
	if b.RunID != run || b.SpentTaskID != task {
		return censusRecoveryBindingDocument{}, ai.ErrReviewerRecoveryBinding
	}
	return censusRecoveryBindingDocument{"lsp-trace.reviewer-recovery-binding.v3", b, map[string][]string{"recover_review": censusOwnerArgv(dir, "recover-review", run, task), "current_task": censusOwnerArgv(dir, "task", run)}, censusRecoveryGuidance}, nil
}

func censusRecoveryCause(e error) string {
	switch {
	case errors.Is(e, context.Canceled):
		return "CANCELED"
	case errors.Is(e, context.DeadlineExceeded):
		return "DEADLINE"
	case errors.Is(e, cat.ErrObservationOverflowV3):
		return "OVERFLOW"
	case errors.Is(e, ai.ErrReviewerRecoveryAccounting):
		return "ACCOUNTING"
	case errors.Is(e, publication.ErrBoundFileBusy):
		return "BUSY"
	case errors.Is(e, ai.ErrReviewerRecoveryBinding):
		return "BINDING"
	case errors.Is(e, ai.ErrReviewerRecoveryUnsupported):
		return "UNSUPPORTED"
	case errors.Is(e, ai.ErrReviewerRecoveryOutput):
		return "OUTPUT"
	case errors.Is(e, ai.ErrReviewerRecoveryBudget):
		return "BUDGET"
	default:
		return "UNCONFIRMED"
	}
}
func writeCensusRecoveryFailure(w io.Writer, op string, reason censusresult.OperationReason, run string, e error) int {
	cause := censusRecoveryCause(e)
	if censusresult.IsOperationConfigReason(reason) {
		cause = "CONFIG"
	} else if reason == censusresult.InvalidOperation {
		cause = "INPUT"
	}
	d := censusresult.ReviewerRecoveryDiagnostic{OperationDiagnostic: censusresult.OperationDiagnostic{SchemaVersion: censusresult.ReviewerRecoveryDiagnosticSchemaVersion, Operation: op, Reason: reason, Action: "STOP"}, Cause: cause}
	if censusresult.IsOperationConfigReason(reason) {
		d.Action = "CORRECT_CONFIG"
	}
	if reason == censusresult.OperationUnconfirmed && run != "" {
		d.Action = "OBSERVE_CURRENT_TASK"
		d.Recovery = &censusresult.OperationRecovery{RunID: run, StoreContext: "SAME_SELECTION"}
	}
	raw, err := censusresult.MarshalReviewerRecoveryDiagnostic(d)
	if err != nil {
		return writeCensusOperationFailure(w, "unknown", censusresult.InvalidOperation, "")
	}
	_, _ = w.Write(raw)
	return 1
}
