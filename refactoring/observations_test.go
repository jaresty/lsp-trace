package refactoring

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"lsp-trace/census"
	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/capturegit"
	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/jsonrpc"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceobject"
)

const fixtureBody = "package p\nfunc a() {}\nfunc b() {}\nfunc c() {}\n"
const fixtureSupport = "package p\nfunc e() {}\n"

type captureOptions struct {
	result, incoming, terminal            string
	conflict, duplicate, noPlan, siteMass bool
}

// Controlled real capture-v3 acquisition over an in-memory fake provider. Git
// identities, replay and all shared source readers run normally and offline.
func captureFixture(t *testing.T, o captureOptions) (census.Dependencies, census.Reference, string, string) {
	t.Helper()
	artifacts, err := publication.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := artifacts.Close(); err != nil {
			t.Error(err)
		}
	})
	objects, err := sourceobject.NewUnbounded(artifacts)
	if err != nil {
		t.Fatal(err)
	}
	deps := census.Dependencies{Artifacts: artifacts, Objects: objects}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"x.go": fixtureBody, "y.go": fixtureSupport} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"commit", "-qm", "controlled refactor fixture"}} {
		cmd := exec.Command("git", append([]string{"-c", "core.hooksPath=" + os.DevNull, "-c", "commit.gpgsign=false", "-c", "user.name=Fixture", "-c", "user.email=fixture@invalid", "-C", root}, args...)...)
		cmd.Env = capturegit.Environment()
		if raw, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git: %v %s", err, raw)
		}
	}
	uri, support := fileuri.FromPath(filepath.Join(root, "x.go")), fileuri.FromPath(filepath.Join(root, "y.go"))
	rng := func(line, start, end int) string {
		return fmt.Sprintf(`{"start":{"line":%d,"character":%d},"end":{"line":%d,"character":%d}}`, line, start, line, end)
	}
	symbol := func(name, u string, line, end int) string {
		return fmt.Sprintf(`{"name":%q,"kind":12,"uri":%q,"range":%s,"selectionRange":%s}`, name, u, rng(line, 0, end), rng(line, 5, 6))
	}
	a, b, c, e := symbol("a", uri, 1, 11), symbol("b", uri, 2, 11), symbol("c", uri, 3, 11), symbol("e", support, 1, 11)
	plan := &provider.CapturePlan{Version: provider.CapturePlanVersion, DownDepth: 1, UpDepth: 1, ExplorationRoots: []string{"."}}
	for _, line := range []int{1, 3, 1} {
		plan.Queries = append(plan.Queries, provider.CaptureQuery{Path: "x.go", Digest: capturegit.Digest([]byte(fixtureBody)), ByteLength: uint64(len(fixtureBody)), Encoding: "utf-16", Position: lsp.Position{Line: uint32(line), Character: 5}, Prepare: true, Incoming: true, Outgoing: true})
	}
	if o.noPlan {
		plan = nil
	}
	left, right := net.Pipe()
	conn := jsonrpc.New(left, left)
	done := make(chan struct{})
	go func() {
		defer close(done)
		reader := bufio.NewReader(right)
		for {
			n := 0
			for {
				line, err := reader.ReadString('\n')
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
			if _, err := io.ReadFull(reader, raw); err != nil {
				return
			}
			var msg struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
				Params struct {
					Position lsp.Position `json:"position"`
					Item     struct {
						Name string `json:"name"`
					} `json:"item"`
				} `json:"params"`
			}
			if json.Unmarshal(raw, &msg) != nil {
				return
			}
			if len(msg.ID) == 0 {
				continue
			}
			result := "[]"
			rpcError := false
			switch msg.Method {
			case "initialize":
				result = `{"capabilities":{"documentSymbolProvider":true,"callHierarchyProvider":true}}`
			case "textDocument/documentSymbol":
				aa := a
				if o.conflict {
					aa = symbol("a", uri, 1, 10)
				}
				result = "[" + aa + "," + b + "," + c + "]"
				// Hierarchical document symbols cannot contain uri.
				result = strings.ReplaceAll(result, `,"uri":`+strconv.Quote(uri), "")
			case "textDocument/prepareCallHierarchy":
				if msg.Params.Position.Line == 1 {
					result = "[" + a + "]"
				} else if msg.Params.Position.Line == 3 {
					result = "[" + c + "]"
				}
			case "callHierarchy/incomingCalls":
				if o.incoming == "error" {
					rpcError = true
				} else if o.incoming != "" {
					result = o.incoming
				}
			case "callHierarchy/outgoingCalls":
				if msg.Params.Item.Name == "a" || msg.Params.Item.Name == "c" {
					row := `{"to":` + b + `,"fromRanges":[]}`
					supportRow := `{"to":` + e + `,"fromRanges":[]}`
					// An invalid result cannot authorize new support acquisition. Use an
					// already-selected sibling to isolate endpoint-survival semantics.
					if o.result == "site" || o.result == "wrapper" {
						supportRow = `{"to":` + c + `,"fromRanges":[]}`
					}
					if o.siteMass {
						line := 1
						if msg.Params.Item.Name == "c" {
							line = 3
						}
						site := `"fromRanges":[` + rng(line, 5, 6) + `]`
						row = strings.Replace(row, `"fromRanges":[]`, site, 1)
						supportRow = strings.Replace(supportRow, `"fromRanges":[]`, site, 1)
					}
					result = "[" + row + "," + supportRow + "]"
					switch o.result {
					case "empty":
						result = "[]"
					case "null":
						result = "null"
					case "error":
						rpcError = true
					case "unresolved":
						result = strings.Replace(result, strconv.Quote(uri), strconv.Quote("file:///unselected-missing.go"), 1)
					case "site":
						result = strings.Replace(result, `"fromRanges":[]`, `"fromRanges":[{"start":{"line":1,"character":5}}]`, 1)
					case "wrapper":
						result = strings.Replace(result, `{"to":`, `{"to":null,"to":`, 1)
					}
					if o.duplicate && o.result == "" {
						result = "[" + row + "," + row + "," + supportRow + "]"
					}
				}
			}
			response := fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":%s}`, msg.ID, result)
			if rpcError {
				response = fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"error":{"code":-32601,"message":"controlled failed observation"}}`, msg.ID)
			}
			if _, err := fmt.Fprintf(right, "Content-Length: %d\r\n\r\n%s", len(response), response); err != nil {
				return
			}
		}
	}()
	defer func() { _ = left.Close(); _ = right.Close(); <-conn.Done(); <-done }()
	manifest := filepath.Join(t.TempDir(), "capture.json")
	captureCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m, err := census.CaptureIndependent(captureCtx, manifest, deps, func(ctx context.Context) (provider.CaptureResult, error) {
		session, e := provider.PrepareCapture(ctx, provider.Scope{Workspace: root, Roots: []string{"x.go"}}, plan, deps.Objects.Publish)
		if e != nil {
			return session.Finish(e), e
		}
		client := lsp.NewClient(conn)
		init, ie := client.InitializeObserved(ctx, fileuri.FromPath(root))
		e = errors.Join(ie, session.Execute(ctx, client, init))
		if o.terminal == "failed" {
			e = errors.New("controlled terminal failure")
		}
		if o.terminal == "canceled" {
			cancel()
			e = context.Canceled
		}
		return session.Finish(e), e
	})
	if err != nil && o.terminal == "" {
		t.Fatal(err)
	}
	if m.Evidence == nil {
		t.Fatal("missing retained capture", err)
	}
	return deps, *m.Evidence, root, manifest
}
func named(t *testing.T, r Report, name string) Candidate {
	t.Helper()
	for _, c := range r.Candidates {
		if c.Symbol.Name == name {
			return c
		}
	}
	t.Fatalf("missing candidate %s", name)
	return Candidate{}
}
func analyzeFixture(t *testing.T, o captureOptions) (Report, census.Dependencies, string, string) {
	t.Helper()
	d, ref, root, path := captureFixture(t, o)
	r, err := Analyze(context.Background(), ref, "outgoing", nil, d)
	if err != nil {
		t.Fatal(err)
	}
	return r, d, root, path
}

func TestCaptureObservationStatesAndDirection(t *testing.T) {
	for _, tc := range []struct{ option, want string }{{"", "OBSERVED_NONEMPTY"}, {"empty", "OBSERVED_EMPTY"}, {"null", "UNAVAILABLE"}, {"error", "FAILED"}, {"unresolved", "PARTIAL"}, {"wrapper", "PARTIAL"}, {"site", "PARTIAL"}} {
		t.Run(tc.option, func(t *testing.T) {
			r, d, _, _ := analyzeFixture(t, captureOptions{result: tc.option, incoming: "error"})
			a := named(t, r, "a")
			if a.State != tc.want {
				t.Fatalf("P1 state: got %s want %s", a.State, tc.want)
			}
			if tc.option == "site" && (len(a.Neighbors) != 2 || len(a.Limitations) == 0) {
				t.Fatalf("P1 malformed site erased independently valid endpoints or qualification: neighbors=%d limits=%v evidence=%+v", len(a.Neighbors), a.Limitations, a.Evidence)
			}
			if tc.option == "wrapper" && len(a.Neighbors) != 1 {
				t.Fatalf("P1 malformed wrapper granted endpoint availability or erased valid sibling: neighbors=%d limits=%v", len(a.Neighbors), a.Limitations)
			}
			incoming, err := Analyze(context.Background(), r.Census, "incoming", nil, d)
			if err != nil {
				t.Fatal(err)
			}
			if named(t, incoming, "a").State != "FAILED" {
				t.Fatal("P1 opposite direction filled availability")
			}
		})
	}
}
func TestCaptureAbsentAttempts(t *testing.T) {
	r, _, _, _ := analyzeFixture(t, captureOptions{noPlan: true})
	if len(r.Calls) == 0 {
		t.Fatal("P1 missing unattempted diagnostics")
	}
	for _, call := range r.Calls {
		if call.Attempt.Attempted || call.Attempt.Reason != "no-query-plan" || call.Query.Item != nil || call.Attempt.RawResult != "absent" {
			t.Fatalf("P1 no-plan diagnostic lost: %+v", call)
		}
	}
	for _, c := range r.Candidates {
		if c.State != "ABSENT" || len(c.Neighbors) != 0 {
			t.Fatal("P1 absent attempt became empty")
		}
	}
}

func TestCaptureCandidatesAndDuplicateSets(t *testing.T) {
	r, _, _, _ := analyzeFixture(t, captureOptions{duplicate: true, conflict: true})
	a := named(t, r, "a")
	if len(r.Candidates) != 3 || len(a.Neighbors) != 2 || len(a.Symbol.Extents) != 2 {
		t.Fatalf("P2 candidate/support/extent accounting: candidates=%d neighbors=%d extents=%d", len(r.Candidates), len(a.Neighbors), len(a.Symbol.Extents))
	}
	if len(a.Evidence) != 1 {
		t.Fatalf("P1 traversal reuse inflated evidence: %d", len(a.Evidence))
	}
	if len(a.Evidence[0].EntryOrdinals) != 3 {
		t.Fatal("P2 duplicate provenance lost")
	}
	if named(t, r, "b").State != "ABSENT" {
		t.Fatal("P1 missing query became empty")
	}
	for _, n := range a.Neighbors {
		if n.Name == "e" && (!n.SupportSource || n.SelectedSource) {
			t.Fatal("P2 support role")
		}
	}
	admitted := false
	for _, p := range r.Pairs {
		admitted = admitted || p.Admitted
	}
	if !admitted {
		t.Fatal("P2 shared neighbor rule")
	}
}
func TestCaptureTerminalUnscored(t *testing.T) {
	for _, status := range []string{"failed", "canceled"} {
		t.Run(status, func(t *testing.T) {
			r, _, _, _ := analyzeFixture(t, captureOptions{terminal: status})
			if r.CensusStatus != status {
				t.Fatal(r.CensusStatus)
			}
			for _, p := range r.Pairs {
				if p.Score != nil || p.Admitted {
					t.Fatal("P2 terminal scored")
				}
			}
		})
	}
}
