//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/acquisition"
	ai "lsp-trace/internal/applicationinventory"
	dw "lsp-trace/internal/describeworker"
	"lsp-trace/internal/graphkernel"
	"lsp-trace/internal/lsp"
	pa "lsp-trace/internal/partitionaccounting"
	"lsp-trace/internal/programc"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	rg "lsp-trace/internal/referencegrouping"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func verifyScopedRanges(t *testing.T, ws, home string, files map[string]string, issued [][]folderInventoryReply, raw []byte, variant string) {
	t.Helper()
	_, roots := numberedFolder(variant)
	peer := map[string]int{}
	for i, rows := range issued {
		seen := map[string]bool{}
		for _, q := range rows {
			peer[q.method]++
			switch q.method {
			case "textDocument/definition", "textDocument/references", "textDocument/prepareCallHierarchy", "callHierarchy/outgoingCalls", "callHierarchy/incomingCalls":
				if variant == "scoped-down-zero" && (q.method == "textDocument/definition" || q.method == "callHierarchy/outgoingCalls") || variant == "scoped-up-zero" && (q.method == "textDocument/references" || q.method == "callHierarchy/incomingCalls") {
					t.Fatal("unfunded direction reached peer", q.method)
				}
				key := q.method + string(q.params)
				if seen[key] {
					t.Fatal("duplicate peer query", i, key)
				}
				seen[key] = true
				var params struct {
					TextDocument struct{ URI string }
					Item         lsp.CallHierarchyItem
				}
				if json.Unmarshal(q.params, &params) != nil {
					t.Fatal("invalid params")
				}
				uri := params.TextDocument.URI
				if uri == "" {
					uri = params.Item.URI
				}
				foreign := filepath.Base(uri) == "price.go"
				if _, ok := files[filepath.Base(uri)]; !ok {
					t.Fatal("unknown URI", uri)
				}
				if roots > 0 {
					var k int
					if _, e := fmt.Sscanf(filepath.Base(uri), "s%03d.go", &k); e != nil || k < 0 || (k+1)/16 != i {
						t.Fatal("foreign fifteen-root query", i, key)
					}
				} else if foreign != (i == 1) {
					t.Fatal("out-of-range peer query", i, key)
				}
			}
		}
	}
	for method, enabled := range map[string]bool{"callHierarchy/outgoingCalls": variant != "scoped-down-zero", "textDocument/definition": variant != "scoped-down-zero", "callHierarchy/incomingCalls": variant != "scoped-up-zero", "textDocument/references": variant != "scoped-up-zero"} {
		if (peer[method] > 0) != enabled {
			t.Fatal(method, peer)
		}
	}
	exe, _ := os.Executable()
	var task ai.DurableTask
	if json.Unmarshal(raw, &task) != nil {
		t.Fatal("no first task")
	}
	attempt := func(op string, body []byte, offset int) ([]byte, error) {
		t.Helper()
		argv := slices.Clone(task.Contract.Operations[op])
		if op == "read" {
			argv[7] = fmt.Sprint(offset)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, exe, append([]string{"-test.run=^TestFirstDescribeProcess$", "--"}, argv[1:]...)...)
		cmd.Env = append(os.Environ(), "CENSUS_FIRST_DESCRIBE_CHILD=consumer")
		cmd.Stdin = bytes.NewReader(body)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		b, e := cmd.Output()
		if e != nil {
			return b, fmt.Errorf("%s: %w: %s", op, e, stderr.String())
		}
		return b, nil
	}
	call := func(op string, body []byte, offset int) []byte {
		t.Helper()
		b, e := attempt(op, body, offset)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	if variant == "prep35" && task.Phase != "PrepareInputs" {
		t.Fatal("expected resumable preparation", task.Phase)
	}
	for task.Phase == "PrepareInputs" {
		prior := task
		before := call("current_task", nil, 0)
		ctl := ""
		if variant == "prep35" {
			ctl = os.Getenv("PINNED_PREP_CONTROL")
			if prior.Sequence == 1 {
				t.Logf("frozen inputs captured at %d bytes", prior.Used)
			}
			if len(prior.Contract.Operations) != 2 {
				t.Fatal("semantic operation during preparation")
			}
		}
		if ctl == "spent" && prior.Sequence == 2 {
			paths, _ := filepath.Glob(filepath.Join(home, "Library/Application Support/lsp-trace/census/*/durable/inventory-preparation-source-*.json"))
			if len(paths) != 35 {
				t.Fatal("lost frozen source set", len(paths))
			}
			hits := 0
			for _, path := range paths {
				b, e := os.ReadFile(path)
				var v struct{ Lead string }
				if e != nil || json.Unmarshal(b, &v) != nil {
					t.Fatal("bad source")
				}
				if v.Lead == "range-000000-target-000001" {
					hits++
					b[0] ^= 1
					if e = os.WriteFile(path, b, 0600); e != nil {
						t.Fatal(e)
					}
				}
			}
			if hits != 1 {
				t.Fatal("wrong staged target", hits)
			}
		}
		var raw []byte
		var e error
		if prior.Sequence == 1 && variant == "prep35" && ctl == "" {
			killPreparationBeforeReply(t, exe, prior.Contract.Operations["prepare"])
			raw = call("current_task", nil, 0)
		} else {
			raw, e = attempt("prepare", nil, 0)
		}
		if e != nil {
			if len(raw) != 0 {
				t.Fatal("refusal emitted successor")
			}
			switch ctl {
			case "packets", "bytes":
				if !strings.Contains(e.Error(), `"Operation":"prepare"`) || !strings.Contains(e.Error(), `"Reason":"CAPACITY_`+strings.ToUpper(ctl)+`"`) || !bytes.Equal(before, call("current_task", nil, 0)) {
					t.Fatal("not a pre-effect refusal", e)
				}
				t.Log(e)
				return
			case "spent", "handoff":
				if ctl == "handoff" && (prior.Sequence != 36 || !strings.Contains(e.Error(), `"action":"OBSERVE_CURRENT_TASK"`)) {
					t.Fatal("handoff diagnostic did not disclose uncertain claim", prior.Sequence, e)
				}
				var spent ai.DurableTask
				obs := call("current_task", nil, 0)
				if json.Unmarshal(obs, &spent) != nil || spent.Status != "UNCERTAIN_SPENT" || spent.TaskID != prior.TaskID || spent.Used <= prior.Used || spent.Packets != prior.Packets+1 || spent.Work != 32*spent.Used {
					t.Fatal("missing spent preparation", spent)
				}
				if _, e = attempt("prepare", nil, 0); e == nil || !bytes.Equal(obs, call("current_task", nil, 0)) {
					t.Fatal("replayed spent preparation")
				}
				return
			default:
				t.Fatal(e)
			}
		}
		if prior.Sequence == 1 {
			raw = call("current_task", nil, 0)
			if stale, e := attempt("prepare", nil, 0); e == nil || len(stale) != 0 || !bytes.Equal(raw, call("current_task", nil, 0)) {
				t.Fatal("stale prep advanced head")
			}
		}
		task = ai.DurableTask{}
		if json.Unmarshal(raw, &task) != nil || task.RunID != prior.RunID || task.PreviousTaskID != prior.TaskID || task.TaskID == prior.TaskID || task.Used <= prior.Used || task.Work != task.Used*32 || task.Packets != prior.Packets+1 || task.RunDeadlineUnixNano != prior.RunDeadlineUnixNano {
			t.Fatal("lost preparation custody", prior, task)
		}
		if task.Phase != "PrepareInputs" {
			if ctl != "" {
				t.Fatal("missed preparation refusal", ctl)
			}
			t.Logf("prepared after %d operations at %d cumulative bytes", prior.Sequence, task.Used)
		}
	}
	type step struct {
		Phase, TaskID, InputDigest string
		Sequence                   int
	}
	var observedSteps []step
	seen := map[string]bool{}
	n := 2
	if variant == "" || variant == "corrupt-view" || strings.HasPrefix(variant, "heavy") {
		n = 4
	}
	if roots > 0 {
		n = roots
	}
	phases := make([]string, n)
	for i := range phases {
		phases[i] = "Describe"
	}
	for _, phase := range append(phases, "GroupDecision", "Reviewer") {
		if task.Phase != phase {
			t.Fatal(task.Phase, phase)
		}
		var pages uint64
		var data []byte
		for {
			var p struct {
				TaskID        string
				Data          []byte
				Offset, Total int
			}
			if json.Unmarshal(call("read", nil, len(data)), &p) != nil || p.Offset != len(data) || p.TaskID != task.TaskID || len(p.Data) == 0 {
				t.Fatal("bad read")
			}
			if len(p.Data) != min(32768, p.Total-p.Offset) {
				t.Fatal("unexpected partial forward page")
			}
			pages++
			data = append(data, p.Data...)
			if len(data) == p.Total {
				break
			}
		}
		if phase != "Describe" {
			observedSteps = append(observedSteps, step{phase, task.TaskID, cat.NativeDigestV3(data), task.Sequence})
			if variant == "aggregate" || variant == "prep35" {
				t.Logf("%s actual catalog: %d bytes in %d pages", phase, len(data), pages)
			}
		}
		answer := []byte(task.Contract.Example)
		if os.Getenv("RICH_STREAM_FIXTURE") == "1" && phase == "Describe" {
			var a struct{ Text string }
			if json.Unmarshal(answer, &a) != nil {
				t.Fatal("bad adapter")
			}
			a.Text = strings.Replace(a.Text, "performs the source-visible operation", "performs the source-visible operation; the attributed declarations describe a local source boundary and do not establish an external consumer or runtime execution", 1)
			answer = dw.EncodeAdapterResultV2(a.Text)
		}
		if strings.HasPrefix(variant, "heavy") && phase == "Describe" {
			var adapter struct{ Text string }
			if json.Unmarshal(answer, &adapter) != nil {
				t.Fatal("invalid example")
			}
			answer = dw.EncodeAdapterResultV2(strings.Repeat(" ", 31000) + adapter.Text)
		}
		if phase == "Describe" {
			var in struct {
				LeadID string
				Trace  struct {
					Target, LeadID       string
					DocumentSymbolWireID int64
				}
				Unit struct{ URI, Body, SourceDigest string }
			}
			if json.Unmarshal(data, &in) != nil {
				t.Fatal("bad input")
			}
			file := filepath.Base(in.Unit.URI)
			r := 0
			if file == "price.go" {
				r = 1
			}
			if roots > 0 {
				var k int
				if _, e := fmt.Sscanf(file, "s%03d.go", &k); e != nil || !selectedNumberedSource(variant, k) {
					t.Fatal("unexpected selected file", file)
				}
				r = (k + 1) / 16
			}
			found := false
			for _, q := range issued[r] {
				if q.method == "textDocument/documentSymbol" && q.id == fmt.Sprint(in.Trace.DocumentSymbolWireID) && bytes.Contains(q.params, []byte(in.Unit.URI)) {
					found = true
				}
			}
			if !found || in.Trace.LeadID != in.LeadID || seen[file] || !strings.HasPrefix(in.LeadID, fmt.Sprintf("range-%06d-", r)) || in.Trace.Target != strings.TrimPrefix(in.LeadID, fmt.Sprintf("range-%06d-", r)) || !strings.HasPrefix(strings.TrimPrefix(files[file], "package checkout\n"), in.Unit.Body) || in.Unit.Body == "" || cat.NativeDigestV3([]byte(files[file])) != in.Unit.SourceDigest {
				t.Fatal("wrong selected source", file, in)
			}
			seen[file] = true
		} else {
			var c cat.NativeCatalogWireV3
			if cat.DecodeNativeV3(data, &c) != nil || len(c.Evidence) != n {
				t.Fatal("wrong catalog")
			}
			decision := cat.NativeDecisionV3{Predecessor: c.Revision, Actor: task.Actor, Reason: "bounded proposal", Groups: []cat.NativeGroupV3{{ID: "local", Label: "proposed", Reason: "caller proposal", Members: []string{c.Evidence[0].ID}}}, Affected: []string{}}
			if phase == "Reviewer" {
				decision.Affected = []string{"local"}
				decision.Groups[0].Label = "reviewed"
				decision.Reason = "separate review"
			}
			if variant == "aggregate" || variant == "prep35" {
				if pages < 2 {
					t.Fatal("expected paged catalog")
				}
				members := []string{}
				for i, ev := range c.Evidence {
					if phase != "Reviewer" || i != 1 {
						members = append(members, ev.ID)
					}
				}
				decision.Groups[0].Members = members
			}
			answer, _ = json.Marshal(decision)
		}
		prior := task
		if variant == "packets" || variant == "packets-capped" {
			var limit uint64
			if variant == "packets-capped" {
				limit = 64
			}
			if task.Contract.StepPacketLimit != 64 || task.Contract.RunPacketLimit != limit {
				t.Fatal("incorrect advertised packet budget", task.Contract)
			}
		}
		if n == 4 && prior.Sequence == 1 {
			before := call("current_task", nil, 0)
			interruptPartialSubmit(t, exe, prior.Contract.Operations["submit"])
			if !bytes.Equal(before, call("current_task", nil, 0)) {
				t.Fatal("partial submission changed head")
			}
		}
		if n >= 4 && (n < 45 || phase == "Describe") {
			prefix, e := attempt("result", nil, 0)
			if e == nil || len(prefix) != 0 {
				t.Fatal("published Describe prefix")
			}
		}
		if phase == "Reviewer" && ((variant == "aggregate" || variant == "prep35") || variant == "corrupt-view") {
			path := filepath.Join(home, "Library", "Application Support", "lsp-trace", "census", "*", "durable", "inventory-proposal-view-*.json")
			views, err := filepath.Glob(path)
			if err != nil || len(views) != 1 {
				t.Fatal("expected one committed proposal projection", views, err)
			}
			b, e := os.ReadFile(views[0])
			if e != nil {
				t.Fatal(e)
			}
			t.Logf("retained proposal projection: %d bytes", len(b))
			if variant == "corrupt-view" {
				b[0] ^= 1
				if err := os.WriteFile(views[0], b, 0600); err != nil {
					t.Fatal(err)
				}
				if out, e := attempt("submit", answer, 0); e == nil || len(out) != 0 {
					t.Fatal("corrupt projection published")
				}
				var spent ai.DurableTask
				if json.Unmarshal(call("current_task", nil, 0), &spent) != nil || spent.TaskID != prior.TaskID || spent.Status != "UNCERTAIN_SPENT" || spent.Used <= prior.Used {
					t.Fatal("missing permanent claim")
				}
				if out, e := attempt("result", nil, 0); e == nil || len(out) != 0 {
					t.Fatal("partial inventory exposed")
				}
				return
			}
		}
		if os.Getenv("STREAM_CONTROL") == "cap" && phase == "GroupDecision" || variant == "packets-capped" && prior.Sequence == 25 || os.Getenv("REVIEW_CONTROL") == "cap" && phase == "GroupDecision" {
			out, e := attempt("submit", answer, 0)
			if e == nil || len(out) != 0 {
				t.Fatal("unfunded successor was advertised")
			}
			obs := call("current_task", nil, 0)
			var spent ai.DurableTask
			if json.Unmarshal(obs, &spent) != nil || spent.Status != "UNCERTAIN_SPENT" || spent.TaskID != prior.TaskID || (variant == "packets-capped" && spent.Packets != 57 || variant == "prep35" && spent.Packets != prior.Packets+pages+1) || spent.Used <= prior.Used || spent.RunDeadlineUnixNano != prior.RunDeadlineUnixNano {
				t.Fatal("wrong permanent claim", spent)
			}
			for _, op := range []string{"result", "submit"} {
				if raw, e := attempt(op, answer, 0); e == nil || len(raw) != 0 {
					t.Fatal("published prefix or replayed claim", op)
				}
			}
			if !bytes.Equal(obs, call("current_task", nil, 0)) {
				t.Fatal("changed spent head")
			}
			t.Logf("%s submit stopped at sequence %d with %d charged packets", phase, prior.Sequence, spent.Packets)
			return
		}
		if variant == "heavy-capped" {
			out, e := attempt("submit", answer, 0)
			if e == nil {
				raw = out
			} else {
				if len(out) != 0 || phase != "GroupDecision" && phase != "Reviewer" {
					t.Fatal("unexpected capped refusal", phase, e, string(out))
				}
				var spent ai.DurableTask
				observed := call("current_task", nil, 0)
				if json.Unmarshal(observed, &spent) != nil || spent.Status != "UNCERTAIN_SPENT" || spent.TaskID != prior.TaskID || spent.Used > 64<<20 || spent.Used <= prior.Used || spent.Contract.RunByteLimit != 64<<20 {
					t.Fatal("capped head", spent)
				}
				matches, _ := filepath.Glob(filepath.Join(home, "Library", "Application Support", "lsp-trace", "census", "*", "durable", "inventory-output-*"))
				if len(matches) > 0 {
					t.Fatal("published incomplete catalog", matches)
				}
				t.Logf("explicit ceiling stopped %s before successor; charged %d of %d", phase, spent.Used, spent.Contract.RunByteLimit)
				return
			}
		} else {
			raw = call("submit", answer, 0)
		}
		if n >= 4 && (n < 45 || phase == "Describe" && prior.Sequence < n) { // Simulate losing the whole submit reply after the process exits.
			raw = call("current_task", nil, 0)
			if stale, e := attempt("submit", answer, 0); e == nil || len(stale) != 0 {
				t.Fatal("stale submit accepted")
			}
			if !bytes.Equal(raw, call("current_task", nil, 0)) {
				t.Fatal("stale replay changed the durable head")
			}
		}
		task = ai.DurableTask{}
		if json.Unmarshal(raw, &task) != nil || task.PreviousTaskID != prior.TaskID || task.Sequence != prior.Sequence+1 || task.RunDeadlineUnixNano != prior.RunDeadlineUnixNano || task.Used <= prior.Used || task.Work != 32*task.Used || task.Packets <= prior.Packets {
			t.Fatal("lost durable progress", prior.Sequence, task.Sequence)
		}
		if variant == "prep35" && os.Getenv("PINNED_CAPTURE_BARRIER") == "proposal" && phase == "GroupDecision" {
			gate := task
			if gate.Phase != "ActivateReview" || gate.Role != "controller" || len(gate.Contract.Operations) != 2 || len(gate.Artifacts) != 0 {
				t.Fatal("not a bounded activation", gate.Phase)
			}
			if os.Getenv("REVIEW_CONTROL") == "corrupt" {
				dir := filepath.Join(home, "Library/Application Support/lsp-trace/census/durable-quota-v1/durable")
				paths, e := filepath.Glob(filepath.Join(dir, "inventory-chunk-index-*.json"))
				if e != nil {
					t.Fatal(e)
				}
				hits := 0
				for _, path := range paths {
					b, e := os.ReadFile(path)
					var index struct{ PreviousTaskID string }
					if e != nil || json.Unmarshal(b, &index) != nil {
						t.Fatal("unreadable index", e)
					}
					if index.PreviousTaskID == gate.TaskID {
						hits++
						b[0] ^= 1
						if e = os.WriteFile(path, b, 0600); e != nil {
							t.Fatal(e)
						}
					}
				}
				if hits != 1 {
					t.Fatal("wrong reviewer index count", hits)
				}
				if out, e := attempt("prepare", nil, 0); e == nil || len(out) != 0 {
					t.Fatal("corrupt delivery activated")
				}
				obs := call("current_task", nil, 0)
				var spent ai.DurableTask
				if json.Unmarshal(obs, &spent) != nil || spent.TaskID != gate.TaskID || spent.Phase != "ActivateReview" || spent.Status != "UNCERTAIN_SPENT" || spent.Used <= gate.Used || spent.Work != 32*spent.Used || spent.Packets != gate.Packets+1 || len(spent.Contract.Operations) != 1 {
					t.Fatal("lost activation claim")
				}
				if out, e := attempt("prepare", nil, 0); e == nil || len(out) != 0 || !bytes.Equal(obs, call("current_task", nil, 0)) {
					t.Fatal("replayed corrupt activation")
				}
				outputs, _ := filepath.Glob(filepath.Join(dir, "inventory-output-*"))
				if len(outputs) != 0 {
					t.Fatal("published prefix")
				}
				return
			}
			killPreparationBeforeReply(t, exe, gate.Contract.Operations["prepare"])
			raw = call("current_task", nil, 0)
			// The activation process died before writing a reply. Use its one
			// recovery operation; the already-running reviewer lease is not renewed.
			task = ai.DurableTask{}
			if json.Unmarshal(raw, &task) != nil || task.Phase != "Reviewer" || task.PreviousTaskID != gate.TaskID || task.Sequence != gate.Sequence || task.Status != "PENDING" || task.Used <= gate.Used || task.Work != 32*task.Used || task.Packets != gate.Packets+1 || task.SemanticReservedNS != gate.SemanticReservedNS || task.DeadlineUnixNano != gate.DeadlineUnixNano || task.RunDeadlineUnixNano != gate.RunDeadlineUnixNano {
				t.Fatal("review activation lost custody")
			}
			t.Logf("activated full Reviewer; bytes %d -> %d", gate.Used, task.Used)
		}
		if variant == "packets" && task.Packets != prior.Packets+pages+1 {
			t.Fatal("unexplained packet charge", prior.Packets, pages, task.Packets)
		}
		if n >= 4 {
			var wantLimit uint64
			if os.Getenv("STREAM_CONTROL") == "cap" {
				wantLimit = 565000000
			}
			if os.Getenv("REVIEW_CONTROL") == "cap" {
				wantLimit = 510000000
			}
			if variant == "heavy-capped" {
				wantLimit = 64 << 20
			}
			if task.Contract.RunByteLimit != wantLimit || task.Contract.StepByteLimit != 64<<20 {
				t.Fatal("wrong incremental policy", task.Contract)
			}
			t.Logf("%s -> %s; cumulative %d -> %d; packets %d", prior.Phase, task.Phase, prior.Used, task.Used, task.Packets)
		}
	}
	if variant == "heavy-capped" {
		t.Fatal("explicit limit failed to stop completion")
	}
	if variant == "packets" && task.Packets <= 64 {
		t.Fatalf("only %d packets", task.Packets)
	}
	if task.Phase != "Published" {
		t.Fatal(task.Phase)
	}
	var result struct{ InventoryPath string }
	if os.Getenv("STREAM_CONTROL") == "tamper" {
		paths, _ := filepath.Glob(filepath.Join(home, "Library", "Application Support", "lsp-trace", "census", "*", "durable", "inventory-output-*", "inventory.json"))
		if len(paths) != 1 {
			t.Fatal("output path", paths)
		}
		f, e := os.OpenFile(paths[0], os.O_WRONLY, 0)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = f.WriteAt([]byte("!"), 65536); e != nil {
			t.Fatal(e)
		}
		if e = f.Close(); e != nil {
			t.Fatal(e)
		}
		if raw, e := attempt("result", nil, 0); e == nil || len(raw) != 0 {
			t.Fatal("tampered inventory advertised")
		}
		return
	}
	if json.Unmarshal(call("result", nil, 0), &result) != nil {
		t.Fatal("no result")
	}
	if variant == "packets" || variant == "heavy" {
		var observed ai.DurableTask
		if json.Unmarshal(call("current_task", nil, 0), &observed) != nil || observed.TaskID != task.TaskID || observed.Packets != task.Packets+1 {
			t.Fatal("incorrect result charge", observed.Packets)
		}
		if variant == "heavy" && observed.Used <= 64<<20 {
			t.Fatal("did not cross step cumulatively", observed.Used)
		}
		t.Logf("verified result at %d packets, %d bytes", observed.Packets, observed.Used)
	}
	b, e := os.ReadFile(result.InventoryPath)
	if e != nil {
		t.Fatal(e)
	}
	if variant == "aggregate" || variant == "prep35" {
		var d struct{ DecisionSteps []step }
		if json.Unmarshal(b, &d) != nil || !slices.Equal(d.DecisionSteps, observedSteps) {
			t.Fatal("exported steps did not match public task IDs and page bytes", d.DecisionSteps, observedSteps)
		}
	}
	t.Logf("copied standalone inventory: %d bytes", len(b))
	path := filepath.Join(t.TempDir(), "inventory.json")
	if e = os.WriteFile(path, b, 0600); e != nil {
		t.Fatal(e)
	}
	for _, dir := range []string{ws, home} {
		if e = os.RemoveAll(dir); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := os.Stat(result.InventoryPath); !os.IsNotExist(e) {
		t.Fatal("original inventory still accessible", e)
	}
	cmd := exec.Command(exe, "-test.run=^TestScopedMixedCopy$")
	cmd.Dir = filepath.Dir(path)
	cmd.Env = []string{"SCOPED_COPY=1", "SCOPED_ARM=" + variant, "PINNED_CAPTURE_BARRIER=" + os.Getenv("PINNED_CAPTURE_BARRIER"), "REVIEW_CONTROL=" + os.Getenv("REVIEW_CONTROL"), "RICH_STREAM_FIXTURE=" + os.Getenv("RICH_STREAM_FIXTURE"), "PATH="}
	if b, e := cmd.CombinedOutput(); e != nil {
		t.Fatal(e, string(b))
	}
}
func TestScopedMixedCopy(t *testing.T) {
	if os.Getenv("SCOPED_COPY") == "" {
		t.Skip("copy-only reader")
	}
	b, e := os.ReadFile("inventory.json")
	if e != nil {
		t.Fatal(e)
	}
	var d struct {
		Status, Completeness, ProposalRevision, ReviewedRevision string
		EvidenceIDs                                              map[string]string
		DecisionSteps                                            []struct {
			Phase, TaskID, InputDigest string
			Sequence                   int
		}
		Groups []struct {
			Name    string
			Members []struct{ Anchor, File, Evidence string }
		}
		Accepted            bool
		Authority           int
		PartitionAccounting pa.Coverage
		Explanation         struct {
			Items                  map[string]struct{ File string }
			AffectedProposalGroups []string
			ProposedGroups         []struct {
				Name    string
				Members []string
			}
		}
		MixedTraces map[string]struct {
			Target, Node, LeadID string
			DownDepth, UpDepth   *int
			Outgoing, Incoming   []acquisition.Expansion
			Contributions        []rg.PairContribution
			Predecessors         []programc.FolderOccurrencePredecessor

			ReferenceGaps []struct {
				Reason, RequestID string
				Range             lsp.Range
				BindingRequests   []string
			}
			SharedPartitionArcs []graphkernel.Arc
		}
	}
	n := 2
	if os.Getenv("SCOPED_ARM") == "" || os.Getenv("SCOPED_ARM") == "heavy" {
		n = 4
	}
	ranges := 2
	sources, roots := numberedFolder(os.Getenv("SCOPED_ARM"))
	if roots > 0 {
		n = roots
		ranges = (sources + 16) / 16
	}
	if n == 48 {
		var compact struct {
			Schema           string
			ObservationBases map[string]string
			Explanation      struct {
				Items map[string]struct {
					File        string
					Judgment    struct{ Role string }
					Observation struct{ Basis string }
				}
			}
			EvidenceIDs map[string]string
			Groups      []struct {
				Name    string
				Members []string
			}
		}
		if json.Unmarshal(b, &compact) != nil || compact.Schema != "lsp-trace.ordinary-discovery-inventory.v2" || ((len(b) > 128<<10) != (os.Getenv("RICH_STREAM_FIXTURE") == "1")) {
			t.Fatal("invalid compact copy")
		}
		var fields map[string]json.RawMessage
		if json.Unmarshal(b, &fields) != nil {
			t.Fatal("copy fields")
		}
		delete(fields, "Groups")
		rest, err := json.Marshal(fields)
		if err != nil || json.Unmarshal(rest, &d) != nil {
			t.Fatal("copy fields")
		}
		for _, item := range compact.Explanation.Items {
			if os.Getenv("RICH_STREAM_FIXTURE") == "1" && !strings.HasSuffix(item.Judgment.Role, "an external consumer or runtime execution") {
				t.Fatal("lost rich judgment")
			}
			if compact.ObservationBases[item.Observation.Basis] == "" {
				t.Fatal("unresolved observation basis")
			}
		}
		for _, g := range compact.Groups {
			var members []struct{ Anchor, File, Evidence string }
			for _, a := range g.Members {
				members = append(members, struct{ Anchor, File, Evidence string }{a, compact.Explanation.Items[a].File, compact.EvidenceIDs[a]})
			}
			d.Groups = append(d.Groups, struct {
				Name    string
				Members []struct{ Anchor, File, Evidence string }
			}{g.Name, members})
		}
		t.Logf("self-contained v2: %d bytes", len(b))
	} else if json.Unmarshal(b, &d) != nil {
		t.Fatal("invalid copy")
	}
	if d.Status != "PROVISIONAL" || d.Accepted || d.Authority != 0 || len(d.MixedTraces) != n || len(d.PartitionAccounting.Ranges) != ranges {
		t.Fatal("incomplete portable inventory")
	}
	if d.ProposalRevision == "" || d.ReviewedRevision == d.ProposalRevision || len(d.Groups) != 1 || d.Groups[0].Name != "reviewed" || len(d.Explanation.ProposedGroups) != 1 || d.Explanation.ProposedGroups[0].Name != "proposed" {
		t.Fatal("lost review lineage")
	}
	if os.Getenv("SCOPED_ARM") == "aggregate" || os.Getenv("SCOPED_ARM") == "prep35" {
		if len(d.DecisionSteps) != 2 || d.DecisionSteps[0].Phase != "GroupDecision" || d.DecisionSteps[1].Phase != "Reviewer" || d.DecisionSteps[0].Sequence != n+1 || d.DecisionSteps[1].Sequence != n+2 || !slices.Equal(d.Explanation.AffectedProposalGroups, []string{"local"}) || len(d.Groups[0].Members) != n-1 || len(d.Explanation.ProposedGroups[0].Members) != n {
			t.Fatal("missing global decision history")
		}
		seen := map[string]bool{}
		for _, m := range d.Groups[0].Members {
			if seen[m.Anchor] || m.Anchor == "item-2" || m.Evidence == "" || m.Evidence != d.EvidenceIDs[m.Anchor] || m.File != d.Explanation.Items[m.Anchor].File {
				t.Fatal("changed reviewed membership", m)
			}
			seen[m.Anchor] = true
		}
		for _, a := range d.Explanation.ProposedGroups[0].Members {
			if _, ok := d.EvidenceIDs[a]; !ok || seen["p/"+a] {
				t.Fatal("wrong proposal member", a)
			}
			seen["p/"+a] = true
		}
	}
	names := []string{"checkout.go", "go.mod"}
	for i := 0; i < 14; i++ {
		names = append(names, fmt.Sprintf("member%02d.go", i))
	}
	names = append(names, "price.go")
	if roots > 0 {
		names = []string{"go.mod"}
		for k := 0; k < sources; k++ {
			names = append(names, fmt.Sprintf("s%03d.go", k))
		}
	}
	for i, r := range d.PartitionAccounting.Ranges {
		for j, m := range r.Members {
			if m.File != names[16*i+j] {
				t.Fatal("unordered range", i, j, m)
			}
		}
		if r.Ordinal != i || len(r.Members) != min(16, len(names)-16*i) {
			t.Fatal("wrong membership")
		}
	}
	unique := map[string]bool{}
	foundFiles := map[string]bool{}
	for a, tr := range d.MixedTraces {
		f := d.Explanation.Items[a].File
		if foundFiles[f] {
			t.Fatal("duplicate file", f)
		}
		foundFiles[f] = true
		arm := os.Getenv("SCOPED_ARM")
		down, up := 2, 2
		if arm == "scoped-down-zero" {
			down = 0
		}
		if arm == "scoped-up-zero" {
			up = 0
		}
		if tr.DownDepth == nil || tr.UpDepth == nil || *tr.DownDepth != down || *tr.UpDepth != up {
			t.Fatal("wrong frozen depths", tr)
		}
		if n >= 4 {
			if unique[d.EvidenceIDs[a]] {
				t.Fatal("duplicate evidence ID", a)
			}
			unique[d.EvidenceIDs[a]] = true
			if d.Completeness != "UNKNOWN" || len(d.EvidenceIDs) != n || d.EvidenceIDs[a] == "" || len(d.Explanation.Items) != n {
				t.Fatal("missing reviewed evidence", a)
			}
			if (arm == "aggregate" || arm == "prep35") && f == "s000.go" {
				if tr.LeadID != "range-000000-root" || len(tr.Contributions) != 1 || tr.Contributions[0].Kind != "CALLS" || len(tr.Predecessors) != 1 || len(tr.Predecessors[0].RequestIDs) != 1 || tr.Predecessors[0].Range.Start.Character != 26 || tr.Predecessors[0].Range.End.Character != 31 || len(tr.Outgoing) != 2 || tr.Outgoing[0].RequestID != tr.Predecessors[0].RequestIDs[0] || len(tr.SharedPartitionArcs) != 1 || tr.SharedPartitionArcs[0].Weight != 1 {
					t.Fatal("wrong retained call", tr)
				}
				continue
			}
			if roots > 0 {
				var k int
				if _, e := fmt.Sscanf(f, "s%03d.go", &k); e != nil || !selectedNumberedSource(arm, k) || len(tr.Outgoing) != 1 || len(tr.Incoming) != 1 || tr.Outgoing[0].Status != acquisition.SuccessEmpty || tr.Incoming[0].Status != acquisition.SuccessEmpty || tr.Outgoing[0].NodeID != tr.Node || tr.Incoming[0].NodeID != tr.Node || tr.Node == "" || tr.Target == "" || tr.LeadID != fmt.Sprintf("range-%06d-%s", (k+1)/16, tr.Target) {
					t.Fatal("wrong copied trace", f, tr)
				}
				continue
			}
			want := map[string]string{"checkout.go": "range-000000-root", "member00.go": "range-000000-target-000001", "member01.go": "range-000000-target-000002", "price.go": "range-000001-root"}
			if tr.LeadID != want[f] || tr.Node == "" {
				t.Fatal("wrong four-root copy", f, tr.LeadID)
			}
			continue
		}
		switch f {
		case "price.go":
			if up == 0 {
				if len(tr.ReferenceGaps) != 0 || len(tr.Contributions) != 0 {
					t.Fatal("unissued incoming graph")
				}
				continue
			}
			if tr.LeadID != "range-000001-root" || len(tr.Contributions) != 0 || len(tr.ReferenceGaps) != 1 || tr.ReferenceGaps[0].Reason != "TARGET_URI_NOT_ADMITTED" || len(tr.ReferenceGaps[0].BindingRequests) != 0 || len(tr.SharedPartitionArcs) != 0 || tr.ReferenceGaps[0].Range.Start.Character != 29 || tr.ReferenceGaps[0].Range.End.Character != 34 || tr.ReferenceGaps[0].RequestID == "" {
				t.Fatal("cross-range ref became a binding", tr)
			}
		case "member00.go":
			if down == 0 {
				if len(tr.Outgoing) != 1 || tr.Outgoing[0].Status != acquisition.Frontier || tr.Outgoing[0].RequestID != "" {
					t.Fatal("wrong limit disposition", tr.Outgoing)
				}
				continue
			}
			n := 0
			calls := 0
			var id string
			for i, c := range tr.Contributions {
				if c.Kind == "CALLS" {
					calls++
					r := tr.Predecessors[i].Range
					if arm == "reverse" {
						if c.To != tr.Node || c.From == tr.Node || r.Start.Character != 5 {
							t.Fatal("not reverse", c, r)
						}
					} else if arm == "wrong-target" {
						if c.From != tr.Node || c.To != tr.Node || r.Start.Character != 29 {
							t.Fatal("not self", c, r)
						}
					} else if c.From != tr.Node || c.To == tr.Node || r.Start.Character != 29 {
						t.Fatal("wrong call", c, r)
					}
				}
				if c.Kind == "RESOLVES_TO_DEFINITION" {
					p := tr.Predecessors[i]
					if len(p.RequestIDs) != 1 || len(p.BindingRequests) == 0 || n > 0 && id != p.RequestIDs[0] || c.From != tr.Node || !strings.HasSuffix(c.OccurrenceIdentity, fmt.Sprintf(":%d", n)) {
						t.Fatal("lost predecessor", c, p)
					}
					id = p.RequestIDs[0]
					n++
				}
			}
			wantCalls := 1
			if arm == "withheld" {
				wantCalls = 0
			}
			if tr.LeadID != "range-000000-root" || len(tr.Outgoing) != 2 || tr.Outgoing[1].Depth != 1 || (arm != "reverse" && tr.Outgoing[1].Status != acquisition.SuccessEmpty) || n != 2 || calls != wantCalls || (strings.HasPrefix(arm, "scoped") && (len(tr.SharedPartitionArcs) != 1 || tr.SharedPartitionArcs[0].Weight != 3)) {
				t.Fatal("local graph", tr)
			}

		default:
			t.Fatal(f)
		}
	}
}
