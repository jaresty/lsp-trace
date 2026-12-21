//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	ai "lsp-trace/internal/applicationinventory"
	"lsp-trace/internal/describerequest"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/managedprocess"
	pa "lsp-trace/internal/partitionaccounting"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/scopejob"
	tp "lsp-trace/internal/targetpacket"
	"lsp-trace/sessionruntime"
)

// This is a test-only boundary adapter, not an alternate coordinator. It uses
// Create/Enumerate/IndexedFolderOwner/ExecuteStart and the production capture,
// controller and PrepareInputs functions. It never writes an audit or a head.
func commonHandoffSmallOwner(t *testing.T, requirement string) {
	t.Helper()
	home := censusF11ProtectedHome(t)
	t.Setenv("HOME", home)
	for _, key := range []string{censusCallerFDEnv, censusDurableCallerEnv, censusDurableStoreEnv} {
		t.Setenv(key, "")
	}
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	if err := os.WriteFile(filepath.Join(bin, "gopls"), []byte("not an executable provider"), 0700); err != nil {
		t.Fatal(err)
	}
	ws := folderInventoryTemp(t)
	files := map[string]string{"checkout.go": "package checkout\nfunc Checkout() int { return price() }\n", "price.go": "package checkout\nfunc price() int { return 7 }\n", "go.mod": "module controlled.example/checkout\n\ngo 1.26\n"}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(ws, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, stop := context.WithTimeout(t.Context(), 2*time.Minute) // harness only, including default race-exit delays
	defer stop()
	deps := productionCensusRunnerDependencies()
	deps.lookPath = func(string) (string, error) { return filepath.Join(bin, "gopls"), nil }
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PARTITION_COMMAND_PEER_LOG", t.TempDir())
	t.Setenv("PARTITION_PEER_START_LOG", t.TempDir())
	var calls int
	deps.runOwnedInventory = func(o censusCLIOptions, out, diag io.Writer) int {
		calls++
		selection, err := scopejob.FreezeSelection([]string{"go"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		ec, err := scopejob.Canonical(scopejob.Config{Workspace: ws, Roots: []string{"."}, Profile: "gopls", Language: "go", Selection: selection, Budget: scopejob.DefaultBudget()})
		if err != nil {
			t.Fatal(err)
		}
		_, vector, ok := is.InventoryRetainedBatchQuoteV1(1)
		if !ok {
			t.Fatal("quote")
		}
		provider := &ai.OrdinaryProviderRoute{Name: "fixture", Executable: exe, Args: []string{"-test.run=^TestPartitionCommandPeer$"}, Environment: []string{"HOME", "TMPDIR", "PARTITION_COMMAND_PEER_LOG", "PARTITION_PEER_START_LOG"}, IsolatedEnvironment: true}
		cfg, err := ai.RetainedAcquisitionConfig(ec, 64<<20, ai.InventoryAcquisitionLimits{Provider: provider, MaxOperations: 1, MaxQueriesPerOperation: 1, Vector: vector})
		if err != nil {
			t.Fatal(err)
		}
		cfg, err = ai.OrdinaryEnumerationFunding(cfg, false, false)
		if err != nil {
			t.Fatal(err)
		}
		cfg.AcquisitionLimits.DefaultUnit = is.InventoryFirstUnitV1
		cfg.AcquisitionLimits.FirstFolder, cfg.AcquisitionLimits.PartitionCursorV2 = true, true
		cfg, err = ai.BindFolderEnumerationFunding(cfg, ec.Budget)
		if err != nil {
			t.Fatal(err)
		}
		cfg.PreparedOperationOnly, cfg.AcquisitionLifetime = true, new(uint64)
		dir, _, err := preflightCensusQuotaStore(ws, o.PublicationRoot)
		if err != nil {
			t.Fatal(err)
		}
		root, err := publication.OpenRoot(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()
		if err := publication.ConfigureStorage(ctx, root, o.StorageBytes); err != nil {
			t.Fatal(err)
		}
		s := ai.DurableStore{Root: root, Directory: dir}
		st, err := s.Create(ctx, cfg)
		if err != nil {
			t.Fatal(err)
		}
		st, err = s.Enumerate(ctx, st.RunID, st.Head)
		if err != nil || !st.HasLiveFolderIndex() {
			t.Fatal("live index", err)
		}
		p, proof, err := s.IndexedFolderOwner(ctx, st)
		if err != nil {
			t.Fatal(err)
		}
		captureRoot, err := root.OpenPrivateChild("durable", true)
		if err != nil {
			t.Fatal(err)
		}
		defer captureRoot.Close()
		capture := ai.FolderRangeCapture{Root: captureRoot}
		o.PartitionOnlyRecovery, o.PartitionTrafficPolicy = true, is.PartitionTraversalPolicy
		makeRange, service := folderRangeCallbacks(o, st.RunID, bindFolderProvider(func(b ai.InventoryNativeBatchV1, end time.Time, prep *managedprocess.OrdinaryLinuxPreparationV1) (sessionruntime.PrivateDiscoveryConstruction, error) {
			c, e := censusProductionInventoryConstruction(b, end, prep)
			return c, e
		}, provider, selection), time.Time{})
		done, err := p.ExecuteStart(ctx, proof, indexedCheckpointRange(makeRange), service, capture.Transfer, nil)
		if err != nil || p.Count() != 1 || len(done) != 1 {
			t.Fatalf("small capture count=%d done=%d: %v", p.Count(), len(done), err)
		}
		starts, err := os.ReadDir(os.Getenv("PARTITION_PEER_START_LOG"))
		if err != nil || len(starts) != 1 {
			t.Fatal("expected exactly one controlled peer", err, len(starts))
		}
		headPath := filepath.Join(dir, "inventory-run-"+st.RunID+".json")
		before, err := os.ReadFile(headPath)
		if err != nil {
			t.Fatal(err)
		}
		head := fmt.Sprintf("sha256:%x", sha256.Sum256(before))
		invoked := 0
		var issueMu sync.Mutex
		consumeCtx, cancelConsume := context.WithCancel(ctx)
		defer cancelConsume()
		var commonResponse bytes.Buffer
		var commonTask ai.DurableTask
		issue := func(callCtx context.Context, _ []byte, expiry time.Time, producer is.DiscoveryProducer, completion is.DiscoveryCompletion, coverage []string) (ai.DurableTask, error) {
			issueMu.Lock()
			defer issueMu.Unlock()
			invoked++
			if requirement == "post-spend" {
				cancelConsume()
				return ai.DurableTask{}, consumeCtx.Err()
			}
			options := o
			options.durablePublicRoot, options.durableStorePath, options.durableDeadline = dir, filepath.Join(dir, "durable"), expiry
			err := startFolderInventoryWithCoverage(callCtx, options, nil, nil, nil, &commonResponse, producer, completion, &commonTask, coverage)
			if requirement == "unlinked" {
				cancelConsume()
			}
			return commonTask, err
		}
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		if err := s.ConsumeDescribeHandoff(canceled, st.RunID, head, issue); err == nil || invoked != 0 {
			t.Fatal("canceled boundary admitted")
		}
		boundaryErr := s.ConsumeDescribeHandoff(ctx, st.RunID, head, issue)
		if boundaryErr == nil {
			t.Fatal("unbound evidence authorized consumption")
		}
		after, err := os.ReadFile(headPath)
		if err != nil || !bytes.Equal(before, after) || invoked != 0 {
			t.Fatal("unbound consumer changed owner", err)
		}
		if requirement == "" || requirement == "api" {
			var response bytes.Buffer
			if err := partitionController(ctx, o, s, st.RunID, p, done, &response, &commonTask); err != nil {
				t.Fatal("runtime common handoff", err)
			}
			var coverage pa.Coverage
			originals := commonHandoffCapturedProjection(t, ctx, captureRoot, st.RunID, files, &coverage)
			if requirement == "api" {
				commonAPICapturedLifecycle(t, ctx, ws, originals, coverage)
				return 0
			}
			commonHandoffDescribe(t, ctx, dir, st.RunID, commonTask, originals)
			if response.Len() != 0 {
				t.Fatal("PrepareInputs leaked before finishing linked preparation")
			}
			return 0
		}
		work, err := root.OpenPrivateChild("first-folder-"+st.RunID, true)
		if err != nil {
			t.Fatal(err)
		}
		defer work.Close()
		controller, err := work.OpenPrivateChild("folder-controller", true)
		if err != nil {
			t.Fatal(err)
		}
		defer controller.Close()
		b := applicationCoordinatorQuote(1, 0)
		b.ActiveNS = 0
		bounds := [14]uint64{b.LogicalBytes, b.ReadHashBytes, b.WriteBytes, b.Records, b.ParserBytes, b.ProviderRequests, b.ProviderMessages, b.Work, b.ActiveNS, b.Calls, b.RequestBytes, b.ResponseBytes, b.WireBytes, b.OutputBytes}
		oldHead := head
		head, err = s.CommitFolderDescribeHandoff(ctx, st.RunID, p, done, controller, bounds)
		if err != nil {
			t.Fatal("bind verified small evidence", err)
		}
		bound, err := os.ReadFile(headPath)
		if err != nil {
			t.Fatal(err)
		}
		var owner struct{ Content map[string]json.RawMessage }
		if json.Unmarshal(bound, &owner) != nil || owner.Content["NativePrep"] != nil || owner.Content["PreparedAudit"] != nil || owner.Content["TerminalReceipt"] != nil {
			t.Fatal("fabricated prepared history")
		}
		if err := s.ConsumeDescribeHandoff(canceled, st.RunID, head, issue); err == nil || invoked != 0 {
			t.Fatal("canceled bound claim")
		}
		unchanged, err := os.ReadFile(headPath)
		if err != nil || !bytes.Equal(bound, unchanged) {
			t.Fatal("preclaim cancellation spent bound owner")
		}
		if err := s.ConsumeDescribeHandoff(ctx, st.RunID, oldHead, issue); err == nil || invoked != 0 {
			t.Fatal("stale predecessor admitted")
		}
		if requirement == "missing" || requirement == "corrupt" || requirement == "permissions" {
			var ref publication.StoredObject
			if json.Unmarshal(owner.Content["TerminalHandoff"], &ref) != nil {
				t.Fatal("handoff ref")
			}
			raw, err := publication.ReadObjectContext(ctx, root, "folder-describe-handoff-", ref)
			if err != nil {
				t.Fatal(err)
			}
			var h struct{ Evidence publication.StoredObject }
			if json.Unmarshal(raw, &h) != nil || !h.Evidence.Valid() {
				t.Fatal("evidence ref")
			}
			path := filepath.Join(dir, "folder-describe-evidence-"+h.Evidence.ID+".json")
			original, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			switch requirement {
			case "missing":
				err = os.Remove(path)
			case "corrupt":
				err = os.WriteFile(path, []byte("corrupt"), 0600)
			case "permissions":
				err = os.Chmod(path, 0644)
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := s.ConsumeDescribeHandoff(ctx, st.RunID, head, issue); err == nil || invoked != 0 {
				t.Fatal("invalid evidence authorized issuance")
			}
			refusedOwner, readErr := os.ReadFile(headPath)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if requirement == "permissions" && !bytes.Equal(refusedOwner, bound) {
				t.Fatal("permissions refusal unexpectedly changed owner")
			}
			if err := os.WriteFile(path, original, 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(path, 0600); err != nil {
				t.Fatal(err)
			}
			if requirement == "permissions" {
				t.Log("GREEN_PERMISSION_PRECLAIM: owner unchanged, no callback; no automatic retry")
				return 0
			}
			if err := s.ConsumeDescribeHandoff(ctx, st.RunID, head, issue); err == nil || invoked != 0 {
				t.Fatal("restoration replayed spent claim")
			}
			t.Log("GREEN_INVALID_EVIDENCE_SPENT", requirement)
			return 0
		}
		if requirement == "competing" {
			results := make(chan error, 2)
			for range 2 {
				go func() { results <- s.ConsumeDescribeHandoff(consumeCtx, st.RunID, head, issue) }()
			}
			a, b := <-results, <-results
			if (a == nil) == (b == nil) {
				t.Fatal("competing claims did not have exactly one winner", a, b)
			}
		} else {
			err = s.ConsumeDescribeHandoff(consumeCtx, st.RunID, head, issue)
			if requirement == "post-spend" || requirement == "unlinked" {
				if err == nil || invoked != 1 {
					t.Fatal("cancellation after spend admitted", err)
				}
				if requirement == "unlinked" {
					child := ai.DurableStore{Root: captureRoot, Directory: filepath.Join(dir, "durable")}
					task, e := child.Task(ctx, st.RunID, commonTask.TaskID)
					if e == nil && task.Status == "PENDING" {
						t.Fatal("unlinked accepted child usable")
					}
				}
				if e := s.ConsumeDescribeHandoff(ctx, st.RunID, head, issue); e == nil || invoked != 1 {
					t.Fatal("post-spend replay")
				}
				t.Log("GREEN_CANCELLATION_SPENT", requirement)
				return 0
			}
			if err != nil {
				t.Fatal("common consume/issue/link", err)
			}
		}
		if invoked != 1 || commonTask.Phase != "PrepareInputs" {
			t.Fatal("common consumer did not issue preparation")
		}
		originals := commonHandoffCapturedProjection(t, ctx, captureRoot, st.RunID, files)
		final, describe := commonHandoffDescribe(t, ctx, dir, st.RunID, commonTask, originals)
		if requirement == "review" {
			invoke := func(argv []string, body []byte) ([]byte, error) {
				cmd := exec.CommandContext(ctx, exe, append([]string{"-test.run=^TestFirstDescribeProcess$", "--"}, argv[1:]...)...)
				cmd.Env = append(os.Environ(), "CENSUS_FIRST_DESCRIBE_CHILD=consumer")
				cmd.Stdin = bytes.NewReader(body)
				var diagnostic bytes.Buffer
				cmd.Stderr = &diagnostic
				b, e := cmd.Output()
				if e != nil {
					return b, fmt.Errorf("%w: %s", e, diagnostic.String())
				}
				return b, nil
			}
			// Readback below was non-consuming private evidence; the public reader
			// still starts at offset zero in the independent fixture processes.
			_ = final
			verifyScopedRanges(t, "", "", files, nil, describe, "strict-export", advertisedExportRun{dir, t.TempDir(), invoke})
		}
		if err := s.ConsumeDescribeHandoff(ctx, st.RunID, head, issue); err == nil || invoked != 1 {
			t.Fatal("spent common handoff replayed")
		}
		if _, err := s.CommitFolderDescribeHandoff(ctx, st.RunID, p, done, controller, bounds); err == nil {
			t.Fatal("completed capture rebound")
		}
		t.Logf("GREEN_SUBSTITUTION_%s: same capture and identity mapping owner=child=%s; common exact claim -> PrepareInputs -> Describe; no prepared audit; replay refused", requirement, st.RunID)
		return 0
	}
	var out, diag bytes.Buffer
	if code := runCensusWithDependencies([]string{ws}, &out, &diag, deps); code != 0 || calls != 1 {
		t.Fatalf("route code=%d calls=%d %s", code, calls, diag.String())
	}
}

func TestCommonHandoffSmallCurrentRouteGREEN(t *testing.T) { commonHandoffSmallOwner(t, "") }
func TestSUBSTITUTIONWITNESSMissingCommonBindingRED(t *testing.T) {
	commonHandoffSmallOwner(t, "common")
}
func TestCommonHandoffSmallUntimedOwnerLinkRED(t *testing.T) { commonHandoffSmallOwner(t, "link") }

// Compare references emitted by real capture with the actual accepted child's
// source slots, original bytes, canonical trace and formatted request identity.
// No semantic equality between different runs/routes is asserted here.
type commonHandoffOriginal struct {
	Unit    tp.PrivateSourceUnit
	Request describerequest.Record
	Trace   json.RawMessage
}

func commonHandoffCapturedProjection(t *testing.T, ctx context.Context, root *publication.Root, run string, files map[string]string, coverage ...*pa.Coverage) map[string]commonHandoffOriginal {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(root.Path(), "inventory-accepted-"+run+"-"+"*"))
	if err != nil {
		t.Fatal(err)
	}
	var accepted []byte
	for _, path := range matches {
		if filepath.Ext(path) == ".receipt" {
			continue
		}
		if accepted != nil {
			t.Fatal("multiple accepted children")
		}
		accepted, err = publication.ReadVerifiedBoundFileCheckedContext(ctx, root, filepath.Base(path), 1<<20)
		if err != nil {
			t.Fatal(err)
		}
	}
	var h struct {
		RunID, Phase, DiscoveryCompletion string
		AcceptanceDeadline                int64
		State                             publication.StoredObject
		FolderPrep                        *struct {
			Slots []struct {
				Lead   string
				Source publication.StoredObject
			}
		}
	}
	if json.Unmarshal(accepted, &h) != nil || h.RunID != run || h.Phase != "PrepareInputs" || h.AcceptanceDeadline != 0 || h.FolderPrep == nil || len(h.FolderPrep.Slots) != 2 {
		t.Fatal("unexpected accepted child", string(accepted))
	}
	var receipt struct {
		Run, Plan, Observation, Status string
		Ordinal                        int
		Receipt                        publication.StoredObject
	}
	raw, err := publication.ReadVerifiedBoundFileCheckedContext(ctx, root, "folder-range-"+run+"-000000", 1<<20)
	if err != nil || json.Unmarshal(raw, &receipt) != nil || receipt.Run != run || receipt.Ordinal != 0 || receipt.Status != "CAPTURED" || !receipt.Receipt.Valid() {
		t.Fatal("capture receipt", err)
	}
	raw, err = publication.ReadObjectContext(ctx, root, "folder-range-receipt-", receipt.Receipt)
	var captured struct {
		Run, Plan, Observation string
		Slots                  []struct {
			Lead   string
			Source publication.StoredObject
		}
	}
	if err != nil || json.Unmarshal(raw, &captured) != nil || captured.Run != run || captured.Plan != receipt.Plan || captured.Observation != receipt.Observation || len(captured.Slots) != len(h.FolderPrep.Slots) {
		t.Fatal("receipt provenance", err)
	}
	digest := func(b []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(b)) }
	originals := map[string]commonHandoffOriginal{}
	for i, slot := range h.FolderPrep.Slots {
		if slot.Lead != captured.Slots[i].Lead || slot.Source != captured.Slots[i].Source {
			t.Fatal("capture -> preparation source identity changed")
		}
		raw, err = publication.ReadObjectContext(ctx, root, "inventory-preparation-source-", slot.Source)
		var source struct {
			Run, Lead, RequestID string
			DeadlineMS           int
			Unit                 tp.PrivateSourceUnit
			Trace, Packet        json.RawMessage
		}
		if err != nil || json.Unmarshal(raw, &source) != nil || source.Run != run || source.Lead != slot.Lead || digest(source.Trace) != source.Unit.ID {
			t.Fatal("source/trace custody", err)
		}
		body, ok := files[filepath.Base(source.Unit.URI)]
		lines := strings.Split(body, "\n")
		r := source.Unit.DisplayRange
		if !ok || r.Start.Line != 1 || r.End.Line != 1 || int(r.End.Character) > len(lines[1]) || r.Start.Character > r.End.Character {
			t.Fatal("unexpected ASCII fixture range", r)
		}
		if lines[1][r.Start.Character:r.End.Character] != source.Unit.Body || digest([]byte(body)) != source.Unit.SourceDigest {
			t.Fatalf("original source identity uri=%s body=%q digest=%s expected-body=%q expected-digest=%s", source.Unit.URI, source.Unit.Body, source.Unit.SourceDigest, body, digest([]byte(body)))
		}
		q, err := describerequest.FormatMixedFolderRequest(source.Unit, source.Packet, source.DeadlineMS, 1<<20)
		if err != nil || q.RecordID != source.RequestID {
			t.Fatal("request identity", err)
		}
		originals[slot.Lead] = commonHandoffOriginal{source.Unit, q, source.Trace}
		t.Logf("GREEN_SOURCE_TRACE_REQUEST lead=%s source=%s trace=%s request=%s", slot.Lead, source.Unit.SourceDigest, source.Unit.ID, source.RequestID)
	}
	raw, err = publication.ReadObjectContext(ctx, root, "inventory-state-", h.State)
	var state struct {
		Report struct {
			PartitionAccounting *pa.Coverage
			Manifest            struct{ Provenance string }
		}
	}
	if err != nil || json.Unmarshal(raw, &state) != nil || state.Report.PartitionAccounting == nil {
		t.Fatal("coverage state", err)
	}
	a := state.Report.PartitionAccounting
	if a.Run != run || a.Plan != receipt.Plan || a.Denominator == "" || a.PlanMembers != 3 || a.EligibleSources != 2 || len(a.Ranges) != 1 || a.Ranges[0].Ordinal != 0 || len(a.Ranges[0].Selections) != 2 {
		t.Fatalf("coverage binding: %+v", a)
	}
	for _, out := range coverage {
		*out = *a
	}
	t.Logf("GREEN_COVERAGE run=%s plan=%s denominator=%s completion=%s members=%d eligible=%d selections=%d", a.Run, a.Plan, a.Denominator, h.DiscoveryCompletion, a.PlanMembers, a.EligibleSources, len(a.Ranges[0].Selections))
	return originals
}

func TestCommonHandoffSmallCustodyGuards(t *testing.T) {
	for _, kind := range []string{"missing", "corrupt", "permissions", "post-spend", "unlinked", "competing"} {
		t.Run(kind, func(t *testing.T) { commonHandoffSmallOwner(t, kind) })
	}
}
func TestCommonHandoffControlledReview(t *testing.T) { commonHandoffSmallOwner(t, "review") }

func TestCommonHandoffIndexedRangeCommands(t *testing.T) {
	for _, variant := range []string{"process", "process-sparse48"} {
		t.Run(variant, func(t *testing.T) {
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			config := t.TempDir()
			t.Setenv("XDG_CONFIG_HOME", config)
			if err := os.Mkdir(filepath.Join(config, "lsp-trace"), 0700); err != nil {
				t.Fatal(err)
			}
			raw := fmt.Sprintf("[profiles.fixture]\ncommand=%q\nargs=[\"-test.run=^TestPartitionCommandPeer$\"]\nlanguage_ids=[\"go\"]\nenv=[\"HOME\",\"TMPDIR\",\"PARTITION_COMMAND_PEER_LOG\",\"PARTITION_PEER_START_LOG\",\"PARTITION_PEER_DATA\"]\n", exe)
			if err := os.WriteFile(filepath.Join(config, "lsp-trace", "config.toml"), []byte(raw), 0600); err != nil {
				t.Fatal(err)
			}
			runMixedRelationshipFixture(t, variant, func(raw []byte, err error) {
				if err != nil {
					t.Fatal("indexed command", err)
				}
				var task ai.DurableTask
				if json.Unmarshal(raw, &task) != nil || task.Phase != "Describe" || task.Status != "PENDING" {
					t.Fatal("missing linked Describe")
				}
				argv := task.Contract.Operations["current_task"]
				if len(argv) < 2 {
					t.Fatal("missing task operation")
				}
				dir := argv[len(argv)-1]
				b, err := os.ReadFile(filepath.Join(dir, "inventory-run-"+task.RunID+".json"))
				if err != nil {
					t.Fatal(err)
				}
				var owner struct {
					Content struct {
						Status                    string
						TerminalHandoff           *publication.StoredObject
						TerminalHandoffSpent      bool
						NativePrep, PreparedAudit json.RawMessage
					}
				}
				if json.Unmarshal(b, &owner) != nil || owner.Content.Status != "LINKED" || owner.Content.TerminalHandoff == nil || !owner.Content.TerminalHandoffSpent || owner.Content.NativePrep != nil || owner.Content.PreparedAudit != nil {
					t.Fatal("wrong indexed handoff history", string(b))
				}
				want := 2
				if variant == "process-sparse48" {
					want = 3
				}
				ranges, err := filepath.Glob(filepath.Join(dir, "durable", "folder-range-"+task.RunID+"-??????"))
				if err != nil || len(ranges) != want {
					t.Fatal("wrong actual range count", len(ranges), err)
				}
				t.Logf("GREEN_INDEXED_COMMAND: %d actual ranges, common spent owner linked to Describe", len(ranges))
			})
		})
	}
}

func commonHandoffDescribe(t *testing.T, ctx context.Context, dir, run string, task ai.DurableTask, originals map[string]commonHandoffOriginal) (ai.DurableTask, []byte) {
	t.Helper()
	var describe bytes.Buffer
	if err := finishLinkedFolderPreparation(ctx, dir, run, time.Time{}, task, &describe); err != nil {
		t.Fatal("Describe handoff", err)
	}
	var final ai.DurableTask
	if err := json.Unmarshal(describe.Bytes(), &final); err != nil || final.Phase != "Describe" || final.RunID != run || final.TaskID == task.TaskID {
		t.Fatal("Describe identity", err)
	}
	root, err := publication.OpenRoot(filepath.Join(dir, "durable"))
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	child := ai.DurableStore{Root: root, Directory: root.Path()}
	readback, err := child.Task(ctx, run, final.TaskID)
	if err != nil || readback.Status != "PENDING" || readback.TaskID != final.TaskID {
		t.Fatal("exact Describe readback", err)
	}
	// Read the actual prepared evidence objects independently. They are originals
	// referenced by the live task state, not handwritten expected payloads.
	raw, err := publication.ReadVerifiedBoundFileCheckedContext(ctx, root, "inventory-run-"+run+".json", 1<<20)
	var envelope struct {
		Content struct{ State publication.StoredObject }
	}
	if err != nil || json.Unmarshal(raw, &envelope) != nil {
		t.Fatal(err)
	}
	raw, err = publication.ReadObjectContext(ctx, root, "inventory-state-", envelope.Content.State)
	var state struct{ Prepared []publication.StoredObject }
	if err != nil || json.Unmarshal(raw, &state) != nil || len(state.Prepared) != len(originals) {
		t.Fatal("prepared readback", err)
	}
	for _, ref := range state.Prepared {
		raw, err = publication.ReadObjectContext(ctx, root, "inventory-evidence-", ref)
		var got struct {
			RunID, LeadID string
			Unit          tp.PrivateSourceUnit
			Request       describerequest.Record
			Trace         json.RawMessage
		}
		if err != nil || json.Unmarshal(raw, &got) != nil {
			t.Fatal(err)
		}
		expected, ok := originals[got.LeadID]
		if !ok || got.RunID != run || !reflect.DeepEqual(got.Unit, expected.Unit) || !reflect.DeepEqual(got.Request, expected.Request) || !bytes.Equal(got.Trace, expected.Trace) {
			t.Fatal("capture to Describe identity changed", got.LeadID)
		}
	}
	t.Log("GREEN_DESCRIBE_READBACK: actual source/request/trace identical; owner/run mapping is identity")
	return final, describe.Bytes()
}
