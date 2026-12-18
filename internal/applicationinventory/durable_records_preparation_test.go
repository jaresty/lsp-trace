//go:build darwin || linux

package applicationinventory

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"lsp-trace/internal/describerequest"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	tp "lsp-trace/internal/targetpacket"
)

func TestRecordOrdinaryPreparation(t *testing.T) {
	s := ownedTestStore(t)
	ctx := context.Background()
	c := ownedTestConfig()
	run := strings.Repeat("c", 64)
	v := durableInventoryState{Schema: "lsp-trace.inventory-state.v1", RunID: run, Interpreter: "i", Reviewer: "r", Policy: c.Policy, Report: initialInventoryReport()}
	v.Report.ReviewMode = c.Policy.ReviewMode
	prep := &folderPreparation{Pins: c.Pins, Limits: c.ResponseLimits}
	for i, lead := range []string{"small", "large"} {
		trace := json.RawMessage(`{"synthetic":"` + lead + `"}`)
		packet := json.RawMessage(`{"authored_fixture":true}`)
		body := "fixture" + strings.Repeat("x", i*4096)
		unit := tp.PrivateSourceUnit{Version: tp.PrivateSourceVersion, ClaimCeiling: tp.PrivateSourceCeiling, ID: cat.NativeDigestV3(trace), Body: body, SourceDigest: cat.NativeDigestV3([]byte(body)), SessionID: "synthetic-capture"}
		request, e := describerequest.FormatMixedFolderRequest(unit, packet, 1000, 1<<20)
		if e != nil {
			t.Fatal(e)
		}
		raw, e := json.Marshal(struct {
			Run, Lead, RequestID string
			DeadlineMS           int
			Unit                 tp.PrivateSourceUnit
			Trace, Packet        json.RawMessage
		}{run, lead, request.RecordID, 1000, unit, trace, packet})
		if e != nil {
			t.Fatal(e)
		}
		source, e := publication.StoreObject(s.Root, "inventory-preparation-source-", raw)
		if e != nil {
			t.Fatal(e)
		}
		prep.Slots = append(prep.Slots, preparationSlot{Lead: lead, Source: source})
		v.Prepared = append(v.Prepared, publication.StoredObject{})
		v.Report.Census = append(v.Report.Census, Lead{ID: lead})
		v.Report.Dispositions = append(v.Report.Dispositions, Disposition{lead, "PREPARATION_PENDING", ""})
	}
	prep.Slots = append(prep.Slots, preparationSlot{})
	v.Prepared = append(v.Prepared, publication.StoredObject{})
	v.Report.Census = append(v.Report.Census, Lead{ID: "unavailable"})
	v.Report.Dispositions = append(v.Report.Dispositions, Disposition{LeadID: "unavailable", Status: "UNAVAILABLE"})
	now := time.Now()
	end := now.Add(time.Minute)
	h := durableInventoryHead{Schema: discoveryInventoryHeadVersion, RunID: run, DiscoveryCompletion: cat.NativeDigestV3([]byte("synthetic discovery")), Window: int64(time.Second), Issued: now.UnixNano(), RunDeadline: end.UnixNano()}
	b, e := cat.NewObservationalCallerBudgetV3(end, 0)
	if e != nil {
		t.Fatal(e)
	}
	task, e := s.startFolderPreparation(ctx, h, v, Request{IncrementalFolder: true}, prep, b)
	if e != nil {
		t.Fatal("ordinary start:", e)
	}
	for i := 0; i < 4; i++ {
		task, e = s.PrepareFolderInput(ctx, run, task.TaskID)
		if e != nil {
			t.Fatal("ordinary prepare:", i, e)
		}
	}
	if task.Phase != "Describe" {
		t.Fatal("preparation not complete")
	}
	work, e := s.Work(ctx, run)
	if e != nil || work.Version != RecordsVersionV1 || len(work.Records) != 3 || work.Records[2].Status != "UNAVAILABLE" {
		t.Fatal("fresh ordinary mode not enabled", e)
	}
	for _, record := range work.Records {
		if record.Status != "PENDING" {
			continue
		}
		if _, e = s.RecordPacket(ctx, record.Binding); e != nil {
			t.Fatal(e)
		}
	}
	task, e = s.SubmitRecord(ctx, task.TaskID, work.Records[1].Binding, recordAnswer())
	if e != nil {
		t.Fatal(e)
	}
	task, e = s.SubmitRecord(ctx, task.TaskID, work.Records[0].Binding, recordAnswer())
	if e != nil || task.Phase != "GroupDecision" {
		t.Fatal("ordinary completion", e)
	}
}
