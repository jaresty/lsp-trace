//go:build darwin || linux

package applicationinventory

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lsp-trace/internal/describerequest"
	dw "lsp-trace/internal/describeworker"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	tp "lsp-trace/internal/targetpacket"
)

// Authored synthetic source, not a provider admission or a real-source judgment.
// Only fixture setup writes the initial accepted head; every tested transition
// uses the real durable reader, semantic completion, CAS and catalog builder.
func recordFixture(t *testing.T, count int, legacy ...bool) (DurableStore, DurableTask) {
	t.Helper()
	return recordBodyFixture(t, count, "", legacy...)
}
func recordBodyFixture(t *testing.T, count int, largeBody string, legacy ...bool) (DurableStore, DurableTask) {
	t.Helper()
	s := ownedTestStore(t)
	c := ownedTestConfig()
	run, err := newDurableID()
	if err != nil {
		t.Fatal(err)
	}
	v := durableInventoryState{Schema: "lsp-trace.inventory-state.v1", RunID: run, Interpreter: "i", Reviewer: "r", Policy: c.Policy, Report: initialInventoryReport(), RecordsVersion: RecordsVersionV1}
	if len(legacy) == 1 && legacy[0] {
		v.RecordsVersion = ""
	}
	v.Report.ReviewMode = c.Policy.ReviewMode
	for i := 0; i < count; i++ {
		lead := fmt.Sprintf("record-%d", i)
		trace := json.RawMessage(fmt.Sprintf(`{"synthetic":%d}`, i))
		body := "synthetic function " + strings.Repeat("x", i*8192)
		if largeBody != "" {
			body = largeBody
		}
		u := tp.PrivateSourceUnit{Version: tp.PrivateSourceVersion, ClaimCeiling: tp.PrivateSourceCeiling, ID: cat.NativeDigestV3(trace), SessionID: "synthetic-capture", URI: "file:///synthetic/fixture.go", Workspace: "/synthetic", PositionEncoding: "utf-16", Body: body, SourceDigest: cat.NativeDigestV3([]byte(body))}
		requestBound := 1 << 20
		if largeBody != "" {
			requestBound = 8 << 20
		}
		q, e := describerequest.FormatPrivateSourceRequestCandidate(u, 1000, requestBound)
		if e != nil {
			t.Fatal(e)
		}
		pins := c.Pins
		pins.PromptSHA256 = "sha256:" + q.Envelope.InputSHA256
		host := dw.ResponseHostV2{RequestRecordID: q.RecordID, MessageID: q.Envelope.MessageID, AttemptID: lead, Consumer: dw.ConsumerIdentityV2{Resolution: dw.ConsumerUnresolvedV2, AlternativeID: "OUTWARD_CONSUMER_UNRESOLVED"}, Pins: pins, Provenance: dw.HostProvenanceV2{PacketID: u.ID, RequestLineageIdentity: q.Lineage.LineageIdentity}, Custody: dw.HostCustodyV2{GraphDigest: u.ID, CaptureID: u.SessionID}}
		raw, e := json.Marshal(struct {
			Schema, RunID, LeadID, Interpreter string
			Unit                               tp.PrivateSourceUnit
			Request                            describerequest.Record
			Host                               dw.ResponseHostV2
			Limits                             dw.SuppliedResponseLimits
			Trace                              json.RawMessage
		}{"lsp-trace.mixed-folder-describe.v1", v.RunID, lead, "i", u, q, host, c.ResponseLimits, trace})
		if e != nil {
			t.Fatal(e)
		}
		ref, e := publication.StoreObject(s.Root, "inventory-evidence-", raw)
		if e != nil {
			t.Fatal(e)
		}
		v.Prepared = append(v.Prepared, ref)
		v.Report.Census = append(v.Report.Census, Lead{ID: lead})
		v.Report.Dispositions = append(v.Report.Dispositions, Disposition{lead, "PREPARED", "DESCRIBE_PENDING"})
	}
	raw, _ := json.Marshal(v)
	ref, e := publication.StoreObject(s.Root, "inventory-state-", raw)
	if e != nil {
		t.Fatal(e)
	}
	now := time.Now()
	h := durableInventoryHead{Schema: discoveryInventoryHeadVersion, DiscoveryCompletion: cat.NativeDigestV3([]byte("synthetic fixture provenance")), RunID: v.RunID, State: ref, RecordsVersion: v.RecordsVersion, Phase: "Describe", Window: int64(time.Second), Issued: now.UnixNano(), RunDeadline: now.Add(time.Minute).UnixNano(), StepByteLimit: durableRunLimit}
	if e = s.issueNext(&h, v); e != nil {
		t.Fatal(e)
	}
	h.Completion, e = firstDescribePlan(v.Prepared, 0, h.Input, ref.Bytes, c.ResponseLimits)
	if e != nil {
		t.Fatal(e)
	}
	h.Completion.Payloads = make([]uint64, count)
	h.Completion.Adapters = make([]int, count)
	for i := range v.Prepared {
		h.Completion.Payloads[i] = uint64(v.Prepared[i].Bytes + 16384)
		h.Completion.Adapters[i] = c.ResponseLimits.MaxAdapterBytes
	}
	h.Completion.Stages[0] = 1 // Deliberately inadequate old ordinal estimate.
	h.Completion.DurableWait = true
	h.AcceptanceDeadline = h.Deadline
	h.Deadline = 0
	h.RunDeadline = 0
	h.Acceptance = "inventory-accepted-" + h.RunID + "-" + h.TaskID
	if _, e = s.change(context.Background(), nil, h); e != nil {
		t.Fatal("fixture head:", e)
	}
	if e = publication.PublishTimedCompletion(context.Background(), s.Root, h.Acceptance, inventoryAcceptance(h), time.Unix(0, h.AcceptanceDeadline)); e != nil {
		t.Fatal(e)
	}
	task, e := s.Task(context.Background(), h.RunID, h.TaskID)
	if e != nil || task.Status != "PENDING" {
		t.Fatal("fixture task:", task, e)
	}
	return s, task
}
func recordAnswer() []byte {
	return dw.EncodeAdapterResultV2(`{"verdict":"COMPLETE","target_role":"synthetic fixture","consumer_need":{"status":"UNRESOLVED","value":""},"provided_behavior":{"value":"authored synthetic operation","consumer_relative":false},"boundary_contribution":"test fixture only","limitations":["not a real-source semantic judgment"]}`)
}

func TestRecordIndependentOrder(t *testing.T) {
	for _, order := range [][]int{{1, 0}, {3, 1, 0, 2}} {
		t.Run(fmt.Sprint(order), func(t *testing.T) {
			s, task := recordFixture(t, len(order))
			ctx := context.Background()
			work, e := s.Work(ctx, task.RunID)
			if e != nil {
				t.Fatal(e)
			}
			if len(work.Records) != len(order) {
				t.Fatal("manifest cardinality")
			}
			for _, r := range work.Records {
				p, e := s.RecordPacket(ctx, r.Binding)
				if e != nil || p.Binding != r.Binding || len(p.Evidence) != r.Binding.Bytes {
					t.Fatal("independent packet", e)
				}
			}
			if work.Records[1].Binding.Bytes <= work.Records[0].Binding.Bytes {
				t.Fatal("fixture must be asymmetric")
			}
			for step, index := range order {
				previous := task.TaskID
				task, e = s.SubmitRecord(ctx, previous, work.Records[index].Binding, recordAnswer())
				if e != nil {
					t.Fatal("valid independently selected record denied:", index, e)
				}
				if step < len(order)-1 && task.Phase != "Describe" {
					t.Fatal("premature barrier")
				}
				if _, e = s.SubmitRecord(ctx, task.TaskID, work.Records[index].Binding, recordAnswer()); e == nil {
					t.Fatal("completed record replay")
				}
				if _, e = s.SubmitRecord(ctx, previous, work.Records[order[0]].Binding, recordAnswer()); e == nil {
					t.Fatal("stale task accepted")
				}
				root, e := publication.OpenRoot(s.Directory)
				if e != nil {
					t.Fatal(e)
				}
				reopened := DurableStore{Root: root, Directory: s.Directory}
				status, e := reopened.Work(ctx, task.RunID)
				if e != nil {
					t.Fatal(e)
				}
				if status.Records[index].Status != "COMPLETED" {
					t.Fatal("completion lost on reopen")
				}
				if status.Records[0].Binding != work.Records[0].Binding {
					t.Fatal("work identity changed")
				}
				if e = root.Close(); e != nil {
					t.Fatal(e)
				}
			}
			if task.Phase != "GroupDecision" {
				t.Fatal("barrier did not release")
			}
			h, _, e := s.head(task.RunID)
			if e != nil {
				t.Fatal(e)
			}
			b, _ := cat.NewObservationalCallerBudgetV3(time.Now().Add(time.Minute), 0)
			state, e := s.state(ctx, h, b)
			if e != nil {
				t.Fatal(e)
			}
			ds, e := s.descriptions(ctx, state, b)
			if e != nil || len(ds) != len(order) {
				t.Fatal("canonical descriptions", e)
			}
			catalogRaw, e := publication.ReadObject(s.Root, "inventory-catalog-", state.Base)
			var catalog cat.NativeCatalogWireV3
			if e != nil || cat.DecodeNativeV3(catalogRaw, &catalog) != nil || len(catalog.Evidence) != len(order) || catalog.Authority != 0 || catalog.Accepted || catalog.Completeness != "UNKNOWN" || catalog.ReviewMode != state.Policy.ReviewMode {
				t.Fatal("catalog barrier/authority", e)
			}
			expected := make(map[string][]byte, len(ds))
			for _, d := range ds {
				raw, e := d.Bytes(ctx)
				var item cat.SelectedEvidenceV3
				if e != nil || json.Unmarshal(raw, &item) != nil {
					t.Fatal("description decode", e)
				}
				expected[item.ID] = raw
			}
			for i, item := range catalog.Evidence {
				raw, _ := json.Marshal(item)
				if !bytes.Equal(raw, expected[item.ID]) || i > 0 && catalog.Evidence[i-1].ID >= item.ID {
					t.Fatal("catalog canonical evidence mismatch", i)
				}
			}
			for i, d := range ds {
				raw, e := d.Bytes(ctx)
				if e != nil || !bytes.Contains(raw, []byte(fmt.Sprintf(`"attempt_id":"record-%d"`, i))) {
					t.Fatalf("description %d order mismatch: %v", i, e)
				}
			}
		})
	}
}
func TestRecordBindingAndCancellation(t *testing.T) {
	s, task := recordFixture(t, 2)
	ctx := context.Background()
	w, e := s.Work(ctx, task.RunID)
	if e != nil {
		t.Fatal(e)
	}
	binding := w.Records[1].Binding
	for _, mutate := range []func(*RecordBinding){func(b *RecordBinding) { b.RunID = strings.Repeat("b", 64) }, func(b *RecordBinding) { b.Index = 0 }, func(b *RecordBinding) { b.LeadID = "wrong" }, func(b *RecordBinding) { b.SHA256 = "sha256:" + strings.Repeat("0", 64) }, func(b *RecordBinding) { b.Bytes++ }} {
		wrong := binding
		mutate(&wrong)
		if _, e = s.SubmitRecord(ctx, task.TaskID, wrong, recordAnswer()); e == nil {
			t.Fatal("wrong binding accepted")
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, e = s.SubmitRecord(canceled, task.TaskID, binding, recordAnswer()); e == nil {
		t.Fatal("canceled claim accepted")
	}
	current, e := s.Task(ctx, task.RunID, task.TaskID)
	if e != nil || current.Status != "PENDING" {
		t.Fatal("preclaim refusal changed task", e)
	}
	path := filepath.Join(s.Directory, "inventory-evidence-"+strings.TrimPrefix(binding.SHA256, "sha256:")+".json")
	raw, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	raw[len(raw)/2] ^= 1
	if e = os.WriteFile(path, raw, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = s.RecordPacket(ctx, binding); e == nil {
		t.Fatal("same-length corruption exported")
	}
	if _, e = s.SubmitRecord(ctx, task.TaskID, binding, recordAnswer()); e == nil {
		t.Fatal("corrupt evidence accepted")
	}
	current, e = s.Task(ctx, task.RunID, task.TaskID)
	if e != nil || current.Status != "UNCERTAIN_SPENT" {
		t.Fatal("failed claimed work replayable", current, e)
	}
	if _, e = s.SubmitRecord(ctx, task.TaskID, binding, recordAnswer()); e == nil {
		t.Fatal("spent claim replay")
	}
}
