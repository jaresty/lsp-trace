//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	ai "lsp-trace/internal/applicationinventory"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/publication"
)

const freshTerminalFixture = "LSP_TRACE_FIXTURE_FRESH_TERMINAL"
const freshTerminalFault = "LSP_TRACE_FIXTURE_TERMINAL_FAULT"

func TestFreshPreparedTerminal(t *testing.T) {
	t.Setenv(freshTerminalFixture, "1")
	if is.PreparedRouteThreshold() != 3 {
		t.Skip("requires lsp_trace_fast_terminal in the controlled Darwin fixture build")
	}
	for _, key := range []string{"CENSUS_513", "CENSUS_TEST_ORDERED_SCALE", "LSP_TRACE_513_FAULT", "LSP_TRACE_513_DRIFT", "LSP_TRACE_513_PREVIOUS_CREATOR", "LSP_TRACE_513_PREPOLICY_CREATOR"} {
		t.Setenv(key, "")
	}
	for _, tc := range []struct{ name, fault string }{
		{"handoff-and-stale", ""},
		{"staged-reset", "staged-reset"},
		{"claim-lock-busy", "claim-lock-busy"},
		{"claim-lock-cancel", "claim-lock-busy"},
		{"retire-quota-busy", "claim-retirement-quota-busy"},
		{"retire-quota-cancel", "claim-retirement-quota-busy"},
		{"claim-staging-quota-busy", "claim-staging-quota-busy"},
		{"claim-staging-quota-cancel", "claim-staging-quota-busy"},
		{"competing-claims", "competing-claims"},
		{"loss-before-handoff", "before-handoff"},
		{"loss-after-handoff", "after-handoff"},
		{"missing-receipt-after-handoff", "missing-after-handoff"},
		{"missing-terminal-receipt", "missing-terminal"},
		{"kill-after-spent", "after-spent"},
		{"kill-after-accepted", "after-accepted"},
		{"observed-lock-busy", "observed-lock-busy"},
		{"observed-lock-cancel", "observed-lock-busy"},
		{"task-head-lock-busy", "task-head-lock-busy"},
		{"task-head-lock-cancel", "task-head-lock-busy"},
		{"acceptance-lock-busy", "acceptance-lock-busy"},
		{"acceptance-lock-cancel", "acceptance-lock-busy"},
		{"owner-link-lock-busy", "owner-link-lock-busy"},
		{"owner-link-lock-cancel", "owner-link-lock-busy"},
		{"owner-link-quota-busy", "owner-link-quota-busy"},
		{"owner-link-quota-cancel", "owner-link-quota-busy"},
		{"expired-issuance", "expired-issuance"},
		{"explicit-expiry", "explicit-expiry"},
		{"late-fresh", "late-fresh"},
		{"cancel-fresh", "cancel-fresh"},
		{"caller-deadline-fresh", "caller-deadline-fresh"},
		{"corrupt-handoff", "corrupt-handoff"},
		{"handoff-permissions", "handoff-permissions"},
		{"issued-submit-live", "issued-submit-live"},
		{"issued-submit-expired", "issued-submit-expired"},
		{"prepare-after-run-cutoff", "prepare-after-run-cutoff"},
		{"linked-task-outlives-issuance", "linked-task-outlives-issuance"},
		{"missing-earlier-receipt", "missing-earlier"},
		{"canceled-terminal-receipt-commit", "cancel-commit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(freshTerminalFault, tc.fault)
			t.Setenv("LSP_TRACE_FIXTURE_LOCK_CANCEL", "")
			if strings.HasSuffix(tc.name, "-cancel") {
				t.Setenv("LSP_TRACE_FIXTURE_LOCK_CANCEL", "1")
			}
			runMixedRelationshipFixture(t, "process-sparse48")
		})
	}
}

func verifyFreshTerminal(t *testing.T, ops map[string][]string, run func([]string) ([]byte, error), starts string, checkSupply func(int), smallExport func([]string, []byte, []byte)) {
	t.Helper()
	fault := os.Getenv(freshTerminalFault)
	type advertised struct {
		RunID, Status, Head string
		Operations          map[string][]string
	}
	type capture struct {
		Status      string
		Ordinal     int
		InlineEmpty bool
		Receipt     publication.StoredObject
	}
	type link struct {
		RunID, TaskID    string
		ControllerCharge [14]uint64
	}
	type ownerView struct {
		Used, Work, Limit    uint64
		TerminalHandoffEnd   int64
		Status               string
		PreparedAudit        *is.PreparedTerminalAudit
		PreparedPeer         is.PreparedPeerHead
		TerminalReceipt      *publication.StoredObject
		TerminalHandoff      *publication.StoredObject
		TerminalHandoffSpent bool
		FirstFolderLink      *link
	}
	first := ops["verify-prepared"]
	if len(first) != 8 || first[3] != "verify-prepared" || first[6] != "--store" {
		t.Fatal("missing first advertised paid verification", first)
	}
	store, ownerRun := first[7], first[4]
	durable := filepath.Join(store, "durable")
	read := func(path string) []byte {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	capturePath := func(ordinal int) string {
		return filepath.Join(durable, fmt.Sprintf("folder-range-%s-%06d", ownerRun, ordinal))
	}
	readCapture := func(ordinal int) capture {
		t.Helper()
		var c capture
		if err := json.Unmarshal(read(capturePath(ordinal)), &c); err != nil || c.Status != "CAPTURED" || c.Ordinal != ordinal || !c.Receipt.Valid() {
			t.Fatalf("invalid capture %d: %+v %v", ordinal, c, err)
		}
		return c
	}
	readOwner := func() ([]byte, ownerView) {
		t.Helper()
		b := read(filepath.Join(store, "inventory-run-"+ownerRun+".json"))
		var envelope struct{ Content ownerView }
		if err := json.Unmarshal(b, &envelope); err != nil {
			t.Fatal(err)
		}
		return b, envelope.Content
	}
	checkHead := func(step []string, action, head string) {
		t.Helper()
		if len(step) != 8 || step[3] != action || step[4] != ownerRun || step[5] != head || step[6] != "--store" || step[7] != store {
			t.Fatalf("unexpected %s argv: %q", action, step)
		}
		b, _ := readOwner()
		if fmt.Sprintf("sha256:%x", sha256.Sum256(b)) != head {
			t.Fatal("advertised head is not the retained head")
		}
	}
	checkPeers := func(n int) {
		t.Helper()
		entries, err := os.ReadDir(starts)
		if err != nil || len(entries) != n {
			t.Fatalf("peer starts = %d, want %d: %v", len(entries), n, err)
		}
	}
	checkNoDescribe := func(h ownerView) {
		t.Helper()
		matches, err := filepath.Glob(filepath.Join(durable, "inventory-accepted-*"))
		if err != nil || len(matches) != 0 || h.Status != "CLAIMED" || h.TerminalReceipt != nil || h.FirstFolderLink != nil {
			t.Fatalf("unexpected task or terminal receipt: head=%+v accepted=%v err=%v", h, matches, err)
		}
	}
	checkRefusal := func(body []byte, err error) {
		t.Helper()
		var exit *exec.ExitError
		var resp struct{ Schema, Status string }
		if !errors.As(err, &exit) || exit.ExitCode() != 1 || json.Unmarshal(body, &resp) != nil || resp.Schema != "lsp-trace.census-owner-refusal.v1" || resp.Status != "REFUSED_OR_UNCERTAIN" {
			t.Fatalf("not a clean owner refusal: %v %s", err, body)
		}
	}
	checkStale := func(step []string, peers int) {
		t.Helper()
		before, _ := readOwner()
		checkRefusal(run(step))
		after, _ := readOwner()
		if !bytes.Equal(before, after) {
			t.Fatal("stale operation changed the retained owner")
		}
		checkPeers(peers)
	}

	checkPeers(3)
	v := advertised{Head: first[5], Operations: ops}
	for i, remaining := range []uint64{1, 0} {
		step := v.Operations["verify-prepared"]
		checkHead(step, "verify-prepared", v.Head)
		if i == 1 && fault == "missing-earlier" {
			// The first window already checked ordinals 2 and 1. Remove the
			// separate, content-addressed receipt of ordinal 0, not its head.
			c := readCapture(0)
			if c.InlineEmpty {
				t.Fatal("ordinal 0 must have a separate receipt")
			}
			path := filepath.Join(durable, "folder-range-receipt-"+c.Receipt.ID+".json")
			b := read(path)
			sum := sha256.Sum256(b)
			if len(b) != c.Receipt.Bytes || hex.EncodeToString(sum[:]) != c.Receipt.ID {
				t.Fatal("fixture receipt does not match the committed reference")
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			begin := time.Now()
			checkRefusal(run(step))
			_, h := readOwner()
			if h.PreparedAudit == nil || !h.PreparedAudit.Spent || h.PreparedAudit.Remaining != 1 || h.PreparedPeer.Spent {
				t.Fatalf("missing earlier receipt did not stop the final paid window: %+v", h)
			}
			checkNoDescribe(h)
			if _, err := os.Stat(capturePath(3)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unexpected terminal capture: %v", err)
			}
			checkStale(step, 3)
			t.Logf("missing ordinal-0 receipt refused final verification in %s; no terminal peer or Describe", time.Since(begin))
			return
		}
		begin := time.Now()
		body, err := run(step)
		v = advertised{}
		if err != nil || json.Unmarshal(body, &v) != nil || v.RunID != ownerRun || v.Status != "PREPARED_TERMINAL_BOUNDARY" {
			t.Fatalf("paid verification window %d: %v %s", i+1, err, body)
		}
		_, h := readOwner()
		if h.PreparedAudit == nil || h.PreparedAudit.Spent || h.PreparedAudit.Remaining != remaining || h.PreparedPeer.Spent {
			t.Fatalf("unexpected audit after window %d: %+v", i+1, h)
		}
		checkNoDescribe(h)
		if smallExport == nil {
			checkStale(step, 3)
		}
		t.Logf("verification window %d (remaining %d): %s", i+1, remaining, time.Since(begin))
	}

	step := v.Operations["terminal-prepared"]
	checkHead(step, "terminal-prepared", v.Head)
	begin := time.Now()
	body, err := run(step)
	elapsed := time.Since(begin)
	checkPeers(4)
	checkSupply(3)
	terminalCapture := readCapture(3)
	fullDense := smallExport != nil && os.Getenv("ORDINARY_V1_SYNTHETIC_STREAM") == "grammar"
	if smallExport != nil && !fullDense && terminalCapture.InlineEmpty {
		t.Fatal("dense terminal missing genuine receipt")
	}
	_, h := readOwner()
	if !h.PreparedPeer.Spent {
		t.Fatal("terminal peer claim was not spent")
	}
	if fault == "cancel-commit" {
		checkRefusal(body, err)
		checkNoDescribe(h)
		t.Logf("terminal receipt commit refused in %s after genuine capture; no Describe", elapsed)
	} else {
		if h.Status != "CLAIMED" || h.TerminalReceipt == nil || h.FirstFolderLink != nil || h.TerminalHandoffSpent {
			t.Fatalf("terminal crossed Describe boundary: %+v", h)
		}
		if fault == "before-handoff" || fault == "after-handoff" {
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 71 || len(body) != 0 {
				t.Fatalf("did not lose terminal process at requested boundary: %v %s", err, body)
			}
		} else {
			var reply advertised
			if err != nil || json.Unmarshal(body, &reply) != nil {
				t.Fatalf("terminal handoff: %v %s", err, body)
			}
			checkHead(reply.Operations["prepare-describe"], "prepare-describe", reply.Head)
		}
		if smallExport != nil {
			if fullDense {
				verifyDenseReceiptChain(t, store, ownerRun, *h.TerminalReceipt, denseProfile().ranges)
			}
			smallExport(step, body, read(capturePath(3)))
			return
		}
		var current advertised
		body, err = run(v.Operations["status"])
		if err != nil || json.Unmarshal(body, &current) != nil {
			t.Fatalf("fresh owner status: %v %s", err, body)
		}
		prepare := current.Operations["prepare-describe"]
		if fault == "before-handoff" {
			matches, globErr := filepath.Glob(filepath.Join(durable, "inventory-accepted-*"))
			if globErr != nil || len(matches) != 0 || len(prepare) != 0 || h.TerminalHandoff != nil {
				t.Fatal("uncommitted handoff advertised")
			}
			manual := append([]string(nil), step...)
			manual[3], manual[5] = "prepare-describe", current.Head
			checkStale(manual, 4)
			checkStale(step, 4)
			return
		}
		if h.TerminalHandoff == nil || !h.TerminalHandoff.Valid() {
			t.Fatal("missing committed handoff")
		}
		checkHead(prepare, "prepare-describe", current.Head)
		waitForIssuanceEnd := func(until int64) {
			wait := time.Until(time.Unix(0, until).Add(30 * time.Millisecond))
			maxWait := 15 * time.Second
			if fault == "explicit-expiry" {
				maxWait = 45 * time.Second
			}
			if wait > maxWait {
				t.Fatalf("unexpected issuance duration %s", wait)
			}
			if wait > 0 {
				time.Sleep(wait)
			}
		}
		frozen := read(filepath.Join(store, "folder-describe-handoff-"+h.TerminalHandoff.ID+".json"))
		var carrier struct {
			Grant struct {
				Charge  map[string]uint64
				Expires int64
				Job     struct {
					TaskExpiry int64 `json:"prepared_describe_task_expiry_unix_nano"`
				}
			}
			OperationEnd, CaptureExpiry, TaskExpiry int64
		}
		if json.Unmarshal(frozen, &carrier) != nil {
			t.Fatal("invalid frozen grant")
		}
		oldCutoff := min(carrier.Grant.Expires, carrier.OperationEnd)
		if carrier.TaskExpiry > 0 {
			oldCutoff = min(oldCutoff, carrier.TaskExpiry)
		}
		fresh := fault != "expired-issuance" && fault != "explicit-expiry" && fault != "linked-task-outlives-issuance"
		if fresh && (carrier.Grant.Job.TaskExpiry != 0 || h.TerminalHandoffEnd != 0 || carrier.OperationEnd != 0 || carrier.CaptureExpiry != 0 || carrier.Grant.Expires != 0 || carrier.Grant.Charge["active_ns"] != 0 || carrier.TaskExpiry != 0) ||
			!fresh && (carrier.Grant.Job.TaskExpiry != 0 || h.TerminalHandoffEnd != oldCutoff) {
			t.Fatalf("wrong persisted cutoff: fresh=%t selected=%d frozen=%+v", fresh, h.TerminalHandoffEnd, carrier)
		}
		if fault == "late-fresh" {
			ownerBefore, _ := readOwner()
			waitForIssuanceEnd(oldCutoff)
			statusStart := time.Now()
			out, statusErr := run(v.Operations["status"])
			statusEnd := time.Now()
			var late advertised
			decodeErr := json.Unmarshal(out, &late)
			ownerAfter, unclaimed := readOwner()
			prepare = late.Operations["prepare-describe"]
			t.Logf("former cutoff=%s task run cutoff=%s status start=%s end=%s advertised=%t owner=%s spent=%t linked=%t", time.Unix(0, oldCutoff).Format(time.RFC3339Nano), time.Unix(0, carrier.TaskExpiry).Format(time.RFC3339Nano), statusStart.Format(time.RFC3339Nano), statusEnd.Format(time.RFC3339Nano), len(prepare) != 0, unclaimed.Status, unclaimed.TerminalHandoffSpent, unclaimed.FirstFolderLink != nil)
			if statusErr != nil || decodeErr != nil || statusStart.UnixNano() <= oldCutoff || !bytes.Equal(ownerBefore, ownerAfter) || unclaimed.TerminalHandoffSpent || unclaimed.FirstFolderLink != nil || late.Head != current.Head || len(prepare) == 0 {
				t.Fatalf("late status did not advertise the exact unclaimed handoff: %v %v %s", statusErr, decodeErr, out)
			}
			checkHead(prepare, "prepare-describe", late.Head)
		}
		if fault == "prepare-after-run-cutoff" {
			// The prior ordinary implementation started its 180s run clock
			// before returning the terminal handoff. Waiting 180s from this
			// later observation is conservative, without persisting a new clock.
			formerRunUpper := time.Now().Add(180 * time.Second)
			ownerBefore, _ := readOwner()
			time.Sleep(time.Until(formerRunUpper.Add(50 * time.Millisecond)))
			statusStart := time.Now()
			out, statusErr := run(v.Operations["status"])
			var late advertised
			decodeErr := json.Unmarshal(out, &late)
			ownerAfter, after := readOwner()
			prepare = late.Operations["prepare-describe"]
			t.Logf("former short cutoff=%s former run cutoff upper bound=%s status start=%s advertised=%t owner=%s spent=%t", time.Unix(0, oldCutoff).Format(time.RFC3339Nano), formerRunUpper.Format(time.RFC3339Nano), statusStart.Format(time.RFC3339Nano), len(prepare) != 0, after.Status, after.TerminalHandoffSpent)
			if !statusStart.After(formerRunUpper) || statusErr != nil || decodeErr != nil || len(prepare) == 0 || late.Head != current.Head || !bytes.Equal(ownerBefore, ownerAfter) || after.TerminalHandoffSpent || after.FirstFolderLink != nil {
				t.Fatalf("late status failed to advertise unchanged unspent handoff: %v %v %s", statusErr, decodeErr, out)
			}
			checkHead(prepare, "prepare-describe", late.Head)
		}
		if fault == "corrupt-handoff" || fault == "handoff-permissions" {
			path := filepath.Join(store, "folder-describe-handoff-"+h.TerminalHandoff.ID+".json")
			if fault == "corrupt-handoff" {
				changed := bytes.Replace(frozen, []byte(`"OperationEnd":0`), []byte(`"OperationEnd":1`), 1)
				if bytes.Equal(changed, frozen) {
					t.Fatal("missing zero operation end")
				}
				if err := os.WriteFile(path, changed, 0600); err != nil {
					t.Fatal(err)
				}
			} else if err := os.Chmod(path, 0644); err != nil {
				t.Fatal(err)
			}
			checkRefusal(run(prepare))
			_, spent := readOwner()
			if spent.TerminalHandoffSpent != (fault == "corrupt-handoff") || spent.FirstFolderLink != nil || spent.Used != h.Used || spent.Work != h.Work {
				t.Fatal("invalid handoff changed custody", spent)
			}
			checkStale(prepare, 4)
			return
		}
		if fault == "cancel-fresh" || fault == "caller-deadline-fresh" {
			root, err := publication.OpenRoot(store)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			ctx, cancel := context.WithCancel(context.Background())
			wantErr := error(context.Canceled)
			if fault == "caller-deadline-fresh" {
				cancel()
				ctx, cancel = context.WithTimeout(context.Background(), 2*time.Second)
				wantErr = context.DeadlineExceeded
			}
			defer cancel()
			called := 0
			err = (ai.DurableStore{Root: root, Directory: store}).ConsumeDescribeHandoff(ctx, ownerRun, current.Head, func(ctx context.Context, _ []byte, _ time.Time, _ is.DiscoveryProducer, _ is.DiscoveryCompletion, _ []string) (ai.DurableTask, error) {
				called++
				if fault == "caller-deadline-fresh" {
					<-ctx.Done()
				} else {
					cancel()
				}
				return ai.DurableTask{}, ctx.Err()
			})
			_, spent := readOwner()
			matches, globErr := filepath.Glob(filepath.Join(durable, "inventory-accepted-*"))
			if called != 1 || !errors.Is(err, wantErr) || !spent.TerminalHandoffSpent || spent.FirstFolderLink != nil || spent.Used != h.Used || spent.Work != h.Work || globErr != nil || len(matches) != 0 {
				t.Fatalf("cancellation did not preserve spent custody: %d %v %+v %v", called, err, spent, matches)
			}
			checkStale(prepare, 4)
			t.Log("fresh grant canceled after exact-head spend; no accepted child, link, or replay")
			return
		}
		if fault == "expired-issuance" || fault == "explicit-expiry" {
			waitForIssuanceEnd(h.TerminalHandoffEnd)
			checkStale(prepare, 4)
			matches, err := filepath.Glob(filepath.Join(durable, "inventory-accepted-*"))
			if err != nil || len(matches) != 0 {
				t.Fatalf("expired issuance created task: %v %v", matches, err)
			}
			t.Log("expired original grant refused without spending or renewal")
			return
		}
		if fault == "missing-terminal" {
			if err := os.Remove(filepath.Join(store, "folder-prefix-"+h.TerminalReceipt.ID+".json")); err != nil {
				t.Fatal(err)
			}
			checkRefusal(run(prepare))
			_, h = readOwner()
			matches, err := filepath.Glob(filepath.Join(durable, "inventory-accepted-*"))
			if err != nil || len(matches) != 0 || !h.TerminalHandoffSpent || h.FirstFolderLink != nil {
				t.Fatalf("missing terminal receipt crossed task boundary: %+v %v %v", h, matches, err)
			}
			checkStale(prepare, 4)
			t.Log("missing terminal prefix receipt refused")
			return
		}
		var contentionBody []byte
		contentionComplete := preparedContentionFault(fault)
		if contentionComplete {
			var canceled bool
			contentionBody, canceled = verifyPreparedLockContention(t, fault, store, ownerRun, current.Head, run)
			if canceled {
				unspent := strings.HasPrefix(fault, "claim-")
				if !unspent {
					checkStale(prepare, 4)
				}
				out, e := run(v.Operations["status"])
				var status advertised
				if e != nil || json.Unmarshal(out, &status) != nil || (len(status.Operations["prepare-describe"]) != 0) != unspent {
					t.Fatalf("contention status violated spend boundary: %v %s", e, out)
				}
				return
			}
		}
		if fault == "after-spent" || fault == "after-accepted" {
			var exit *exec.ExitError
			if body, err = run(prepare); !errors.As(err, &exit) || !exit.Sys().(syscall.WaitStatus).Signaled() || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL || len(body) != 0 {
				t.Fatalf("not killed at %s: %v %s", fault, err, body)
			}
			_, h = readOwner()
			if !h.TerminalHandoffSpent || h.FirstFolderLink != nil || h.Status != "CLAIMED" {
				t.Fatalf("kill did not leave spent unlinked owner: %+v", h)
			}
			matches, err := filepath.Glob(filepath.Join(durable, "inventory-accepted-*"))
			if err != nil {
				t.Fatal(err)
			}
			var accepted []string
			for _, path := range matches {
				if !strings.HasSuffix(path, ".receipt") {
					accepted = append(accepted, path)
				}
			}
			if fault == "after-spent" && len(accepted) != 0 || fault == "after-accepted" && len(accepted) != 1 {
				t.Fatalf("wrong accepted count at %s: %v", fault, accepted)
			}
			if len(accepted) == 1 {
				var child struct{ RunID, TaskID string }
				if json.Unmarshal(read(accepted[0]), &child) != nil || child.RunID == "" || child.TaskID == "" {
					t.Fatal("missing accepted child IDs")
				}
				childPath := filepath.Join(durable, "inventory-run-"+child.RunID+".json")
				beforeChild := read(childPath)
				for _, command := range [][]string{{"task", child.RunID, child.TaskID}, {"read", child.RunID, child.TaskID, "input", "0", "256"}, {"submit", child.RunID, child.TaskID, "interpreter"}} {
					argv := append(append([]string{"lsp-trace", "census", "durable"}, command...), "--publication-root", store)
					if out, e := run(argv); !errors.As(e, &exit) || exit.ExitCode() != 1 {
						t.Fatalf("unlinked accepted child admitted %s: %v %s", command[0], e, out)
					}
				}
				if !bytes.Equal(beforeChild, read(childPath)) {
					t.Fatal("unlinked child operations mutated the child head")
				}
			}
			checkStale(prepare, 4)
			body, err = run(v.Operations["status"])
			current = advertised{}
			if err != nil || json.Unmarshal(body, &current) != nil || len(current.Operations["prepare-describe"]) != 0 {
				t.Fatalf("spent handoff re-advertised: %v %s", err, body)
			}
			t.Logf("%s left spent owner; accepted=%d; no replay or usable child", fault, len(accepted))
			return
		}
		if fault == "missing-after-handoff" {
			c := readCapture(0)
			if c.InlineEmpty {
				t.Fatal("ordinal 0 must have separate receipt")
			}
			if err := os.Remove(filepath.Join(durable, "folder-range-receipt-"+c.Receipt.ID+".json")); err != nil {
				t.Fatal(err)
			}
			checkRefusal(run(prepare))
			_, h = readOwner()
			matches, err := filepath.Glob(filepath.Join(durable, "inventory-accepted-*"))
			if err != nil || len(matches) != 0 || !h.TerminalHandoffSpent || h.FirstFolderLink != nil {
				t.Fatalf("missing receipt crossed task boundary: %+v %v %v", h, matches, err)
			}
			checkStale(prepare, 4)
			return
		}
		before := h
		beginPrepare := time.Now()
		if contentionComplete {
			body, err = contentionBody, nil
		} else if fault == "competing-claims" {
			type result struct {
				body []byte
				err  error
			}
			both := make(chan result, 2)
			for range 2 {
				go func() { b, e := run(prepare); both <- result{b, e} }()
			}
			a, b := <-both, <-both
			if a.err != nil {
				a, b = b, a
			}
			checkRefusal(b.body, b.err)
			body, err = a.body, a.err
		} else {
			body, err = run(prepare)
		}
		endPrepare := time.Now()
		prepareElapsed := endPrepare.Sub(beginPrepare)
		_, h = readOwner()
		if fault == "late-fresh" || fault == "prepare-after-run-cutoff" {
			t.Logf("prepare start=%s end=%s err=%v owner=%s spent=%t link=%+v", beginPrepare.Format(time.RFC3339Nano), endPrepare.Format(time.RFC3339Nano), err, h.Status, h.TerminalHandoffSpent, h.FirstFolderLink)
			if err != nil {
				t.Logf("prepare refusal: %s", body)
			}
		}
		checkPeers(4)
		var task struct {
			Phase, Status, RunID, TaskID          string
			DeadlineUnixNano, RunDeadlineUnixNano int64
		}
		if fault == "competing-claims" {
			matches, e := filepath.Glob(filepath.Join(durable, "inventory-accepted-*"))
			accepted := 0
			for _, path := range matches {
				if !strings.HasSuffix(path, ".receipt") {
					accepted++
				}
			}
			if e != nil || accepted != 1 || !h.TerminalHandoffSpent || h.Used != before.Used || h.Work != before.Work || h.Limit != before.Limit || h.TerminalHandoffEnd != before.TerminalHandoffEnd || h.TerminalHandoff == nil || *h.TerminalHandoff != *before.TerminalHandoff {
				t.Fatalf("competing claims changed funding or admitted more than one task: accepted=%d err=%v", accepted, e)
			}
		}
		if fault == "staged-reset" || fault == "" || fault == "late-fresh" || fault == "competing-claims" || contentionComplete {
			checkStale(prepare, 4)
			var current ai.DurableTask
			if err != nil || json.Unmarshal(body, &current) != nil || h.FirstFolderLink == nil || h.Status != "LINKED" || h.FirstFolderLink.TaskID != current.TaskID || current.Phase != "PrepareInputs" || current.Sequence != 1 || current.PreviousTaskID != "" {
				t.Fatalf("initial controller not linked: %v %s", err, body)
			}
			for steps := 0; current.Phase == "PrepareInputs"; steps++ {
				if steps > 8 || current.Status != "PENDING" {
					t.Fatalf("unexpected controller step %d: %+v", steps, current)
				}
				prior := current.TaskID
				out, e := run([]string{"lsp-trace", "census", "durable", "prepare", current.RunID, prior, "--publication-root", store})
				current = ai.DurableTask{}
				if e != nil || json.Unmarshal(out, &current) != nil || current.PreviousTaskID != prior {
					t.Fatalf("prepare step %d: %v %s", steps, e, out)
				}
			}
			if current.Sequence != 1 || current.Phase != "Describe" || current.Status != "PENDING" {
				t.Fatalf("reset not pending: %+v", current)
			}
			out, e := run([]string{"lsp-trace", "census", "durable", "task", current.RunID, current.TaskID, "--publication-root", store})
			var reopened ai.DurableTask
			if e != nil || json.Unmarshal(out, &reopened) != nil || reopened.Status != "PENDING" || reopened.TaskID != current.TaskID || reopened.PreviousTaskID != current.PreviousTaskID {
				t.Fatalf("reset did not reopen: %v %s", e, out)
			}
			// The linked selectors are not authorization without the current receipt.
			if e := os.Remove(filepath.Join(durable, "inventory-accepted-"+current.RunID+"-"+current.TaskID+".receipt")); e != nil {
				t.Fatal(e)
			}
			out, e = run([]string{"lsp-trace", "census", "durable", "task", current.RunID, current.TaskID, "--publication-root", store})
			reopened = ai.DurableTask{}
			if e != nil || json.Unmarshal(out, &reopened) != nil || reopened.Status != "UNCERTAIN_SPENT" {
				t.Fatalf("missing reset receipt admitted: %v %s", e, out)
			}
			return
		}
		if err != nil || json.Unmarshal(body, &task) != nil || !h.TerminalHandoffSpent || h.Status != "LINKED" || h.TerminalReceipt == nil || !h.TerminalReceipt.Valid() || h.FirstFolderLink == nil || task.Phase != "Describe" || task.Status != "PENDING" || task.RunID == "" || task.TaskID == "" || h.FirstFolderLink.RunID != task.RunID || h.FirstFolderLink.TaskID != task.TaskID {
			t.Fatalf("terminal did not link the emitted PENDING Describe task: %v, %+v, %+v", err, h, task)
		}
		terminal := read(filepath.Join(store, "folder-prefix-"+h.TerminalReceipt.ID+".json"))
		if len(terminal) != h.TerminalReceipt.Bytes || fmt.Sprintf("%x", sha256.Sum256(terminal)) != h.TerminalReceipt.ID {
			t.Fatal("terminal receipt object does not match the committed reference")
		}
		acceptedRaw := read(filepath.Join(durable, "inventory-accepted-"+task.RunID+"-"+task.TaskID))
		var acceptedFirst struct{ Issued, Window, Deadline, AcceptanceDeadline, RunDeadline int64 }
		if json.Unmarshal(acceptedRaw, &acceptedFirst) != nil || (!fresh && acceptedFirst.Issued >= before.TerminalHandoffEnd) || acceptedFirst.Window <= 0 || (!fresh && acceptedFirst.AcceptanceDeadline != task.DeadlineUnixNano) || (fresh && acceptedFirst.AcceptanceDeadline != 0) || acceptedFirst.Deadline != task.DeadlineUnixNano || acceptedFirst.RunDeadline != task.RunDeadlineUnixNano || task.DeadlineUnixNano < min(acceptedFirst.Issued+acceptedFirst.Window, task.RunDeadlineUnixNano) || task.DeadlineUnixNano > min(time.Now().UnixNano()+acceptedFirst.Window, task.RunDeadlineUnixNano) {
			t.Fatalf("changed legacy task issuance/lease contract: %+v %+v", task, acceptedFirst)
		}
		if fault == "linked-task-outlives-issuance" {
			if task.DeadlineUnixNano <= before.TerminalHandoffEnd {
				t.Fatal("fixture task must outlive issuance")
			}
			waitForIssuanceEnd(before.TerminalHandoffEnd)
			argv := []string{"lsp-trace", "census", "durable", "task", task.RunID, task.TaskID, "--publication-root", store}
			var reopened = task
			out, e := run(argv)
			if e != nil || json.Unmarshal(out, &reopened) != nil || reopened.Status != "PENDING" || reopened.DeadlineUnixNano != task.DeadlineUnixNano || reopened.RunDeadlineUnixNano != task.RunDeadlineUnixNano {
				t.Fatalf("task lease was replaced by issuance cutoff: %v %s", e, out)
			}
			t.Log("linked task remains pending after original issuance cutoff; both task deadlines unchanged")
			waitForIssuanceEnd(task.DeadlineUnixNano)
			out, e = run(argv)
			if e != nil || json.Unmarshal(out, &reopened) != nil || reopened.Status != "EXPIRED" || reopened.DeadlineUnixNano != task.DeadlineUnixNano {
				t.Fatalf("linked task did not expire at its own frozen lease: %v %s", e, out)
			}
			t.Log("linked task subsequently expired at its own lease")
		}
		matches, err := filepath.Glob(filepath.Join(durable, "inventory-accepted-*"))
		var accepted int
		for _, path := range matches {
			if !strings.HasSuffix(path, ".receipt") {
				accepted++
			}
		}
		if err != nil || accepted != 1 {
			t.Fatalf("want exactly one accepted task: %v %v", matches, err)
		}
		if h.Used != before.Used || h.Work != before.Work || h.Limit != before.Limit || h.TerminalHandoffEnd != before.TerminalHandoffEnd || h.TerminalHandoff == nil || *h.TerminalHandoff != *before.TerminalHandoff {
			t.Fatal("fresh preparation changed retained funding or expiry")
		}
		if !fresh && carrier.TaskExpiry != task.RunDeadlineUnixNano || fresh && task.RunDeadlineUnixNano != acceptedFirst.Issued+int64(180*time.Second) {
			t.Fatal("handoff lost original expiry")
		}
		for i, key := range []string{"logical_bytes", "read_hash_bytes", "write_bytes", "records", "parser_bytes", "provider_requests", "provider_messages", "work", "active_ns", "calls", "request_bytes", "response_bytes", "wire_bytes", "output_bytes"} {
			if v, ok := carrier.Grant.Charge[key]; !ok || v != h.FirstFolderLink.ControllerCharge[i] {
				t.Fatalf("linked grant field %s changed: %v", key, carrier.Grant.Charge)
			}
		}
		if fault == "late-fresh" || fault == "prepare-after-run-cutoff" {
			heads, e := filepath.Glob(filepath.Join(store, "first-folder-"+ownerRun, "folder-controller", "inventory-successor/heads/private/v2/current/*.json"))
			if e != nil || len(heads) != 1 {
				t.Fatalf("expected one selected controller: %v %v", heads, e)
			}
			var observed struct {
				Disposition string            `json:"disposition"`
				Charged     map[string]uint64 `json:"cumulative_charged"`
			}
			if json.Unmarshal(read(heads[0]), &observed) != nil || observed.Disposition != "OBSERVED" || !reflect.DeepEqual(observed.Charged, carrier.Grant.Charge) || acceptedFirst.Issued <= oldCutoff {
				t.Fatalf("late observation/charge not established: %+v issued=%d old=%d", observed, acceptedFirst.Issued, oldCutoff)
			}
			t.Logf("OBSERVED with exact prepaid charge, one linked Describe; issued %s after old cutoff", time.Duration(acceptedFirst.Issued-oldCutoff))
		}
		if fault == "prepare-after-run-cutoff" {
			checkStale(prepare, 4)
			verifyPreparedObservedProcess(t, store, *h.TerminalHandoff, "", task.RunDeadlineUnixNano)
		}
		if strings.HasPrefix(fault, "issued-submit-") || fault == "prepare-after-run-cutoff" {
			var issued ai.DurableTask
			if e := json.Unmarshal(body, &issued); e != nil {
				t.Fatal(e)
			}
			verifyIssuedSubmit(t, issued, run, store, *h.TerminalHandoff, fault == "issued-submit-expired")
		}
		checkStale(prepare, 4)
		t.Logf("terminal committed a handoff in %s; fresh prepare linked one PENDING Describe in %s", elapsed, prepareElapsed)
	}
	checkStale(step, 4)
	t.Log("stale terminal refused without a duplicate peer or owner-head change")
}
