package acquisition

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const ownedOverlayChild = "LSP_TRACE_OWNED_OVERLAY_CHILD"

// TestOwnedAdjacencyOverlay is part of ordinary go test, not a manual script.
// It instruments CURRENT source, never a hand-copied candidate. Only the Indexes
// entry counter and the connect budget's initial Work are injected. All search,
// proof, ordering, accounting and error handling remain the maintained code.
// Child selection plus an environment sentinel prevents recursive execution.
// This child is deliberately a normal build; direct package race tests exercise
// the uninstrumented implementation. No production hook or counter is linked.
func TestOwnedAdjacencyOverlay(t *testing.T) {
	if os.Getenv(ownedOverlayChild) != "" {
		t.Fatal("overlay driver must never execute in its child")
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Clean(filepath.Join(cwd, "..", ".."))
	for _, mode := range []string{"count", "overflow"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			replace := map[string]string{}
			put := func(relative, text string) {
				t.Helper()
				name := filepath.Join(dir, filepath.Base(relative))
				if err := os.WriteFile(name, []byte(text), 0600); err != nil {
					t.Fatal(err)
				}
				replace[filepath.Join(root, filepath.FromSlash(relative))] = name
			}
			instrument := func(relative, old, replacement string) {
				t.Helper()
				b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(relative)))
				if err != nil {
					t.Fatal(err)
				}
				text, err := ownedReplaceOnce(string(b), old, replacement)
				if err != nil {
					t.Fatalf("%s: %v", relative, err)
				}
				put(relative, text)
			}
			child := ownedCountChild
			if mode == "count" {
				const seam = "func Indexes(edges []Edge) (Adjacency, Adjacency) {"
				instrument("internal/retainedpath/path.go", seam,
					"var OwnedTestConstructionCount int\n\n"+seam+"\nOwnedTestConstructionCount++")
			} else {
				// Inject after budget selection, before target admission. This drives
				// the actual connect accumulation and final overflow error branch.
				const seam = "\t\tbudget = retainedpath.NewObservationBudget(c.ctx)\n\t}\n\troot := c.result.Targets[0]"
				instrument("internal/acquisition/coordinator.go", seam,
					"\t\tbudget = retainedpath.NewObservationBudget(c.ctx)\n\t}\n\tbudget.Work = int(^uint(0)>>1) - 1\n\troot := c.result.Targets[0]")
				child = ownedOverflowChild
			}
			put("internal/acquisition/owned_overlay_child_test.go", child)
			data, err := json.Marshal(struct{ Replace map[string]string }{replace})
			if err != nil {
				t.Fatal(err)
			}
			overlay := filepath.Join(dir, "overlay.json")
			if err := os.WriteFile(overlay, data, 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, filepath.Join(runtime.GOROOT(), "bin", "go"),
				"test", "-overlay", overlay, "-p", "1", "-count=1", "-timeout=45s",
				"-run", "^TestOwnedOverlayChildFixture$", "-json", "./internal/acquisition")
			cmd.Dir = root
			cmd.Env = ownedOverlayEnv(os.Environ(), cmd.Dir, mode)
			out, err := cmd.CombinedOutput()
			if err := ownedChildPassed(out, err); err != nil {
				t.Fatalf("%s overlay child: %v (context: %v)\n%s", mode, err, ctx.Err(), out)
			}
			t.Logf("%s", out)
		})
	}
}

// ownedOverlayEnv preserves OS/temp/cache configuration, but prohibits downloads
// and inherited Go build flags/overlays. PWD must match the child directory so
// Go discovers the same logical paths used by the overlay. Matching is case-folded.
func ownedOverlayEnv(inherited []string, root, mode string) []string {
	overrides := map[string]string{
		ownedOverlayChild: mode, "GOENV": "off", "GOPROXY": "off", "GOSUMDB": "off",
		"GOTOOLCHAIN": "local", "GOWORK": "off", "GOTELEMETRY": "off",
		"GOPACKAGESDRIVER": "off", "GOFLAGS": "-mod=readonly", "PWD": root,
	}
	var env []string
	for _, entry := range inherited {
		key, _, _ := strings.Cut(entry, "=")
		upper := strings.ToUpper(key)
		if _, ok := overrides[upper]; !ok && upper != "GORACE" && upper != "GOOS" && upper != "GOARCH" {
			env = append(env, entry)
		}
	}
	for k, v := range overrides {
		env = append(env, k+"="+v)
	}
	return env
}

func TestOwnedOverlayEnvironment(t *testing.T) {
	root := t.TempDir()
	inherited := []string{
		"PWD=stale", "pwd=other", "PwD=duplicate",
		"gOeNv=on", "GoPrOxY=network", "GoSuMdB=network", "GoToOlChAiN=auto",
		"GoWoRk=other", "GoTeLeMeTrY=on", "GoPaCkAgEsDrIvEr=other",
		"GOFLAGS=-overlay=stale.json", "goflags=-race",
		"lsp_trace_owned_overlay_child=stale",
		"GORACE=halt_on_error=1", "gorace=other", "goos=other", "GoArCh=other",
		"PATH=unchanged", "TMPDIR=unchanged", "GOCACHE=unchanged", "mixedKeep=a=b", "EMPTY=",
	}
	want := map[string]string{
		"PWD": root, ownedOverlayChild: "count",
		"GOENV": "off", "GOPROXY": "off", "GOSUMDB": "off", "GOTOOLCHAIN": "local",
		"GOWORK": "off", "GOTELEMETRY": "off", "GOPACKAGESDRIVER": "off", "GOFLAGS": "-mod=readonly",
		"PATH": "unchanged", "TMPDIR": "unchanged", "GOCACHE": "unchanged", "mixedKeep": "a=b", "EMPTY": "",
	}
	for _, entry := range ownedOverlayEnv(inherited, root, "count") {
		key, value, ok := strings.Cut(entry, "=")
		if expected, exists := want[key]; !ok || !exists || value != expected {
			t.Fatalf("unexpected, duplicate or incorrect child environment entry %q", entry)
		}
		delete(want, key)
	}
	if len(want) != 0 {
		t.Fatalf("missing child environment entries: %v", want)
	}
}

func ownedReplaceOnce(source, old, replacement string) (string, error) {
	// Normalize only the in-memory test overlay, not checkout source. Count after
	// normalization so mixed-newline duplicates still fail closed.
	source = strings.ReplaceAll(source, "\r\n", "\n")
	old = strings.ReplaceAll(old, "\r\n", "\n")
	replacement = strings.ReplaceAll(replacement, "\r\n", "\n")
	if n := strings.Count(source, old); n != 1 {
		return "", fmt.Errorf("instrumentation seam matches %d times; want exactly 1", n)
	}
	return strings.Replace(source, old, replacement, 1), nil
}

// Exit zero alone also describes "no tests to run" and skipped fixtures. Require
// the generated fixture's run/pass events and its package pass, not log text.
func ownedChildPassed(out []byte, runErr error) error {
	if runErr != nil {
		return runErr
	}
	decoder := json.NewDecoder(strings.NewReader(string(out)))
	runs, passes, packages := 0, 0, 0
	for {
		var event struct{ Action, Package, Test string }
		err := decoder.Decode(&event)
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("invalid child test events: %w", err)
		}
		if event.Action == "" || event.Action == "skip" || event.Action == "fail" || event.Action == "build-fail" {
			return fmt.Errorf("invalid/unsuccessful child event: %+v", event)
		}
		if event.Package == "lsp-trace/internal/acquisition" {
			if event.Test == "TestOwnedOverlayChildFixture" {
				switch event.Action {
				case "run":
					runs++
				case "pass":
					if runs != 1 {
						return fmt.Errorf("child fixture passed without one run")
					}
					passes++
				}
			} else if event.Test == "" && event.Action == "pass" {
				packages++
			}
		}
	}
	if runs != 1 || passes != 1 || packages != 1 {
		return fmt.Errorf("child fixture execution missing/duplicate: runs=%d passes=%d packages=%d", runs, passes, packages)
	}
	return nil
}

func TestOwnedOverlaySeamGuard(t *testing.T) {
	for _, source := range []string{"absent", "seamseam"} {
		if _, err := ownedReplaceOnce(source, "seam", "injected"); err == nil {
			t.Fatalf("accepted missing/ambiguous seam: %q", source)
		}
	}
	if got, err := ownedReplaceOnce("before seam after", "seam", "injected"); err != nil || got != "before injected after" {
		t.Fatalf("unique replacement: %q %v", got, err)
	}
	t.Run("child-results", func(t *testing.T) {
		event := func(action, test string) string {
			return fmt.Sprintf("{\"Action\":%q,\"Package\":\"lsp-trace/internal/acquisition\",\"Test\":%q}\n", action, test)
		}
		const fixture = "TestOwnedOverlayChildFixture"
		run, pass, pkg := event("run", fixture), event("pass", fixture), event("pass", "")
		good := run + pass + pkg
		for _, tc := range []struct {
			name, output string
			err          error
			wantOK       bool
		}{
			{"pass", good, nil, true},
			{"CRLF-events", strings.ReplaceAll(good, "\n", "\r\n"), nil, true},
			{"empty", "", nil, false},
			{"no-tests", pkg, nil, false},
			{"skip", run + event("skip", fixture) + pkg, nil, false},
			{"fail", run + event("fail", fixture) + pkg, nil, false},
			{"nonzero", good, fmt.Errorf("child exit 1"), false},
			{"missing-pass", run + pkg, nil, false},
			{"missing-run", pass + pkg, nil, false},
			{"missing-package", run + pass, nil, false},
			{"other-test", event("run", "Other") + event("pass", "Other") + pkg, nil, false},
			{"other-package", strings.ReplaceAll(good, "lsp-trace/internal/acquisition", "other"), nil, false},
			{"duplicate", good + pass, nil, false},
			{"malformed", good + "{", nil, false},
			{"output-only", event("output", fixture) + pkg, nil, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				if err := ownedChildPassed([]byte(tc.output), tc.err); (err == nil) != tc.wantOK {
					t.Fatalf("child result acceptance=%v want=%v: %v", err == nil, tc.wantOK, err)
				}
			})
		}
	})
	const seam = "\t\tbudget = retainedpath.NewObservationBudget(c.ctx)\n\t}\n\troot := c.result.Targets[0]"
	const replacement = "\t\tbudget = retainedpath.NewObservationBudget(c.ctx)\n\t}\n\tbudget.Work = 1\n\troot := c.result.Targets[0]"
	crlf := func(s string) string { return strings.ReplaceAll(s, "\n", "\r\n") }
	for _, tc := range []struct{ name, source, old, replacement string }{
		{"LF", seam, seam, replacement},
		{"CRLF-source", crlf(seam), seam, replacement},
		{"CRLF-pattern", seam, crlf(seam), replacement},
		{"CRLF-replacement", seam, seam, crlf(replacement)},
		{"CRLF-all", crlf(seam), crlf(seam), crlf(replacement)},
		{"mixed", strings.Replace(seam, "\n", "\r\n", 1), crlf(seam), replacement},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ownedReplaceOnce("before\n"+tc.source+"\nafter\n", tc.old, tc.replacement)
			want := "before\n" + replacement + "\nafter\n"
			if err != nil || got != want {
				t.Fatalf("normalized replacement: got %q, err %v; want %q", got, err, want)
			}
			for _, source := range []string{"absent\r\n", tc.source + "\n" + tc.source, seam + "\n" + crlf(seam)} {
				if _, err := ownedReplaceOnce(source, tc.old, tc.replacement); err == nil {
					t.Fatalf("accepted absent/duplicate normalized seam: %q", source)
				}
			}
		})
	}
}

// These are assertions only. Candidate implementations are always read from
// current maintained source above. This file is compiled only in the child.
const ownedCountChild = `package acquisition
import (
 "bytes"
 "os"
 "testing"
 "lsp-trace/internal/retainedpath"
)
func TestOwnedOverlayChildFixture(t *testing.T) {
 if os.Getenv(ownedOverlayChild) != "count" { t.Fatal("missing count child sentinel") }
 oracleConstructions = 0
 retainedpath.OwnedTestConstructionCount = 0
 a, b := eqRunner(), eqRunner()
 ae := a.oracleConnect()
 if retainedpath.OwnedTestConstructionCount != 0 { t.Fatal("oracle used candidate constructor") }
 be := b.connect()
 if !bytes.Equal(eqSnapshot(a, ae), eqSnapshot(b, be)) || b.result.Usage.PathWork != 23 {
  t.Fatalf("output/work mismatch: baseline=%s candidate=%s", eqSnapshot(a, ae), eqSnapshot(b, be))
 }
 if oracleConstructions != 4 || retainedpath.OwnedTestConstructionCount != 1 {
  t.Fatalf("construction count baseline=%d candidate=%d; want 4,1", oracleConstructions, retainedpath.OwnedTestConstructionCount)
 }
 for _, v := range b.result.Targets[1:] { if v.Connection.Status != "FOUND" { t.Fatal("fixture must be FOUND") } }
 t.Log("construction count baseline=4 candidate=1; PathWork=23; bytes identical")
 // A second invocation on the same runner must not reuse its previous graph.
 b.result.Graph.Edges = nil
 if err := b.connect(); err != nil { t.Fatal(err) }
 if retainedpath.OwnedTestConstructionCount != 2 || b.result.Targets[1].Connection.Status != "NOT_FOUND_IN_RETAINED_GRAPH" { t.Fatal("cross-connect cache") }
 for _, mode := range []string{"nonadmitted", "missing"} {
  c := eqRunner()
  if mode == "nonadmitted" { c.result.Targets[0].Admission = "" } else { c.result.Targets[1].Resolution.Identity.ID = "missing" }
  retainedpath.OwnedTestConstructionCount = 0
  err := c.connect()
  if (mode == "missing") != (err != nil) { t.Fatalf("admission error: %v", err) }
  if retainedpath.OwnedTestConstructionCount != 0 { t.Fatal("construction before admission") }
 }
}
`

const ownedOverflowChild = `package acquisition
import (
 "os"
 "testing"
)
func TestOwnedOverlayChildFixture(t *testing.T) {
 if os.Getenv(ownedOverlayChild) != "overflow" { t.Fatal("missing overflow child sentinel") }
 r := eqRunner()
 r.boundary = ownedNoDispatchBoundary{t}
 r.result.Request.Limits.MaxPathWork = 0
 err := r.connect()
 if err == nil || err.Error() != "path work counter overflow" { t.Fatalf("connect overflow error: %v", err) }
 if r.result.Usage.PathWork != int(^uint(0)>>1) { t.Fatalf("overflow PathWork=%d", r.result.Usage.PathWork) }
 for i, target := range r.result.Targets[1:] {
  c := target.Connection
  want := 0
  if i == 0 { want = 1 }
  if c.Status != "INCOMPLETE" || c.Reason != "OVERFLOW" || c.Work != want || len(c.Path.Nodes) != 0 || len(c.Path.GroupIDs) != 0 || len(c.Path.OccurrenceIDs) != 0 {
   t.Fatalf("overflow target %d: %+v", i, c)
  }
 }
 t.Log("actual connect returns overflow with MaxInt usage, target work 1/0 and empty witnesses")
}
`
