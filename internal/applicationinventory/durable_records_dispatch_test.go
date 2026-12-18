//go:build darwin || linux

package applicationinventory

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	is "lsp-trace/internal/inventorysuccessor"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
)

// This is a synthetic stored-head dispatch fixture, not a native acquisition
// receipt. The existing history fixture supplies a fresh private store; no live
// original or retained external run is accessed. Validate every constructed
// predecessor so a malformed head cannot make the rejection test pass early.
func recordLegacyMixedFixture(t *testing.T) (DurableStore, DurableTask) {
	t.Helper()
	ctx := context.Background()
	s, h, old := retainedHistoryFixture(t)
	encode := func(h durableInventoryHead) []byte {
		raw, e := encodeInventoryHead(h)
		if e != nil {
			t.Fatal(e)
		}
		return raw
	}
	ref, e := publication.StoreObject(s.Root, "inventory-input-", []byte(`{"fixture":"dispatch-only"}`))
	if e != nil {
		t.Fatal(e)
	}
	cost, allocation := is.RetainedPreparerQuote()
	g := is.RetainedPreparerClaim{Mixed: true, CallerBytes: ordinaryInputPolicy().CallerBytes, H: cost, Allocation: allocation, RunID: h.RunID, Parent: cat.NativeDigestV3(old), NativeParent: cat.NativeDigestV3(old), Denominator: h.Acquisition.Denominator, Prefix: h.Acquisition.Prefix, Deadline: time.Now().Add(time.Minute).UnixNano()}
	charged := h
	charged.Phase = "RetainedPreparation"
	charged.Status = "CLAIMED"
	charged.TaskID = strings.Repeat("d", 64)
	charged.Deadline = g.Deadline
	charged.RetainedInput = &g
	charged.Used += cost + g.CallerBytes
	charged.Work = 32 * charged.Used
	charged.Packets += 2
	chargedRaw := encode(charged)
	g.Output = ref
	admission := ownedAdmissionRecord{Schema: "lsp-trace.ordinary-input-admission.v1", RunID: h.RunID, LeadID: h.RunID + "-000000", Evidence: ref, AdmittedEvidenceBytes: uint64(ref.Bytes)}
	admission.Binding.Provenance = g.Parent
	admission.Binding.SourceUnitID = "fixture-unit-0"
	admission.Binding.RequestID = "fixture-request-0"
	admissionRaw, e := json.Marshal(admission)
	if e != nil {
		t.Fatal(e)
	}
	admissionRef, e := publication.StoreObject(s.Root, "inventory-admission-", admissionRaw)
	if e != nil {
		t.Fatal(e)
	}
	mixed := &is.MixedAdmissionCursor{Before: old, Charged: chargedRaw, Record: admissionRaw, Claim: g, Admission: admissionRef, EvidenceBytes: uint64(ref.Bytes)}
	paid, _, ok := mixed.Charges()
	if !ok {
		t.Fatal("invalid first mixed admission fixture")
	}
	h.MixedAdmission = mixed
	h.Input = admissionRef
	h.OutputBytes = uint64(ref.Bytes)
	h.Sequence = 1
	h.Used += paid
	h.Work = 32 * h.Used
	h.Packets += 2
	a := *h.Acquisition
	batchCost, batchVector, ok := is.InventoryRetainedBatchQuoteV1(a.BatchQueries)
	if !ok {
		t.Fatal("invalid synthetic second batch")
	}
	h.Used += batchCost
	h.Work = 32 * h.Used
	h.Packets++
	for i, n := range batchVector {
		a.Charged[i] += n
	}
	a.Batches = 2
	a.Retained = 2
	a.Next.Ordinal = 2
	a.Done = true
	h.Acquisition = &a
	if !retainedAcquisitionHeadValid(h) {
		t.Fatal("invalid second retained fixture")
	}
	second := g
	second.Batch = 1
	second.Parent = cat.NativeDigestV3(encode(h))
	second.Ordinal = 1
	h.RetainedInput = &second
	h.Phase = "RetainedPreparation"
	h.Status = "INPUT_ADMITTED"
	h.Sequence = 2
	h.Input = ref
	h.OutputBytes = 2 * uint64(ref.Bytes)
	h.Used += cost + second.CallerBytes
	h.Work = 32 * h.Used
	h.Packets += 2
	if !retainedPreparerHeadValid(h) {
		t.Fatal("invalid prepared mixed fixture")
	}
	m := &mixedDescribeCursor{Parent: cat.NativeDigestV3(encode(h)), VerifiedFrontier: true}
	for i := range m.Items {
		admitted := admissionRef
		if i == 1 {
			admitted = ref
		}
		m.Items[i] = mixedDescribeItem{Admission: admitted, Evidence: ref, Input: ref, Lead: fmt.Sprintf("%s-%06d", h.RunID, i), Request: fmt.Sprintf("fixture-request-%d", i), Unit: fmt.Sprintf("fixture-unit-%d", i)}
	}
	m.Pages[0] = 1
	m.BytesRead[0] = uint64(ref.Bytes)
	m.Forward[0] = ref.Bytes
	h.MixedDescribe = m
	h.Phase = "Describe"
	h.Status = "PENDING"
	h.TaskID = m.id(0)
	h.Deadline = time.Now().Add(time.Minute).UnixNano()
	h.Used += mixedSealCost + 8*uint64(ref.Bytes) + 16384
	h.Work = 32 * h.Used
	h.Packets += 2
	if !mixedDescribeValid(h) {
		t.Fatal("invalid mixed describe fixture")
	}
	if _, e = s.change(ctx, old, h); e != nil {
		t.Fatal(e)
	}
	task, e := s.Task(ctx, h.RunID, h.TaskID)
	if e != nil || task.Status != "PENDING" {
		t.Fatal("mixed fixture did not reopen", e)
	}
	return s, task
}

func TestRecordRejectsLegacyDispatchBeforeMutation(t *testing.T) {
	for _, mixed := range []bool{false, true} {
		t.Run(fmt.Sprintf("mixed=%t", mixed), func(t *testing.T) {
			var s DurableStore
			var task DurableTask
			if mixed {
				s, task = recordLegacyMixedFixture(t)
			} else {
				s, task = recordFixture(t, 2, true)
			}
			ctx := context.Background()
			h, before, e := s.head(task.RunID)
			if e != nil {
				t.Fatal(e)
			}
			if h.RecordsVersion != "" || (h.MixedDescribe != nil) != mixed {
				t.Fatal("unsupported-mode fixture shape")
			}
			entries := func() []string {
				ds, e := os.ReadDir(s.Directory)
				if e != nil {
					t.Fatal(e)
				}
				names := make([]string, len(ds))
				for i, d := range ds {
					names[i] = d.Name()
				}
				return names
			}
			names := entries()
			binding := RecordBinding{Version: RecordsVersionV1, RunID: task.RunID, Index: 0, LeadID: "not-a-record-mode-head", SHA256: "sha256:" + h.Input.ID, Bytes: h.Input.Bytes}
			answer := recordAnswer()
			if task.Contract.RouteHeader != "" {
				answer = append([]byte(task.Contract.RouteHeader+"\n"), answer...)
			}
			_, submitErr := s.SubmitRecord(ctx, task.TaskID, binding, answer)
			_, after, readErr := s.head(task.RunID)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if submitErr == nil || !bytes.Equal(before, after) || !reflect.DeepEqual(names, entries()) {
				t.Fatal("record API delegated to unsupported legacy route or mutated store", submitErr)
			}
			next, e := s.Submit(ctx, task.RunID, task.TaskID, "interpreter", answer)
			if e != nil || next.TaskID == task.TaskID || next.Status != "PENDING" {
				t.Fatal("ordinary Submit legacy route changed", e)
			}
		})
	}
}
