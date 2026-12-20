//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"crypto/sha256"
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
// The numbered-folder arms differ only in the number of distinct source roots.
func numberedFolder(arm string) (sources, roots int) {
	switch strings.TrimPrefix(arm, "process-") {
	case "sparse48":
		if os.Getenv("CENSUS_DENSE_REFERENCE_PEER") == "1" {
			return denseProfile().sources, 8
		}
		if os.Getenv(freshTerminalFixture) == "1" {
			return 48, 4
		}
		if os.Getenv("CENSUS_513") != "" {
			return 8192, 4
		}
		return 47, 4
	case "sparse600":
		return 599, 4
	case "nine":
		return 8, 4
	case "fifteen":
		return 51, 15
	case "prep35":
		if os.Getenv("PINNED_CAPTURE_BARRIER") == "proposal" {
			if os.Getenv("REVIEW_CONTROL") == "larger" {
				return 98, 48
			}
			return 98, 45
		}
		return 98, 35
	case "aggregate":
		return 98, 33
	case "packets", "packets-capped":
		return 98, 26
	}
	return 0, 0
}

type denseFixtureProfile struct {
	sources, firstRef int
	targets           [8]int
	ranges            [4]int
}

func denseProfile() denseFixtureProfile {
	switch os.Getenv("CENSUS_TEST_DENSE_LAYOUT") {
	case "clustered":
		return denseFixtureProfile{48, 16, [8]int{0, 1, 2, 3, 4, 5, 6, 7}, [4]int{8, 0, 0, 0}}
	case "", "distributed":
		return denseFixtureProfile{49, 8, [8]int{0, 1, 16, 17, 32, 33, 47, 48}, [4]int{2, 2, 2, 2}}
	default:
		panic("unknown controlled dense fixture layout")
	}
}

func selectedNumberedSource(arm string, k int) bool {
	if strings.TrimPrefix(arm, "process-") == "sparse48" {
		if os.Getenv(freshTerminalFixture) == "1" {
			if os.Getenv("CENSUS_DENSE_REFERENCE_PEER") == "1" {
				for _, target := range denseProfile().targets {
					if k == target {
						return true
					}
				}
				return false
			}
			return k >= 0 && k < 8
		}
		return k >= 0 && k < 4
	}
	if strings.TrimPrefix(arm, "process-") == "sparse600" {
		return k == 0 || k == 151 || k == 310 || k == 598
	}
	sources, _ := numberedFolder(arm)
	if k < 0 || k >= sources {
		return false
	}
	if strings.TrimPrefix(arm, "process-") == "prep35" {
		if os.Getenv("PINNED_CAPTURE_BARRIER") == "proposal" {
			if os.Getenv("REVIEW_CONTROL") == "larger" {
				return k%16 < 7 || k%16 == 7 && k < 64
			}
			return k%16 < 7 || k == 7
		}
		return k%16 < 5 || (k%16 == 5 && k < 48)
	}
	if strings.TrimPrefix(arm, "process-") == "aggregate" {
		return k%16 < 5 || k == 5
	}
	return k%16 < 4
}
func mixedRangeWire(t *testing.T, ws string, issued *[]folderInventoryReply, variant string) *folderInventoryWire {
	uri := func(n string) string { return (&url.URL{Scheme: "file", Path: filepath.Join(ws, n)}).String() }
	a, b := io.Pipe()
	c, d := io.Pipe()
	f := &folderInventoryWire{inventoryPipePrivate: &inventoryPipePrivate{in: a, input: b, out: c, output: d, done: make(chan struct{})}, checkout: uri("checkout.go"), price: uri("price.go")}
	go func() {
		defer close(f.done)
		r := lspwire.NewReader(a, lspwire.DefaultLimits())
		w := lspwire.NewWriter(d, lspwire.DefaultLimits())
		// Keep the original selector inodes alive. A replace-and-restore CAS
		// cannot masquerade as unchanged bytes or reuse a pinned inode.
		var pinned []*os.File
		defer func() {
			for _, f := range pinned {
				f.Close()
			}
		}()
		limit := 128
		if hundredConfirmedFixture() {
			limit += 4 * candidateFixtureCount()
		}
		if os.Getenv("CENSUS_TEST_DENSE_COUNT") == "1" {
			limit += candidateFixtureCount()
		}
		noteWire := func(direction string) {
			if os.Getenv("CENSUS_PARTITION_GROUP_TEST") != "1" {
				return
			}
			f, e := os.OpenFile(os.Getenv("PARTITION_COMMAND_PEER_LOG")+".wire", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
			if e != nil {
				os.Exit(7)
			}
			_, e = f.WriteString(direction + "\n")
			if ce := f.Close(); e != nil || ce != nil {
				os.Exit(7)
			}
		}
		compact := os.Getenv(compactOrdinaryFixture) == "1"
		firstReference := true
		for n := 0; compact || n < limit; n++ {
			m, e := r.Read()
			if e == nil {
				noteWire("in:" + m.Method)
			}
			if e != nil || m.Method == "exit" {
				return
			}
			if os.Getenv("CENSUS_TEST_RESPONSIVE_SLOW") == "1" && (m.Method == "textDocument/definition" || m.Method == "textDocument/references" || m.Method == "callHierarchy/incomingCalls" || m.Method == "callHierarchy/outgoingCalls") {
				start := time.Now()
				time.Sleep(4 * time.Second)
				f, err := os.OpenFile(os.Getenv("PARTITION_COMMAND_PEER_LOG")+".timings", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
				if err != nil {
					return
				}
				_, err = fmt.Fprintf(f, "%s %d\n", m.Method, time.Since(start).Milliseconds())
				if closeErr := f.Close(); err != nil || closeErr != nil {
					return
				}
			}
			if m.Method == "textDocument/prepareCallHierarchy" && os.Getenv("PARTITION_GROUP_STALL_PREPARE") == "1" {
				var q lsp.PrepareCallHierarchyParams
				if json.Unmarshal(m.Params, &q) == nil && q.Position.Line == 2 {
					if err := os.WriteFile(os.Getenv("PARTITION_COMMAND_PEER_LOG")+".stalled", []byte("prepare:2"), 0600); err != nil {
						return
					}
					_, _ = io.Copy(io.Discard, a)
					return
				}
			}
			if arm := os.Getenv("CENSUS_TEST_OUTGOING_DISPOSITION"); arm != "" && m.Method == "callHierarchy/outgoingCalls" {
				var q struct{ Item lsp.CallHierarchyItem }
				if json.Unmarshal(m.Params, &q) != nil {
					return
				}
				if filepath.Base(q.Item.URI) == "s017.go" && q.Item.Name == "f0017" {
					if arm == "disconnect" {
						return
					}
					if w.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: m.ID, Result: json.RawMessage("[]")}) != nil {
						return
					}
					continue
				}
			}
			if log := os.Getenv("CENSUS_TEST_FAILED_PREPARE_LOG"); log != "" && m.Method == "textDocument/prepareCallHierarchy" && (os.Getenv("CENSUS_TEST_FAILED_PREPARE_KIND") != "single" || bytes.Contains(m.Params, []byte("/s016.go\""))) {
				f, err := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
				if err != nil {
					return
				}
				err = json.NewEncoder(f).Encode(m.Params)
				if ce := f.Close(); err != nil || ce != nil {
					return
				}
				// Keep the first-error diagnostic arms on the refusal path after earlier replies.
				kind := os.Getenv("CENSUS_TEST_FAILED_PREPARE_KIND")
				if (kind == "disconnect" || kind == "standard" || kind == "custom") && bytes.Contains(m.Params, []byte("/s020.go\"")) {
					return
				}
				code := -32602
				if bytes.Contains(m.Params, []byte("/s020.go\"")) {
					switch kind {
					case "stop-no-item":
						if w.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: m.ID, Result: json.RawMessage("[]")}) != nil {
							return
						}
						continue
					case "stop-category":
						code = -32801
					}
				}
				if os.Getenv("CENSUS_TEST_FAILED_PREPARE_KIND") == "custom" {
					code = -31999
				}
				if w.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: m.ID, Error: &lspwire.RPCError{Code: code, Message: "PRIVATE_TEST_ERROR_MARKER"}}) != nil {
					return
				}
				continue
			}
			if m.Method == "shutdown" && os.Getenv("PARTITION_GROUP_DROP_ACK") == "1" {
				if os.WriteFile(os.Getenv("PARTITION_COMMAND_PEER_LOG")+".dropped", []byte("shutdown"), 0600) != nil {
					return
				}
				continue
			}
			if m.Method == "shutdown" {
				switch os.Getenv("INDEXED_STDERR_FIXTURE") {
				case "partial-ack":
					if _, err := os.Stdout.WriteString("Content-Length: 32\r\n\r\n{"); err != nil {
						return
					}
					fallthrough
				case "no-ack":
					continue
				}
			}
			if dir := os.Getenv("CENSUS_TEST_SUPPLY_HASH_DIR"); dir != "" && m.Method == "textDocument/didOpen" {
				var q struct{ TextDocument struct{ URI, Text string } }
				if json.Unmarshal(m.Params, &q) != nil {
					return
				}
				f, err := os.OpenFile(filepath.Join(dir, fmt.Sprint(os.Getpid())), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
				if err != nil {
					return
				}
				err = json.NewEncoder(f).Encode([2]string{q.TextDocument.URI, fmt.Sprintf("%x", sha256.Sum256([]byte(q.TextDocument.Text)))})
				ce := f.Close()
				if err != nil || ce != nil {
					return
				}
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
			if compact && !ok && (m.Method == "callHierarchy/outgoingCalls" || m.Method == "callHierarchy/incomingCalls") {
				v, ok = []any{}, true
			}
			if !ok {
				return
			}
			if variant != "" && m.Method == "textDocument/documentSymbol" && (bytes.Contains(m.Params, []byte(f.checkout)) || bytes.Contains(m.Params, []byte(uri("member01.go")))) {
				v = []any{}
			}
			if os.Getenv("CENSUS_PARTITION_GROUP_TEST") == "1" && m.Method == "textDocument/documentSymbol" && !bytes.Contains(m.Params, []byte(uri("member00.go"))) {
				v = []lsp.DocumentSymbol{}
			}
			if os.Getenv(candidateHoldFixture) == "1" && bytes.Contains(m.Params, []byte(uri("member00.go"))) {
				switch m.Method {
				case "textDocument/documentSymbol":
					rows := v.([]lsp.DocumentSymbol)
					for line := uint32(2); line <= uint32(candidateFixtureCount()); line++ {
						s := lsp.Position{Line: line, Character: 5}
						rows = append(rows, lsp.DocumentSymbol{Name: fmt.Sprintf("B%02d", line), Kind: 12, Range: lsp.Range{Start: lsp.Position{Line: line}, End: lsp.Position{Line: line, Character: 13}}, SelectionRange: lsp.Range{Start: s, End: lsp.Position{Line: line, Character: 8}}})
					}
					v = rows
				case "textDocument/prepareCallHierarchy":
					var q lsp.PrepareCallHierarchyParams
					if json.Unmarshal(m.Params, &q) != nil {
						return
					}
					if q.Position.Line != 1 {
						v = []lsp.CallHierarchyItem{}
					}
					if hundredConfirmedFixture() && q.Position.Line >= 2 && q.Position.Line <= 100 && (!compact || q.Position.Line < 100) || q.Position.Line == 17 && os.Getenv("CENSUS_TEST_B17") == "1" || q.Position.Line == 18 && os.Getenv("CENSUS_TEST_B18") == "1" {
						item := folderInventoryItem(x, "price")
						item.Name = fmt.Sprintf("B%02d", q.Position.Line)
						item.Range = lsp.Range{Start: lsp.Position{Line: q.Position.Line}, End: lsp.Position{Line: q.Position.Line, Character: 13}}
						item.SelectionRange = lsp.Range{Start: q.Position, End: lsp.Position{Line: q.Position.Line, Character: 8}}
						v = []lsp.CallHierarchyItem{item}
					}
				case "callHierarchy/outgoingCalls", "callHierarchy/incomingCalls":
					v = []any{}
				}
			}
			if os.Getenv("CENSUS_TEST_CANDIDATE_ABC") == "1" && bytes.Contains(m.Params, []byte(uri("member02.go"))) {
				switch m.Method {
				case "textDocument/documentSymbol":
					var symbols []lsp.DocumentSymbol
					for i := 1; i <= 16; i++ {
						name := fmt.Sprintf("B%02d", i)
						if i == 16 {
							name = "C16"
						}
						line := uint32(i)
						symbols = append(symbols, lsp.DocumentSymbol{Name: name, Kind: 12, Range: lsp.Range{Start: lsp.Position{Line: line}, End: lsp.Position{Line: line, Character: 13}}, SelectionRange: lsp.Range{Start: lsp.Position{Line: line, Character: 5}, End: lsp.Position{Line: line, Character: 8}}})
					}
					v = symbols
				case "textDocument/prepareCallHierarchy":
					v = []lsp.CallHierarchyItem{}
				}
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
			if sources, _ := numberedFolder(variant); sources > 0 {
				var p struct {
					TextDocument struct{ URI string }
					Item         lsp.CallHierarchyItem
				}
				if len(m.Params) > 0 && json.Unmarshal(m.Params, &p) != nil {
					return
				}
				u := p.TextDocument.URI
				if u == "" {
					u = p.Item.URI
				}
				var k int
				_, err := fmt.Sscanf(filepath.Base(u), "s%03d.go", &k)
				ok := err == nil && selectedNumberedSource(variant, k)
				item := folderInventoryItem(u, "price")
				item.Name = fmt.Sprintf("f%04d", k)
				if (variant == "aggregate" || variant == "prep35") && k == 0 {
					item.Range.End.Character = 34
				}
				switch m.Method {
				case "textDocument/documentSymbol":
					v = []any{}
					if ok {
						v = []lsp.DocumentSymbol{{Name: item.Name, Kind: item.Kind, Range: item.Range, SelectionRange: item.SelectionRange}}
					}
				case "textDocument/prepareCallHierarchy":
					v = []lsp.CallHierarchyItem{}
					if ok {
						v = []lsp.CallHierarchyItem{item}
					}
				case "textDocument/definition", "textDocument/references", "callHierarchy/outgoingCalls", "callHierarchy/incomingCalls":
					v = []any{}
					if os.Getenv("CENSUS_DENSE_REFERENCE_PEER") == "1" && variant == "sparse48" && ok && m.Method == "textDocument/references" {
						profile := denseProfile()
						locations := make([]lsp.Location, 0, 48-profile.firstRef)
						for file := profile.firstRef; file < 48; file++ {
							line := uint32(1)
							if selectedNumberedSource(variant, file) {
								line++
							}
							for _, target := range profile.targets {
								if target == k {
									break
								}
								line++
							}
							span := lsp.Range{Start: lsp.Position{Line: line, Character: 8}, End: lsp.Position{Line: line, Character: 13}}
							locations = append(locations, lsp.Location{URI: uri(fmt.Sprintf("s%03d.go", file)), Range: &span})
						}
						v = locations
					}
					if (variant == "aggregate" || variant == "prep35") && ok && k == 0 && m.Method == "callHierarchy/outgoingCalls" {
						peer := folderInventoryItem(uri("s001.go"), "price")
						peer.Name = "f0001"
						site := lsp.Range{Start: lsp.Position{Line: 1, Character: 26}, End: lsp.Position{Line: 1, Character: 31}}
						v = []lsp.CallHierarchyOutgoingCall{{To: peer, FromRanges: []lsp.Range{site}}}
					}
				}
			}
			if os.Getenv("CENSUS_TEST_OVERSIZE_OUTGOING") == "1" && m.Method == "callHierarchy/outgoingCalls" {
				item := folderInventoryItem(uri("member00.go"), "price")
				item.Name = strings.Repeat("x", 65537)
				v = []lsp.CallHierarchyOutgoingCall{{To: item}}
			}
			if os.Getenv(boundOrdinaryFixture) == "1" && (m.Method == "textDocument/definition" || m.Method == "textDocument/prepareCallHierarchy") {
				var q lsp.PrepareCallHierarchyParams
				if json.Unmarshal(m.Params, &q) != nil {
					return
				}
				item := boundOrdinaryItem(uri("member00.go"))
				if q.TextDocument.URI == item.URI {
					switch {
					case m.Method == "textDocument/definition":
						v = []lsp.Location{}
						if q.Position.Line == 1 {
							v = []lsp.Location{{URI: item.URI, Range: &item.SelectionRange}}
							noteWire(fmt.Sprintf("definition:%s:%d:%d->%d:%d", m.ID, q.Position.Line, q.Position.Character, item.SelectionRange.Start.Line, item.SelectionRange.Start.Character))
						}
					case q.Position == item.SelectionRange.Start:
						v = []lsp.CallHierarchyItem{item}
						noteWire(fmt.Sprintf("prepare:%s:%d:%d:%s", m.ID, q.Position.Line, q.Position.Character, item.Name))
					}
				}
			}
			if compact && firstReference && m.Method == "textDocument/references" {
				firstReference = false
				r := lsp.Range{Start: lsp.Position{Line: 2, Character: 5}, End: lsp.Position{Line: 2, Character: 8}}
				v = []lsp.Location{{URI: uri("member00.go"), Range: &r}}
			}
			raw, e := json.Marshal(v)
			if compact && m.Method == "textDocument/documentSymbol" && bytes.Contains(m.Params, []byte(uri("member00.go"))) && len(raw) > 1000 {
				const target = 44063
				if len(raw)+12 > target || !bytes.HasPrefix(raw, []byte("[{")) {
					return
				}
				raw = append(append(append([]byte{}, raw[:2]...), []byte(`"detail":"`+strings.Repeat("x", target-len(raw)-12)+`",`)...), raw[2:]...)
			}
			if e != nil {
				return
			}
			if mode := os.Getenv("INDEXED_STDERR_FIXTURE"); (mode == "paired" || mode == "acquisition-only") && m.Method == "textDocument/documentSymbol" {
				if w.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: m.ID, Error: &lspwire.RPCError{Code: -32603, Message: "private-fixture-message"}}) != nil {
					return
				}
				continue
			}
			if w.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: m.ID, Result: raw}) != nil {
				return
			}
			noteWire("out:" + m.Method)
			if os.Getenv("CENSUS_PARTITION_GROUP_TEST") == "1" && (m.Method == "initialize" || m.Method == "shutdown" || m.Method == "textDocument/prepareCallHierarchy") {
				var p lsp.PrepareCallHierarchyParams
				if m.Method == "textDocument/prepareCallHierarchy" && json.Unmarshal(m.Params, &p) != nil {
					return
				}
				cursors, err := filepath.Glob(filepath.Join(os.Getenv("HOME"), "Library/Application Support/lsp-trace/census/durable-quota-v1/inventory-folder-cursor-v2-*.json"))
				if err != nil || len(cursors) != 1 {
					return
				}
				run := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(cursors[0]), "inventory-folder-cursor-v2-"), ".json")
				selectors := []string{cursors[0], filepath.Join(filepath.Dir(cursors[0]), "inventory-run-"+run+".json")}
				for i, path := range selectors {
					if len(pinned) == i {
						f, e := os.Open(path)
						if e != nil {
							return
						}
						pinned = append(pinned, f)
					}
					original, e := pinned[i].Stat()
					current, ce := os.Stat(path)
					if e != nil || ce != nil || !os.SameFile(original, current) {
						os.Exit(5)
					}
				}
				if m.Method != "textDocument/prepareCallHierarchy" {
					continue
				}
				head, err := os.ReadFile(cursors[0])
				if err != nil {
					return
				}
				sample := fmt.Sprintf("%d %x\n", p.Position.Line, sha256.Sum256(head))
				f, err := os.OpenFile(os.Getenv("PARTITION_COMMAND_PEER_LOG")+".heads", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
				if err != nil {
					return
				}
				_, err = f.WriteString(sample)
				ce := f.Close()
				if err != nil || ce != nil {
					return
				}
				if os.Getenv("PARTITION_GROUP_INCOMPLETE_SAVE") == "1" && p.Position.Line == 129 {
					name := filepath.Join(filepath.Dir(cursors[0]), "partition-"+run+"-000000", "observation.json")
					f, e := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
					if e != nil {
						os.Exit(6)
					}
					_, e = f.WriteString("{\"Schema\":")
					if ce := f.Close(); ce != nil || e != nil {
						os.Exit(6)
					}
				}
				if os.Getenv("PARTITION_GROUP_INTERRUPT") == "1" && p.Position.Line == 16 {
					_, _ = io.Copy(io.Discard, a)
					return
				}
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
func TestReviewActivationRunLimit(t *testing.T) {
	t.Setenv("REVIEW_CONTROL", "cap")
	runProposal45Fixture(t)
}
func TestStreamedRichReview48(t *testing.T) {
	t.Setenv("RICH_STREAM_FIXTURE", "1")
	TestPinnedGlobalReview48(t)
}
func TestStreamedRichReview48Tamper(t *testing.T) {
	t.Setenv("STREAM_CONTROL", "tamper")
	TestStreamedRichReview48(t)
}
func TestStreamedRichReview48Capped(t *testing.T) {
	t.Setenv("STREAM_CONTROL", "cap")
	TestStreamedRichReview48(t)
}
func TestPinnedGlobalReview48(t *testing.T) {
	t.Setenv("REVIEW_CONTROL", "larger")
	runProposal45Fixture(t)
}
func TestReviewActivationCorruptIndex(t *testing.T) {
	t.Setenv("REVIEW_CONTROL", "corrupt")
	runProposal45Fixture(t)
}
func TestPinnedReviewActivation45(t *testing.T) { runProposal45Fixture(t) }
func runProposal45Fixture(t *testing.T) {
	t.Setenv("PINNED_CAPTURE_BARRIER", "proposal")
	t.Setenv("PINNED_PREP_PATH", "range-capture")
	runMixedRelationshipFixture(t, "process-prep35")
}
func TestPinnedRangeCapture35(t *testing.T) {
	t.Setenv("PINNED_PREP_PATH", "range-capture")
	runMixedRelationshipFixture(t, "process-prep35")
}

func runMixedRelationshipFixture(t *testing.T, variant string, observeCurrent ...func([]byte, error)) {
	home := censusF11ProtectedHome(t)
	if variant == "process-prep35" {
		home = filepath.Join(os.Getenv("HOME"), "fixed-preparation-contract-home")
		if e := os.Mkdir(home, 0700); e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { os.RemoveAll(home) })
	}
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
	ws = enumerationBoundaryWorkspace(t, ws)

	if os.Getenv("PINNED_SEAL_SHORT") != "" {
		ws = "/private/tmp/census-seal-short"
		if os.Getenv("PINNED_SEAL_SHORT") == "boundary" {
			ws += "-first-seal-record-admission-boundary-01234567890"
		}
		if e := os.Mkdir(ws, 0700); e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { os.RemoveAll(ws) })
	}
	if variant == "process-prep35" {
		ws = "/private/tmp/ordinary-folder-census-longer-canonical-path-preparation-qualification-source-01234567890123456789"
		if os.Getenv("PINNED_PREP_PATH") == "first-delivery" {
			ws = "/private/tmp/ordinary-folder-census-longer-canonical-path-preparation-qualification-source-0123"
		}
		if e := os.Mkdir(ws, 0700); e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { os.RemoveAll(ws) })
		t.Log("pinned paths", ws, home)
	}
	files := map[string]string{"checkout.go": "package checkout\nfunc Checkout() int { return price() }\n", "price.go": "package checkout\nfunc price() int { return 7 }\n", "go.mod": "module controlled.example/checkout\n\ngo 1.26\n"}
	for i := 0; i < 14; i++ {
		files[fmt.Sprintf("member%02d.go", i)] = "package checkout\n"
	}
	files["member00.go"] = "package checkout\nfunc LocalRun() int { return local() }\n"
	files["member01.go"] = "package checkout\nfunc local() int { return 9}\n"
	if sources, _ := numberedFolder(variant); sources > 0 {
		files = map[string]string{"go.mod": files["go.mod"]}
		for i := 0; i < sources; i++ {
			body := "package checkout\n"
			if selectedNumberedSource(variant, i) {
				body += fmt.Sprintf("func f%04d() int { return 7 }\n", i)
			}
			if os.Getenv("CENSUS_DENSE_REFERENCE_PEER") == "1" && variant == "process-sparse48" && i >= denseProfile().firstRef && i < 48 {
				for _, target := range denseProfile().targets {
					body += fmt.Sprintf("var _ = f%04d()\n", target)
				}
			}
			if (variant == "process-aggregate" || variant == "process-prep35") && i == 0 {
				body = "package checkout\nfunc f0000() int { return f0001() }\n"
			}
			if os.Getenv("PINNED_PREP_PATH") == "range-capture" && selectedNumberedSource(variant, i) {
				body += "// " + strings.Repeat("retained source comment ", 12) + "\n"
			}
			files[fmt.Sprintf("s%03d.go", i)] = body
		}
	}
	if variant == "process-prep35" {
		raw, _ := json.Marshal(files)
		digest := fmt.Sprintf("%x", sha256.Sum256(raw))
		want := "d962a6bde28033615383f56d76827dab70aedd634c7e0d37be4c7be992e371e0"
		if os.Getenv("PINNED_PREP_PATH") == "range-capture" {
			want = "c32de2d57b649389b063d354a1fff267d2593d10100c8f731006a3d49145115f"
		}
		if os.Getenv("PINNED_CAPTURE_BARRIER") == "proposal" {
			want = "f5960e87d9f61ec5587c072fb42bcb5bca76ddc9e33983f45fe6357575e9d37d"
		}
		if os.Getenv("REVIEW_CONTROL") == "larger" {
			want = "6134419bc5062df6255ec15dd7fc92bdf87bbe49b48181fafed51f71ede5b040"
		}
		if digest != want {
			t.Fatal("pinned input changed", digest)
		}
		t.Log("frozen file map SHA256", digest)
	}
	if os.Getenv("CENSUS_TEST_CANDIDATE_ABC") == "1" {
		for i := 1; i <= 16; i++ {
			name := fmt.Sprintf("B%02d", i)
			if i == 16 {
				name = "C16"
			}
			files["member02.go"] += "func " + name + "() {}\n"
		}
	}
	if os.Getenv("CENSUS_TEST_ABC_SIZE") == "one" {
		files = map[string]string{"go.mod": files["go.mod"], "member00.go": files["member00.go"], "member01.go": files["member01.go"], "member02.go": files["member02.go"]}
	}
	if os.Getenv(candidateHoldFixture) == "1" {
		body := "package checkout\nfunc LocalRun() int { return 1234567 }\n"
		for i := 2; i <= candidateFixtureCount(); i++ {
			body += fmt.Sprintf("func B%02d() {}\n", i)
		}
		if os.Getenv(boundOrdinaryFixture) == "1" {
			body += "func Follow() {}\n"
		}
		if os.Getenv("CENSUS_TEST_RECEIPT_LARGE") == "1" {
			body += "//" + strings.Repeat("x", 70000) + "\n"
		}
		files = map[string]string{"go.mod": files["go.mod"], "member00.go": body}
		if os.Getenv("CENSUS_PARTITION_GROUP_TEST") == "1" {
			for i := 1; i <= 16; i++ {
				files[fmt.Sprintf("z%02d.go", i)] = "package checkout\n"
			}
		}
	}
	if t.Name() == "TestPagedDocumentReadiness" {
		for i := 17; i <= 128; i++ {
			files[fmt.Sprintf("z%03d.go", i)] = "package checkout\n"
		}
	}
	setEnumerationBoundaryFiles(files)

	for k, v := range files {
		if e := os.WriteFile(filepath.Join(ws, k), []byte(v), 0600); e != nil {
			t.Fatal(e)
		}
	}
	trackEnumerationBoundaryFiles(t, ws, files)

	if strings.HasPrefix(variant, "process") {
		verifyBareCommand(t, ws, home, bin, files, variant, observeCurrent...)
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
	if code != 0 {
		t.Fatal(diag.String())
	}
	verifyScopedRanges(t, ws, home, files, issued[:], out.Bytes(), variant)
}
