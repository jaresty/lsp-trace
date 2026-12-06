package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	ai "lsp-trace/internal/applicationinventory"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/lspwire"
	"lsp-trace/internal/managedprocess"
	"lsp-trace/internal/runtimeprofile"
	"lsp-trace/sessionruntime"
	"os"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

type joinedPaidPipe struct{ *inventoryPipePrivate }

func (p joinedPaidPipe) Teardown(ctx context.Context) managedprocess.TeardownObservation {
	obs := p.inventoryPipePrivate.Teardown(ctx)
	select {
	case <-p.done:
		obs.Census = managedprocess.GroupCensusObservation{Limit: 1, Bounded: true, Evidence: "owned pipe joined; no OS process"}
	case <-ctx.Done():
	}
	return obs
}

type refusingCompletion struct {
	ai.DurableStore
	t        *testing.T
	cause    error
	deadline time.Time
	paid     ai.InventoryJobStatus
	calls    int
}

func (p *refusingCompletion) CompleteRetainedAcquisition(ctx context.Context, run, head string, _ is.InventoryRetainedResultV1) (ai.InventoryJobStatus, error) {
	p.calls++
	if d, ok := ctx.Deadline(); !ok || !d.Equal(p.deadline) {
		p.t.Fatal("completion lost funded deadline")
	}
	st, e := p.JobStatus(ctx, run)
	if e != nil || st.Head != head {
		p.t.Fatal("paid head", e)
	}
	p.paid = st
	return ai.InventoryJobStatus{}, p.cause
}
func TestRetainedPaidCompletionFailure(t *testing.T) {
	// This is an explicit continuation fixture, not a test of the user's installed profiles.
	t.Setenv("HOME", censusF11ProtectedHome(t))
	t.Setenv(censusCallerFDEnv, "")
	t.Setenv(censusDurableCallerEnv, "")
	t.Setenv(censusDurableStoreEnv, "")
	ctx := context.Background()
	source, parent := censusF11Source(t, 1)
	if e := os.WriteFile(filepath.Join(source, "member00.go"), []byte("package owned\n\nfunc A0() {}\n"), 0600); e != nil {
		t.Fatal(e)
	}
	var out, diag bytes.Buffer
	args := append([]string{source, "--publication-root", parent}, publicCallerFunding(t)...)
	deps := productionCensusRunnerDependencies()
	deps.runOwnedInventory = func(o censusCLIOptions, out, diag io.Writer) int {
		return o.startWithConstruction(out, diag, func(ai.InventoryNativeBatchV1, time.Time, *managedprocess.OrdinaryLinuxPreparationV1) (sessionruntime.PrivateDiscoveryConstruction, error) {
			t.Fatal("explicit start attempted acquisition before continuation")
			return sessionruntime.PrivateDiscoveryConstruction{}, nil
		})
	}
	if code := runCensusWithDependencies(args, &out, &diag, deps); code != 0 {
		t.Fatal(code, diag.String())
	}
	var start censusOwnerView
	censusF11Decode(t, out.Bytes(), &start)
	root, dir, e := openSelectedCensusStore("", start.Store)
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	s := ai.DurableStore{Root: root, Directory: dir}
	before, e := s.JobStatus(ctx, start.RunID)
	if e != nil {
		t.Fatal(e)
	}
	probe := &refusingCompletion{DurableStore: s, t: t, cause: errors.New("injected completion failure")}
	// Use a provider that returns an observed empty symbol list. Conversion of
	// a detailed symbol/call graph is not a prerequisite of this boundary.
	in, stdin := io.Pipe()
	stdout, outpipe := io.Pipe()
	child := &inventoryPipePrivate{in: in, input: stdin, out: stdout, output: outpipe, done: make(chan struct{})}
	go func() {
		defer close(child.done)
		defer outpipe.Close()
		defer in.Close()
		r := lspwire.NewReader(in, lspwire.DefaultLimits())
		w := lspwire.NewWriter(outpipe, lspwire.DefaultLimits())
		for {
			m, e := r.Read()
			if e != nil || m.Method == "exit" {
				return
			}
			if len(m.ID) == 0 {
				continue
			}
			value := `null`
			switch m.Method {
			case "initialize":
				value = `{"capabilities":{"positionEncoding":"utf-16","documentSymbolProvider":true}}`
			case "textDocument/documentSymbol":
				child.queries.Add(1)
				value = `[]`
			}
			if w.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: m.ID, Result: []byte(value)}) != nil {
				return
			}
		}
	}()
	t.Cleanup(func() { child.Close(); <-child.done })
	var starts atomic.Int32
	starter := func() (sessionruntime.Starter, error) {
		return inventoryStartFuncPrivate(func(context.Context, managedprocess.Spec) (sessionruntime.Child, managedprocess.StartObservation) {
			starts.Add(1)
			return joinedPaidPipe{child}, managedprocess.StartObservation{Kind: managedprocess.StartStarted}
		}), nil
	}
	construct := func(b ai.InventoryNativeBatchV1, end time.Time, _ *managedprocess.OrdinaryLinuxPreparationV1) (sessionruntime.PrivateDiscoveryConstruction, error) {
		probe.deadline = end
		selector, e := runtimeprofile.Validate(runtimeprofile.Selector{TrustDomain: "public-acquisition", Workspace: b.Workspace, Profile: "gopls", EnvironmentReference: "cli"})
		if e != nil {
			t.Fatal(e)
		}
		return sessionruntime.PrivateDiscoveryConstruction{CaptureOwnedMethods: true, CaptureCallDirections: sessionruntime.PrivateCallsIncoming | sessionruntime.PrivateCallsOutgoing, Members: b.Members, Limits: is.NewInventoryNativeProfileV1().Limits, Deadline: end, Start: sessionruntime.StartRequest{Profile: runtimeprofile.Resolve(selector), LanguageID: "go", Deadline: end, Process: managedprocess.Spec{Path: "/never-executed/provider", Dir: b.Workspace}}, NewStarter: starter}, nil
	}
	err := censusAcquireInventoryBatch(ctx, s, start.RunID, start.Head, construct, probe)
	var stage *censusRetainedAcquireError
	if !errors.As(err, &stage) || stage.stage != censusAcquireCompleteRetained || errors.Unwrap(err) != probe.cause {
		refusal, _ := is.PrivateDiscoveryOperationRefusalV2(err)
		t.Fatalf("paid completion: got %v, want complete-retained with original cause (mock starts=%d queries=%d refusal=%+v)", err, starts.Load(), child.queries.Load(), refusal)
	}
	after, e := s.JobStatus(ctx, start.RunID)
	if e != nil {
		t.Fatal(e)
	}
	cost, vector, ok := is.InventoryRetainedBatchQuoteV1(16)
	a := after.Acquisition
	if !ok || before.Acquisition != nil || starts.Load() != 1 || child.queries.Load() != 1 || probe.calls != 1 || a == nil || a.Batches != 1 || a.Operations != 0 || a.Charged != vector || after.Used != before.Used+cost || a.Slot == nil || a.Slot.Disposition != "UNCERTAIN_SPENT" || a.Retained != 0 || a.Done || after.RetainedInput != nil || !reflect.DeepEqual(after, probe.paid) {
		t.Fatalf("unaccounted paid effects: starts=%d completions=%d before=%+v after=%+v", starts.Load(), probe.calls, before.Acquisition, a)
	}
	t.Logf("mock starts=%d completion attempts=%d; durable batches=%d used=%d->%d retained=%d disposition=%s", starts.Load(), probe.calls, a.Batches, before.Used, after.Used, a.Retained, a.Slot.Disposition)
}
