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

func TestFolderPreparationUntimedEffectPath(t *testing.T) {
	s := ownedTestStore(t)
	cfg := ownedTestConfig()
	run := strings.Repeat("d", 64)
	ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
	defer cancel()
	v := durableInventoryState{Schema: "lsp-trace.inventory-state.v1", RunID: run, Interpreter: "i", Reviewer: "r", Policy: cfg.Policy, Report: initialInventoryReport()}
	v.Report.ReviewMode = cfg.Policy.ReviewMode
	trace, packet := json.RawMessage(`{"synthetic":"untimed"}`), json.RawMessage(`{"authored_fixture":true}`)
	body := "untimed source"
	unit := tp.PrivateSourceUnit{Version: tp.PrivateSourceVersion, ClaimCeiling: tp.PrivateSourceCeiling, ID: cat.NativeDigestV3(trace), Body: body, SourceDigest: cat.NativeDigestV3([]byte(body)), SessionID: "synthetic-capture"}
	request, err := describerequest.FormatMixedFolderRequest(unit, packet, 1000, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(struct {
		Run, Lead, RequestID string
		DeadlineMS           int
		Unit                 tp.PrivateSourceUnit
		Trace, Packet        json.RawMessage
	}{run, "lead", request.RecordID, 1000, unit, trace, packet})
	if err != nil {
		t.Fatal(err)
	}
	source, err := publication.StoreObjectContext(ctx, s.Root, "inventory-preparation-source-", raw)
	if err != nil {
		t.Fatal(err)
	}
	prep := &folderPreparation{Pins: cfg.Pins, Limits: cfg.ResponseLimits, Slots: []preparationSlot{{Lead: "lead", Source: source}}}
	v.Prepared = []publication.StoredObject{{}}
	v.Report.Census = []Lead{{ID: "lead"}}
	v.Report.Dispositions = []Disposition{{"lead", "PREPARATION_PENDING", ""}}
	h := durableInventoryHead{Schema: discoveryInventoryHeadVersion, RunID: run, DiscoveryCompletion: cat.NativeDigestV3([]byte("synthetic discovery")), Window: int64(time.Second), Issued: time.Now().UnixNano()}
	b, err := cat.NewReservedCompletionStep(time.Time{}, 64<<20, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.startFolderPreparation(ctx, h, v, Request{IncrementalFolder: true}, prep, b)
	if err != nil {
		t.Fatal("start", err)
	}
	if task.Status != "PENDING" || task.DeadlineUnixNano != 0 || task.RunDeadlineUnixNano != 0 {
		t.Fatalf("untimed task: %+v", task)
	}
	before, _, err := s.headContext(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	dead, stop := context.WithCancel(ctx)
	stop()
	if _, err := s.PrepareFolderInput(dead, run, task.TaskID); err == nil {
		t.Fatal("preclaim cancellation ignored")
	}
	unchanged, _, err := s.headContext(ctx, run)
	if err != nil || unchanged.TaskID != before.TaskID || unchanged.Status != "READY" {
		t.Fatal("preclaim cancellation spent task", err)
	}
	old := task.TaskID
	task, err = s.PrepareFolderInput(ctx, run, old)
	if err != nil {
		t.Fatal("source preparation", err)
	}
	if _, err := s.PrepareFolderInput(ctx, run, old); err == nil {
		t.Fatal("old exact-head task replayed")
	}
	task, err = s.PrepareFolderInput(ctx, run, task.TaskID)
	if err != nil {
		t.Fatal("semantic handoff", err)
	}
	if task.Phase != "Describe" {
		t.Fatal("no Describe handoff", task.Phase)
	}
}
