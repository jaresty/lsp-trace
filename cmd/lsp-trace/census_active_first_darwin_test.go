package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	ai "lsp-trace/internal/applicationinventory"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/lspwire"
	"lsp-trace/internal/managedprocess"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/runtimeprofile"
	"lsp-trace/sessionruntime"
	"os"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

func TestBareOwnerFirstRetainedUnit(t *testing.T) {
	t.Setenv("HOME", censusF11ProtectedHome(t))
	t.Setenv("PATH", t.TempDir())
	t.Setenv(censusCallerFDEnv, "")
	t.Setenv(censusDurableCallerEnv, "")
	t.Setenv(censusDurableStoreEnv, "")
	src, _ := censusF11Source(t, 300)
	for i := 0; i < 300; i++ {
		if err := os.WriteFile(filepath.Join(src, fmt.Sprintf("member%02d.go", i)), []byte("package owner\nfunc Marker() {}\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var bound atomic.Value
	in, stdin := io.Pipe()
	stdout, outpipe := io.Pipe()
	child := &inventoryPipePrivate{in: in, input: stdin, out: stdout, output: outpipe, done: make(chan struct{})}
	go func() {
		defer close(child.done)
		defer in.Close()
		defer outpipe.Close()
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
				var p struct{ TextDocument struct{ URI string } }
				if err := json.Unmarshal(m.Params, &p); err != nil || p.TextDocument.URI != bound.Load() {
					t.Errorf("documentSymbol target: %s, want %s", m.Params, bound.Load())
				}
				value = `[{"name":"Marker","kind":12,"range":{"start":{"line":1,"character":0},"end":{"line":1,"character":16}},"selectionRange":{"start":{"line":1,"character":5},"end":{"line":1,"character":11}}}]`
			}
			if w.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: m.ID, Result: []byte(value)}) != nil {
				return
			}
		}
	}()
	t.Cleanup(func() { child.Close(); in.Close(); outpipe.Close(); <-child.done })
	var starts atomic.Int32
	construct := func(b ai.InventoryNativeBatchV1, end time.Time, _ *managedprocess.OrdinaryLinuxPreparationV1) (sessionruntime.PrivateDiscoveryConstruction, error) {
		if len(b.Members) != 1 || b.Members[0].URI == "" {
			t.Fatal("missing bound member")
		}
		bound.Store(b.Members[0].URI)
		selector, e := runtimeprofile.Validate(runtimeprofile.Selector{TrustDomain: "public-acquisition", Workspace: b.Workspace, Profile: "gopls", EnvironmentReference: "cli"})
		if e != nil {
			t.Fatal(e)
		}
		return sessionruntime.PrivateDiscoveryConstruction{CaptureOwnedMethods: true, CaptureCallDirections: sessionruntime.PrivateCallsIncoming | sessionruntime.PrivateCallsOutgoing, Members: b.Members, Limits: is.NewInventoryNativeProfileV1().Limits, Deadline: end, Start: sessionruntime.StartRequest{Profile: runtimeprofile.Resolve(selector), LanguageID: "go", Deadline: end, Process: managedprocess.Spec{Path: "/never-executed/provider", Dir: b.Workspace}}, NewStarter: func() (sessionruntime.Starter, error) {
			return inventoryStartFuncPrivate(func(context.Context, managedprocess.Spec) (sessionruntime.Child, managedprocess.StartObservation) {
				starts.Add(1)
				return joinedPaidPipe{child}, managedprocess.StartObservation{Kind: managedprocess.StartStarted}
			}), nil
		}}, nil
	}
	deps := productionCensusRunnerDependencies()
	deps.runOwnedInventory = func(o censusCLIOptions, out, diag io.Writer) int {
		return o.startWithConstruction(out, diag, construct)
	}
	var out, diag bytes.Buffer
	code := runCensusWithDependencies([]string{src}, &out, &diag, deps)
	if child.queries.Load() != 1 {
		t.Fatalf("bare.first.documentSymbol: got %d want 1 (code=%d diag=%s)", child.queries.Load(), code, &diag)
	}
	if code != 0 {
		t.Fatalf("start=%d diag=%s", code, &diag)
	}
	var v censusOwnerView
	censusF11Decode(t, out.Bytes(), &v)
	h, vec, ok := is.InventoryRetainedBatchQuoteV1(1)
	if !ok || h != 56688640 || starts.Load() != 1 || v.Acquisition == nil || v.Acquisition.Retained != 1 || v.Acquisition.Batches != 1 || v.Acquisition.BatchQueries != 1 || v.Acquisition.Charged != vec || v.Acquisition.Done || !v.Acquisition.Prefix.Valid() || v.Enumeration.Counts.Selected != 300 || v.Admissions != 0 {
		t.Fatalf("first retained incomplete: %+v", v)
	}
	root, err := publication.OpenRoot(v.Store)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	raw, err := publication.ReadObject(root, "inventory-retained-batch-", v.Acquisition.Prefix)
	if err != nil {
		t.Fatal(err)
	}
	var record struct {
		RunID    string
		Evidence is.InventoryRetainedBatchEvidenceV1
	}
	if err = json.Unmarshal(raw, &record); err != nil || record.RunID != v.RunID || record.Evidence.RunID != v.RunID || len(record.Evidence.Families) != 5 {
		t.Fatal("retained record identity or family count", err)
	}
	wantURI := bound.Load()
	first := record.Evidence.Families[0]
	if first.URI != wantURI || first.Family != "SYMBOLS" || first.Disposition != "OBSERVED" || first.Generation == 0 || first.RequestID == 0 {
		t.Fatalf("retained symbols: %+v", first)
	}
	if _, err := publication.ReadObject(root, "inventory-retained-original-", first.Original); err != nil {
		t.Fatal(err)
	}
	for _, f := range record.Evidence.Families[1:] {
		if f.URI != wantURI || f.Disposition != "UNATTEMPTED" && f.Disposition != "UNSUPPORTED" {
			t.Fatalf("unperformed query reported as evidence: %+v", f)
		}
	}
	out.Reset()
	diag.Reset()
	if code := runCensusOwnerOperation(v.Operations["status"][3:], nil, &out, &diag); code != 0 {
		t.Fatal(code, &diag)
	}
	var status censusOwnerView
	censusF11Decode(t, out.Bytes(), &status)
	if !reflect.DeepEqual(v, status) || child.queries.Load() != 1 || starts.Load() != 1 {
		t.Fatal("status issued or mutated")
	}
	t.Logf("retained=%d prefix=%s done=%t members=%d starts=%d documentSymbol=%d aggregate=%d", v.Acquisition.Retained, v.Acquisition.Prefix.ID, v.Acquisition.Done, v.Enumeration.Counts.Selected, starts.Load(), child.queries.Load(), v.Used)
}
