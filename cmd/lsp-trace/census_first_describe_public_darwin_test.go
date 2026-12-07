//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/trace"
	"slices"
	"syscall"
	"testing"
	"time"

	ai "lsp-trace/internal/applicationinventory"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/managedprocess"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/runtimeprofile"
	"lsp-trace/sessionruntime"
)

// One invocation per process. The consumer has neither producer memory nor a provider.
func TestFirstDescribeProcess(t *testing.T) {
	mode := os.Getenv("CENSUS_FIRST_DESCRIBE_CHILD")
	if mode == "" {
		t.Skip("invocation helper")
	}
	split := slices.Index(os.Args, "--")
	if split < 0 {
		t.Fatal("missing argv")
	}
	args := os.Args[split+1:]
	if mode == "consumer" {
		if cut := os.Getenv("CENSUS_PREPARED_CUT"); cut != "" && len(args) == 7 && args[2] == "prepared-range" {
			root, dir, err := openSelectedCensusStore("", args[6])
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			s := ai.DurableStore{Root: root, Directory: dir}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if cut == "kill-before" {
				if err := syscall.Kill(os.Getpid(), syscall.SIGKILL); err != nil {
					t.Fatal(err)
				}
				select {}
			}
			if cut == "cancel-before" {
				cancel()
			}
			o, err := s.ClaimPreparedOrdinal(ctx, args[3], args[4])
			if cut == "cancel-before" {
				if err == nil {
					t.Fatal("canceled claim")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if cut == "cuts" {
				if err := syscall.Kill(os.Getpid(), syscall.SIGKILL); err != nil {
					t.Fatal(err)
				}
				select {}
			}
			cancel()
			if _, _, err = o.Execute(nil, nil); err != context.Canceled {
				t.Fatal("lost cancellation", err)
			}
			return
		}
		if os.Getenv("CENSUS_TEST_DROP_VERIFY_CLAIM") == "1" && len(args) == 7 && args[2] == "verify-ranges" {
			root, dir, e := openSelectedCensusStore("", args[6])
			if e != nil {
				t.Fatal(e)
			}
			s := ai.DurableStore{Root: root, Directory: dir}
			if _, e = s.ClaimFolderFinalWindow(context.Background(), args[3], args[4]); e != nil {
				t.Fatal(e)
			}
			if e = syscall.Kill(os.Getpid(), syscall.SIGKILL); e != nil {
				t.Fatal(e)
			}
			select {}
		}
		path := ""
		if len(args) == 2 && args[0] == "census" {
			path = os.Getenv("CENSUS_TEST_RANGE_TRACE")
		}
		if dir := os.Getenv("CENSUS_TEST_RESUME_TRACE_DIR"); dir != "" && len(args) == 7 && (args[2] == "next-range" || args[2] == "verify-ranges") {
			path = filepath.Join(dir, fmt.Sprintf("%d.trace", os.Getpid()))
		}
		if path != "" {
			f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if err != nil {
				t.Fatal(err)
			}
			if err = trace.Start(f); err != nil {
				t.Fatal(err)
			}
			code := run(args)
			trace.Stop()
			if err = f.Close(); err != nil {
				t.Fatal(err)
			}
			os.Exit(code)
		}
		os.Exit(run(args))
	}
	if len(args) != 1 || mode != "historical" && mode != "candidate" {
		t.Fatal("bad producer invocation")
	}
	wire := newFolderInventoryWire(t, args[0])
	starts := 0
	starter := func() (sessionruntime.Starter, error) { starts++; return terminalStarter{child: wire}, nil }
	deps := productionCensusRunnerDependencies()
	deps.lookPath = func(string) (string, error) { return "/never-executed/provider", nil }
	deps.newStarter = starter
	if mode == "historical" {
		deps.runOwnedInventory = nil
	} else {
		deps.runOwnedInventory = func(o censusCLIOptions, out, diag io.Writer) int {
			return o.startWithConstruction(out, diag, func(b ai.InventoryNativeBatchV1, end time.Time, _ *managedprocess.OrdinaryLinuxPreparationV1) (sessionruntime.PrivateDiscoveryConstruction, error) {
				s, e := runtimeprofile.Validate(runtimeprofile.Selector{TrustDomain: "public-acquisition", Workspace: b.Workspace, Profile: "gopls", EnvironmentReference: "cli"})
				if e != nil {
					return sessionruntime.PrivateDiscoveryConstruction{}, e
				}
				return sessionruntime.PrivateDiscoveryConstruction{CaptureOwnedMethods: true, CaptureCallDirections: sessionruntime.PrivateCallsIncoming | sessionruntime.PrivateCallsOutgoing, Members: b.Members, Limits: is.NewInventoryNativeProfileV1().Limits, Deadline: end, Start: sessionruntime.StartRequest{Profile: runtimeprofile.Resolve(s), LanguageID: "go", Deadline: end, Process: managedprocess.Spec{Path: "/never-executed/provider", Dir: b.Workspace}}, NewStarter: starter}, nil
			})
		}
	}
	code := runCensusWithDependencies(args, os.Stdout, os.Stderr, deps)
	wire.Close()
	select {
	case <-wire.done:
	case <-time.After(time.Second):
		t.Fatal("provider did not join")
	}
	if starts != 1 {
		t.Fatal("provider starts", starts)
	}
	if code == 0 && mode == "candidate" && os.Getenv("DURABLE_INVENTORY_MODE") == "" {
		counts := map[string]int{}
		seen := map[string]bool{}
		for _, r := range wire.snapshot() {
			switch r.method {
			case "textDocument/definition", "textDocument/references", "callHierarchy/incomingCalls", "callHierarchy/outgoingCalls":
				key := r.method + string(r.params)
				if seen[key] {
					t.Fatal("duplicate peer request", r.method)
				}
				seen[key] = true
				counts[r.method]++
			}
		}
		if len(counts) != 4 {
			t.Fatal(counts)
		}
		for method, n := range counts {
			if n != 2 {
				t.Fatal(method, n)
			}
		}
	}
	os.Exit(code)
}

func TestFirstDescribePublic(t *testing.T) {
	for _, mode := range []string{"historical", "candidate", "mixed"} {
		t.Run(mode, func(t *testing.T) {
			privateHome := censusF11ProtectedHome(t)
			t.Setenv("HOME", privateHome)
			t.Setenv("PATH", t.TempDir())
			t.Setenv(censusCallerFDEnv, "")
			t.Setenv(censusDurableCallerEnv, "")
			t.Setenv(censusDurableStoreEnv, "")
			workspace := folderInventoryTemp(t)
			for name, body := range map[string]string{"go.mod": "module controlled.example/checkout\n\ngo 1.26\n", "checkout.go": "package checkout\nfunc Checkout() int { return price() }\n", "price.go": "package checkout\nfunc price() int { return 7 }\n"} {
				if e := os.WriteFile(filepath.Join(workspace, name), []byte(body), 0600); e != nil {
					t.Fatal(e)
				}
			}
			exe, e := os.Executable()
			if e != nil {
				t.Fatal(e)
			}
			exe, e = filepath.EvalSymlinks(exe)
			if e != nil {
				t.Fatal(e)
			}
			calls := 0
			var stdin []byte
			invoke := func(role string, args ...string) []byte {
				t.Helper()
				calls++
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				profile := fmt.Sprintf("(version 1)(allow default)(deny network*)(deny process-exec (require-not (literal %q)))", exe)
				cmd := exec.CommandContext(ctx, "/usr/bin/sandbox-exec", append([]string{"-p", profile, exe, "-test.run=^TestFirstDescribeProcess$", "--"}, args...)...)
				cmd.Env = append(os.Environ(), "CENSUS_FIRST_DESCRIBE_CHILD="+role)
				var diag bytes.Buffer
				cmd.Stdin = bytes.NewReader(stdin)
				cmd.Stderr = &diag
				raw, e := cmd.Output()
				if e != nil {
					t.Fatalf("%s %v: %v stderr=%s stdout=%s", role, args, e, &diag, raw)
				}
				return raw
			}
			producer := mode
			if mode == "mixed" {
				producer = "candidate"
				t.Setenv("DURABLE_INVENTORY_MODE", "single-mixed-root")
			}
			raw := invoke(producer, workspace)
			var task ai.DurableTask
			if e := json.Unmarshal(raw, &task); e != nil {
				t.Fatal(e)
			}
			if task.Phase != "Describe" || task.Status != "PENDING" || task.Role != "interpreter" {
				t.Fatalf("first.public.pending: got phase=%q status=%q role=%q want Describe/PENDING/interpreter", task.Phase, task.Status, task.Role)
			}
			ops := task.Contract.Operations
			for _, op := range []string{"current_task", "read", "submit"} {
				if len(ops[op]) < 4 || ops[op][0] != "lsp-trace" {
					t.Fatal("missing advertised command", op)
				}
			}
			var current ai.DurableTask
			if e := json.Unmarshal(invoke("consumer", ops["current_task"][1:]...), &current); e != nil || current.TaskID != task.TaskID || current.RunID != task.RunID {
				t.Fatal("fresh current_task", e)
			}
			var page struct {
				RunID, TaskID, ArtifactID string
				Offset, Total             int
				Data                      []byte
			}
			read := func() {
				args := append([]string(nil), task.Contract.Operations["read"][1:]...)
				var data []byte
				for {
					args[6] = fmt.Sprint(len(data))
					if e := json.Unmarshal(invoke("consumer", args...), &page); e != nil || page.Offset != len(data) || page.TaskID != task.TaskID || len(page.Data) == 0 {
						t.Fatal("invalid advertised read", e)
					}
					data = append(data, page.Data...)
					if len(data) == page.Total {
						break
					}
					if len(data) > page.Total {
						t.Fatal("invalid read length")
					}
				}
				page.Data = data
				page.Offset = 0
			}
			read()
			var evidence struct {
				Schema, RunID string
				Unit          struct{ Body, URI string }
				Accounting    struct{ Event, Disposition string }
			}
			if err := json.Unmarshal(page.Data, &evidence); err != nil {
				t.Fatal(err)
			}
			{
				if evidence.Schema != "lsp-trace.mixed-folder-describe.v1" || evidence.RunID != task.RunID || evidence.Unit.Body != "func Checkout() int { return price() }" {
					t.Fatal("wrong mixed Describe input", evidence)
				}
				t.Logf("fresh advertised mixed Describe read: %d bytes", page.Total)
			}
			if len(task.Artifacts) != 1 || page.Offset != 0 || page.RunID != task.RunID || page.TaskID != task.TaskID || page.ArtifactID != "input" || page.Total != task.Artifacts[0].Bytes || page.Total != len(page.Data) || evidence.RunID != task.RunID || filepath.Base(evidence.Unit.URI) != "checkout.go" {
				t.Fatalf("fresh read: bytes=%d total=%d unit=%+v accounting=%+v", len(page.Data), page.Total, evidence.Unit, evidence.Accounting)
			}
			t.Logf("first.public.pending: Describe/PENDING/interpreter; fresh current_task and read: %d bytes", page.Total)
			if mode == "historical" {
				return
			}
			phases := []string{"Describe", "Describe", "GroupDecision", "Reviewer"}
			nEvidence := 2
			if mode == "mixed" {
				phases = phases[1:]
				nEvidence = 1
			}
			traces := map[string]json.RawMessage{}
			for _, phase := range phases {
				if phase == "Describe" {
					var input struct {
						LeadID string
						Trace  json.RawMessage
						Unit   struct{ URI, Body string }
					}
					if json.Unmarshal(page.Data, &input) != nil {
						t.Fatal("invalid selected input")
					}
					var trace struct {
						Target, Node         string
						DocumentSymbolWireID int64
					}
					if json.Unmarshal(input.Trace, &trace) != nil || trace.Target != input.LeadID || trace.Node == "" || trace.DocumentSymbolWireID <= 0 {
						t.Fatal("wrong selected identity", trace)
					}
					file := filepath.Base(input.Unit.URI)
					if _, dup := traces[file]; dup || map[string]string{"checkout.go": "func Checkout() int { return price() }", "price.go": "func price() int { return 7 "}[file] != input.Unit.Body {
						t.Fatal("wrong selected source", file)
					}
					traces[file] = input.Trace
				}
				if task.Phase != phase || task.Status != "PENDING" {
					t.Fatal("unexpected task", task.Phase, task.Status)
				}
				answer := []byte(task.Contract.Example)
				if phase != "Describe" {
					var catalog cat.NativeCatalogWireV3
					if err := cat.DecodeNativeV3(page.Data, &catalog); err != nil || len(catalog.Evidence) != nEvidence {
						t.Fatal("catalog", err)
					}
					decision := cat.NativeDecisionV3{Predecessor: catalog.Revision, Actor: task.Actor, Reason: "controlled caller decision", Affected: []string{}, Groups: []cat.NativeGroupV3{{ID: "checkout", Label: "proposal label", Reason: "one described member", Members: []string{catalog.Evidence[0].ID}}}}
					if phase == "Reviewer" {
						decision.Affected = []string{"checkout"}
						decision.Groups[0].Label = "reviewed label"
					}
					answer, _ = json.Marshal(decision)
				}
				stdin = answer
				raw = invoke("consumer", task.Contract.Operations["submit"][1:]...)
				stdin = nil
				task = ai.DurableTask{}
				if err := json.Unmarshal(raw, &task); err != nil {
					t.Fatal(err)
				}
				read()
			}
			if task.Phase != "Published" || task.Status != "PUBLISHED" {
				t.Fatal(task.Phase, task.Status)
			}
			var result struct{ InventoryPath string }
			if err := json.Unmarshal(invoke("consumer", task.Contract.Operations["result"][1:]...), &result); err != nil {
				t.Fatal(err)
			}
			if result.InventoryPath == "" {
				t.Fatal("ordinary PUBLISHED result did not deliver a private inventory.json file")
			}
			if mode != "mixed" && calls != 12 {
				t.Fatalf("got %d invocations; want one start and eleven advertised followups", calls)
			}
			var corrected cat.NativeCatalogWireV3
			if err := cat.DecodeNativeV3(page.Data, &corrected); err != nil {
				t.Fatal(err)
			}
			if mode == "mixed" {
				verifyMixedDelivery(t, result.InventoryPath, workspace, privateHome)
				return
			}
			predecessor, revision, member := checkStandaloneDelivery(t, result.InventoryPath, workspace, privateHome, traces)
			if revision != corrected.Revision || predecessor != corrected.Predecessor || len(corrected.Groups) != 1 || len(corrected.Groups[0].Members) != 1 || member != corrected.Groups[0].Members[0] {
				t.Fatal("standalone review lineage differed from public reviewed catalog")
			}
			t.Log("one start + eleven advertised followups; inventory.json alone retained the corrected label and its evidence after fixture workspace and store removal")
		})
	}
}
