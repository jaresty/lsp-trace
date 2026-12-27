package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"lsp-trace/internal/sourceobject"
	inv "lsp-trace/inventory"
)

func TestInventoryClaimBundleDescribe(t *testing.T) {
	dir, _ := workCLIFixture(t)
	dest := filepath.Join(t.TempDir(), "claim")
	args := []string{"read", dir, "--worker", "author", "--request", "bundle", "--out", dest}
	code, raw, stderr := invokeWorkCLI(t, args, "")
	if code != 0 {
		t.Fatalf("bundle rejected: %d %s", code, stderr)
	}
	var work inventoryWorkResult
	if err := json.Unmarshal(raw, &work); err != nil || work.View == nil || work.View.Packet == nil {
		t.Fatal("native claim missing", err)
	}
	saved, err := os.ReadFile(filepath.Join(dest, "claim.json"))
	if err != nil || !bytes.Equal(raw, saved) {
		t.Fatal("full native response differs", err)
	}
	var packet struct {
		Selection inv.Selection
		inv.View
	}
	saved, err = os.ReadFile(filepath.Join(dest, "packet.json"))
	if err != nil || json.Unmarshal(saved, &packet) != nil || !reflect.DeepEqual(packet.Selection, *work.Selection) || !reflect.DeepEqual(packet.View, *work.View) {
		t.Fatal("selected view changed", err)
	}
	for i, p := range work.View.Packet.Parts {
		saved, err = os.ReadFile(filepath.Join(dest, fmt.Sprintf("part-%04d.bin", i+1)))
		if err != nil || !bytes.Equal(saved, p.Content) {
			t.Fatal("part changed", i, err)
		}
	}
	for _, name := range []string{"request.json", "brief.md", "manifest.json"} {
		if _, err := os.Stat(filepath.Join(dest, name)); err != nil {
			t.Fatal(name, err)
		}
	}
	before, _ := os.ReadFile(filepath.Join(dir, "inventory.json"))
	args[len(args)-1] = filepath.Join(t.TempDir(), "retry")
	code, retry, stderr := invokeWorkCLI(t, args, "")
	after, _ := os.ReadFile(filepath.Join(dir, "inventory.json"))
	if code != 0 || !bytes.Equal(raw, retry) || !bytes.Equal(before, after) {
		t.Fatal("retry allocated or changed disposition", code, stderr)
	}
}

type claimBundleReader struct {
	view      inv.View
	reads     int
	afterRead func()
	err       error
}

func (r *claimBundleReader) ReadContext(context.Context, inv.RunID, inv.Selection) (inv.View, error) {
	r.reads++
	if r.afterRead != nil {
		r.afterRead()
	}
	return r.view, r.err
}

func TestInventoryClaimBundleDelivery(t *testing.T) {
	for _, kind := range []string{"describe", "review-complete", "review-partial", "group-propose", "group-review", "waiting", "blocked", "complete", "completed", "released", "canceled", "superseded"} {
		t.Run(kind, func(t *testing.T) {
			selection, view := handoffFixture()
			work := inv.Work{Worker: "worker", Request: "request", Disposition: "assignment", Selection: &selection, Assignment: &inv.Assignment{ID: "fence", Worker: "worker"}}
			exact := []byte(" {\"verdict\":\"ABSTAINED\"} \n")
			packet := true
			switch kind {
			case "review-complete", "review-partial":
				view.Packet.Task.Kind = "review"
				selection.Packet.Task = view.Packet.Task
				view.Packet.Candidate = &inv.PacketCandidate{ID: "candidate", Revision: 1, Bytes: len(exact)}
				content := exact
				if kind == "review-partial" {
					content = exact[:5]
				}
				view.Packet.Parts = []inv.PacketPart{{Section: "candidate", Total: len(exact), Content: content}}
			case "group-propose", "group-review":
				packet = false
				selection = inv.Selection{Grouping: true}
				view = inv.View{Run: "run", Grouping: &inv.GroupingView{Task: inv.Task{ID: "group", Kind: kind}, Coverage: "controlled grouping qualification"}}
			case "describe":
			default:
				packet = false
				work.Disposition = kind
				work.Selection = nil
			}
			parent := t.TempDir()
			bundle, err := prepareInventoryOutput(context.Background(), filepath.Join(parent, "bundle"))
			if err != nil {
				t.Fatal(err)
			}
			defer bundle.cleanup()
			reader := &claimBundleReader{view: view}
			var out, stderr bytes.Buffer
			code := renderInventoryWorkBundle(context.Background(), reader, "inventory ' dir", "run", work, bundle, "worker", "request", nil, &out, &stderr)
			if code != 0 {
				t.Fatal(code, stderr.String())
			}
			expectedReads := 0
			if work.Selection != nil {
				expectedReads = 1
			}
			if reader.reads != expectedReads {
				t.Fatal("extra read", reader.reads)
			}
			saved, err := os.ReadFile(filepath.Join(bundle.output, "claim.json"))
			if err != nil || !bytes.Equal(saved, out.Bytes()) {
				t.Fatal("native response differs", err)
			}
			var req inventoryClaimRequest
			saved, err = os.ReadFile(filepath.Join(bundle.output, "request.json"))
			binary, _ := os.Executable()
			if err != nil || json.Unmarshal(saved, &req) != nil || req.Worker != "worker" || req.Request != "request" || req.Binary != binary || req.Directory != "inventory ' dir" || req.Schema != "lsp-trace.inventory-claim-request.v1" {
				t.Fatal("replay bindings", err, string(saved))
			}
			_, err = os.Stat(filepath.Join(bundle.output, "packet.json"))
			if packet != (err == nil) {
				t.Fatal("packet shape invented/lost", err)
			}
			candidate, err := os.ReadFile(filepath.Join(bundle.output, "candidate.json"))
			if kind == "review-complete" {
				if err != nil || !bytes.Equal(candidate, exact) {
					t.Fatal("candidate changed", err)
				}
			} else if !os.IsNotExist(err) {
				t.Fatal("invented complete candidate", err)
			}
			if strings.HasPrefix(kind, "group-") {
				saved, err = os.ReadFile(filepath.Join(bundle.output, "grouping.json"))
				var got inv.View
				if err != nil || json.Unmarshal(saved, &got) != nil || !reflect.DeepEqual(got, view) {
					t.Fatal("grouping changed", err)
				}
			}
			if kind == "describe" {
				saved, _ = os.ReadFile(filepath.Join(bundle.output, "brief.md"))
				quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
				for _, want := range []string{quote(binary), quote("inventory ' dir"), "'--after' 'packet/cursor/2'", "'--size' '2'", "'--member' 'root'", "'--section' 'member' 'root'"} {
					if !bytes.Contains(saved, []byte(want)) {
						t.Fatal("continuation missing", want)
					}
				}
			}
		})
	}
}

func TestInventoryClaimBundleFailures(t *testing.T) {
	for _, failure := range []string{"read", "write", "rename", "cancel-read", "cancel-publish", "stdout", "cancel-stdout"} {
		t.Run(failure, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			selection, view := handoffFixture()
			work := inv.Work{Disposition: "assignment", Assignment: &inv.Assignment{ID: "committed"}, Selection: &selection}
			parent := t.TempDir()
			bundle, err := prepareInventoryOutput(ctx, filepath.Join(parent, "bundle"))
			if err != nil {
				t.Fatal(err)
			}
			reader := &claimBundleReader{view: view}
			switch failure {
			case "read":
				reader.err = errors.New("controlled read failure")
			case "write":
				reader.afterRead = func() {
					if err := os.RemoveAll(bundle.temporary); err != nil {
						t.Fatal(err)
					}
				}
			case "rename":
				reader.afterRead = func() {
					if err := os.WriteFile(bundle.output, []byte("do not overwrite"), 0600); err != nil {
						t.Fatal(err)
					}
				}
			case "cancel-read":
				reader.afterRead = cancel
			}
			out := &countingReceiptWriter{}
			broken := &failingReceiptWriter{}
			var writer io.Writer = out
			if failure == "stdout" {
				writer = broken
			}
			if failure == "cancel-stdout" {
				out.cancel = cancel
			}
			if failure == "cancel-publish" {
				// A no-selection committed disposition still must check cancellation.
				work.Selection = nil
				cancel()
			}
			var stderr bytes.Buffer
			code := renderInventoryWorkBundle(ctx, reader, "inventory", "run", work, bundle, "worker", "request", nil, writer, &stderr)
			bundle.cleanup()
			if code != 1 {
				t.Fatal("failure returned success", stderr.String())
			}
			if failure == "stdout" {
				if broken.calls != 1 {
					t.Fatal("stdout retried", broken.calls)
				}
			} else {
				if out.calls != 1 {
					t.Fatal("stdout attempts", out.calls)
				}
				var got inventoryWorkResult
				if err := json.Unmarshal(out.Bytes(), &got); err != nil || got.Assignment.ID != "committed" {
					t.Fatal("committed response lost", err)
				}
				if (failure == "read" || failure == "cancel-read") != (got.PostAssignmentError != "") {
					t.Fatal("read error classification", got)
				}
				bundleFailure := failure == "write" || failure == "rename" || failure == "cancel-read" || failure == "cancel-publish"
				if bundleFailure != (got.BundleError != "") {
					t.Fatal("publication classification", got)
				}
			}
			if _, err := os.Stat(bundle.temporary); !os.IsNotExist(err) {
				t.Fatal("temporary leaked", err)
			}
			if failure == "rename" {
				raw, _ := os.ReadFile(bundle.output)
				if string(raw) != "do not overwrite" {
					t.Fatal("existing destination overwritten")
				}
			}
		})
	}
}

func TestInventoryClaimBundleCommittedRetry(t *testing.T) {
	dir, _ := workCLIFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	out := &countingReceiptWriter{cancel: cancel}
	var stderr bytes.Buffer
	dest := filepath.Join(t.TempDir(), "first")
	args := []string{"read", dir, "--worker", "author", "--request", "retry", "--out", dest}
	code := runInventoryWithQuestion(ctx, args, nil, out, &stderr, nil)
	if code != 1 || out.calls != 1 {
		t.Fatal("postcommit cancellation", code, stderr.String())
	}
	before, _ := os.ReadFile(filepath.Join(dir, "inventory.json"))
	args[len(args)-1] = filepath.Join(t.TempDir(), "retry")
	code, raw, message := invokeWorkCLI(t, args, "")
	after, _ := os.ReadFile(filepath.Join(dir, "inventory.json"))
	if code != 0 || !bytes.Equal(raw, out.Bytes()) || !bytes.Equal(before, after) {
		t.Fatal("retry changed claim", code, message)
	}
	var work inventoryWorkResult
	if json.Unmarshal(raw, &work) != nil {
		t.Fatal("response")
	}
	task, _ := json.Marshal(work.Assignment.Task)
	targetArgs := []string{"read", dir, "--worker", "other", "--request", "target", "--task", string(task), "--out", filepath.Join(t.TempDir(), "target")}
	code, raw, message = invokeWorkCLI(t, targetArgs, "")
	if code != 0 {
		t.Fatal(code, message)
	}
	var waiting inventoryWorkResult
	if json.Unmarshal(raw, &waiting) != nil || waiting.Disposition != "waiting" {
		t.Fatal(string(raw))
	}
	var req inventoryClaimRequest
	saved, _ := os.ReadFile(filepath.Join(targetArgs[len(targetArgs)-1], "request.json"))
	if json.Unmarshal(saved, &req) != nil || req.Target == nil || *req.Target != work.Assignment.Task {
		t.Fatal("target lost")
	}
}

type claimBundleReadFunc func(context.Context, inv.RunID, inv.Selection) (inv.View, error)

func (f claimBundleReadFunc) ReadContext(ctx context.Context, run inv.RunID, s inv.Selection) (inv.View, error) {
	return f(ctx, run, s)
}

func TestInventoryClaimBundlePublicationRetry(t *testing.T) {
	dir, run := workCLIFixture(t)
	ctx := context.Background()
	bundle, err := prepareInventoryOutput(ctx, filepath.Join(t.TempDir(), "blocked-publication"))
	if err != nil {
		t.Fatal(err)
	}
	defer bundle.cleanup()
	root, err := openConfiguredArtifactStore("")
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	objects, err := sourceobject.NewUnbounded(root)
	if err != nil {
		t.Fatal(err)
	}
	path, release, err := inventoryAdmit(filepath.Join(dir, "inventory.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if release != nil {
			_ = release()
		}
	}()
	owner, operation, err := inv.ReopenReferenceReadContext(ctx, path, inv.ReferenceDependencies{Artifacts: root, Objects: objects})
	if err != nil {
		t.Fatal(err)
	}
	work, err := owner.AcquireWork(ctx, run, "author", "publication-retry")
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	calls := 0
	reader := claimBundleReadFunc(func(ctx context.Context, run inv.RunID, s inv.Selection) (inv.View, error) {
		calls++
		view, err := operation.ReadContext(ctx, run, s)
		if writeErr := os.WriteFile(bundle.output, []byte("competing publication"), 0600); writeErr != nil {
			t.Fatal(writeErr)
		}
		return view, err
	})
	var out, stderr bytes.Buffer
	code := renderInventoryWorkBundle(ctx, reader, dir, run, work, bundle, "author", "publication-retry", nil, &out, &stderr)
	if code != 1 || calls != 1 {
		t.Fatal(code, calls, stderr.String())
	}
	var failed inventoryWorkResult
	if json.Unmarshal(out.Bytes(), &failed) != nil || failed.BundleError == "" || failed.View == nil || failed.PostAssignmentError != "" {
		t.Fatal(out.String())
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	release = nil
	retry := filepath.Join(t.TempDir(), "retry")
	code, raw, message := invokeWorkCLI(t, []string{"read", dir, "--worker", "author", "--request", "publication-retry", "--out", retry}, "")
	var recovered inventoryWorkResult
	after, _ := os.ReadFile(path)
	if code != 0 || json.Unmarshal(raw, &recovered) != nil || recovered.Assignment.ID != failed.Assignment.ID || !reflect.DeepEqual(recovered.View, failed.View) || !bytes.Equal(before, after) {
		t.Fatal("publication retry changed native work", code, message)
	}
}

func TestInventoryClaimBundleLifecycle(t *testing.T) {
	dir, run := workCLIFixture(t)
	for n := 0; n < 20; n++ {
		worker := fmt.Sprintf("controlled-worker-%d", n)
		destination := filepath.Join(t.TempDir(), "claim")
		args := []string{"read", dir, "--worker", worker, "--request", worker, "--out", destination}
		code, raw, stderr := invokeWorkCLI(t, args, "")
		var work inventoryWorkResult
		if code != 0 || json.Unmarshal(raw, &work) != nil || work.Assignment == nil || work.View == nil {
			t.Fatal("automatic claim", code, stderr, string(raw))
		}
		task := work.Assignment.Task
		if task.Kind == "group-propose" {
			if work.Selection == nil || !work.Selection.Grouping || work.View.Grouping == nil || work.View.Packet != nil {
				t.Fatal("grouping filtered or invented", work)
			}
			if _, err := os.Stat(filepath.Join(destination, "grouping.json")); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(destination, "packet.json")); !os.IsNotExist(err) {
				t.Fatal("invented grouping packet")
			}
			return
		}
		response := []string{"respond", dir, string(run), string(task.ID), fmt.Sprint(task.Revision), worker}
		input := "controlled independent fixture review"
		switch task.Kind {
		case "describe":
			response = append(response, "describe", "-")
			input = `{"verdict":"COMPLETE","target_role":"Controlled community","consumer_need":{"status":"UNRESOLVED","value":""},"provided_behavior":{"value":"Controlled behavior","consumer_relative":false},"boundary_contribution":"Controlled boundary","limitations":["Not semantic acceptance"]}`
		case "review":
			response = append(response, "approve", work.View.Packet.Candidate.ID, "-")
		default:
			t.Fatal("unexpected kind", task.Kind)
		}
		response = append(response, "--assignment", work.Assignment.ID)
		code, raw, stderr = invokeWorkCLI(t, response, input)
		var ack inventorySubmissionResult
		if code != 0 || json.Unmarshal(raw, &ack) != nil || !ack.Accepted {
			t.Fatal("response", code, stderr, string(raw))
		}
		args[len(args)-1] = filepath.Join(t.TempDir(), "inactive")
		code, raw, stderr = invokeWorkCLI(t, args, "")
		var inactive inventoryWorkResult
		if code != 0 || json.Unmarshal(raw, &inactive) != nil || inactive.Disposition != "completed" || inactive.View != nil {
			t.Fatal("inactive replay", code, stderr, string(raw))
		}
		if _, err := os.Stat(filepath.Join(args[len(args)-1], "packet.json")); !os.IsNotExist(err) {
			t.Fatal("invented inactive packet")
		}
	}
	t.Fatal("automatic grouping not reached")
}

func TestInventoryClaimBundlePreflight(t *testing.T) {
	dir, _ := workCLIFixture(t)
	existing := t.TempDir()
	missing := filepath.Join(t.TempDir(), "missing", "out")
	before, _ := os.ReadFile(filepath.Join(dir, "inventory.json"))
	stagingParent := t.TempDir()
	for _, flags := range [][]string{
		{"--out", existing}, {"--out", missing}, {"--out"}, {"--out", ""},
		{"--out", existing, "--out", missing}, {"--worker", "duplicate"}, {"--request", "duplicate"},
		{"--task", "{}", "--task", "{}"}, {"--out", "--task"},
		{"--task", "{}", "--out", filepath.Join(stagingParent, "invalid-task")},
		{"--task", `{"ID":"a","ID":"b"}`, "--out", filepath.Join(stagingParent, "duplicate-json")},
		{"--task", `{"Unknown":true}`}, {"--unknown", "value"}, {"--request"},
	} {
		args := append([]string{"read", dir, "--worker", "author", "--request", "bad-output"}, flags...)
		code, raw, _ := invokeWorkCLI(t, args, "")
		after, _ := os.ReadFile(filepath.Join(dir, "inventory.json"))
		if code == 0 || len(raw) != 0 || !bytes.Equal(before, after) {
			t.Fatalf("preflight mutated: %q code=%d", flags, code)
		}
	}
	entries, err := os.ReadDir(stagingParent)
	if err != nil || len(entries) != 0 {
		t.Fatal("precommit failure leaked staging", entries, err)
	}
}
