//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	ai "lsp-trace/internal/applicationinventory"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/lspwire"
	"lsp-trace/internal/managedprocess"
	"lsp-trace/sessionruntime"
)

// A second pair has the same token widths as the historical pair. Each
// response is dispatched from the incoming URI, not from an expected sequence.
func mixedRangeWire(t *testing.T, ws string, issued *[]folderInventoryReply, variant string) *folderInventoryWire {
	uri := func(n string) string { return (&url.URL{Scheme: "file", Path: filepath.Join(ws, n)}).String() }
	a, b := io.Pipe()
	c, d := io.Pipe()
	f := &folderInventoryWire{inventoryPipePrivate: &inventoryPipePrivate{in: a, input: b, out: c, output: d, done: make(chan struct{})}, checkout: uri("checkout.go"), price: uri("price.go")}
	go func() {
		defer close(f.done)
		r := lspwire.NewReader(a, lspwire.DefaultLimits())
		w := lspwire.NewWriter(d, lspwire.DefaultLimits())
		for n := 0; n < 128; n++ {
			m, e := r.Read()
			if e != nil || m.Method == "exit" {
				return
			}
			if len(m.ID) == 0 {
				continue
			}
			*issued = append(*issued, folderInventoryReply{method: m.Method, params: m.Params, id: string(m.ID)})
			x, y := f.checkout, f.price
			local := bytes.Contains(m.Params, []byte(uri("member00.go"))) || bytes.Contains(m.Params, []byte(uri("member01.go")))
			if local {
				x, y = uri("member00.go"), uri("member01.go")
			}
			caller, callee := "Checkout", "price"
			if local {
				caller, callee = "LocalRun", "local"
			}
			v, ok := namedFolderInventoryResponse(m, x, y, caller, callee)
			if !ok {
				return
			}
			if variant != "" && m.Method == "textDocument/documentSymbol" && (bytes.Contains(m.Params, []byte(f.checkout)) || bytes.Contains(m.Params, []byte(uri("member01.go")))) {
				v = []any{}
			}
			if variant != "" && m.Method == "textDocument/definition" && bytes.Contains(m.Params, []byte(x)) {
				r := folderInventoryItem(y, "price").SelectionRange
				v = []lsp.Location{{URI: y, Range: &r}, {URI: y, Range: &r}}
			}
			if local && !strings.HasPrefix(variant, "scoped") && variant != "" && strings.HasPrefix(m.Method, "callHierarchy/") {
				// Change only provider replies. Source, selections, D/R and requests are untouched.
				var p struct{ Item lsp.CallHierarchyItem }
				if json.Unmarshal(m.Params, &p) != nil {
					return
				}
				v = []any{}
				if m.Method == "callHierarchy/outgoingCalls" {
					switch {
					case variant == "wrong-target" && p.Item.URI == x:
						v = []lsp.CallHierarchyOutgoingCall{{To: p.Item, FromRanges: []lsp.Range{folderInventoryCallsite()}}}
					case variant == "reverse" && p.Item.URI == y:
						target := folderInventoryItem(x, "Checkout")
						target.Name = caller
						v = []lsp.CallHierarchyOutgoingCall{{To: target, FromRanges: []lsp.Range{p.Item.SelectionRange}}}
					}
				}
			}
			raw, e := json.Marshal(v)
			if e != nil {
				return
			}
			if w.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: m.ID, Result: raw}) != nil {
				return
			}
			f.mu.Lock()
			f.replies = append(f.replies, folderInventoryReply{m.Method, m.Params, raw, string(m.ID)})
			f.mu.Unlock()
		}
	}()
	t.Cleanup(func() { f.Close(); <-f.done })
	return f
}

func TestBarePublicStartMixedPartitions(t *testing.T) {
	runMixedRelationshipFixture(t, "")
}
func TestBareScopedPartitionMixed(t *testing.T) { runMixedRelationshipFixture(t, "scoped") }
func TestExplicitScopedPartitionMixed(t *testing.T) {
	runMixedRelationshipFixture(t, "scoped-explicit")
}
func TestPartitionIndependentDepths(t *testing.T) {
	for _, v := range []string{"scoped-down-zero", "scoped-up-zero"} {
		t.Run(v, func(t *testing.T) { runMixedRelationshipFixture(t, v) })
	}
}
func TestMixedRelationshipResponses(t *testing.T) {
	for _, v := range []string{"wrong-target", "reverse", "withheld"} {
		t.Run(v, func(t *testing.T) { runMixedRelationshipFixture(t, v) })
	}
}
func runMixedRelationshipFixture(t *testing.T, variant string) {
	home := censusF11ProtectedHome(t)
	t.Setenv("HOME", home)
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	for _, k := range []string{censusCallerFDEnv, censusDurableCallerEnv, censusDurableStoreEnv} {
		t.Setenv(k, "")
	}
	if e := os.WriteFile(filepath.Join(bin, "gopls"), []byte("not executable image"), 0700); e != nil {
		t.Fatal(e)
	}
	ws := folderInventoryTemp(t)
	files := map[string]string{"checkout.go": "package checkout\nfunc Checkout() int { return price() }\n", "price.go": "package checkout\nfunc price() int { return 7 }\n", "go.mod": "module controlled.example/checkout\n\ngo 1.26\n"}
	for i := 0; i < 14; i++ {
		files[fmt.Sprintf("member%02d.go", i)] = "package checkout\n"
	}
	files["member00.go"] = "package checkout\nfunc LocalRun() int { return local() }\n"
	files["member01.go"] = "package checkout\nfunc local() int { return 9}\n"
	for k, v := range files {
		if e := os.WriteFile(filepath.Join(ws, k), []byte(v), 0600); e != nil {
			t.Fatal(e)
		}
	}
	if variant == "process" {
		verifyBareCommand(t, ws, home, bin, files)
		return
	}
	var wires []*folderInventoryWire
	var issued [2][]folderInventoryReply
	starter := func() (sessionruntime.Starter, error) {
		if len(wires) >= 2 {
			t.Fatal("third provider")
		}
		w := mixedRangeWire(t, ws, &issued[len(wires)], variant)
		wires = append(wires, w)
		return terminalStarter{child: w}, nil
	}
	deps := productionCensusRunnerDependencies()
	deps.lookPath = func(string) (string, error) { return "/never-executed/provider", nil }
	deps.newStarter = starter
	var sizes []int
	deps.runOwnedInventory = func(o censusCLIOptions, out, diag io.Writer) int {
		return o.startWithConstruction(out, diag, func(b ai.InventoryNativeBatchV1, end time.Time, _ *managedprocess.OrdinaryLinuxPreparationV1) (sessionruntime.PrivateDiscoveryConstruction, error) {
			c, e := censusProductionInventoryConstruction(b, end, nil)
			sizes = append(sizes, len(c.Members))
			c.NewStarter = starter
			return c, e
		})
	}
	var out, diag bytes.Buffer
	args := []string{ws}
	if variant == "scoped-explicit" {
		args = []string{"--down-depth", "2", ws}
	}
	if variant == "scoped-down-zero" {
		args = []string{"--down-depth", "0", ws}
	}
	if variant == "scoped-up-zero" {
		args = []string{"--up-depth", "0", ws}
	}
	code := runCensusWithDependencies(args, &out, &diag, deps)
	for _, w := range wires {
		<-w.done
	}
	if !slices.Equal(sizes, []int{16, 1}) || len(wires) != 2 {
		t.Fatal(code, sizes, diag.String())
	}
	if variant == "" { // Four selected roots: prove the normal grant cannot cover the completion stages alone.
		var owner struct{ RunID string }
		var refusal struct {
			Schema, Reason, Action string
			Required, Limit        uint64
		}
		dec := json.NewDecoder(&diag)
		if code == 0 || out.Len() != 0 || dec.Decode(&owner) != nil || owner.RunID == "" || dec.Decode(&refusal) != nil || refusal.Schema != "lsp-trace.folder-completion-refusal.v1" || refusal.Action != "STOP" || refusal.Reason != "COMPLETION_STAGES_EXCEED_RUN_LIMIT" || refusal.Limit != 64<<20 || refusal.Required <= refusal.Limit {
			t.Fatal("expected quantified pre-task refusal", refusal, code)
		}
		t.Logf("completion stages alone require %d bytes; limit %d", refusal.Required, refusal.Limit)
		return
	}
	if code != 0 {
		t.Fatal(diag.String())
	}
	verifyScopedRanges(t, ws, home, files, issued, out.Bytes(), variant)
}
