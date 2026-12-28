package acquisition

import (
	"context"
	"encoding/json"
	"fmt"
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
				"-run", "^TestOwnedOverlayChildFixture$", "-v", "./internal/acquisition")
			cmd.Dir = root
			// Preserve OS/temp/cache configuration; prohibit downloads and inherited
			// Go build flags/overlays. Environment matching is Windows-safe.
			overrides := map[string]string{
				ownedOverlayChild: mode, "GOENV": "off", "GOPROXY": "off", "GOSUMDB": "off",
				"GOTOOLCHAIN": "local", "GOWORK": "off", "GOTELEMETRY": "off",
				"GOPACKAGESDRIVER": "off", "GOFLAGS": "-mod=readonly",
			}
			for _, entry := range os.Environ() {
				key, _, _ := strings.Cut(entry, "=")
				upper := strings.ToUpper(key)
				if _, ok := overrides[upper]; !ok && upper != "GORACE" && upper != "GOOS" && upper != "GOARCH" {
					cmd.Env = append(cmd.Env, entry)
				}
			}
			for k, v := range overrides {
				cmd.Env = append(cmd.Env, k+"="+v)
			}
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("%s overlay child: %v (context: %v)\n%s", mode, err, ctx.Err(), out)
			}
			t.Logf("%s", out)
		})
	}
}

func ownedReplaceOnce(source, old, replacement string) (string, error) {
	if n := strings.Count(source, old); n != 1 {
		return "", fmt.Errorf("instrumentation seam matches %d times; want exactly 1", n)
	}
	return strings.Replace(source, old, replacement, 1), nil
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
