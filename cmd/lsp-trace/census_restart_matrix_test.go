package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"lsp-trace/census"
	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/capturegit"
	"lsp-trace/internal/lsp"
)

func mustRestartJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func restartObservedMarker(state *provider.CaptureState, marker string) bool {
	if state == nil {
		return false
	}
	for _, attempt := range state.Attempts {
		if bytes.Contains(attempt.Result, []byte(marker)) {
			return true
		}
	}
	return false
}

func TestRestartProcessMatrix(t *testing.T) {
	root := t.TempDir()
	peer, binary := restartExecutables(t)
	scope, store := filepath.Join(root, "source"), filepath.Join(root, "store")
	for _, p := range []string{scope, store} {
		if err := os.Mkdir(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(scope, "x.go"), []byte("package p\nfunc F() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	captureCommitFixture(t, scope)
	counter := filepath.Join(root, "counter")
	t.Setenv("RESTART_TEST_COUNTER", counter)
	config := fixtureConfig(t, "artifact_store = "+strconv.Quote(store)+"\ndefault_profile = \"fixture\"\n[profiles.fixture]\ncommand = "+strconv.Quote(peer)+"\nargs = [\"-test.run=^TestRestartProviderPeer$\"]\n")
	invoke := func(privatePoint string, args ...string) ([]byte, error) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binary, args...)
		cmd.Env = restartOfflineEnv()
		if privatePoint != "" {
			encoded, _ := json.Marshal(args)
			cmd = exec.CommandContext(ctx, peer, "-test.run=^TestRestartPrivatePeer$")
			cmd.Env = append(restartOfflineEnv(), "RESTART_TEST_PEER=cli", "RESTART_TEST_STOP="+privatePoint, "RESTART_TEST_ARGS="+string(encoded))
		}
		var out, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &stderr
		err := cmd.Run()
		if err != nil {
			t.Logf("command %v: %v %s", args, err, stderr.String())
		}
		return out.Bytes(), err
	}
	starts := func() int {
		raw, err := os.ReadFile(counter)
		if os.IsNotExist(err) {
			return 0
		}
		if err != nil {
			t.Fatal(err)
		}
		return strings.Count(string(raw), "start\n")
	}
	read := func(path string) []byte {
		t.Helper()
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	previous := filepath.Join(root, "previous")
	if _, err := invoke("", "census", "capture", scope, previous); err != nil {
		t.Fatal(err)
	}
	old := read(filepath.Join(previous, "capture.json"))
	token := census.CaptureSnapshotToken(old)
	argsFor := func(request string) []string {
		return []string{"census", "restart", previous, filepath.Join(root, request), "--request", request, "--previous", token, "--authorize-fresh"}
	}
	recoverArgs := func(request string) []string {
		return []string{"census", "restart", "--recover", filepath.Join(root, request), "--request", request}
	}
	t.Run("recursive-plan-fresh-observations", func(t *testing.T) {
		deps, closeDeps, err := captureOfflineDependencies()
		if err != nil {
			t.Fatal(err)
		}
		defer closeDeps()
		workspace, err := filepath.EvalSymlinks(scope)
		if err != nil {
			t.Fatal(err)
		}
		body := read(filepath.Join(scope, "x.go"))
		yes, budget := true, 31
		plan := &provider.CapturePlan{Version: provider.CapturePlanVersion, DownDepth: 2, UpDepth: 3, ExplorationRoots: []string{"."}, Queries: []provider.CaptureQuery{{Path: "x.go", Digest: capturegit.Digest(body), ByteLength: uint64(len(body)), Encoding: "utf-16", Position: lsp.Position{Line: 1, Character: 5}, Definition: true, References: true, IncludeDeclaration: &yes, Prepare: true, Incoming: true, Outgoing: true}}}
		selected := provider.Scope{Workspace: workspace, Roots: []string{"."}}
		selected.Limits.MaxRequests = &budget
		selected.Limits.MaxNodes = 19
		selected.Limits.Timeout = 15 * time.Second
		selected.Limits.RequestTimeout = 3 * time.Second
		selected.Traversal.MaxEntries = 40
		selected.Traversal.MaxAccepted = 30
		selected.Traversal.MaxWork = 100
		selected.Traversal.MaxPathBytes = 4096
		selected.Traversal.MaxDepth = 10
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		session, err := provider.PrepareCapture(ctx, selected, plan, deps.Objects.Publish)
		if err != nil {
			t.Fatal(err)
		}
		prepared, err := session.PreparedInvocation()
		if err != nil {
			t.Fatal(err)
		}
		prior := filepath.Join(root, "recursive-prior")
		if err = os.Mkdir(prior, 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("RESTART_TEST_SYMBOL", "predecessor-only")
		before := starts()
		_, err = census.CaptureIndependent(ctx, filepath.Join(prior, "capture.json"), deps, func(active context.Context) (provider.CaptureResult, error) {
			return captureSourceExecute(active, inventorySourceConfig{Workspace: workspace, Command: peer, Args: []string{"-test.run=^TestRestartProviderPeer$"}}, session)
		})
		if err != nil {
			t.Fatal(err)
		}
		priorRaw := read(filepath.Join(prior, "capture.json"))
		priorView, err := census.InspectCapture(ctx, filepath.Join(prior, "capture.json"), deps)
		if err != nil {
			t.Fatal(err)
		}
		if starts() != before+1 || priorView.State == nil || !restartObservedMarker(priorView.State, "predecessor-only") {
			t.Fatal("P1 predecessor lacks actual nonempty observations")
		}
		t.Setenv("RESTART_TEST_SYMBOL", "successor-only")
		dest := filepath.Join(root, "recursive-successor")
		raw, err := invoke("", "census", "restart", prior, dest, "--request", "recursive-successor", "--previous", census.CaptureSnapshotToken(priorRaw), "--authorize-fresh")
		var receipt census.RestartReceipt
		if err != nil || json.Unmarshal(raw, &receipt) != nil || receipt.SelectionComparison != "SAME" || receipt.SourceComparison != "SAME" {
			t.Fatalf("P1 complete plan restart: %s %v", raw, err)
		}
		view, err := census.InspectCapture(ctx, filepath.Join(dest, "capture.json"), deps)
		if err != nil || view.Invocation == nil || view.State == nil {
			t.Fatalf("P1 successor inspection: %+v %v", view, err)
		}
		got := *view.Invocation
		if got.Scope.Context.ID == prepared.Scope.Context.ID {
			t.Fatal("P1 successor reused predecessor execution binding")
		}
		got.Scope.Context = prepared.Scope.Context
		if !reflect.DeepEqual(got, prepared) {
			t.Fatalf("P1 complete prepared invocation drift: got %s want %s", mustRestartJSON(t, got), mustRestartJSON(t, prepared))
		}
		state := mustRestartJSON(t, view.State)
		if restartObservedMarker(view.State, "predecessor-only") || !restartObservedMarker(view.State, "successor-only") || len(view.State.Traversals) == 0 {
			t.Fatalf("P1 observations inherited or recursive evidence absent: %s", state)
		}
		if starts() != before+2 || !bytes.Equal(priorRaw, read(filepath.Join(prior, "capture.json"))) {
			t.Fatal("P1 acquisition count or predecessor changed")
		}
	})
	var complete string
	for _, point := range []string{"reserved", "terminal", "receipt", "stdout-failure", "cleanup-failure"} {
		t.Run(point, func(t *testing.T) {
			before := starts()
			if _, err := invoke(point, argsFor(point)...); err == nil {
				t.Fatal("P4 expected injected fault")
			}
			count := starts()
			want := before + 1
			if point == "reserved" {
				want = before
			}
			if count != want {
				t.Fatalf("P2 dispatch count %d want %d", count, want)
			}
			raw, err := invoke("", recoverArgs(point)...)
			if point == "reserved" {
				if err == nil || !bytes.Contains(raw, []byte("UNKNOWN")) {
					t.Fatalf("P3 reserved unknown %s %v", raw, err)
				}
				if _, err := os.Stat(filepath.Join(root, point, "capture.json.inventory-writer")); err != nil {
					t.Fatal("P4 crash guard removed")
				}
			} else {
				var receipt census.RestartReceipt
				if e := json.Unmarshal(raw, &receipt); e != nil {
					t.Fatalf("P3 receipt %s %v", raw, e)
				}
				if point == "cleanup-failure" {
					if err == nil || receipt.Outcome != "failed" || receipt.Evidence == nil {
						t.Fatalf("P4 failure upgrade: %s %v", raw, err)
					}
				} else if err != nil || receipt.Outcome != "completed" {
					t.Fatalf("P3 terminal recover %s %v", raw, err)
				}
				again, e := invoke("", recoverArgs(point)...)
				if (e == nil) != (err == nil) || !bytes.Equal(raw, again) {
					t.Fatal("P3 nondeterministic recovery")
				}
				if point != "terminal" {
					stored := read(filepath.Join(store, "census-restart-receipt-"+receipt.Reservation.ID+".json"))
					if !bytes.Equal(bytes.TrimSpace(raw), stored) {
						t.Fatal("P3 published receipt differs")
					}
				} else {
					deps, close, e := restartDependencies(filepath.Join(root, point))
					if e != nil {
						t.Fatal(e)
					}
					pointer, e := census.ReadRestartPointer(filepath.Join(root, point))
					if e != nil {
						t.Fatal(e)
					}
					var reservation census.RestartReservation
					if e = json.Unmarshal(read(filepath.Join(pointer.Store, "census-restart-reservation-"+pointer.Reservation.ID+".json")), &reservation); e != nil {
						t.Fatal(e)
					}
					canonical, e := filepath.EvalSymlinks(filepath.Join(root, point))
					if e != nil {
						t.Fatal(e)
					}
					t.Logf("destination invariant: supplied=%q reserved=%q canonical=%q direct-equality=%t canonical-equality=%t", filepath.Join(root, point), reservation.Intent.Destination, canonical, reservation.Intent.Destination == filepath.Join(root, point), reservation.Intent.Destination == canonical)
					if canonical != filepath.Join(root, point) {
						if _, e := census.RecoverRestart(context.Background(), filepath.Join(root, point), point, deps); e == nil {
							t.Fatal("P1 noncanonical direct API destination admitted")
						}
					}
					published, e := census.PublishRestartReceipt(context.Background(), canonical, point, deps)
					if e != nil {
						t.Fatal(e)
					}
					if e = close(); e != nil {
						t.Fatal(e)
					}
					stored, _ := json.Marshal(published.Receipt)
					if !bytes.Equal(bytes.TrimSpace(raw), stored) {
						t.Fatal("P3 gap reconstruction differs from publication")
					}
					complete = point
				}
			}
			if starts() != count {
				t.Fatal("P3 recovery started provider")
			}
			inspected, inspectErr := invoke("", "census", "inspect", filepath.Join(root, point))
			if inspectErr != nil || !bytes.Contains(inspected, []byte(`"Successor"`)) {
				t.Fatalf("P3 inspect successor: %s %v", inspected, inspectErr)
			}
			if _, err := invoke("", argsFor(point)...); err == nil {
				t.Fatal("P2 automatic retry admitted")
			}
			if starts() != count {
				t.Fatal("P2 retry dispatched")
			}
			if !bytes.Equal(old, read(filepath.Join(previous, "capture.json"))) {
				t.Fatal("P4 predecessor mutation")
			}
		})
	}
	t.Run("changed-after-reservation", func(t *testing.T) {
		source := filepath.Join(scope, "x.go")
		original := read(source)
		t.Setenv("RESTART_TEST_SOURCE", source)
		before := starts()
		raw, err := invoke("changed-after-reservation", argsFor("changed-after-reservation")...)
		if err == nil {
			t.Fatalf("P1 dirty post-reservation accepted: %s", raw)
		}
		if e := os.WriteFile(source, original, 0600); e != nil {
			t.Fatal(e)
		}
		if starts() != before {
			t.Fatal("P2 prelaunch Git recheck missing: provider launched")
		}
		recovered, e := invoke("", recoverArgs("changed-after-reservation")...)
		var receipt census.RestartReceipt
		if e == nil || json.Unmarshal(recovered, &receipt) != nil || receipt.Outcome != "failed" {
			t.Fatalf("P3 failed prelaunch retention: %s %v", recovered, e)
		}
	})
	for _, abrupt := range []bool{false, true} {
		name, request := "cancel-during-provider", "canceled"
		if abrupt {
			name, request = "abrupt-cli-death-during-provider", "crashed"
		}
		t.Run(name, func(t *testing.T) {
			before := starts()
			control := t.TempDir()
			wait := func(label string, ready func() bool) {
				t.Helper()
				deadline := time.Now().Add(5 * time.Second)
				for !ready() {
					if time.Now().After(deadline) {
						t.Fatalf("P4 %s timeout", label)
					}
					time.Sleep(5 * time.Millisecond)
				}
			}
			exists := func(path string) bool { _, err := os.Stat(path); return err == nil }
			put := func(path string) {
				t.Helper()
				if err := os.WriteFile(path, []byte("test control\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			// The sentinel is a directly owned, unrelated child with a separate
			// logical instance directory. No process-group or PID targeting.
			sentinelControl := t.TempDir()
			sentinel := exec.Command(peer, "-test.run=^TestRestartPrivatePeer$")
			sentinel.Env = append(restartOfflineEnv(), "RESTART_TEST_PEER=sentinel", "RESTART_TEST_CONTROL="+sentinelControl)
			if err := sentinel.Start(); err != nil {
				t.Fatal(err)
			}
			sentinelDone := make(chan error, 1)
			go func() { sentinelDone <- sentinel.Wait() }()
			defer func() {
				put(filepath.Join(sentinelControl, "stop"))
				select {
				case err := <-sentinelDone:
					if err != nil {
						t.Errorf("sentinel wait: %v", err)
					}
				case <-time.After(5 * time.Second):
					_ = sentinel.Process.Kill()
					<-sentinelDone
					t.Error("sentinel stop timeout")
				}
			}()
			wait("sentinel heartbeat", func() bool { return exists(filepath.Join(sentinelControl, "heartbeat")) })
			guards := map[string][]byte{}
			put(filepath.Join(previous, "capture.json.inventory-writer"))
			guards[filepath.Join(previous, "capture.json.inventory-writer")] = read(filepath.Join(previous, "capture.json.inventory-writer"))
			cmd := exec.Command(binary, argsFor(request)...)
			cmd.Env = append(restartOfflineEnv(), "RESTART_TEST_BLOCK=1", "RESTART_TEST_CONTROL="+control)
			if !abrupt {
				encoded, _ := json.Marshal(argsFor(request))
				cmd = exec.Command(peer, "-test.run=^TestRestartPrivatePeer$")
				cmd.Env = append(restartOfflineEnv(), "RESTART_TEST_BLOCK=1", "RESTART_TEST_CONTROL="+control, "RESTART_TEST_PEER=cli", "RESTART_TEST_STOP=cancel-inflight", "RESTART_TEST_ARGS="+string(encoded))
			}
			var output, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &output, &stderr
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- cmd.Wait() }()
			reaped := false
			defer func() {
				if !reaped {
					_ = cmd.Process.Kill()
					<-done
				}
				// After abrupt death this explicitly stops the test provider;
				// only the directly owned CLI and sentinel are Wait-reaped here.
				put(filepath.Join(control, "stop"))
				if (abrupt || !exists(filepath.Join(control, "closed-before-terminal"))) && exists(filepath.Join(control, "pid")) {
					wait("orphan fixture stop acknowledgement", func() bool { return exists(filepath.Join(control, "stopped")) })
				}
				t.Logf("provider transcript:\n%s\nCLI stderr:\n%s", read(counter), stderr.String())
			}()
			wait("provider inflight", func() bool { return exists(filepath.Join(control, "inflight")) })
			if starts() != before+1 {
				t.Fatal("P2 inflight dispatch count")
			}
			acquiring := read(filepath.Join(root, request, "capture.json"))
			var manifest census.CaptureManifest
			if json.Unmarshal(acquiring, &manifest) != nil || manifest.Status != "acquiring" {
				t.Fatal("P4 inflight requires durable acquiring")
			}
			t.Logf("inflight instance=%s providerPID=%s cliPID=%d acquiring=%s", control, read(filepath.Join(control, "pid")), cmd.Process.Pid, acquiring)
			if abrupt {
				guards[filepath.Join(root, request, "capture.json.inventory-writer")] = read(filepath.Join(root, request, "capture.json.inventory-writer"))
				deps, closeDeps, err := restartDependencies(filepath.Join(root, request))
				if err != nil {
					t.Fatal(err)
				}
				requestPath, err := census.RestartRequestPath(deps.Artifacts, request)
				if err != nil {
					t.Fatal(err)
				}
				if err := closeDeps(); err != nil {
					t.Fatal(err)
				}
				guards[requestPath+".inventory-writer"] = read(requestPath + ".inventory-writer")
				if err := cmd.Process.Kill(); err != nil {
					t.Fatal(err)
				}
			} else {
				put(filepath.Join(control, "cancel"))
			}
			select {
			case err := <-done:
				reaped = true
				if err == nil {
					t.Fatal("P4 interrupted command reported success")
				}
			case <-time.After(5 * time.Second):
				_ = cmd.Process.Kill()
				<-done
				reaped = true
				t.Fatal("P4 cancellation/crash cleanup timeout")
			}
			if !abrupt {
				if !exists(filepath.Join(control, "closed-before-terminal")) {
					t.Fatal("P4 missing owned cleanup before terminal")
				}
				deps, closeDeps, e := restartDependencies(filepath.Join(root, request))
				if e != nil {
					t.Fatal(e)
				}
				requestPath, e := census.RestartRequestPath(deps.Artifacts, request)
				if e != nil {
					t.Fatal(e)
				}
				if e := closeDeps(); e != nil {
					t.Fatal(e)
				}
				for _, guard := range []string{requestPath + ".inventory-writer", filepath.Join(root, request, "capture.json.inventory-writer")} {
					if _, e := os.Stat(guard); !os.IsNotExist(e) {
						t.Fatalf("P4 canceled owned guard retained: %s %v", guard, e)
					}
				}
				t.Logf("owned release before terminal: %s", read(filepath.Join(control, "closed-before-terminal")))
			}
			if abrupt {
				put(filepath.Join(control, "stop"))
				wait("explicit crash fixture stop", func() bool { return exists(filepath.Join(control, "stopped")) })
				t.Logf("crash fixture acknowledgement: %s; direct CLI Wait returned", read(filepath.Join(control, "stopped")))
			}
			if abrupt && !bytes.Equal(acquiring, read(filepath.Join(root, request, "capture.json"))) {
				t.Fatal("P4 crash fabricated terminal capture")
			}
			recovered, err := invoke("", recoverArgs(request)...)
			if abrupt {
				if err == nil || !bytes.Contains(recovered, []byte("UNKNOWN")) {
					t.Fatalf("P4 crash must remain UNKNOWN: %s %v", recovered, err)
				}
				pointer, e := census.ReadRestartPointer(filepath.Join(root, request))
				if e != nil {
					t.Fatal(e)
				}
				if _, e := os.Stat(filepath.Join(store, "census-restart-receipt-"+pointer.Reservation.ID+".json")); !os.IsNotExist(e) {
					t.Fatalf("P4 crash receipt fabricated: %v", e)
				}
			} else {
				var receipt census.RestartReceipt
				if err == nil || json.Unmarshal(recovered, &receipt) != nil || receipt.Outcome != "canceled" || receipt.Evidence == nil {
					t.Fatalf("P4 canceled retained outcome: %s %v %s", recovered, err, stderr.String())
				}
				stored := read(filepath.Join(store, "census-restart-receipt-"+receipt.Reservation.ID+".json"))
				if !bytes.Equal(bytes.TrimSpace(recovered), stored) || !bytes.Equal(output.Bytes(), recovered) {
					t.Fatal("P3 canceled receipt mismatch")
				}
			}
			inspected, inspectErr := invoke("", "census", "inspect", filepath.Join(root, request))
			if inspectErr != nil || !bytes.Contains(inspected, []byte(`"Successor"`)) {
				t.Fatalf("P3 interrupted inspect: %s %v", inspected, inspectErr)
			}
			t.Logf("interrupted receipt=%s cleanup-before-terminal=%t", recovered, exists(filepath.Join(control, "closed-before-terminal")))
			again, againErr := invoke("", recoverArgs(request)...)
			if againErr == nil || !bytes.Equal(recovered, again) {
				t.Fatal("P3 interrupted exact recovery mismatch")
			}
			if _, err := invoke("", argsFor(request)...); err == nil {
				t.Fatal("P2 interrupted same-ID retry admitted")
			}
			if starts() != before+1 {
				t.Fatal("P3 interrupted recovery/retry dispatched")
			}
			if !bytes.Equal(old, read(filepath.Join(previous, "capture.json"))) {
				t.Fatal("P4 interrupted predecessor changed")
			}
			for path, raw := range guards {
				if !bytes.Equal(raw, read(path)) {
					t.Fatalf("P4 guard changed: %s", path)
				}
			}
			if err := os.Remove(filepath.Join(previous, "capture.json.inventory-writer")); err != nil {
				t.Fatal(err)
			}
			beats := len(read(filepath.Join(sentinelControl, "heartbeat")))
			wait("unrelated sentinel continues", func() bool { return len(read(filepath.Join(sentinelControl, "heartbeat"))) > beats })
		})
	}
	t.Run("legacy", func(t *testing.T) {
		legacy := filepath.Join(root, "legacy")
		if err := os.Mkdir(legacy, 0700); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(census.CaptureManifest{Version: census.CaptureVersion, Status: "acquiring", Qualification: census.CaptureQualification})
		if err := os.WriteFile(filepath.Join(legacy, "capture.json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
		token := census.CaptureSnapshotToken(raw)
		args := []string{"census", "restart", legacy, filepath.Join(root, "legacy-new"), "--request", "legacy-new", "--previous", token, "--authorize-fresh"}
		before := starts()
		if _, err := invoke("", args...); err == nil {
			t.Fatal("P1 implicit legacy selection admitted")
		}
		if starts() != before {
			t.Fatal("P2 implicit legacy dispatched")
		}
		result, err := invoke("", append(args, "--fresh-scope", scope, "--symbols-only")...)
		var r census.RestartReceipt
		if err != nil || json.Unmarshal(result, &r) != nil || r.PreviousOutcome != "UNKNOWN" || r.PreviousInvocation != "UNAVAILABLE" || r.SourceComparison != "UNAVAILABLE" {
			t.Fatalf("P1 explicit legacy %s %v", result, err)
		}
		if starts() != before+1 || !bytes.Equal(raw, read(filepath.Join(legacy, "capture.json"))) {
			t.Fatal("P2/P4 legacy launch or mutation")
		}
	})
	var competingDestination string
	var competingReceipt []byte
	t.Run("competing-request-different-destinations", func(t *testing.T) {
		barrier, hold := t.TempDir(), t.TempDir()
		wait := func(path string) {
			t.Helper()
			deadline := time.NewTimer(10 * time.Second)
			defer deadline.Stop()
			tick := time.NewTicker(5 * time.Millisecond)
			defer tick.Stop()
			for {
				if _, err := os.Stat(path); err == nil {
					return
				}
				select {
				case <-deadline.C:
					t.Fatalf("P3 barrier timeout: %s", path)
				case <-tick.C:
				}
			}
		}
		put := func(path string) {
			t.Helper()
			if err := os.WriteFile(path, []byte("release\n"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		request := "competing"
		dests := []string{filepath.Join(root, "contender-a"), filepath.Join(root, "contender-b")}
		args := func(dest string) []string {
			return []string{"census", "restart", previous, dest, "--request", request, "--previous", token, "--authorize-fresh"}
		}
		guard := filepath.Join(previous, "capture.json.inventory-writer")
		put(guard)
		oldGuard := read(guard)
		defer os.Remove(guard)
		before := starts()
		type completed struct {
			index int
			err   error
		}
		done := make(chan completed, 2)
		var outputs, errorsOut [2]bytes.Buffer
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		remaining := 0
		defer func() {
			_ = os.WriteFile(filepath.Join(hold, "release"), []byte("cleanup\n"), 0600)
			cancel()
			for remaining > 0 {
				<-done
				remaining--
			}
		}()
		for i := range dests {
			encoded, _ := json.Marshal(args(dests[i]))
			cmd := exec.CommandContext(ctx, peer, "-test.run=^TestRestartPrivatePeer$")
			cmd.Env = append(restartOfflineEnv(), "RESTART_TEST_PEER=cli", "RESTART_TEST_ARGS="+string(encoded), "RESTART_TEST_ADMISSION="+barrier, "RESTART_TEST_CONTENDER="+strconv.Itoa(i), "RESTART_TEST_HOLD="+hold)
			cmd.Stdout, cmd.Stderr = &outputs[i], &errorsOut[i]
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			remaining++
			go func(i int) { done <- completed{i, cmd.Wait()} }(i)
		}
		wait(filepath.Join(barrier, "0"))
		wait(filepath.Join(barrier, "1"))
		if starts() != before {
			t.Fatal("P3 provider started before admission barrier")
		}
		put(filepath.Join(barrier, "release"))
		wait(filepath.Join(hold, "inflight"))
		var loser completed
		select {
		case loser = <-done:
			remaining--
		case <-time.After(10 * time.Second):
			t.Fatalf("P3 competing admission did not refuse loser: additional starts=%d, counter=%s", starts()-before, read(counter))
		}
		if loser.err == nil {
			t.Fatal("P3 competing request admitted twice")
		}
		if !strings.Contains(errorsOut[loser.index].String(), "writer") {
			t.Fatalf("P3 loser did not encounter writer guard: %s", errorsOut[loser.index].String())
		}
		winner := 1 - loser.index
		deps, closeDeps, err := restartDependencies(dests[winner])
		if err != nil {
			t.Fatal(err)
		}
		defer closeDeps()
		requestPath, err := census.RestartRequestPath(deps.Artifacts, request)
		if err != nil {
			t.Fatal(err)
		}
		requestRaw := read(requestPath)
		for _, p := range []string{requestPath + ".inventory-writer", filepath.Join(dests[winner], "capture.json.inventory-writer")} {
			_ = read(p) // An empty, exclusively created guard is valid.
		}
		if starts() != before+1 {
			t.Fatal("P3 competing provider dispatch count")
		}
		instances := map[string]bool{}
		for _, line := range strings.Split(string(read(counter)), "\n") {
			if !strings.HasPrefix(line, "instance=") {
				continue
			}
			id := strings.Fields(line)[0]
			if instances[id] {
				t.Fatal("P3 duplicate dispatch instance")
			}
			instances[id] = true
		}
		if len(instances) != before+1 {
			t.Fatal("P3 start/unique-instance counter mismatch")
		}
		if _, err := os.Stat(filepath.Join(dests[loser.index], census.RestartSidecar)); !os.IsNotExist(err) {
			t.Fatalf("P3 loser published reservation: %v", err)
		}
		put(filepath.Join(hold, "release"))
		select {
		case result := <-done:
			remaining--
			if result.index != winner || result.err != nil {
				t.Fatalf("P3 winner failed: %v %s", result.err, errorsOut[result.index].String())
			}
		case <-time.After(10 * time.Second):
			t.Fatal("P3 winner completion timeout")
		}
		competingDestination = dests[winner]
		competingReceipt = append([]byte(nil), outputs[winner].Bytes()...)
		var receipt census.RestartReceipt
		if json.Unmarshal(competingReceipt, &receipt) != nil || receipt.Outcome != "completed" {
			t.Fatalf("P3 missing winner receipt: %s", competingReceipt)
		}
		winnerRaw := read(filepath.Join(dests[winner], "capture.json"))
		// The same exact intent, a different destination, and an explicit-fresh
		// conflicting intent all refuse: none is a new UUID-authorized operation.
		for _, retry := range [][]string{args(dests[winner]), args(dests[loser.index]), append(args(dests[loser.index]), "--fresh-scope", scope, "--symbols-only")} {
			if _, err := invoke("", retry...); err == nil {
				t.Fatal("P3 same-ID intent retry admitted")
			}
		}
		canonical, err := filepath.EvalSymlinks(dests[winner])
		if err != nil {
			t.Fatal(err)
		}
		alias := canonical + string(os.PathSeparator) + "."
		recovered, err := invoke("", "census", "restart", "--recover", alias, "--request", request)
		if err != nil || !bytes.Equal(recovered, competingReceipt) {
			t.Fatalf("P3 CLI alias normalization: %s %v", recovered, err)
		}
		if _, err := census.RecoverRestart(context.Background(), alias, request, deps); err == nil {
			t.Fatal("P3 direct API nonexact destination admitted")
		}
		if _, err := census.RecoverRestart(context.Background(), canonical, request, deps); err != nil {
			t.Fatal(err)
		}
		if starts() != before+1 || !bytes.Equal(requestRaw, read(requestPath)) || !bytes.Equal(winnerRaw, read(filepath.Join(dests[winner], "capture.json"))) || !bytes.Equal(old, read(filepath.Join(previous, "capture.json"))) || !bytes.Equal(oldGuard, read(guard)) {
			t.Fatal("P3 retry mutated winner/predecessor or dispatched")
		}
		for _, p := range []string{requestPath + ".inventory-writer", filepath.Join(dests[winner], "capture.json.inventory-writer")} {
			if _, err := os.Stat(p); !os.IsNotExist(err) {
				t.Fatalf("P3 successful owner retained guard %s: %v", p, err)
			}
		}
	})
	t.Run("changed-pins", func(t *testing.T) {
		if err := os.WriteFile(filepath.Join(scope, "x.go"), []byte("package p\nfunc Different() {}\n"), 0600); err != nil {
			t.Fatal(err)
		}
		captureCommitFixture(t, scope)
		before := starts()
		if _, err := invoke("", argsFor("changed")...); err == nil {
			t.Fatal("P1 changed pin admitted")
		}
		if starts() != before {
			t.Fatal("P2 changed pin dispatched")
		}
		raw, err := invoke("", append(argsFor("fresh-changed"), "--fresh-scope", scope, "--symbols-only")...)
		var r census.RestartReceipt
		if err != nil || json.Unmarshal(raw, &r) != nil || r.SourceComparison != "DIFFERENT" {
			t.Fatalf("P1 explicit changed %s %v", raw, err)
		}
	})
	t.Run("tamper-and-no-config", func(t *testing.T) {
		directory := filepath.Join(root, complete)
		pointer, err := census.ReadRestartPointer(directory)
		if err != nil {
			t.Fatal(err)
		}
		receiptPath := filepath.Join(store, "census-restart-receipt-"+pointer.Reservation.ID+".json")
		receipt := read(receiptPath)
		before := starts()
		for _, bad := range [][]byte{append([]byte(`{"Extra":true,`), receipt[1:]...), bytes.Replace(receipt, []byte(`"Outcome":"completed"`), []byte(`"Outcome":"failed"`), 1), bytes.Replace(receipt, []byte(`"Version":`), []byte(`"Version":null,"Version":`), 1)} {
			if err := os.WriteFile(receiptPath, bad, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := invoke("", recoverArgs(complete)...); err == nil {
				t.Fatal("P3 corrupt receipt accepted")
			}
		}
		if err := os.WriteFile(receiptPath, receipt, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(config); err != nil {
			t.Fatal(err)
		}
		// Evidence-only recovery must not need this repository or provider settings.
		if err := os.RemoveAll(scope); err != nil {
			t.Fatal(err)
		}
		raw, err := invoke("", recoverArgs(complete)...)
		if err != nil || !bytes.Equal(bytes.TrimSpace(raw), receipt) {
			t.Fatalf("P3 config-free recovery %s %v", raw, err)
		}
		if competingDestination == "" {
			t.Fatal("P3 competing fixture did not complete")
		}
		for i := 0; i < 2; i++ {
			got, e := invoke("", "census", "restart", "--recover", competingDestination, "--request", "competing")
			if e != nil || !bytes.Equal(got, competingReceipt) {
				t.Fatalf("P3 competing config/workspace-free recovery: %s %v", got, e)
			}
		}
		if starts() != before {
			t.Fatal("P3 provider launched during tamper/recovery")
		}
		inspected, e := invoke("", "census", "inspect", directory)
		if e != nil || !bytes.Contains(inspected, []byte(`"Successor"`)) {
			t.Fatalf("P3 config-free inspect %s %v", inspected, e)
		}
	})
	if !t.Failed() {
		t.Log("P1 matrix admission PASS; P2 dispatch-count matrix PASS; P3 recovery matrix PASS; P4 lifecycle matrix PASS")
	}
}
