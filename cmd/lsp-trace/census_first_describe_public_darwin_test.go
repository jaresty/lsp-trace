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
	"slices"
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
	os.Exit(code)
}

func TestFirstDescribePublic(t *testing.T) {
	for _, mode := range []string{"historical", "candidate"} {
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
			raw := invoke(mode, workspace)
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
			if e := json.Unmarshal(invoke("consumer", ops["read"][1:]...), &page); e != nil {
				t.Fatal(e)
			}
			var evidence struct {
				Schema, RunID string
				Unit          struct{ Body, URI string }
				Accounting    struct{ Event, Disposition string }
			}
			if err := json.Unmarshal(page.Data, &evidence); err != nil {
				t.Fatal(err)
			}
			if len(task.Artifacts) != 1 || page.Offset != 0 || page.RunID != task.RunID || page.TaskID != task.TaskID || page.ArtifactID != "input" || page.Total != task.Artifacts[0].Bytes || page.Total != len(page.Data) || evidence.RunID != task.RunID || evidence.Schema != "lsp-trace.inventory-evidence.v1" || evidence.Unit.Body != "func Checkout() int { return price() }" || filepath.Base(evidence.Unit.URI) != "checkout.go" || evidence.Accounting.Event != "OBSERVE" || evidence.Accounting.Disposition != "OBSERVED" {
				t.Fatalf("fresh read: bytes=%d total=%d unit=%+v accounting=%+v", len(page.Data), page.Total, evidence.Unit, evidence.Accounting)
			}
			t.Logf("first.public.pending: Describe/PENDING/interpreter; fresh current_task and read: %d bytes", page.Total)
			if mode != "candidate" {
				return
			}
			for _, phase := range []string{"Describe", "Describe", "GroupDecision", "Reviewer"} {
				if task.Phase != phase || task.Status != "PENDING" {
					t.Fatal("unexpected task", task.Phase, task.Status)
				}
				answer := []byte(task.Contract.Example)
				if phase != "Describe" {
					var catalog cat.NativeCatalogWireV3
					if err := cat.DecodeNativeV3(page.Data, &catalog); err != nil || len(catalog.Evidence) != 2 {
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
				if err := json.Unmarshal(invoke("consumer", task.Contract.Operations["read"][1:]...), &page); err != nil || page.Total != len(page.Data) {
					t.Fatal("incomplete page", err)
				}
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
			if calls != 12 {
				t.Fatalf("got %d invocations; want one start and eleven advertised followups", calls)
			}
			var corrected cat.NativeCatalogWireV3
			if err := cat.DecodeNativeV3(page.Data, &corrected); err != nil {
				t.Fatal(err)
			}
			predecessor, revision, member := checkStandaloneDelivery(t, result.InventoryPath, workspace, privateHome)
			if revision != corrected.Revision || predecessor != corrected.Predecessor || len(corrected.Groups) != 1 || len(corrected.Groups[0].Members) != 1 || member != corrected.Groups[0].Members[0] {
				t.Fatal("standalone review lineage differed from public reviewed catalog")
			}
			t.Log("one start + eleven advertised followups; inventory.json alone retained the corrected label and its evidence after fixture workspace and store removal")
		})
	}
}
