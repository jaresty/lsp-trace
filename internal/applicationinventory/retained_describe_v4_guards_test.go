//go:build darwin || linux

package applicationinventory

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	dr "lsp-trace/internal/describerequest"
	dw "lsp-trace/internal/describeworker"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	tp "lsp-trace/internal/targetpacket"
)

type referenceEvidenceV4Test struct {
	Schema, RunID, LeadID, Interpreter string
	Unit                               tp.PrivateSourceUnit
	Request                            dr.Record
	Host                               dw.ResponseHostV2
	Limits                             dw.SuppliedResponseLimits
	Trace                              json.RawMessage
}

func v4Context(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func TestRetainedDescribeV4Publication(t *testing.T) {
	s, oldTask := referenceV3SmallFixture(t)
	ctx := v4Context(t)
	before, err := s.Work(ctx, oldTask.RunID)
	if err != nil {
		t.Fatal(err)
	}
	oldPacket, err := s.RecordPacket(ctx, before.Records[0].Binding)
	if err != nil {
		t.Fatal(err)
	}
	// Exercise nonzero historic read reservations and delivery spending.
	if _, err = s.Read(ctx, oldTask.RunID, oldTask.TaskID, "input", 0, 128); err != nil {
		t.Fatal(err)
	}
	oldHead, _, err := s.headContext(ctx, oldTask.RunID)
	if err != nil {
		t.Fatal(err)
	}
	oldState, err := publication.ReadObject(s.Root, "inventory-state-", oldHead.State)
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.ReconcileRetainedWorkspaceDescribeV4(ctx, oldTask.RunID, oldTask.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	h, _, err := s.headContext(ctx, task.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if h.Delivery.Next != 0 || h.DeliverySpent != oldHead.DeliverySpent || h.Completion.PreparationUsed != oldHead.Completion.PreparationUsed || h.SuccessorReserve != oldHead.SuccessorReserve || h.SuccessorPackets != oldHead.SuccessorPackets || !reflect.DeepEqual(h.Completion.Adapters, oldHead.Completion.Adapters) {
		t.Fatal("P3 historical reservations changed")
	}
	if task.Contract.RetainedDescribeContract != dr.RetainedDescribeContractV4 || strings.Contains(task.Contract.Rules, "Read the entire input before judging.") {
		t.Fatal("P2 task selector/instructions mismatch")
	}
	after, err := s.Work(ctx, task.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if len(after.Records) != 2 {
		t.Fatal("controlled fixture expected two roots")
	}
	packet, err := s.RecordPacket(ctx, after.Records[0].Binding)
	if err != nil {
		t.Fatal(err)
	}
	oldManifest, err := sc.ParseRetainedWorkspaceReferenceEvidenceV3(oldPacket.Evidence, task.RunID, before.Records[0].LeadID)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := sc.ParseRetainedWorkspaceReferenceEvidenceV4(packet.Evidence, task.RunID, after.Records[0].LeadID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(oldManifest, manifest) {
		t.Fatal("P2 V4 changed backing identity")
	}
	if _, err = sc.ParseRetainedWorkspaceReferenceEvidenceV3(packet.Evidence, task.RunID, after.Records[0].LeadID); err == nil {
		t.Fatal("P2 V4 accepted as V3")
	}
	if _, err = s.SubmitRecord(ctx, task.TaskID, before.Records[0].Binding, recordAnswer()); err == nil {
		t.Fatal("P3 old binding admitted on new task")
	}
	if _, err = s.SubmitRecord(ctx, oldTask.TaskID, after.Records[0].Binding, recordAnswer()); err == nil {
		t.Fatal("P3 new binding admitted on old task")
	}
	if _, err = s.RecordRead(ctx, task.TaskID, after.Records[0].Binding, "shared-context", 0, 128); err != nil {
		t.Fatal("P2 V4 reference read", err)
	}
	if s.accepted(oldHead) != nil {
		t.Fatal("P3 old acceptance changed")
	}
	stateAgain, err := publication.ReadObject(s.Root, "inventory-state-", oldHead.State)
	if err != nil || !bytes.Equal(oldState, stateAgain) {
		t.Fatal("P3 predecessor state changed", err)
	}
	evidenceAgain, err := publication.ReadObject(s.Root, "inventory-evidence-", oldHead.Input)
	if err != nil || !bytes.Equal(oldPacket.Evidence, evidenceAgain) {
		t.Fatal("P2 historical evidence changed", err)
	}
	for _, r := range after.Records {
		task, err = s.SubmitRecord(ctx, task.TaskID, r.Binding, recordAnswer())
		if err != nil {
			t.Fatal("P4 V4 completion", err)
		}
	}
	for _, phase := range []string{"GroupDecision", "Reviewer"} {
		if task.Phase != phase {
			t.Fatal("P4 phase", task.Phase)
		}
		var input []byte
		for offset := 0; offset < task.Artifacts[0].Bytes; {
			p, e := s.Read(ctx, task.RunID, task.TaskID, "input", offset, 32768)
			if e != nil {
				t.Fatal(e)
			}
			input = append(input, p.Data...)
			offset += len(p.Data)
		}
		var view struct {
			Revision string `json:"revision"`
		}
		if json.Unmarshal(input, &view) != nil || view.Revision == "" {
			t.Fatal("catalog")
		}
		answer, _ := json.Marshal(cat.NativeDecisionV3{Predecessor: view.Revision, Actor: task.Actor, Reason: "controlled V4 bridge mechanics; not authentic review", Affected: []string{}, Groups: []cat.NativeGroupV3{}})
		task, err = s.Submit(ctx, task.RunID, task.TaskID, task.Role, answer)
		if err != nil {
			t.Fatal("P4 publication phase", phase, err)
		}
	}
	if task.Sequence != 5 || task.Status != "PUBLISHED" {
		t.Fatal("P4 two-root sequence", task.Sequence, task.Status)
	}
	report, err := s.Result(ctx, task.RunID, task.TaskID)
	if err != nil {
		t.Fatal("P4 actual publication reader", err)
	}
	if report.Authority != 0 || report.Accepted || report.Completeness != "UNKNOWN" {
		t.Fatal("P4 qualification upgraded")
	}
	final, err := s.Work(ctx, task.RunID)
	if err != nil {
		t.Fatal(err)
	}
	budget, _ := cat.NewObservationalCallerBudgetV3(time.Now().Add(time.Minute), 0)
	ref := final.Records[0].Description
	if ref == nil {
		t.Fatal("description")
	}
	if _, err = sc.ReopenInventoryDescriptionForRunV1(ctx, s.Root, *ref, budget, task.RunID, final.Records[0].LeadID); err != nil {
		t.Fatal("P4 V4 description reopen", err)
	}
	indexRaw, err := publication.ReadObject(s.Root, sc.RetainedWorkspaceIndexPrefixV3, manifest.SharedIndex)
	if err != nil {
		t.Fatal(err)
	}
	index, err := sc.ValidateRetainedWorkspaceIndexV3(indexRaw, manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(filepath.Join(s.Directory, sc.RetainedWorkspaceChunkPrefixV3+index.Chunks[0].ID+".json")); err != nil {
		t.Fatal(err)
	}
	if _, err = sc.ReopenInventoryDescriptionForRunV1(ctx, s.Root, *ref, budget, task.RunID, final.Records[0].LeadID); err == nil {
		t.Fatal("P4 missing backing accepted on reopen")
	}
	t.Log("P2 explicit dispatch and immutable V3: PASS; P3 bindings/history: PASS; P4 controlled V4 publication and reopen: PASS")
}

func TestRetainedDescribeV4Refusals(t *testing.T) {
	for _, kind := range []string{"no-deadline", "canceled", "expired", "stale", "collision", "completed", "claimed", "missing-backing", "concurrent-replace", "concurrent-submit", "receipt"} {
		t.Run(kind, func(t *testing.T) {
			s, task := referenceV3SmallFixture(t)
			ctx := v4Context(t)
			var hook func(string)
			id := newDurableID
			expected := task.TaskID
			switch kind {
			case "no-deadline":
				ctx = context.Background()
			case "canceled":
				c, cancel := context.WithCancel(ctx)
				cancel()
				ctx = c
			case "expired":
				c, cancel := context.WithDeadline(ctx, time.Now().Add(-time.Second))
				defer cancel()
				ctx = c
			case "stale":
				expected = strings.Repeat("b", 64)
			case "collision":
				id = func() (string, error) { return task.TaskID, nil }
			case "completed":
				w, e := s.Work(ctx, task.RunID)
				if e != nil {
					t.Fatal(e)
				}
				if _, e = s.SubmitRecord(ctx, task.TaskID, w.Records[0].Binding, recordAnswer()); e != nil {
					t.Fatal(e)
				}
			case "claimed":
				c, cancel := context.WithCancel(ctx)
				ctx = c
				hook = func(stage string) {
					if stage == "claimed" {
						cancel()
					}
				}
			case "receipt":
				c, cancel := context.WithCancel(ctx)
				ctx = c
				hook = func(stage string) {
					if stage == "receipt" {
						cancel()
					}
				}
			case "concurrent-replace":
				hook = func(stage string) {
					if stage == "before-claim" {
						if _, e := s.ReconcileRetainedWorkspaceDescribeV4(ctx, task.RunID, task.TaskID); e != nil {
							t.Fatal("winning replacement", e)
						}
					}
				}
			case "concurrent-submit":
				hook = func(stage string) {
					if stage == "before-claim" {
						w, e := s.Work(ctx, task.RunID)
						if e != nil {
							t.Fatal(e)
						}
						if _, e = s.SubmitRecord(ctx, task.TaskID, w.Records[0].Binding, recordAnswer()); e != nil {
							t.Fatal("winning submit", e)
						}
					}
				}
			case "missing-backing":
				w, e := s.Work(ctx, task.RunID)
				if e != nil {
					t.Fatal(e)
				}
				p, e := s.RecordPacket(ctx, w.Records[0].Binding)
				if e != nil {
					t.Fatal(e)
				}
				m, e := sc.ParseRetainedWorkspaceReferenceEvidenceV3(p.Evidence, task.RunID, w.Records[0].LeadID)
				if e != nil {
					t.Fatal(e)
				}
				if e = os.Remove(filepath.Join(s.Directory, sc.RetainedWorkspaceSharedPrefixV3+m.SharedContext.ID+".json")); e != nil {
					t.Fatal(e)
				}
			}
			if _, err := s.reconcileRetainedWorkspaceDescribeV4(ctx, task.RunID, expected, hook, id); err == nil {
				t.Fatal("P3 unsafe reconciliation admitted", kind)
			}
			if kind == "claimed" || kind == "receipt" || kind == "missing-backing" {
				current, e := s.Task(context.Background(), task.RunID, "")
				if e != nil || current.Status != "UNCERTAIN_SPENT" {
					t.Fatal("P3 interrupted operation must remain spent", current.Status, e)
				}
				if _, e = s.ReconcileRetainedWorkspaceDescribeV4(v4Context(t), task.RunID, current.TaskID); e == nil {
					t.Fatal("P3 interrupted operation replayed")
				}
			}
			t.Log("P3 refusal", kind, "PASS")
		})
	}
}

func TestRetainedDescribeV4ExpiredFiniteLease(t *testing.T) {
	s, task := referenceV3SmallFixture(t)
	ctx := v4Context(t)
	h, old, err := s.headContext(ctx, task.RunID)
	if err != nil {
		t.Fatal(err)
	}
	h.Completion.DurableWait = false
	h.RunDeadline = time.Now().Add(time.Minute).UnixNano()
	h.Deadline = time.Now().Add(-time.Second).UnixNano()
	h.Acceptance += "-finite-control"
	if _, err = s.change(ctx, old, h); err != nil {
		t.Fatal(err)
	}
	if err = publication.PublishTimedCompletion(ctx, s.Root, h.Acceptance, inventoryAcceptance(h), time.Unix(0, h.AcceptanceDeadline)); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ReconcileRetainedWorkspaceDescribeV4(ctx, task.RunID, task.TaskID); err == nil {
		t.Fatal("P3 expired finite lease was renewed")
	}
	after, _, err := s.headContext(ctx, task.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if after.RetainedDescribeRevision != nil || after.Deadline != h.Deadline || after.SemanticNS != h.SemanticNS || after.Used != h.Used {
		t.Fatal("P3 expired finite lease changed")
	}
}

func TestRetainedDescribeV4ExpiredHistoricalReceipt(t *testing.T) {
	s, task := referenceV3SmallFixture(t)
	ctx := v4Context(t)
	h, raw, err := s.headContext(ctx, task.RunID)
	if err != nil {
		t.Fatal(err)
	}
	h.AcceptanceDeadline = time.Now().Add(500 * time.Millisecond).UnixNano()
	h.Acceptance += "-expiry-control"
	if _, err = s.change(ctx, raw, h); err != nil {
		t.Fatal(err)
	}
	if err = publication.PublishTimedCompletion(ctx, s.Root, h.Acceptance, inventoryAcceptance(h), time.Unix(0, h.AcceptanceDeadline)); err != nil {
		t.Fatal(err)
	}
	timer := time.NewTimer(time.Until(time.Unix(0, h.AcceptanceDeadline)) + time.Millisecond)
	defer timer.Stop()
	<-timer.C
	if s.accepted(h) != nil {
		t.Fatal("timely old receipt must remain valid")
	}
	next, err := s.ReconcileRetainedWorkspaceDescribeV4(ctx, task.RunID, task.TaskID)
	if err != nil {
		t.Fatal("P3 separate operation receipt", err)
	}
	after, _, err := s.headContext(ctx, task.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if next.Status != "PENDING" || after.AcceptanceDeadline != h.AcceptanceDeadline || after.RetainedDescribeRevision.OperationReceiptDeadline <= h.AcceptanceDeadline {
		t.Fatal("P3 receipt deadline distinction lost")
	}
	t.Log("P3 expired historical receipt plus new bounded operation receipt: PASS")
}

func TestRetainedDescribeV4SelectorMismatchCompletion(t *testing.T) {
	s, task := referenceV3SmallFixture(t)
	ctx := v4Context(t)
	old, _, err := s.headContext(ctx, task.RunID)
	if err != nil {
		t.Fatal(err)
	}
	task, err = s.ReconcileRetainedWorkspaceDescribeV4(ctx, task.RunID, task.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	h, raw, err := s.headContext(ctx, task.RunID)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := cat.NewObservationalCallerBudgetV3(time.Now().Add(time.Minute), 0)
	v, err := s.state(ctx, h, b)
	if err != nil {
		t.Fatal(err)
	}
	// Controlled accepted malformed-state fixture: selector V4 with a V3 record.
	// This deliberately constructs a fresh test receipt, never an owner repair.
	v.Prepared[0] = old.Input
	h.Input = old.Input
	h.Completion.Inputs[0] = old.Input.Bytes
	h.State, err = s.saveState(ctx, v, b)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.buildDelivery(ctx, &h, b); err != nil {
		t.Fatal(err)
	}
	h.Acceptance += "-selector-control"
	if _, err = s.change(ctx, raw, h); err != nil {
		t.Fatal(err)
	}
	if err = publication.PublishTimedCompletion(ctx, s.Root, h.Acceptance, inventoryAcceptance(h), time.Unix(0, h.RetainedDescribeRevision.OperationReceiptDeadline)); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SubmitRecord(ctx, task.TaskID, recordBinding(v, 0), recordAnswer()); err == nil {
		t.Fatal("P2 V4 task selector admitted V3 completion")
	}
}

func TestRetainedDescribeV4WorkSelectorMismatch(t *testing.T) {
	s, task := referenceV3SmallFixture(t)
	ctx := v4Context(t)
	task, err := s.ReconcileRetainedWorkspaceDescribeV4(ctx, task.RunID, task.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	w, err := s.Work(ctx, task.RunID)
	if err != nil {
		t.Fatal(err)
	}
	packet, err := s.RecordPacket(ctx, w.Records[0].Binding)
	if err != nil {
		t.Fatal(err)
	}
	var evidence referenceEvidenceV4Test
	if json.Unmarshal(packet.Evidence, &evidence) != nil {
		t.Fatal("packet")
	}
	evidence.Schema = "lsp-trace.mixed-folder-describe.v1"
	rawEvidence, _ := json.Marshal(evidence)
	ref, err := publication.StoreObject(s.Root, "inventory-evidence-", rawEvidence)
	if err != nil {
		t.Fatal(err)
	}
	h, raw, err := s.headContext(ctx, task.RunID)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := cat.NewObservationalCallerBudgetV3(time.Now().Add(time.Minute), 0)
	v, err := s.state(ctx, h, b)
	if err != nil {
		t.Fatal(err)
	}
	v.Prepared[0] = ref
	h.Input = ref
	h.Completion.Inputs[0] = ref.Bytes
	h.State, err = s.saveState(ctx, v, b)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.buildDelivery(ctx, &h, b); err != nil {
		t.Fatal(err)
	}
	h.Acceptance += "-work-selector-control"
	if _, err = s.change(ctx, raw, h); err != nil {
		t.Fatal(err)
	}
	if err = publication.PublishTimedCompletion(ctx, s.Root, h.Acceptance, inventoryAcceptance(h), time.Unix(0, h.RetainedDescribeRevision.OperationReceiptDeadline)); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Work(ctx, task.RunID); err == nil {
		t.Error("P2 V4 Work admitted generic evidence")
	}
	if _, err = s.RecordPacket(ctx, recordBinding(v, 0)); err == nil {
		t.Error("P2 V4 RecordPacket admitted generic evidence")
	}
}

func TestRetainedDescribeV4MissingBackingCompletion(t *testing.T) {
	s, task := referenceV3SmallFixture(t)
	ctx := v4Context(t)
	task, err := s.ReconcileRetainedWorkspaceDescribeV4(ctx, task.RunID, task.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	w, err := s.Work(ctx, task.RunID)
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.RecordPacket(ctx, w.Records[0].Binding)
	if err != nil {
		t.Fatal(err)
	}
	m, err := sc.ParseRetainedWorkspaceReferenceEvidenceV4(p.Evidence, task.RunID, w.Records[0].LeadID)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(filepath.Join(s.Directory, sc.RetainedWorkspaceSharedPrefixV3+m.SharedContext.ID+".json")); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SubmitRecord(ctx, task.TaskID, w.Records[0].Binding, recordAnswer()); err == nil {
		t.Fatal("P4 missing backing accepted at completion")
	}
	now, err := s.Task(ctx, task.RunID, "")
	if err != nil || now.Status != "UNCERTAIN_SPENT" {
		t.Fatal("P3 failed completion replayable", err)
	}
}

func TestRetainedDescribeV4ClaimAuthentication(t *testing.T) {
	s, task := referenceV3SmallFixture(t)
	ctx, cancel := context.WithCancel(v4Context(t))
	defer cancel()
	hook := func(stage string) {
		if stage != "claimed" {
			return
		}
		h, _, err := s.headContext(ctx, task.RunID)
		if err != nil {
			t.Fatal(err)
		}
		if s.accepted(h) != nil || h.CompletionCursor != 0 || h.Sequence != 1 {
			t.Fatal("P3 dedicated claim invalid")
		}
		bad := h
		bad.DeliverySpent++
		if s.accepted(bad) == nil {
			t.Error("P3 claim changed predecessor delivery history")
		}
		bad = h
		bad.Used = 0
		bad.Work = 0
		if s.accepted(bad) == nil {
			t.Error("P3 claim reset predecessor accounting")
		}
		bad = h
		bad.SemanticNS++
		if s.accepted(bad) == nil {
			t.Fatal("P3 claim marker authenticated changed predecessor")
		}
		bad = h
		copy := *h.RetainedDescribeRevision
		copy.Contract = "UNKNOWN"
		bad.RetainedDescribeRevision = &copy
		if bad.completionValid() || s.accepted(bad) == nil {
			t.Fatal("P2 unknown selector admitted")
		}
		bad = h
		bad.CompletionCursor++
		if bad.completionValid() {
			t.Fatal("P3 ordinary claim cursor admitted for contract claim")
		}
		cancel()
	}
	if _, err := s.reconcileRetainedWorkspaceDescribeV4(ctx, task.RunID, task.TaskID, hook, newDurableID); err == nil {
		t.Fatal("P3 canceled claim completed")
	}
}

func TestRetainedDescribeV4Tamper(t *testing.T) {
	s, task := referenceV3SmallFixture(t)
	ctx := v4Context(t)
	if _, err := s.ReconcileRetainedWorkspaceDescribeV4(ctx, task.RunID, task.TaskID); err != nil {
		t.Fatal(err)
	}
	w, err := s.Work(ctx, task.RunID)
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.RecordPacket(ctx, w.Records[0].Binding)
	if err != nil {
		t.Fatal(err)
	}
	var original referenceEvidenceV4Test
	if json.Unmarshal(p.Evidence, &original) != nil {
		t.Fatal("decode")
	}
	for _, kind := range []string{"schema", "lineage", "prompt", "hash", "host"} {
		t.Run(kind, func(t *testing.T) {
			v := original
			switch kind {
			case "schema":
				v.Schema = sc.RetainedWorkspaceEvidenceVersionV3
			case "lineage":
				v.Request.Lineage.AlternativeID = "RETAINED_WORKSPACE_REFERENCE_V3"
			case "prompt":
				v.Request.Envelope.Prompt += "tamper"
			case "hash":
				v.Host.Pins.PromptSHA256 = "sha256:" + strings.Repeat("0", 64)
			case "host":
				v.Host.AttemptID = "other"
			}
			raw, e := json.Marshal(v)
			if e != nil {
				t.Fatal(e)
			}
			if _, e = sc.ParseRetainedWorkspaceReferenceEvidence(raw, task.RunID, w.Records[0].LeadID); e == nil {
				t.Fatal("P2 tampered V4 accepted", kind)
			}
		})
	}
}
