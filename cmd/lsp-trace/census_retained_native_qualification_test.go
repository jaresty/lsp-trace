//go:build (darwin || linux) && lsp_trace_retained_native

package main

// HOSTED QUALIFICATION ONLY. Compile locally; do not execute under the restricted
// pure-test assignment. This fixture uses the ordinary external gopls boundary,
// never SELF, an in-process provider, a reconstructed original or a pipe fixture.
import (
	"bytes"
	"context"
	"debug/buildinfo"
	"encoding/base64"
	"encoding/json"
	"errors"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestHostedRetainedOrdinaryOriginalsAcrossFiles(t *testing.T) {
	if runtime.GOOS == "linux" && (runtime.GOARCH != "amd64" || !filepath.IsAbs(os.Getenv("LSP_TRACE_RETAINED_GOPLS"))) {
		t.Fatal("hosted Linux/amd64 pinned gopls prerequisite required")
	}
	workspace, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal("workspace canonicalization failed")
	}
	sources := map[string][]byte{"a.go": []byte("package retained\nfunc One() {}\nfunc Two() {}\n"), "b.go": []byte("package retained\nfunc Three() {}\nfunc Four() {}\n")}
	sourcesByURI := map[string][]byte{}
	for name, body := range sources {
		sourcesByURI[(&url.URL{Scheme: "file", Path: filepath.Join(workspace, name)}).String()] = body
		if e := os.WriteFile(filepath.Join(workspace, name), body, 0600); e != nil {
			t.Fatal("source fixture creation failed")
		}
	}
	if e := os.WriteFile(filepath.Join(workspace, "go.mod"), []byte("module retained.test\n\ngo 1.26\n"), 0600); e != nil {
		t.Fatal("module fixture creation failed")
	}
	if runtime.GOOS == "darwin" && !filepath.IsAbs(os.Getenv("LSP_TRACE_RETAINED_GOPLS")) {
		t.Fatal("absolute hosted pinned gopls prerequisite required")
	}
	options := hostedRetainedFixtureOptions(t, workspace)
	assertHostedRetainedFixtureRoot(t, options.PublicationRoot, workspace)
	// Build and every child share the existing two-minute qualification ceiling.
	// Reserve join time inside it; never add a new per-child two-minute window.
	end := time.Now().Add(2 * time.Minute)
	if deadline, ok := t.Deadline(); ok && deadline.Before(end) {
		end = deadline
	}
	ctx, cancel := context.WithDeadline(context.Background(), end.Add(-2*time.Second))
	defer cancel()
	binary := filepath.Join(t.TempDir(), "lsp-trace")
	goBinary, err := exec.LookPath("go")
	if err != nil {
		t.Fatal("Go build tool unavailable")
	}
	build := []string{"go", "build", "-buildvcs=false"}
	if runtime.GOOS == "darwin" {
		// Only the first acquire child gets an active diagnostic descriptor.
		t.Setenv(is.RetainedQualificationBinding, "")
		t.Setenv("GOTOOLCHAIN", "local")
		var binding string
		goBinary, binding = hostedRetainedGoBinding(t, workspace, os.Getenv("LSP_TRACE_RETAINED_GOPLS"), goBinary)
		build = append(build, "-tags=lsp_trace_retained_stage,lsp_trace_retained_go_fixture", "-ldflags=-X main.retainedGoBinding="+binding)
	}
	runHostedRetainedCLI(t, ctx, goBinary, append(build, "-o", binary, "."))
	start := hostedRetainedStartArgv(options.Workspace, options.PublicationRoot, options.Profile, options.InventoryInterpreter, options.InventoryReviewer, options.StorageBytes, options.AcquisitionBytes, options.AcquisitionBatches, options.AcquisitionQueries, options.Sources)
	// --publication-root is the parent; durable --store operations use its owned child.
	store := hostedRetainedExpectedStore(options.PublicationRoot, publication.StorageDirectoryName)
	view := decodeHostedRetainedOwner(t, runHostedRetainedCLI(t, ctx, binary, start), "", store)
	if view.Enumeration == nil || !view.Enumeration.Closed || !view.Enumeration.DenominatorComplete || view.Enumeration.UnknownRemainder || view.Enumeration.Counts.Selected != 2 || (view.Acquisition != nil && (view.Acquisition.Retained != 0 || view.Acquisition.Done)) {
		t.Fatal("frozen two-member start missing")
	}
	initial := view
	denominator := ""
	prefixes := make([]publication.StoredObject, 2)
	for i := 0; i < 2; i++ {
		argv := requireHostedRetainedOperation(t, view.Operations["acquire"], censusOwnerArgv(view.Store, "acquire", view.RunID, view.Head))
		raw := runHostedRetainedChild(t, ctx, binary, argv, runtime.GOOS == "darwin" && i == 0)
		next := decodeHostedRetainedOwner(t, raw, initial.RunID, initial.Store)
		if next.Head == view.Head || next.Acquisition == nil || next.Acquisition.Retained != uint64(i+1) || next.Acquisition.Denominator == "" || (i > 0 && next.Acquisition.Denominator != denominator) || !reflect.DeepEqual(next.Enumeration, initial.Enumeration) || next.JobExpiry != initial.JobExpiry || !next.Acquisition.Prefix.Valid() || next.Acquisition.Slot != nil {
			t.Fatal("acquisition progression/frozen population drift", i)
		}
		if err := hostedRetainedProgress(next.Acquisition.Retained, initial.Enumeration.Counts.Selected, next.Acquisition.Done); err != nil {
			t.Fatal("acquisition progression invalid")
		}
		denominator = next.Acquisition.Denominator
		prefixes[i] = next.Acquisition.Prefix
		view = next
	}
	if prefixes[0] == prefixes[1] {
		t.Fatal("acquisitions share one prefix")
	}
	// A separate real status child reopens the store without provider work.
	argv := requireHostedRetainedOperation(t, view.Operations["status"], censusOwnerArgv(view.Store, "status", view.RunID))
	status := decodeHostedRetainedOwner(t, runHostedRetainedCLI(t, ctx, binary, argv), view.RunID, view.Store)
	if !reflect.DeepEqual(status, view) {
		t.Fatal("terminal status changed on reopen")
	}
	// Two existing funded inspections AFTER completion. No mandatory expiry wait:
	// focused V3 history tests cover expiry separately, not in this native run.
	argv = requireHostedRetainedOperation(t, status.Operations["inspect-retained"], censusOwnerArgv(status.Store, "inspect-retained", status.RunID, status.Head))
	ref := status.Acquisition.Prefix
	counts := map[string]int{}
	memberURIs := map[string]bool{}
	for i := 0; i < 2; i++ {
		var envelope struct {
			Inspection is.InventoryRetainedInspectionDataV1
			Operations map[string][]string
		}
		if err := hostedRetainedDecode(runHostedRetainedCLI(t, ctx, binary, argv), &envelope); err != nil {
			t.Fatal("inspection envelope invalid")
		}
		data := envelope.Inspection
		if data.RunID != status.RunID || data.Evidence.RunID != status.RunID || data.Head == "" || data.Head == status.Head || data.Record != prefixes[1-i] || data.Record != ref || data.Evidence.BatchOrdinal != 1-i || data.Evidence.Denominator != denominator || data.Evidence.ParentHead != publication.DigestForTest(data.Evidence.ReservationClaim) || len(data.Evidence.ReservationBefore) == 0 || data.Qualification == "" {
			t.Fatal("production inspection binding")
		}
		requireHostedRetainedOperation(t, envelope.Operations["status"], censusOwnerArgv(status.Store, "status", status.RunID))
		status.Head = data.Head
		if i == 0 {
			if data.Previous != prefixes[0] {
				t.Fatal("first prefix lost")
			}
			argv = requireHostedRetainedOperation(t, envelope.Operations["inspect-previous"], censusOwnerArgv(status.Store, "inspect-retained", status.RunID, data.Head, data.Previous.ID, strconv.Itoa(data.Previous.Bytes)))
		} else if _, exists := envelope.Operations["inspect-previous"]; exists {
			t.Fatal("unexpected previous operation")
		}
		evidence, previous := data.Evidence, data.Previous
		uris := map[string]bool{}
		for _, f := range evidence.Families {
			uris[f.URI] = true
			expectedSource, present := sourcesByURI[f.URI]
			if !present {
				t.Fatal("family outside frozen source population")
			}
			if f.Disposition != "OBSERVED" && f.Disposition != "OBSERVED_EMPTY" {
				t.Fatalf("retained family disposition not observed: family=%s disposition=%s",
					hostedRetainedClass(f.Family, "SYMBOLS", "D", "R", "INCOMING", "OUTGOING"),
					hostedRetainedClass(f.Disposition, "UNSUPPORTED", "UNAVAILABLE", "UNATTEMPTED", "UNCERTAIN_SPENT"))
			}
			raw, ok := data.Artifacts[f.Original.ID]
			if !ok || len(raw) != f.Original.Bytes || publication.DigestForTest(raw) != "sha256:"+f.Original.ID {
				t.Fatal("production readback omitted original")
			}
			for _, artifact := range []publication.StoredObject{f.Proof, f.Composite} {
				if artifact != (publication.StoredObject{}) {
					if b, ok := data.Artifacts[artifact.ID]; !ok || len(b) != artifact.Bytes || publication.DigestForTest(b) != "sha256:"+artifact.ID {
						t.Fatal("production readback omitted proof/composite")
					}
				}
			}
			counts[f.Family]++
			if f.Family == "INCOMING" || f.Family == "OUTGOING" {
				if !f.Proof.Valid() || !f.Composite.Valid() || f.ConversionUnavailable {
					t.Fatal("native proof/composite missing")
				}
				var original sessionruntime.PrivateDirectionalEvidenceViewV2
				if json.Unmarshal(raw, &original) != nil || len(original.Requests) != 3 || original.Session.Generation != f.Generation || original.Request.URI != f.URI {
					t.Fatal("native original identity absent")
				}
				ordinal := 1
				if f.Family == "OUTGOING" {
					ordinal = 2
				}
				if original.Requests[ordinal].RequestID != f.RequestID || original.Requests[ordinal].Ordinal != ordinal || len(original.Requests[ordinal].RequestFrame) == 0 || len(original.Requests[ordinal].ResponseFrames) == 0 {
					t.Fatal("original native wire/ordinal binding absent")
				}
				if !bytes.Equal(original.Supply.Content, expectedSource) {
					t.Fatal("actual supplied native source missing")
				}
			} else {
				var original struct {
					Pair   sessionruntime.OwnedMethodPair
					Supply sessionruntime.DocumentSupply
				}
				if json.Unmarshal(raw, &original) != nil || original.Pair.Key.ID != f.RequestID || original.Pair.Generation != f.Generation || original.Pair.Source == nil || original.Pair.Source.URI != f.URI || len(original.Pair.Params) == 0 || len(original.Pair.Result) == 0 {
					t.Fatal("original D/R/SYMBOLS identity absent")
				}
				if !bytes.Equal(original.Supply.Content, expectedSource) {
					t.Fatal("actual supplied source missing")
				}
			}
		}
		if len(uris) != 1 {
			t.Fatal("batch must bind one actual member")
		}
		for uri := range uris {
			if memberURIs[uri] {
				t.Fatal("repeated member")
			}
			memberURIs[uri] = true
		}
		ref = previous
	}
	if len(memberURIs) != 2 || counts["SYMBOLS"] != 2 || ref != (publication.StoredObject{}) || counts["D"] != 4 || counts["R"] != 4 || counts["INCOMING"] != 4 || counts["OUTGOING"] != 4 {
		t.Fatal("plural full-family/fourth-query retention missing")
	}
}

// Trust the installed hosted toolchain and the test owner's private tree for
// the duration of this run, not an arbitrary executable found on PATH.
func hostedRetainedGoBinding(t *testing.T, workspace, provider, build string) (string, string) {
	t.Helper()
	tool, err := filepath.EvalSymlinks(build)
	if err != nil || !filepath.IsAbs(tool) {
		t.Fatal("invalid Go build tool")
	}
	rootTool, err := filepath.EvalSymlinks(filepath.Join(runtime.GOROOT(), "bin", "go"))
	if err != nil || rootTool != tool {
		t.Fatal("Go build tool differs from installed toolchain")
	}
	// setup-go takes its exact version from this module. A test and build
	// tool that agree with each other but not with that pin are insufficient.
	mod, err := os.ReadFile(filepath.Join("..", "..", "go.mod"))
	if err != nil || !strings.Contains(string(mod), "\ngo "+strings.TrimPrefix(runtime.Version(), "go")+"\n") {
		t.Fatal("test toolchain differs from hosted go.mod pin")
	}
	info, err := buildinfo.ReadFile(tool)
	if err != nil || info.Path != "cmd/go" || info.GoVersion != runtime.Version() {
		t.Fatal("Go build tool version mismatch")
	}
	root, err := os.MkdirTemp(t.TempDir(), "retained-go-")
	if err != nil {
		t.Fatal(err)
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil || strings.ContainsRune(root, os.PathListSeparator) {
		t.Fatal("invalid Go fixture root")
	}
	for _, name := range []string{"bin", "cache", "tmp"} {
		if err := os.Mkdir(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(tool, filepath.Join(root, "bin", "go")); err != nil {
		t.Fatal(err)
	}
	return tool, base64.RawURLEncoding.EncodeToString([]byte(strings.Join([]string{workspace, provider, root, tool}, "\x00")))
}

// Return only a caller-supplied constant, never an unknown envelope value.
func hostedRetainedClass(value string, allowed ...string) string {
	for _, label := range allowed {
		if value == label {
			return label
		}
	}
	return "other"
}

func requireHostedRetainedOperation(t *testing.T, actual, expected []string) []string {
	t.Helper()
	argv, err := hostedRetainedOperationArgv(actual, expected)
	if err != nil {
		t.Fatal("advertised operation binding invalid")
	}
	return argv
}

func decodeHostedRetainedOwner(t *testing.T, raw []byte, run, store string) censusOwnerView {
	t.Helper()
	var v censusOwnerView
	if err := hostedRetainedDecode(raw, &v); err != nil {
		t.Fatal("owner envelope invalid")
	}
	if run == "" {
		run = v.RunID
	}
	if err := hostedRetainedBinding(v.RunID, v.Head, run, v.Head); err != nil {
		t.Fatal("owner run/head binding invalid")
	}
	if v.Schema != "lsp-trace.census-owner.v1" || !hostedRetainedStoreMatches(v.Store, store) || v.Admissions != 0 || v.TaskID != "" || !strings.HasPrefix(v.Qualification, "Retained acquisition only;") || !strings.Contains(v.Qualification, "no aggregate graph, semantic admission, review, publication, or native qualification") {
		t.Fatal("owner identity/retained-only qualification")
	}
	return v
}

// Only the tagged native root calls this function. No SELF helper or injected
// provider is used. CommandContext cancellation is observed separately from a
// nonzero child exit; Wait always runs exactly once after a successful Start.
func runHostedRetainedCLI(t *testing.T, ctx context.Context, executable string, argv []string) []byte {
	t.Helper()
	return runHostedRetainedChild(t, ctx, executable, argv, false)
}

func runHostedRetainedChild(t *testing.T, ctx context.Context, executable string, argv []string, observe bool) []byte {
	t.Helper()
	if len(argv) < 2 || ctx.Err() != nil {
		t.Fatal("invalid/unfunded child invocation")
	}
	cmd := exec.CommandContext(ctx, executable, argv[1:]...)
	cmd.WaitDelay = time.Second // inside the shared outer ceiling, not new authority
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	var stdout bytes.Buffer
	var refusal hostedRefusalStatus
	cmd.Stdout, cmd.Stderr = &stdout, &refusal
	var stage *os.File
	if observe {
		stage = attachHostedRetainedStage(cmd)
		if stage != nil {
			defer stage.Close()
		}
	}
	receipt := hostedRetainedCLIReceipt{Exit: -1}
	if err := cmd.Start(); err != nil {
		receipt.StartError = "start-failed"
	} else {
		receipt.Started, receipt.PID = true, cmd.Process.Pid
		err := cmd.Wait()
		receipt.Waited = true
		if err != nil {
			receipt.WaitError = "wait-failed"
		}
		if cmd.ProcessState != nil {
			receipt.WaitPID, receipt.Exit = cmd.ProcessState.Pid(), cmd.ProcessState.ExitCode()
		}
	}
	receipt.TimedOut = errors.Is(ctx.Err(), context.DeadlineExceeded)
	receipt.Cancelled = errors.Is(ctx.Err(), context.Canceled)
	if observe {
		t.Logf("ordinary first acquire receipt=%+v retained_batch=%s", receipt, hostedRetainedStage(stage))
	} else {
		t.Logf("ordinary child receipt=%+v", receipt)
	}
	if err := receipt.success(); err != nil {
		t.Fatalf("%v; public_status=%s", err, refusal.label())
	}
	return stdout.Bytes()
}
