package census

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/capturegit"
	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/jsonrpc"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/sourceposition"
)

const symbolBody = "package p\nfunc main() { run() }\nfunc run() {}\n"
const symbolDoc = "textDocument/documentSymbol"
const symbolPrepare = "textDocument/prepareCallHierarchy"
const symbolIncoming = "callHierarchy/incomingCalls"
const symbolOutgoing = "callHierarchy/outgoingCalls"

func symbolWire(name string, line, start, end int, call bool) string {
	width := 13
	if name == "main" {
		width = 21
	}
	uri := ""
	if call {
		uri = `,"uri":$URI`
	}
	return fmt.Sprintf(`{"name":%q,"kind":12%s,"range":{"start":{"line":%d,"character":0},"end":{"line":%d,"character":%d}},"selectionRange":{"start":{"line":%d,"character":%d},"end":{"line":%d,"character":%d}},"opaque":{"unknown":[true,2]}}`, name, uri, line, line, width, line, start, line, end)
}
func symbolResponses() map[string]string {
	mainDoc, runDoc := symbolWire("main", 1, 5, 9, false), symbolWire("run", 2, 5, 8, false)
	mainCall, runCall := symbolWire("main", 1, 5, 9, true), symbolWire("run", 2, 5, 8, true)
	return map[string]string{symbolDoc: "[" + mainDoc + "," + runDoc + "]", symbolPrepare: "[" + mainCall + "]", symbolIncoming: `[{"from":` + mainCall + `,"fromRanges":[]}]`, symbolOutgoing: `[{"to":` + runCall + `,"fromRanges":[]}]`}
}

// Unlike sourceFixture/readingFixture's early Finish, this fixture executes
// controlled observations through an in-memory transport before finishing.
// It creates only isolated committed repositories, never an engineering checkout.
func captureSymbolFixture(t *testing.T, body, caps string, planned bool, responses map[string]string) (Dependencies, string, string) {
	t.Helper()
	return captureSymbolFixtureFiles(t, body, caps, planned, responses, nil)
}
func captureSymbolFixtureFiles(t *testing.T, body, caps string, planned bool, responses map[string]string, files map[string]string) (Dependencies, string, string) {
	return captureSymbolFixtureConfigured(t, body, caps, planned, responses, files, nil)
}
func captureSymbolFixtureConfigured(t *testing.T, body, caps string, planned bool, responses map[string]string, files map[string]string, configure func(*provider.Scope, *provider.CapturePlan)) (Dependencies, string, string) {
	t.Helper()
	d := captureTestDeps(t)
	root, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(root, "x.go"), []byte(body), 0600); e != nil {
		t.Fatal(e)
	}
	for name, text := range files {
		if e = os.WriteFile(filepath.Join(root, name), []byte(text), 0600); e != nil {
			t.Fatal(e)
		}
	}
	captureCommitFixture(t, root)
	var plan *provider.CapturePlan
	if planned {
		plan = &provider.CapturePlan{Version: provider.CapturePlanVersion, DownDepth: 1, UpDepth: 1, Queries: []provider.CaptureQuery{{Path: "x.go", Digest: capturegit.Digest([]byte(body)), ByteLength: uint64(len(body)), Encoding: "utf-16", Position: lsp.Position{}, Prepare: true, Incoming: true, Outgoing: true}}}
		_, plan.Queries[0].Definition = responses["textDocument/definition"]
		_, plan.Queries[0].References = responses["textDocument/references"]
		if plan.Queries[0].References {
			include := true
			plan.Queries[0].IncludeDeclaration = &include
		}
	}
	a, b := net.Pipe()
	conn := jsonrpc.New(a, a)
	done := make(chan struct{})
	go func() {
		defer close(done)
		r := bufio.NewReader(b)
		for {
			n := 0
			for {
				line, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if line == "\r\n" {
					break
				}
				if strings.HasPrefix(line, "Content-Length: ") {
					n, _ = strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "Content-Length: ")))
				}
			}
			raw := make([]byte, n)
			if _, err := io.ReadFull(r, raw); err != nil {
				return
			}
			var msg struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
			}
			if json.Unmarshal(raw, &msg) != nil {
				return
			}
			if len(msg.ID) == 0 {
				continue
			}
			result := "null"
			if msg.Method == "initialize" {
				result = `{"capabilities":` + caps + `}`
			} else if value, ok := responses[msg.Method]; ok {
				result = strings.ReplaceAll(value, "$URI", strconv.Quote(fileuri.FromPath(filepath.Join(root, "x.go"))))
				result = strings.ReplaceAll(result, "$OTHER", strconv.Quote(fileuri.FromPath(filepath.Join(root, "y.go"))))
			}
			response := fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":%s}`, msg.ID, result)
			if result == "RPC_ERROR" {
				response = fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"error":{"code":-32601,"message":"controlled unsupported method"}}`, msg.ID)
			}
			if _, err := fmt.Fprintf(b, "Content-Length: %d\r\n\r\n%s", len(response), response); err != nil {
				return
			}
		}
	}()
	defer func() { _ = a.Close(); _ = b.Close(); <-conn.Done(); <-done }()
	manifest := filepath.Join(t.TempDir(), "capture.json")
	_, e = CaptureIndependent(context.Background(), manifest, d, func(ctx context.Context) (provider.CaptureResult, error) {
		scope := provider.Scope{Workspace: root, Roots: []string{"."}}
		if configure != nil {
			configure(&scope, plan)
		}
		s, e := provider.PrepareCapture(ctx, scope, plan, d.Objects.Publish)
		if e != nil {
			return s.Finish(e), e
		}
		client := lsp.NewClient(conn)
		init, initErr := client.InitializeObserved(ctx, fileuri.FromPath(root))
		runErr := s.Execute(ctx, client, init)
		e = errors.Join(initErr, runErr)
		return s.Finish(e), e
	})
	if e != nil {
		t.Fatal("controlled capture", e)
	}
	return d, manifest, root
}
func symbolList(t *testing.T, d Dependencies, m string, q CaptureSymbolsRequest) CaptureSymbols {
	t.Helper()
	out, e := ListCaptureSymbols(context.Background(), m, d, q)
	if e != nil {
		t.Fatal(e)
	}
	return out
}
func TestCaptureSymbolSelectionContract(t *testing.T) {
	var selection CaptureReadingSelection
	if err := json.Unmarshal([]byte(`{"Mode":"symbol","Source":null,"Symbol":"occurrence"}`), &selection); err != nil {
		t.Fatal(err)
	}
	if !validCaptureReadingSelection(selection) {
		t.Fatal("P3 symbol selection must be retained and admitted as a distinct mode")
	}
}
func TestCaptureSymbolsSharedSubjects(t *testing.T) {
	d, m, root := captureSymbolFixture(t, symbolBody, `{"documentSymbolProvider":true,"callHierarchyProvider":true}`, true, symbolResponses())
	if e := os.Remove(filepath.Join(root, "x.go")); e != nil {
		t.Fatal(e)
	}
	all := symbolList(t, d, m, CaptureSymbolsRequest{})
	if len(all.Occurrences) != 5 {
		t.Fatalf("P1 observed count: %d", len(all.Occurrences))
	}
	subjects := map[string]string{}
	tokens := map[string]bool{}
	for _, row := range all.Occurrences {
		if !row.Readable || row.Subject == "" || row.SourceResolution != "verified-selected-source" {
			t.Fatalf("P2 unqualified occurrence: %+v", row)
		}
		if prior := subjects[row.Name]; prior != "" && prior != row.Subject {
			t.Fatalf("P2 main/run cross-channel subject mismatch: %s", row.Name)
		}
		subjects[row.Name] = row.Subject
		if tokens[row.Occurrence] {
			t.Fatal("P2 duplicate occurrence token")
		}
		tokens[row.Occurrence] = true
		inspected, e := InspectCaptureSymbol(context.Background(), m, d, row.Occurrence)
		if e != nil || !reflect.DeepEqual(inspected.Symbol, row) {
			t.Fatal("P2 exact occurrence inspection", e)
		}
		page, e := ReadCaptureReading(context.Background(), m, d, CaptureReadingRequest{Selection: &CaptureReadingSelection{Mode: "symbol", Symbol: row.Occurrence}})
		if e != nil || page.Symbol == nil || page.Symbol.Subject != row.Subject || len(page.Parts) != 1 {
			t.Fatal("P3 shared reader", e)
		}
		want := "func run() {}"
		if row.Name == "main" {
			want = "func main() { run() }"
		}
		if page.Parts[0].Text != want {
			t.Fatalf("P3 exact excerpt %q", page.Parts[0].Text)
		}
	}
	if subjects["main"] == subjects["run"] {
		t.Fatal("P2 distinct selections merged")
	}
	for _, q := range []string{"authority=0", "accepted=false", "completeness=UNKNOWN", "absence=PROHIBITED", "ANALYZED_VERSION_UNVERIFIED"} {
		if !strings.Contains(all.Qualification, q) {
			t.Fatal("P1 qualification lost", q)
		}
	}
	zero := symbolList(t, d, m, CaptureSymbolsRequest{Name: "MAIN"})
	if len(zero.Occurrences) != 0 || !reflect.DeepEqual(zero.Availability, all.Availability) {
		t.Fatal("P1 filtered-zero lost availability")
	}
	for _, p := range []string{"../x.go", "./x.go", "missing.go", filepath.Join(root, "x.go")} {
		if _, e := ListCaptureSymbols(context.Background(), m, d, CaptureSymbolsRequest{Path: p}); e == nil {
			t.Fatal("P1 outside/noncanonical path accepted", p)
		}
	}
}
func TestCaptureSymbolsAvailability(t *testing.T) {
	cases := []struct {
		name, caps string
		planned    bool
		responses  map[string]string
		count      int
		want       string
	}{
		{"document-only", `{"documentSymbolProvider":true}`, false, map[string]string{symbolDoc: "[" + symbolWire("main", 1, 5, 9, false) + "]"}, 1, "nonempty"},
		{"prepare-only", `{"callHierarchyProvider":true}`, true, map[string]string{symbolPrepare: "[" + symbolWire("main", 1, 5, 9, true) + "]"}, 1, "unsupported"},
		{"unsupported", `{}`, false, nil, 0, "unsupported"},
		{"null", `{"documentSymbolProvider":true}`, false, nil, 0, "null"},
		{"empty", `{"documentSymbolProvider":true}`, false, map[string]string{symbolDoc: "[]"}, 0, "empty"},
		{"error", `{"documentSymbolProvider":true}`, false, map[string]string{symbolDoc: "RPC_ERROR"}, 0, "error"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, m, _ := captureSymbolFixture(t, symbolBody, c.caps, c.planned, c.responses)
			got := symbolList(t, d, m, CaptureSymbolsRequest{})
			if len(got.Occurrences) != c.count || len(got.Availability) != 4 || len(got.Availability[0].Attempts) != 1 || got.Availability[0].Attempts[0].Availability != c.want {
				t.Fatalf("P1 method availability %+v", got)
			}
			if !c.planned && got.Availability[1].Attempts[0].Availability != "unqueried" {
				t.Fatal("P1 no-plan not visible")
			}
		})
	}
	d, m, _ := sourceFixture(t, []byte(symbolBody), false)
	got := symbolList(t, d, m, CaptureSymbolsRequest{})
	if len(got.Occurrences) != 0 || len(got.Availability) != 4 {
		t.Fatal("P1 no queried observations fabricated")
	}
	encoded, _ := json.Marshal(got.Availability)
	if strings.Count(string(encoded), `"Availability":["unqueried"]`) != 4 {
		t.Fatal("P1 unattempted methods need explicit unqueried availability")
	}
}
func TestCaptureSymbolsDecoder(t *testing.T) {
	doc := symbolWire("main", 1, 5, 9, false)
	flat := `{"name":"main","kind":12,"location":{"uri":$URI,"range":{"start":{"line":1,"character":0},"end":{"line":1,"character":21}}}}`
	cases := []struct {
		name, raw         string
		count             int
		readable, subject bool
	}{
		{"opaque", "[" + strings.Replace(doc, `"opaque":`, `"Flat":null,"extra":{"name":1,"name":2},"opaque":`, 1) + "]", 1, true, true},
		{"flat", "[" + flat + "]", 1, true, false},
		{"foreign", "[" + strings.Replace(flat, "$URI", `"file:///not-selected.go"`, 1) + "]", 1, false, false},
		{"duplicate-name", "[" + strings.Replace(doc, `"name":"main"`, `"name":"other","name":"main"`, 1) + "]", 1, false, false},
		{"duplicate-coordinate", "[" + strings.Replace(doc, `"character":0`, `"character":0,"character":0`, 1) + "]", 1, false, false},
		{"hybrid", "[" + strings.TrimSuffix(doc, "}") + `,"location":{"uri":$URI,"range":{"start":{"line":1,"character":0},"end":{"line":1,"character":21}}}}]`, 1, false, false},
		{"mixed", "[" + doc + "," + flat + "]", 2, false, false},
		{"selection-outside", "[" + strings.Replace(doc, `"character":9`, `"character":22`, 1) + "]", 1, false, false},
		{"selection-not-contained", "[" + strings.Replace(doc, `"character":21`, `"character":6`, 1) + "]", 1, false, false},
		{"inverted", "[" + strings.Replace(doc, `"character":9`, `"character":4`, 1) + "]", 1, false, false},
		{"malformed", "[42]", 1, false, false},
		{"malformed-result", `{"not":"array"}`, 1, false, false},
		{"nested", "[" + strings.TrimSuffix(doc, "}") + `,"children":[` + symbolWire("run", 2, 5, 8, false) + "]}]", 2, true, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, m, _ := captureSymbolFixture(t, symbolBody, `{"documentSymbolProvider":true}`, false, map[string]string{symbolDoc: c.raw})
			got := symbolList(t, d, m, CaptureSymbolsRequest{})
			if len(got.Occurrences) != c.count {
				t.Fatalf("P1 observations dropped: %+v", got.Occurrences)
			}
			for _, row := range got.Occurrences {
				if row.Readable != c.readable || (row.Subject != "") != c.subject {
					t.Fatalf("P1/P2 decoder qualification: %+v", row)
				}
				_, e := ReadCaptureReading(context.Background(), m, d, CaptureReadingRequest{Selection: &CaptureReadingSelection{Mode: "symbol", Symbol: row.Occurrence}})
				if (e == nil) != c.readable {
					t.Fatal("P3 ambiguous/unavailable extent admitted", e)
				}
			}
		})
	}
}
func TestCaptureSymbolsCorrespondence(t *testing.T) {
	for _, name := range []string{"identical", "different-selection", "conflict"} {
		t.Run(name, func(t *testing.T) {
			responses := symbolResponses()
			main := symbolWire("main", 1, 5, 9, false)
			switch name {
			case "identical":
				responses[symbolDoc] = "[" + main + "," + main + "]"
			case "different-selection":
				responses[symbolDoc] = "[" + main + "," + strings.Replace(main, `"character":5`, `"character":6`, 1) + "]"
			case "conflict":
				// Crossing valid extents share the complete selection; the incoming
				// full extent must not hide this incompatible pair.
				responses[symbolDoc] = "[" + strings.Replace(main, `"character":0`, `"character":4`, 1) + "]"
				responses[symbolPrepare] = "[" + strings.Replace(symbolWire("main", 1, 5, 9, true), `"character":21`, `"character":11`, 1) + "]"
			}
			d, m, _ := captureSymbolFixture(t, symbolBody, `{"documentSymbolProvider":true,"callHierarchyProvider":true}`, true, responses)
			got := symbolList(t, d, m, CaptureSymbolsRequest{Name: "main"})
			if name == "identical" {
				if got.Occurrences[0].Occurrence == got.Occurrences[1].Occurrence || got.Occurrences[0].Subject != got.Occurrences[1].Subject {
					t.Fatal("P2 identical rows collapsed or subject changed")
				}
			}
			if name == "different-selection" {
				if got.Occurrences[0].Subject == got.Occurrences[1].Subject || !strings.Contains(got.Occurrences[0].Correspondence, "ambiguous") {
					t.Fatal("P2 ambiguous correspondence hidden")
				}
			}
			if name == "conflict" {
				for _, row := range got.Occurrences {
					if len(row.Conflicts) == 0 || !row.Readable {
						t.Fatal("P2 conflicting extents hidden or deny valid chosen occurrence")
					}
				}
				row := got.Occurrences[1]
				page, e := ReadCaptureReading(context.Background(), m, d, CaptureReadingRequest{Selection: &CaptureReadingSelection{Mode: "symbol", Symbol: row.Occurrence}})
				if e != nil || len(page.Symbol.Conflicts) == 0 || page.Parts[0].Text != "func main()" {
					t.Fatal("P3 chosen conflict extent/qualification lost", e)
				}
			}
		})
	}
}
func TestCaptureSymbolsEncoding(t *testing.T) {
	for _, enc := range []string{"utf-8", "utf-16", "utf-32", "unknown"} {
		t.Run(enc, func(t *testing.T) {
			raw := `[{"name":"face","kind":12,"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":2}},"selectionRange":{"start":{"line":0,"character":0},"end":{"line":0,"character":1}}}]`
			d, m, _ := captureSymbolFixture(t, "😀x\n", `{"documentSymbolProvider":true,"positionEncoding":"`+enc+`"}`, false, map[string]string{symbolDoc: raw})
			got := symbolList(t, d, m, CaptureSymbolsRequest{})
			if len(got.Occurrences) != 1 || got.Occurrences[0].Readable != (enc == "utf-32") || !got.Occurrences[0].Readable && got.Occurrences[0].Subject != "" {
				t.Fatalf("P1 encoding boundaries %+v", got.Occurrences)
			}
		})
	}
}
func TestCaptureSymbolReadingResume(t *testing.T) {
	body := strings.Repeat("A😀B\r\n", 2100) + strings.Repeat("é", 20000)
	raw := `[{"name":"whole","kind":12,"range":{"start":{"line":0,"character":0},"end":{"line":2100,"character":20000}},"selectionRange":{"start":{"line":0,"character":0},"end":{"line":0,"character":1}}}]`
	d, m, root := captureSymbolFixture(t, body, `{"documentSymbolProvider":true}`, false, map[string]string{symbolDoc: raw})
	all := symbolList(t, d, m, CaptureSymbolsRequest{})
	row := all.Occurrences[0]
	if e := os.Remove(filepath.Join(root, "x.go")); e != nil {
		t.Fatal(e)
	}
	first := readingPage(t, d, m, CaptureReadingRequest{Selection: &CaptureReadingSelection{Mode: "symbol", Symbol: row.Occurrence}})
	joined := ""
	page := first
	for {
		if page.Symbol == nil || !reflect.DeepEqual(page.Symbol, first.Symbol) || page.Selection.Symbol != row.Occurrence || page.Presentation.Version != CaptureSymbolReadingVersion {
			t.Fatal("P3 resume downgraded qualification")
		}
		again := readingPage(t, d, m, CaptureReadingRequest{After: page.Replay, Size: 2})
		if again.Revision != first.Revision || again.Selection.Symbol != row.Occurrence {
			t.Fatal("P3 revision depends on size")
		}
		for _, part := range page.Parts {
			joined += part.Text
		}
		if page.End {
			break
		}
		page = readingPage(t, d, m, CaptureReadingRequest{After: page.Next, Size: 2})
	}
	if joined != body || first.Next == "" {
		t.Fatal("P3 exact resumed reconstruction")
	}
	c, e := decodeCaptureReadingCursor(first.Replay)
	if e != nil {
		t.Fatal(e)
	}
	c.Version = captureReadingCursorVersion
	if _, e = ReadCaptureReading(context.Background(), m, d, CaptureReadingRequest{After: encodeCaptureReadingCursor(c)}); e == nil {
		t.Fatal("P3 symbol selection admitted with legacy version")
	}
	c.Version = captureSymbolReadingCursorVersion
	c.Selection = CaptureReadingSelection{Mode: "evidence"}
	if _, e = ReadCaptureReading(context.Background(), m, d, CaptureReadingRequest{After: encodeCaptureReadingCursor(c)}); e == nil {
		t.Fatal("P3 legacy selection admitted with symbol version")
	}
}
func TestCaptureSymbolFreshIdentity(t *testing.T) {
	d, m, root := captureSymbolFixture(t, symbolBody, `{"documentSymbolProvider":true}`, false, map[string]string{symbolDoc: "[" + symbolWire("main", 1, 5, 9, false) + "]"})
	row := symbolList(t, d, m, CaptureSymbolsRequest{}).Occurrences[0]
	c, e := decodeCaptureOccurrence(row.Occurrence)
	if e != nil {
		t.Fatal(e)
	}
	for _, kind := range []string{"length", "digest", "id", "attempt", "method", "index", "version", "duplicate", "case", "padded"} {
		t.Run(kind, func(t *testing.T) {
			changed := c
			changed.ResultPath = append([]CaptureSymbolStep(nil), c.ResultPath...)
			switch kind {
			case "length":
				changed.Evidence.Bytes++
			case "digest":
				changed.Evidence.ID = strings.Repeat("0", 64)
			case "id":
				changed.Evidence.ID = "changed"
			case "attempt":
				changed.AttemptID = "missing"
			case "method":
				changed.Method = symbolPrepare
			case "index":
				changed.ResultPath[0].Index = 99
			case "version":
				changed.Version = "future"
			}
			token := encodeCaptureOccurrence(changed)
			raw, _ := base64.RawURLEncoding.DecodeString(token)
			if kind == "duplicate" {
				raw = bytes.Replace(raw, []byte(`"Version":`), []byte(`"Version":"other","Version":`), 1)
			}
			if kind == "case" {
				raw = bytes.Replace(raw, []byte(`"Version":`), []byte(`"version":`), 1)
			}
			token = base64.RawURLEncoding.EncodeToString(raw)
			if kind == "padded" {
				token += "="
			}
			if _, e := InspectCaptureSymbol(context.Background(), m, d, token); e == nil {
				t.Fatal("P2 stale/noncanonical occurrence accepted", kind)
			}
		})
	}
	blob := filepath.Join(root, ".git", "objects", row.Source.Blob[:2], row.Source.Blob[2:])
	saved, e := os.ReadFile(blob)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.Remove(blob); e != nil {
		t.Fatal(e)
	}
	got := symbolList(t, d, m, CaptureSymbolsRequest{}).Occurrences[0]
	if got.Readable || got.SourceResolution != "unavailable" || !strings.Contains(strings.Join(got.Limitations, ";"), "capturegit: missing blob object") {
		t.Fatalf("P1 removed blob must report missing blob object, not missing Git: %+v", got)
	}
	t.Logf("P1 removed blob cause (Git available): %s", strings.Join(got.Limitations, ";"))
	if page, e := ReadCaptureReading(context.Background(), m, d, CaptureReadingRequest{Selection: &CaptureReadingSelection{Mode: "symbol", Symbol: row.Occurrence}}); e == nil || !strings.Contains(e.Error(), "capturegit: missing blob object") || !reflect.DeepEqual(page, CaptureReadingPage{}) {
		t.Fatal("P3 missing blob must return its cause and no page", e)
	}
	if e = os.WriteFile(blob, saved, 0600); e != nil {
		t.Fatal(e)
	}
	if restored := symbolList(t, d, m, CaptureSymbolsRequest{}).Occurrences[0]; !restored.Readable || restored.Subject != row.Subject {
		t.Fatal("P1 restored blob did not restore the exact subject")
	}
	view, e := InspectCapture(context.Background(), m, d)
	if e != nil {
		t.Fatal(e)
	}
	view.Invocation.Sources[0].Git.ByteLength++
	changed := row
	changed.Limitations = nil
	changed.Readable = false
	changed.Subject = ""
	qualifyCaptureSymbol(context.Background(), view, &changed)
	if changed.Readable || changed.SourceResolution != "unavailable" || !strings.Contains(strings.Join(changed.Limitations, ";"), "digest/length mismatch") {
		t.Fatalf("P1 length mismatch must reach exact byte validation: %+v", changed)
	}
	t.Logf("P1 length mismatch cause (Git available): %s", strings.Join(changed.Limitations, ";"))
	view.Invocation.Sources[0].Git.ByteLength--
	view.Invocation.Sources[0].Git.Digest = "sha256:" + strings.Repeat("0", 64)
	changed = row
	changed.Limitations, changed.Readable, changed.Subject = nil, false, ""
	qualifyCaptureSymbol(context.Background(), view, &changed)
	if changed.Readable || !strings.Contains(strings.Join(changed.Limitations, ";"), "digest/length mismatch") {
		t.Fatalf("P1 digest mismatch cause: %+v", changed)
	}
	t.Logf("P1 digest mismatch cause (Git available): %s", strings.Join(changed.Limitations, ";"))
	raw, e := os.ReadFile(m)
	if e != nil {
		t.Fatal(e)
	}
	var manifest CaptureManifest
	if e = json.Unmarshal(raw, &manifest); e != nil {
		t.Fatal(e)
	}
	manifest.Evidence.Bytes++
	raw, _ = json.Marshal(manifest)
	if e = os.WriteFile(m, raw, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = ListCaptureSymbols(context.Background(), m, d, CaptureSymbolsRequest{}); e == nil {
		t.Fatal("P1 global evidence corruption accepted")
	}
}
func TestCaptureReadingLegacySymbolCompatibility(t *testing.T) {
	for _, mode := range []string{"evidence", "source"} {
		t.Run(mode, func(t *testing.T) {
			selection := CaptureReadingSelection{Mode: mode}
			sourceJSON := "null"
			if mode == "source" {
				selection.Source = &CaptureSourceRequest{Path: "x.go", Encoding: "utf-16", Range: sourceposition.Range{End: sourceposition.Position{Character: 1}}}
				sourceJSON = `{"Path":"x.go","Encoding":"utf-16","Range":{"Start":{"Line":0,"Character":0},"End":{"Line":0,"Character":1}}}`
			}
			// Literal v1 schema golden, independent of current struct serialization.
			legacy := `{"Version":"lsp-trace.capture-reading-cursor.v1","Selection":{"Mode":"` + mode + `","Source":` + sourceJSON + `},"Revision":"` + strings.Repeat("a", 64) + `","Offset":0}`
			cursor := captureReadingCursor{captureReadingCursorVersion, selection, strings.Repeat("a", 64), 0}
			token := base64.RawURLEncoding.EncodeToString([]byte(legacy))
			if encodeCaptureReadingCursor(cursor) != token {
				t.Fatal("P3 legacy golden cursor bytes changed")
			}
			if _, e := decodeCaptureReadingCursor(token); e != nil {
				t.Fatal("P3 legacy golden refused", e)
			}
			d, m, _ := readingFixture(t, "x\n", "controlled failure")
			page := readingPage(t, d, m, CaptureReadingRequest{Selection: &selection})
			raw, _ := json.Marshal(page)
			if bytes.Contains(raw, []byte(`"Symbol"`)) {
				t.Fatal("P3 optional symbol changed legacy JSON/revision header")
			}
		})
	}
}
