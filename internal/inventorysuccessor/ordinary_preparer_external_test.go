//go:build darwin || linux

package inventorysuccessor_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"lsp-trace/internal/adr0011querytarget"
	app "lsp-trace/internal/applicationinventory"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/managedprocess"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/runtimeprofile"
	"lsp-trace/sessionruntime"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func ordinaryAdmissionBytes(t *testing.T, root *publication.Root, run, uri string) []byte {
	t.Helper()
	raw, err := publication.ReadVerifiedBoundFileCheckedContext(context.Background(), root, "inventory-run-"+run+".json", 16384)
	var head struct {
		Content struct{ Input publication.StoredObject }
	}
	if err != nil || json.Unmarshal(raw, &head) != nil {
		t.Fatal("head", err)
	}
	raw, err = publication.ReadObject(root, "inventory-admission-", head.Content.Input)
	var n struct {
		RunID, LeadID string
		Index         int
		Evidence      publication.StoredObject
		Binding       app.InventoryAdmissionBinding
	}
	if err != nil || json.Unmarshal(raw, &n) != nil || n.RunID != run || n.Index != 0 {
		t.Fatal("not this run's first admission", err)
	}
	data, err := publication.ReadObject(root, "inventory-evidence-", n.Evidence)
	var item struct {
		RunID, LeadID, Handoff, Checkpoint string
		Unit                               struct{ ID, URI, Body string }
		Accounting                         struct {
			Windows     int
			Disposition string
		}
		Request struct {
			RecordID string
			Envelope struct{ AdmissionID string }
		}
	}
	if err != nil || json.Unmarshal(data, &item) != nil || item.RunID != run || item.LeadID != n.LeadID || item.Handoff == "" || item.Checkpoint == "" || item.Unit.ID == "" || item.Unit.Body == "" || item.Unit.URI != uri || item.Unit.ID != n.Binding.SourceUnitID || item.Unit.ID != item.Request.Envelope.AdmissionID || item.Request.RecordID != n.Binding.RequestID || item.Accounting.Windows != 3 || item.Accounting.Disposition != "OBSERVED" {
		t.Fatal("incomplete same-run prepared original", err)
	}
	return data
}

func TestOrdinaryProducerPreparerInput(t *testing.T) {
	for _, variant := range []string{"reference", "definition", "ambiguous", "empty", "short-vector", "missing-original", "legacy"} {
		t.Run(variant, func(t *testing.T) { ordinaryProducerPreparer(t, variant) })
	}
}
func ordinaryProducerPreparer(t *testing.T, variant string) {
	ordinaryProducerAt(t, variant, t.TempDir())
}

// The explicit process experiment creates a new child store; it never opens an existing store.
func TestOrdinaryProcessProducer(t *testing.T) {
	parent := os.Getenv("LSP_TRACE_TEST_ORDINARY_HANDOFF")
	if parent == "" {
		t.Skip("explicit process experiment only")
	}
	ordinaryProducerAt(t, "reference", parent)
}
func ordinaryProducerAt(t *testing.T, variant, parent string) {
	ctx := context.Background()
	ws, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(ws, "a.go"), []byte("package fixture\nfunc A() { A() }\n"), 0600); e != nil {
		t.Fatal(e)
	}
	base := controlledRetainedChainConfig(t, ws)
	base.AcquisitionLimits.PrepareFirst = variant != "legacy"
	base.AcquisitionLimits.MaxOperations = 1
	if variant == "short-vector" {
		_, native, _ := is.InventoryRetainedBatchQuoteV1(base.AcquisitionLimits.MaxQueriesPerOperation)
		_, prep := is.RetainedPreparerQuote()
		base.AcquisitionLimits.Vector[0] = native[0] + prep[0] - 1
	}
	cfg, e := app.RetainedAcquisitionConfig(*base.Enumeration, base.BudgetBytes, *base.AcquisitionLimits)
	if e != nil || cfg.SelectedProfile != nil || cfg.Schema != "lsp-trace.inventory-retained-config.v1" {
		t.Fatal("ordinary retained config", e)
	}
	dir := controlledRetainedChainDirectory(t, parent)
	root, e := publication.OpenRoot(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	store := app.DurableStore{Root: root, Directory: dir}
	st, e := store.Create(ctx, cfg)
	if e != nil {
		t.Fatal(e)
	}
	run := st.RunID
	st, e = store.Enumerate(ctx, run, st.Head)
	if e != nil {
		t.Fatal(e)
	}
	batch, e := store.NativeDiscoveryBatchV1(ctx, run, st.Head)
	if e != nil || !batch.Retained || len(batch.Members) != 1 {
		t.Fatal("ordinary retained batch", e)
	}
	profile, e := runtimeprofile.Validate(runtimeprofile.Selector{TrustDomain: "public-acquisition", Workspace: ws, Profile: "gopls", EnvironmentReference: "cli"})
	if e != nil {
		t.Fatal(e)
	}
	end := time.Now().Add(12 * time.Second)
	uri := batch.Members[0].URI
	c := sessionruntime.PrivateDiscoveryConstruction{CaptureOwnedMethods: true, CaptureCallDirections: sessionruntime.PrivateCallsIncoming | sessionruntime.PrivateCallsOutgoing, Members: batch.Members, Limits: is.NewInventoryNativeProfileV1().Limits, Deadline: end, Start: sessionruntime.StartRequest{Profile: runtimeprofile.Resolve(profile), LanguageID: "go", Deadline: end, Process: managedprocess.Spec{Path: "controlled-no-process", Dir: ws}}, NewStarter: is.OrdinaryPreparerPipeForTest(t, uri, variant)}
	permit, e := store.ReserveNativeDiscoveryV1(ctx, run, st.Head, c)
	if e != nil {
		t.Fatal(e)
	}
	owner, e := is.OpenInventoryFundedDiscoveryV1(ctx, permit, c)
	if e != nil {
		t.Fatal(e)
	}
	result, e := is.AcquireRetainedInventoryBatchV1(ctx, owner, c)
	if e != nil {
		t.Fatal(e)
	}
	st, e = store.JobStatus(ctx, run)
	if e != nil {
		t.Fatal(e)
	}
	st, e = store.CompleteRetainedAcquisition(ctx, run, st.Head, result)
	if e != nil {
		t.Fatal(e)
	}
	if st.Acquisition == nil || st.Acquisition.Retained != 1 {
		t.Fatal("missing ordinary prefix")
	}
	raw, e := publication.ReadObject(root, "inventory-retained-batch-", st.Acquisition.Prefix)
	if e != nil {
		t.Fatal(e)
	}
	var record is.InventoryRetainedRecordV1
	if e = json.Unmarshal(raw, &record); e != nil {
		t.Fatal(e)
	}
	ev := record.Evidence
	if ev.RunID != run || len(ev.Families) != 5 {
		t.Fatal("wrong batch identity")
	}
	d, r, in, out := ev.Families[1], ev.Families[2], ev.Families[3], ev.Families[4]
	if variant == "empty" || variant == "ambiguous" || variant == "legacy" {
		if result.HasRetainedPreparerInput() {
			t.Fatal("ineligible candidate")
		}
		if _, err := store.StageRetainedPreparerInput(ctx, run, st.Head, result); err == nil {
			t.Fatal("ineligible staged")
		}
		return
	}
	method := r
	other := d
	if variant == "definition" {
		method, other = d, r
	}
	if other.Disposition != "OBSERVED_EMPTY" || method.Disposition != "OBSERVED" || !method.Original.Valid() || in.Disposition != "OBSERVED" || out.Disposition != "OBSERVED" || in.ConversionUnavailable || !in.Proof.Valid() || !in.Composite.Valid() || in.Original != out.Original {
		t.Fatalf("not eligible: %+v", ev.Families)
	}
	t.Log("verified ordinary same-run nonempty method and converted C")
	if _, e = store.StageRetainedPreparerInput(ctx, run, st.Head, is.InventoryRetainedResultV1{}); e == nil {
		t.Fatal("reopened head supplied custody")
	}
	if variant == "missing-original" {
		if e = os.Remove(filepath.Join(dir, "inventory-retained-original-"+method.Original.ID+".json")); e != nil {
			t.Fatal(e)
		}
	}
	ref, e := store.StageRetainedPreparerInput(ctx, run, st.Head, result)
	if variant == "missing-original" {
		if e == nil {
			t.Fatal("missing original accepted")
		}
		spent, e := store.JobStatus(ctx, run)
		if e != nil || spent.Head == st.Head || spent.Status != "PARTIAL_UNCERTAIN" || spent.RetainedInput == nil || spent.RetainedInput.Output.Valid() || spent.Admissions != 0 || spent.TaskID != "" {
			t.Fatalf("post-CAS refusal %+v %v", spent, e)
		}
		return
	}
	if variant == "short-vector" {
		var short *app.InventoryBudgetShortfall
		if !errors.As(e, &short) || short.Budget.Shortfall != 1 {
			t.Fatal("wrong shortage", e)
		}
		same, e := store.JobStatus(ctx, run)
		if e != nil || same.Head != st.Head || same.RetainedInput != nil {
			t.Fatal("unfunded mutation", e)
		}
		return
	}
	if e != nil {
		t.Fatalf("stage genuine input: %v", e)
	}
	if _, e = store.StageRetainedPreparerInput(ctx, run, st.Head, result); e == nil {
		t.Fatal("stale replay")
	}
	// Capture the bytes through the committed run head. A grouping-only result
	// still reaches the original reopened admission-count assertion below.
	var before []byte
	if current, err := store.JobStatus(ctx, run); err != nil {
		t.Fatal(err)
	} else if current.Admissions == 1 {
		before = ordinaryAdmissionBytes(t, root, run, uri)
	}
	if e = root.Close(); e != nil {
		t.Fatal(e)
	}
	root2, e := publication.OpenRoot(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer root2.Close()
	again := app.DurableStore{Root: root2, Directory: dir}
	after, e := again.JobStatus(ctx, run)
	if e != nil || after.RunID != run || after.Admissions != 1 {
		t.Fatalf("ordinary first genuine admission: run=%s status=%s admissions=%d want=1 err=%v", after.RunID, after.Status, after.Admissions, e)
	}
	if !bytes.Equal(before, ordinaryAdmissionBytes(t, root2, run, uri)) {
		t.Fatal("ordinary evidence bytes differ after reopen")
	}
	if after.RetainedInput == nil || after.RetainedInput.Output != ref {
		t.Fatal("no run-linked output")
	}
	body, e := publication.ReadObject(root2, "inventory-preparer-input-", after.RetainedInput.Output)
	if e != nil {
		t.Fatal(e)
	}
	var got struct {
		Claim                      is.RetainedPreparerClaim
		Method, Incoming, Outgoing is.InventoryRetainedFamilyV1
		Target                     adr0011querytarget.Candidate
		Case, Evaluation           []byte
		ObservedHead               string
	}
	if json.Unmarshal(body, &got) != nil || got.Claim.Parent != st.Head || got.Claim.RunID != run || got.Method != method || got.Incoming != in || got.Outgoing != out || got.Target.SymbolName != "A" || got.Target.QueryURI != uri || got.Target.Generation != method.Generation || len(got.Case) == 0 || len(got.Evaluation) == 0 || got.ObservedHead == "" {
		t.Fatal("wrong preparer input", string(body))
	}
	var evaluated struct {
		Case struct {
			ID         string
			ByteLength uint64 `json:"byte_length"`
		}
		ActiveOccurrenceCount int
		Accepted              bool
	}
	if json.Unmarshal(got.Evaluation, &evaluated) != nil || evaluated.Case.ID != fmt.Sprintf("sha256:%x", sha256.Sum256(got.Case)) || evaluated.Case.ByteLength != uint64(len(got.Case)) || evaluated.ActiveOccurrenceCount < 1 || evaluated.Accepted || !bytes.Contains(got.Case, []byte(run)) {
		t.Fatal("evaluation is not from actual case", string(got.Evaluation))
	}
	task, err := again.Task(ctx, run, after.TaskID)
	if err != nil || task.Status != "INPUT_AVAILABLE" || task.Contract.Operations["read"] == nil {
		t.Fatal("ordinary task unavailable", err)
	}
	var item struct {
		Schema, RunID, LeadID, Selected, Accounting, Unit json.RawMessage
		Request                                           struct{ Original json.RawMessage }
		Handoff, Checkpoint, Interpreter, Host, Limits    json.RawMessage
	}
	if json.Unmarshal(before, &item) != nil {
		t.Fatal("evidence oracle")
	}
	want, err := json.Marshal(struct{ Schema, RunID, LeadID, Selected, Accounting, Unit, Request, Handoff, Checkpoint, Interpreter, Host, Limits json.RawMessage }{item.Schema, item.RunID, item.LeadID, item.Selected, item.Accounting, item.Unit, item.Request.Original, item.Handoff, item.Checkpoint, item.Interpreter, item.Host, item.Limits})
	if err != nil || bytes.Equal(want, before) {
		t.Fatal("projection oracle", err)
	}
	if t.Name() == "TestOrdinaryProcessProducer" {
		if err = os.WriteFile(filepath.Join(parent, "expected"), want, 0600); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(parent, "run"), []byte(run), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if t.Name() == "TestOrdinaryProcessProducer" {
		return
	} // The first page must be read after this process exits.
	var assembled []byte
	for len(assembled) < len(want) {
		page, err := again.Read(ctx, run, task.TaskID, "input", len(assembled), 8192)
		if err != nil || len(page.Data) == 0 || page.Total != len(want) {
			t.Fatal("ordinary page", err)
		}
		assembled = append(assembled, page.Data...)
	}
	if !bytes.Equal(want, assembled) {
		t.Fatal("ordinary projection mismatch")
	}
	t.Logf("reopened same-run historical evaluation %s (%d canonical bytes), target and verified %s/C inputs: %d bytes", fmt.Sprintf("%x", sha256.Sum256(got.Evaluation)), len(got.Evaluation), method.Family, len(body))
}
