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
	"strconv"
	"strings"
	"testing"

	"lsp-trace/internal/sourceobject"
	inv "lsp-trace/inventory"
)

func TestInventoryClaimBundleDescribe(t *testing.T) {
	t.Run("size", testInventoryClaimSize)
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

func testInventoryClaimSize(t *testing.T) {
	dir, _ := workCLIFixture(t)
	args := []string{"read", dir, "--worker", "author", "--request", "sized"}
	code, raw, stderr := invokeWorkCLI(t, args, "")
	var original inventoryWorkResult
	if code != 0 || json.Unmarshal(raw, &original) != nil || original.View == nil || original.View.Packet == nil || len(original.View.Packet.Parts) != 3 || original.Selection.Packet.Page.Size != 0 {
		t.Fatal("default author page", code, stderr, string(raw))
	}
	before, _ := os.ReadFile(filepath.Join(dir, "inventory.json"))
	dest := filepath.Join(t.TempDir(), "sized")
	code, raw, stderr = invokeWorkCLI(t, append(args, "--size", "6", "--out", dest), "")
	var sized inventoryWorkResult
	if code != 0 || json.Unmarshal(raw, &sized) != nil || sized.View == nil || sized.View.Packet == nil {
		t.Fatal("explicit size rejected", code, stderr, string(raw))
	}
	after, _ := os.ReadFile(filepath.Join(dir, "inventory.json"))
	if !bytes.Equal(before, after) || !reflect.DeepEqual(original.Assignment, sized.Assignment) || sized.Disposition != original.Disposition || sized.Selection.Packet.Page.Size != 6 || sized.Selection.Packet.Task != original.Selection.Packet.Task {
		t.Fatal("size changed claim identity or selection", sized)
	}
	if len(sized.View.Packet.Parts) != 6 || !reflect.DeepEqual(original.View.Packet.Parts, sized.View.Packet.Parts[:3]) {
		t.Fatal("size did not extend exact native parts")
	}
	var packet struct {
		Selection inv.Selection
		inv.View
	}
	saved, err := os.ReadFile(filepath.Join(dest, "packet.json"))
	if err != nil || json.Unmarshal(saved, &packet) != nil || !reflect.DeepEqual(packet.Selection, *sized.Selection) || !reflect.DeepEqual(packet.View, *sized.View) {
		t.Fatal("sized packet binding", err)
	}
	var manifest struct {
		Task  inv.Task
		Page  *inv.PageInfo
		Parts []inventoryHandoffPart
	}
	saved, err = os.ReadFile(filepath.Join(dest, "manifest.json"))
	if err != nil || json.Unmarshal(saved, &manifest) != nil || manifest.Task != sized.Assignment.Task || !reflect.DeepEqual(manifest.Page, sized.View.Page) || len(manifest.Parts) != 6 {
		t.Fatal("sized manifest binding", err)
	}
	for i, part := range sized.View.Packet.Parts {
		p := manifest.Parts[i]
		saved, err = os.ReadFile(filepath.Join(dest, p.Path))
		if err != nil || !bytes.Equal(saved, part.Content) || p.Offset != part.Offset || p.SHA256 != part.SHA256 || p.Section != part.Section {
			t.Fatal("sized exact part", i, err)
		}
	}
	saved, err = os.ReadFile(filepath.Join(dest, "brief.md"))
	if err != nil || sized.View.Page.Next == "" || !bytes.Contains(saved, []byte("'--size' '6'")) || !bytes.Contains(saved, []byte("'--after' '"+sized.View.Page.Next+"'")) {
		t.Fatal("sized continuation binding", err)
	}
	// The existing native range is int-sized, not an invented fixed quota.
	maxInt := int(^uint(0) >> 1)
	code, raw, stderr = invokeWorkCLI(t, append(args, "--size", strconv.Itoa(maxInt)), "")
	var maximum inventoryWorkResult
	if code != 0 || json.Unmarshal(raw, &maximum) != nil || maximum.View == nil || maximum.Selection.Packet.Page.Size != maxInt || len(maximum.View.Packet.Parts) != maximum.View.Page.Total || maximum.Assignment.ID != original.Assignment.ID {
		t.Fatal("native maximum part count", code, stderr)
	}
	code, raw, stderr = invokeWorkCLI(t, args, "")
	var retry inventoryWorkResult
	if code != 0 || json.Unmarshal(raw, &retry) != nil || !reflect.DeepEqual(original, retry) {
		t.Fatal("size leaked into default replay", code, stderr)
	}
}

type claimBundleReader struct {
	view      inv.View
	selection inv.Selection
	reads     int
	afterRead func()
	err       error
}

func (r *claimBundleReader) ReadContext(_ context.Context, _ inv.RunID, selection inv.Selection) (inv.View, error) {
	r.selection = selection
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
			originalSelection, _ := json.Marshal(work.Selection)
			code := renderInventoryWorkBundleSize(context.Background(), reader, "inventory ' dir", "run", work, bundle, "worker", "request", nil, 6, &out, &stderr)
			afterSelection, _ := json.Marshal(work.Selection)
			if !bytes.Equal(originalSelection, afterSelection) {
				t.Fatal("shared selection mutated")
			}
			var delivered inventoryWorkResult
			if json.Unmarshal(out.Bytes(), &delivered) != nil {
				t.Fatal("invalid delivered work")
			}
			if packet {
				if delivered.Selection.Packet.Page.Size != 6 || reader.selection.Packet.Page.Size != 6 || !reflect.DeepEqual(reader.selection, *delivered.Selection) {
					t.Fatal("size not used by single read and return")
				}
			} else if !reflect.DeepEqual(delivered.Selection, work.Selection) {
				t.Fatal("nonpacket selection changed")
			}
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
				for _, want := range []string{quote(binary), quote("inventory ' dir"), "'--after' 'packet/cursor/2'", "'--size' '6'", "'--member' 'root'", "'--section' 'member' 'root'"} {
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
			code := renderInventoryWorkBundleSize(ctx, reader, "inventory", "run", work, bundle, "worker", "request", nil, 6, writer, &stderr)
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
	code, raw, message := invokeWorkCLI(t, []string{"read", dir, "--worker", "author", "--request", "publication-retry", "--size", "6", "--out", retry}, "")
	var recovered inventoryWorkResult
	after, _ := os.ReadFile(path)
	if code != 0 || json.Unmarshal(raw, &recovered) != nil || !reflect.DeepEqual(recovered.Assignment, failed.Assignment) || recovered.Disposition != failed.Disposition || recovered.View == nil || recovered.Selection.Packet.Page.Size != 6 || len(recovered.View.Packet.Parts) != 6 || !reflect.DeepEqual(recovered.View.Packet.Parts[:3], failed.View.Packet.Parts) || !bytes.Equal(before, after) {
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
		defaultParts := 3
		if task.Kind == "review" {
			defaultParts = 4
		}
		if work.Selection.Packet.Page.Size != 0 || len(work.View.Packet.Parts) != defaultParts {
			t.Fatal("default page changed", task.Kind)
		}
		before, _ := os.ReadFile(filepath.Join(dir, "inventory.json"))
		code, raw, stderr = invokeWorkCLI(t, []string{"read", dir, "--worker", worker, "--request", worker, "--size", "6"}, "")
		var sized inventoryWorkResult
		after, _ := os.ReadFile(filepath.Join(dir, "inventory.json"))
		if code != 0 || json.Unmarshal(raw, &sized) != nil || !reflect.DeepEqual(work.Assignment, sized.Assignment) || sized.View == nil || sized.Selection.Packet.Page.Size != 6 || len(sized.View.Packet.Parts) != 6 || !reflect.DeepEqual(work.View.Packet.Parts, sized.View.Packet.Parts[:defaultParts]) || !bytes.Equal(before, after) {
			t.Fatal("sized lifecycle replay", code, stderr)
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
		code, raw, stderr = invokeWorkCLI(t, append(args, "--size", "6"), "")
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
	// Claim zero is rejected explicitly, without changing assignment's existing
	// zero-as-default compatibility or native numeric parser.
	_, selection, err := parseInventoryAssignment([]string{"assignment", "dir", "run", "task", "1", "evidence", "describe", "--size", "0"})
	if err != nil || selection.Packet.Page.Size != 0 {
		t.Fatal("assignment zero default changed", err)
	}
	dir, _ := workCLIFixture(t)
	existing := t.TempDir()
	missing := filepath.Join(t.TempDir(), "missing", "out")
	before, _ := os.ReadFile(filepath.Join(dir, "inventory.json"))
	stagingParent := t.TempDir()
	for _, flags := range [][]string{
		{"--size"}, {"--size", ""}, {"--size", "0"}, {"--size", "-1"},
		{"--size", "no"}, {"--size", "1.5"}, {"--size", "999999999999999999999999999999"},
		{"--size", "2", "--size", "3"}, {"--size", "--out"},
		{"--out", existing}, {"--out", missing}, {"--out"}, {"--out", ""},
		{"--out", existing, "--out", missing}, {"--worker", "duplicate"}, {"--request", "duplicate"},
		{"--task", "{}", "--task", "{}"}, {"--out", "--task"},
		{"--task", "{}", "--out", filepath.Join(stagingParent, "invalid-task")},
		{"--task", `{"ID":"a","ID":"b"}`, "--out", filepath.Join(stagingParent, "duplicate-json")},
		{"--task", `{"Unknown":true}`}, {"--unknown", "value"}, {"--request"},
	} {
		if flags[0] == "--size" {
			// A nonexistent directory must not mask the parse error: no admission
			// or output preflight is attempted for an invalid size.
			args := append([]string{"read", filepath.Join(t.TempDir(), "absent"), "--worker", "author", "--request", "bad-size"}, flags...)
			code, raw, message := invokeWorkCLI(t, args, "")
			if code != 1 || len(raw) != 0 || strings.TrimSpace(message) != inv.ErrInvalid.Error() {
				t.Fatalf("size reached admission: %q code=%d error=%q", flags, code, message)
			}
		}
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
