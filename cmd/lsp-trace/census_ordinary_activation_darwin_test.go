//go:build darwin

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
	"reflect"
	"testing"

	ai "lsp-trace/internal/applicationinventory"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/scopejob"
	"lsp-trace/sessionruntime"
)

func TestOrdinaryAcquisitionAllowancePresence(t *testing.T) {
	for _, c := range []struct {
		args             []string
		present, invalid bool
	}{{nil, false, false}, {[]string{"--acquisition-bytes=67108864"}, true, false}, {[]string{"--acquisition-bytes", "0"}, false, true}} {
		o, err := parseCensusCLIOptions(append([]string{"census", "."}, c.args...))
		if (err != nil) != c.invalid || err == nil && (o.AcquisitionBytes != 64<<20 || o.AcquisitionBytesExplicit != c.present) {
			t.Fatalf("args=%v got %d present=%v err=%v", c.args, o.AcquisitionBytes, o.AcquisitionBytesExplicit, err)
		}
	}
}

func TestRemovedAcquisitionLifetimeRefusedBeforeDispatch(t *testing.T) {
	root := t.TempDir()
	deps := productionCensusRunnerDependencies()
	owned, ops, peers := 0, 0, 0
	deps.runOwnedInventory = func(censusCLIOptions, io.Writer, io.Writer) int { owned++; return 0 }
	deps.runOwnedOperation = func([]string, io.Reader, io.Writer, io.Writer) int { ops++; return 0 }
	deps.newStarter = func() (sessionruntime.Starter, error) { peers++; return nil, fmt.Errorf("unexpected peer") }
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	decl, err := defaultCensusDeclaration()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(decl)
	if err != nil {
		t.Fatal(err)
	}
	folder := []string{".", "--publication-root", root}
	for _, route := range []struct {
		name       string
		args       []string
		fd, caller string
	}{
		{"ordinary", folder, "", ""},
		{"explicit-workspace", []string{"--workspace", root, "--server", "no-peer", "--publication-root", root}, "", ""},
		{"connected", folder, fmt.Sprint(r.Fd()), ""},
		{"declared-caller", folder, "", string(raw)},
		{"durable", []string{"durable", "status", "run", "--store", root}, "", ""},
		{"job-status", []string{"job-status"}, "", ""},
	} {
		t.Run(route.name, func(t *testing.T) {
			t.Setenv(censusCallerFDEnv, route.fd)
			t.Setenv(censusDurableCallerEnv, route.caller)
			for _, flags := range [][]string{{"-acquisition-byte-limit", "67108864"}, {"--acquisition-byte-limit", "1"}, {"-acquisition-byte-limit=2"}, {"--acquisition-byte-limit=1"}, {"--acquisition-byte-limit=1", "-acquisition-byte-limit", "2"}} {
				var out, diag bytes.Buffer
				args := append(append([]string{}, route.args...), flags...)
				code := runCensusWithDependencies(args, &out, &diag, deps)
				var d struct{ Stage string }
				if code == 0 || out.Len() != 0 || json.Unmarshal(diag.Bytes(), &d) != nil || d.Stage != string(censusStageSyntax) {
					t.Fatal(args, code, out.String(), diag.String())
				}
			}
		})
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 || owned != 0 || ops != 0 || peers != 0 {
		t.Fatal("pre-dispatch side effect", entries, owned, ops, peers, err)
	}
}

func TestExplicitDefaultBatchControls(t *testing.T) {
	for _, tc := range []struct {
		flag         string
		batch, query bool
	}{{"--acquisition-batches=0", true, false}, {"--acquisition-queries=16", false, true}} {
		o, err := parseCensusCLIOptions([]string{"census", ".", tc.flag})
		if err != nil || o.AcquisitionBytesExplicit || o.AcquisitionBatchesExplicit != tc.batch || o.AcquisitionQueriesExplicit != tc.query {
			t.Fatalf("lost explicit control %s: %v", tc.flag, err)
		}
	}
}

func TestPublicOrdinaryFolderActivation(t *testing.T) {
	for _, tc := range []string{"explicit-query-shortfall", "funded"} {
		t.Run(tc, func(t *testing.T) { publicOrdinaryActivation(t, tc == "funded") })
	}
}
func publicOrdinaryActivation(t *testing.T, funded bool) {
	t.Setenv("HOME", censusF11ProtectedHome(t))
	t.Setenv(censusCallerFDEnv, "")
	t.Setenv(censusDurableCallerEnv, "")
	t.Setenv(censusDurableStoreEnv, "")
	src, parent := censusF11Source(t, 0)
	git := func(args ...string) {
		t.Helper()
		c := exec.Command("git", args...)
		c.Dir = src
		if b, e := c.CombinedOutput(); e != nil {
			t.Fatalf("git: %v %s", e, b)
		}
	}
	git("init", "-q")
	want := map[string]int{}
	for _, kind := range []string{"tracked", "untracked"} {
		for i := 0; i < 150; i++ {
			name := fmt.Sprintf("%s-%03d.go", kind, i)
			want[name]++
			if e := os.WriteFile(filepath.Join(src, name), []byte("package example\n"), 0600); e != nil {
				t.Fatal(e)
			}
		}
		if kind == "tracked" {
			git("add", "--", ".")
		}
	}
	var out, diag bytes.Buffer
	deps := productionCensusRunnerDependencies()
	deps.lookPath = func(string) (string, error) { t.Fatal("provider lookup"); return "", nil }
	deps.newStarter = func() (sessionruntime.Starter, error) { t.Fatal("provider starter"); return nil, nil }
	deps.newManager = func(sessionruntime.Config) (*sessionruntime.Manager, error) {
		t.Fatal("provider manager")
		return nil, nil
	}
	deps.runNativeCatalog = func(censusCLIOptions, censusCoreConfig, io.Writer, io.Writer) int {
		t.Fatal("native dispatch")
		return 1
	}
	args := []string{src}
	if !funded {
		args = append(args, "--acquisition-queries=16")
	}
	if funded {
		args = append(args, "--publication-root", parent, "--machine", "--acquisition-bytes", "1073741824", "--acquisition-batches", "1", "--acquisition-queries", "16")
	}
	if code := runCensusWithDependencies(args, &out, &diag, deps); code != 0 {
		t.Fatalf("start=%d %s", code, &diag)
	}
	var v censusOwnerView
	censusF11Decode(t, out.Bytes(), &v)
	if v.Phase != "ReadyForAcquisition" {
		t.Fatalf("ordinary.phase: got %s want ReadyForAcquisition", v.Phase)
	}
	if v.Status != "READY" || v.Enumeration == nil || !v.Enumeration.Closed || !v.Enumeration.DenominatorComplete || v.Enumeration.UnknownRemainder || v.Enumeration.Counts.Selected != 300 || v.Admissions != 0 {
		t.Fatalf("ordinary.closure: %+v", v)
	}
	offer := []string{"lsp-trace", "census", "durable", "acquire", v.RunID, v.Head, "--store", v.Store}
	if !funded {
		b := v.NextOperationBudget
		_, shown := v.Operations["acquire"]
		if shown || v.Capability != "PAUSED_BUDGET_SHORTFALL" || b == nil || b.Operation != "acquire-retain" || b.Currency != "H_LOGICAL_BYTES" || b.Required != 481853440 || b.Remaining != 67108864 || b.Shortfall != 414744576 {
			t.Fatalf("bare.shortfall: budget=%+v ops=%v", b, v.Operations)
		}
	} else if !reflect.DeepEqual(v.Operations["acquire"], offer) {
		t.Fatalf("ordinary.offer: %v", v.Operations)
	}
	files, e := filepath.Glob(filepath.Join(v.Store, "inventory-scope-"+v.RunID, "segment-*.json"))
	if e != nil {
		t.Fatal(e)
	}
	if len(files) != 3 {
		t.Fatalf("ordinary.segments: %d", len(files))
	}
	got := map[string]int{}
	for _, f := range files {
		raw, e := os.ReadFile(f)
		if e != nil {
			t.Fatal(e)
		}
		var s struct{ Batch scopejob.EnumerationBatch }
		if e = json.Unmarshal(raw, &s); e != nil {
			t.Fatal(e)
		}
		for _, r := range s.Batch.Records {
			if r.Role == "SUPPORTED_UNACQUIRED" {
				got[r.Path]++
			}
		}
	}
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("ordinary.membership: got %v want %v", got, want)
	}
	root, err := publication.OpenRoot(v.Store)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	store := ai.DurableStore{Root: root, Directory: v.Store}
	if _, err = store.NativeDiscoveryBatchV1(context.Background(), v.RunID, "sha256:wrong-head"); err == nil {
		t.Fatal("stale retained preview accepted")
	}
	batch, err := store.NativeDiscoveryBatchV1(context.Background(), v.RunID, v.Head)
	if !funded {
		if err == nil {
			t.Fatal("bare shortfall admitted")
		}
	} else if err != nil || batch.RunID != v.RunID || batch.Head != v.Head || !batch.Retained || len(batch.Members) != 1 || batch.Ordinal != 0 || batch.Counts.Selected != 300 {
		t.Fatalf("ordinary.retained-preview: %+v err=%v", batch, err)
	}
	out.Reset()
	diag.Reset()
	if code := runCensusOwnerOperation([]string{"status", v.RunID, "--store", v.Store}, nil, &out, &diag); code != 0 {
		t.Fatalf("status=%d %s", code, &diag)
	}
	var reopened censusOwnerView
	censusF11Decode(t, out.Bytes(), &reopened)
	if !reflect.DeepEqual(reopened, v) {
		t.Fatal("ordinary.status changed")
	}
	t.Logf("ordinary closure: segments=%d names=%d offered=%v admissions=%d used=%d", len(files), len(got), v.Operations["acquire"], v.Admissions, v.Used)
}
