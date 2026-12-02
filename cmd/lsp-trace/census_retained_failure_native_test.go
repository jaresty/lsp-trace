//go:build (darwin || linux) && lsp_trace_retained_native

package main

// Separate opt-in negative root; never selected by the existing normal CI root.
import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestHostedRetainedControlledLaterFailure(t *testing.T) {
	// Future execution must build this root from published HEAD plus only the
	// reviewed test overlay. Current diagnostic-overlay compilation is not that.
	for key, want := range map[string]string{"GOTOOLCHAIN": "local", "GOPROXY": "off", "GOSUMDB": "off", "GOENV": "off"} {
		if os.Getenv(key) != want {
			t.Fatalf("controlled offline prerequisite %s=%s required", key, want)
		}
	}
	if !filepath.IsAbs(os.Getenv("LSP_TRACE_RETAINED_GOPLS")) {
		t.Fatal("absolute pinned real gopls required")
	}
	end := time.Now().Add(2 * time.Minute)
	if d, ok := t.Deadline(); ok && d.Before(end) {
		end = d
	}
	ctx, cancel := context.WithDeadline(context.Background(), end.Add(-2*time.Second))
	defer cancel()
	workspace, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sources := map[string][]byte{}
	for name, body := range map[string]string{"a.go": "package retained\nfunc One() {}\nfunc Two() {}\n", "b.go": "package retained\nfunc Three() {}\nfunc Four() {}\n"} {
		path := filepath.Join(workspace, name)
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		sources[(&url.URL{Scheme: "file", Path: path}).String()] = []byte(body)
	}
	if err := os.WriteFile(filepath.Join(workspace, "go.mod"), []byte("module retained.test\n\ngo 1.26\n"), 0600); err != nil {
		t.Fatal(err)
	}
	options := hostedRetainedFixtureOptions(t, workspace)
	assertHostedRetainedFixtureRoot(t, options.PublicationRoot, workspace)
	buildDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if censusPathWithin(workspace, buildDir) {
		t.Fatal("helper overlaps selected fixture")
	}
	goBinary, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	binary, helper := filepath.Join(buildDir, "lsp-trace"), filepath.Join(buildDir, "controlled-provider")
	runHostedRetainedCLI(t, ctx, goBinary, []string{"go", "build", "-mod=readonly", "-buildvcs=false", "-o", binary, "."})
	runHostedRetainedCLI(t, ctx, goBinary, []string{"go", "build", "-mod=readonly", "-buildvcs=false", "-o", helper, "./testdata/retained-failure-helper"})
	info, err := os.Lstat(helper)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 || info.Mode().Perm()&0022 != 0 {
		t.Fatal("helper executable custody", err)
	}
	store := hostedRetainedExpectedStore(options.PublicationRoot, publication.StorageDirectoryName)
	start := hostedRetainedStartArgv(options.Workspace, options.PublicationRoot, options.Profile, options.InventoryInterpreter, options.InventoryReviewer, options.StorageBytes, options.AcquisitionBytes, options.AcquisitionBatches, options.AcquisitionQueries, options.Sources)
	initial := decodeHostedRetainedOwner(t, runHostedRetainedCLI(t, ctx, binary, start), "", store)
	if initial.Enumeration == nil || !initial.Enumeration.Closed || !initial.Enumeration.DenominatorComplete || initial.Enumeration.UnknownRemainder || initial.Enumeration.Counts.Selected != 2 {
		t.Fatal("frozen two-member start required")
	}
	argv := requireHostedRetainedOperation(t, initial.Operations["acquire"], censusOwnerArgv(store, "acquire", initial.RunID, initial.Head))
	acquired := decodeHostedRetainedOwner(t, runHostedRetainedCLI(t, ctx, binary, argv), initial.RunID, store)
	if acquired.Acquisition == nil || acquired.Acquisition.Retained != 1 || acquired.Acquisition.Done || acquired.Acquisition.Slot != nil || !acquired.Acquisition.Prefix.Valid() || !reflect.DeepEqual(acquired.Enumeration, initial.Enumeration) {
		t.Fatal("first genuine acquisition required")
	}
	argv = requireHostedRetainedOperation(t, acquired.Operations["inspect-retained"], censusOwnerArgv(store, "inspect-retained", initial.RunID, acquired.Head))
	var inspected struct {
		Inspection is.InventoryRetainedInspectionDataV1
		Operations map[string][]string
	}
	if err := hostedRetainedDecode(runHostedRetainedCLI(t, ctx, binary, argv), &inspected); err != nil {
		t.Fatal(err)
	}
	firstURI := hostedFailureEarlierReadback(t, inspected.Inspection, acquired, sources)
	expected := ""
	for uri := range sources {
		if uri != firstURI {
			expected = uri
		}
	}
	argv = requireHostedRetainedOperation(t, inspected.Operations["status"], censusOwnerArgv(store, "status", initial.RunID))
	before := decodeHostedRetainedOwner(t, runHostedRetainedCLI(t, ctx, binary, argv), initial.RunID, store)
	if before.Head != inspected.Inspection.Head || before.Acquisition == nil || before.Acquisition.Retained != 1 || before.Acquisition.Next != acquired.Acquisition.Next || before.Acquisition.Denominator != acquired.Acquisition.Denominator || before.Acquisition.Inspections != 1 || !before.Acquisition.Prefix.Valid() || before.Acquisition.Prefix == acquired.Acquisition.Prefix || !reflect.DeepEqual(before.Enumeration, initial.Enumeration) {
		t.Fatal("refreshed post-inspection baseline")
	}
	second := requireHostedRetainedOperation(t, before.Operations["acquire"], censusOwnerArgv(store, "acquire", before.RunID, before.Head))
	// No allowance changes: shortfall before this point is a hard stop. Inspection
	// changed history, so the returned ordinary next-operation quote is authoritative.
	if before.NextOperationBudget == nil || before.NextOperationBudget.Shortfall != 0 {
		t.Fatal("unchanged fixture cannot fund second acquisition")
	}
	receiptDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(receiptDir, 0700); err != nil {
		t.Fatal(err)
	}
	receiptPath := filepath.Join(receiptDir, "receipt.json")
	if _, err := os.Lstat(receiptPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("receipt destination not fresh")
	}
	var nonceBytes [32]byte
	if _, err := rand.Read(nonceBytes[:]); err != nil {
		t.Fatal(err)
	}
	nonce := hex.EncodeToString(nonceBytes[:])
	args := []string{receiptPath, nonce, before.RunID, store, before.Head, expected}
	// Only command/args/env differ from the fixture declaration; language and
	// file associations/source bytes remain unchanged. No shell or wrapper.
	var quoted []string
	for _, a := range args {
		quoted = append(quoted, fmt.Sprintf("%q", a))
	}
	config := fmt.Sprintf("[profiles.gopls]\ncommand = %q\nargs = [%s]\nenv = []\nlanguage_ids = [\"go\"]\n", helper, strings.Join(quoted, ","))
	if err := os.WriteFile(filepath.Join(workspace, ".lsp-trace.toml"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	outer, started, finished := runHostedRetainedExpectedFailure(t, ctx, binary, second)
	expectation := hostedControlledExpectation{nonce, before.RunID, store, before.Head, expected, outer.PID, started, finished}
	parent := struct {
		Expected           hostedControlledExpectation
		CLI                hostedRetainedCLIReceipt
		Argv, ProviderArgs []string
		Provider           string
	}{expectation, outer, second, args, helper}
	raw, err := json.Marshal(parent)
	if err != nil {
		t.Fatal(err)
	}
	parentFile, err := os.OpenFile(filepath.Join(buildDir, "parent-record.json"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := parentFile.Write(raw)
	if err := errors.Join(writeErr, parentFile.Close()); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(receiptDir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "receipt.json" {
		t.Fatal("missing/duplicate receipt", err)
	}
	info, err = os.Lstat(receiptPath)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > 16384 {
		t.Fatal("receipt custody/size", err)
	}
	f, err := os.Open(receiptPath)
	if err != nil {
		t.Fatal(err)
	}
	opened, statErr := f.Stat()
	if statErr != nil || !os.SameFile(info, opened) {
		f.Close()
		t.Fatal("receipt identity changed")
	}
	raw, readErr := io.ReadAll(io.LimitReader(f, 16385))
	if err := errors.Join(readErr, f.Close()); err != nil {
		t.Fatal(err)
	}
	consumed := false
	r, err := hostedControlledConsume(raw, expectation, &consumed)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("startup execution-point receipt=%+v parent=%s; NOT provider exit/Wait evidence", r, string(mustHostedJSON(t, parent)))
	argv = requireHostedRetainedOperation(t, before.Operations["status"], censusOwnerArgv(store, "status", before.RunID))
	var after censusOwnerView
	if err := hostedRetainedDecode(runHostedRetainedCLI(t, ctx, binary, argv), &after); err != nil {
		t.Fatal(err)
	}
	if after.Schema != "lsp-trace.census-owner.v1" || after.Acquisition == nil || after.Acquisition.Slot == nil || after.Acquisition.Slot.Cursor != before.Acquisition.Next || !strings.HasPrefix(after.Qualification, "Retained acquisition only;") {
		t.Fatal("ordinary failed status shape")
	}
	if err := hostedRetainedFailureState(hostedFailureProjection(t, before), hostedFailureProjection(t, after), expected); err != nil {
		t.Fatal(err)
	}
	// No replay invocation is authorized by this root. The advertised-operation
	// refusal is checked without reacquisition; this is NOT executed replay proof.
	t.Log("earlier original bytes verified BEFORE failure only; failure status retains prefix identity, not postfailure byte readback; replay command NOT RUN")
}

func mustHostedJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, e := json.Marshal(v)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func hostedFailureProjection(t *testing.T, v censusOwnerView) hostedFailureState {
	t.Helper()
	if v.Acquisition == nil || v.Enumeration == nil {
		t.Fatal("missing public state")
	}
	a := v.Acquisition
	_, advertised := v.Operations["acquire"]
	s := hostedFailureState{Run: v.RunID, Store: v.Store, Head: v.Head, Denominator: a.Denominator, Enumeration: string(mustHostedJSON(t, v.Enumeration)), Prefix: string(mustHostedJSON(t, a.Prefix)), Next: string(mustHostedJSON(t, a.Next)), JobExpiry: string(mustHostedJSON(t, v.JobExpiry)), Retained: a.Retained, Selected: v.Enumeration.Counts.Selected, Admissions: v.Admissions, Done: a.Done, Status: v.Status, Capability: v.Capability, AcquireAdvertised: advertised}
	if a.Slot != nil {
		s.SlotURI = a.Slot.URI
		s.SlotParent = a.Slot.ParentHead
		s.SlotDisposition = a.Slot.Disposition
	}
	return s
}

func runHostedRetainedExpectedFailure(t *testing.T, ctx context.Context, binary string, argv []string) (hostedRetainedCLIReceipt, int64, int64) {
	t.Helper()
	if ctx.Err() != nil || len(argv) < 2 {
		t.Fatal("unfunded failure invocation")
	}
	cmd := exec.CommandContext(ctx, binary, argv[1:]...)
	cmd.WaitDelay = time.Second
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	r := hostedRetainedCLIReceipt{Exit: -1}
	started := time.Now().UnixNano()
	if err := cmd.Start(); err != nil {
		r.StartError = err.Error()
	} else {
		r.Started = true
		r.PID = cmd.Process.Pid
		err := cmd.Wait()
		r.Waited = true
		if err != nil {
			r.WaitError = err.Error()
		}
		if cmd.ProcessState != nil {
			r.WaitPID = cmd.ProcessState.Pid()
			r.Exit = cmd.ProcessState.ExitCode()
		}
	}
	finished := time.Now().UnixNano()
	r.TimedOut = errors.Is(ctx.Err(), context.DeadlineExceeded)
	r.Cancelled = errors.Is(ctx.Err(), context.Canceled)
	t.Logf("ordinary failure argv=%q receipt=%+v stdout=%q stderr=%q", argv, r, stdout.Bytes(), stderr.Bytes())
	if err := hostedRetainedCLIFailed(r); err != nil {
		t.Fatal(err)
	}
	return r, started, finished
}

func hostedFailureEarlierReadback(t *testing.T, data is.InventoryRetainedInspectionDataV1, acquired censusOwnerView, sources map[string][]byte) string {
	t.Helper()
	a := acquired.Acquisition
	e := data.Evidence
	if data.RunID != acquired.RunID || e.RunID != acquired.RunID || data.Head == "" || data.Head == acquired.Head || data.Record != a.Prefix || data.Previous != (publication.StoredObject{}) || e.BatchOrdinal != 0 || e.Denominator != a.Denominator || e.ParentHead != publication.DigestForTest(e.ReservationClaim) || len(e.ReservationBefore) == 0 || data.Qualification == "" {
		t.Fatal("earlier inspection provenance")
	}
	uri := ""
	counts := map[string]int{}
	for _, f := range e.Families {
		source, present := sources[f.URI]
		if !present || uri != "" && uri != f.URI {
			t.Fatal("earlier inspection member")
		}
		uri = f.URI
		if f.Disposition != "OBSERVED" && f.Disposition != "OBSERVED_EMPTY" {
			t.Fatal("earlier family disposition")
		}
		raw, ok := data.Artifacts[f.Original.ID]
		if !ok || len(raw) != f.Original.Bytes || publication.DigestForTest(raw) != "sha256:"+f.Original.ID {
			t.Fatal("earlier original bytes")
		}
		counts[f.Family]++
		if f.Family == "INCOMING" || f.Family == "OUTGOING" {
			if !f.Proof.Valid() || !f.Composite.Valid() || f.ConversionUnavailable {
				t.Fatal("earlier directional proof")
			}
			for _, ref := range []publication.StoredObject{f.Proof, f.Composite} {
				b, ok := data.Artifacts[ref.ID]
				if !ok || len(b) != ref.Bytes || publication.DigestForTest(b) != "sha256:"+ref.ID {
					t.Fatal("earlier proof bytes")
				}
			}
			var o sessionruntime.PrivateDirectionalEvidenceViewV2
			if json.Unmarshal(raw, &o) != nil || len(o.Requests) != 3 || o.Session.Generation != f.Generation || o.Request.URI != f.URI || !bytes.Equal(o.Supply.Content, source) {
				t.Fatal("earlier directional original identity")
			}
			ordinal := 1
			if f.Family == "OUTGOING" {
				ordinal = 2
			}
			if o.Requests[ordinal].RequestID != f.RequestID || o.Requests[ordinal].Ordinal != ordinal || len(o.Requests[ordinal].RequestFrame) == 0 || len(o.Requests[ordinal].ResponseFrames) == 0 {
				t.Fatal("earlier wire identity")
			}
		} else {
			var o struct {
				Pair   sessionruntime.OwnedMethodPair
				Supply sessionruntime.DocumentSupply
			}
			if json.Unmarshal(raw, &o) != nil || o.Pair.Key.ID != f.RequestID || o.Pair.Generation != f.Generation || o.Pair.Source == nil || o.Pair.Source.URI != f.URI || len(o.Pair.Params) == 0 || len(o.Pair.Result) == 0 || !bytes.Equal(o.Supply.Content, source) {
				t.Fatal("earlier original/source identity")
			}
		}
	}
	if uri == "" || counts["SYMBOLS"] != 1 || counts["D"] != 2 || counts["R"] != 2 || counts["INCOMING"] != 2 || counts["OUTGOING"] != 2 {
		t.Fatal("earlier full family readback")
	}
	return uri
}
