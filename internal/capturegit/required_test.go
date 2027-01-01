package capturegit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"lsp-trace/internal/testgit"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

func requiredFixture(t *testing.T) (Repository, []Source) {
	t.Helper()
	dir, r, first, second := commitFixture(t)
	// Preserve the complete existing tree and source identities. Special paths
	// belong only to native Git objects, never to the host filesystem.
	rows := streamGit(t, dir, nil, "ls-tree", "-z", r.Commit)
	body := []byte("shared\n")
	blob := streamGit(t, dir, body, "hash-object", "-w", "--stdin")
	sources := []Source{first, second}
	for _, p := range []string{"star*name", "tab\tline\nfile"} {
		rows += "100644 blob " + blob + "\t" + p + "\x00"
		sources = append(sources, Source{p, "100644", blob, Digest(body), uint64(len(body))})
	}
	tree := streamGit(t, dir, []byte(rows), "mktree", "-z")
	r.Commit = streamGit(t, dir, nil, "-c", "commit.gpgsign=false", "commit-tree", tree, "-p", r.Commit, "-m", "literal paths")
	return r, sources
}
func TestRequiredFixtureNativeLiteralPaths(t *testing.T) {
	r, ss := requiredFixture(t)
	base := fixtureGit(t, r.Root, "rev-parse", r.Commit+"^")
	if fixtureGit(t, r.Root, "rev-parse", "HEAD") != base || fixtureGit(t, r.Root, "status", "--porcelain=v1", "--untracked-files=all") != "" {
		t.Fatal("literal object fixture changed HEAD/worktree")
	}
	if len(ss) != 4 || ss[2].Path != "star*name" || ss[3].Path != "tab\tline\nfile" || ss[2].Blob != ss[3].Blob {
		t.Fatal("literal source identities changed")
	}
	rows := strings.Split(streamGit(t, r.Root, nil, "ls-tree", "-r", "-z", r.Commit), "\x00")
	if len(rows) != len(ss)+1 || rows[len(rows)-1] != "" {
		t.Fatal("literal tree framing/count")
	}
	for _, s := range ss {
		want := s.Mode + " blob " + s.Blob + "\t" + s.Path
		count := 0
		for _, row := range rows[:len(rows)-1] {
			if row == want {
				count++
			}
		}
		if count != 1 {
			t.Fatalf("literal tree mapping %q: count=%d", s.Path, count)
		}
		raw, err := Blob(context.Background(), r, Entry{s.Path, s.Mode, s.Blob, "blob"})
		if err != nil || Digest(raw) != s.Digest || uint64(len(raw)) != s.ByteLength {
			t.Fatalf("native source payload %q: %v", s.Path, err)
		}
	}
	for _, s := range ss[:2] {
		if fixtureGit(t, r.Root, "rev-parse", base+":"+s.Path) != s.Blob {
			t.Fatalf("existing blob changed: %q", s.Path)
		}
	}
	t.Log("ASSERT exact native literal tree, source payloads, and unchanged HEAD/worktree")
}

func bindings(r Repository, ss []Source) []Binding {
	out := make([]Binding, len(ss))
	for i, s := range ss {
		out[i] = Binding{r, s}
	}
	return out
}

func TestRequiredAtomic(t *testing.T) {
	r, ss := requiredFixture(t)
	r2, ss2 := requiredFixture(t)
	ctx := context.Background()
	for _, mode := range []string{"first", "late", "second-repository", "conflict", "invalid", "overflow", "cancel", "healthy"} {
		t.Run(mode, func(t *testing.T) {
			scope := NewReadScope(ctx)
			defer scope.Close()
			// Preexisting entries and facts must survive a failed vector unchanged.
			if _, err := scope.Resolve(ctx, r2, ss2[0]); err != nil {
				t.Fatal(err)
			}
			before := scope.Stats()
			entries := len(scope.entries)
			facts := len(scope.commitFacts)
			vector := bindings(r, ss)
			switch mode {
			case "first":
				vector[0].Source.Digest = Digest([]byte("wrong"))
			case "late":
				vector[len(vector)-1].Source.Digest = Digest([]byte("wrong"))
			case "second-repository":
				bad := ss2[1]
				bad.Digest = Digest([]byte("wrong"))
				vector = append(vector, Binding{r2, bad})
			case "conflict":
				b := vector[0]
				b.Source.ByteLength++
				vector = append(vector, b)
			case "invalid":
				vector[len(vector)-1].Source.Path = "../outside"
			case "overflow":
				scope.stats.Bindings = math.MaxUint64
				before = scope.Stats()
			}
			active, cancel := context.WithCancel(ctx)
			defer cancel()
			if mode == "cancel" {
				cancel()
			}
			err := scope.PreloadRequired(active, vector)
			if mode == "healthy" {
				if err != nil {
					t.Fatal(err)
				}
				if len(scope.entries) != entries+len(ss) || len(scope.commitFacts) != facts+1 {
					t.Fatal("publication incomplete")
				}
				a, _ := scope.Resolve(ctx, r, ss[2])
				b, _ := scope.Resolve(ctx, r, ss[3])
				a[0] = '!'
				if b[0] == '!' {
					t.Fatal("distinct binding alias")
				}
			} else {
				if err == nil {
					t.Fatal("invalid vector accepted")
				}
				if scope.Stats() != before || len(scope.entries) != entries || len(scope.commitFacts) != facts {
					t.Fatal("failed vector published bytes/facts/accounting")
				}
				if _, ok := scope.entries[sourceKey{r2, ss2[0]}]; !ok {
					t.Fatal("old entry lost")
				}
			}
		})
	}
	t.Log("ASSERT P3 atomic vector publication")
}

func TestRequiredRetainedConflict(t *testing.T) {
	_, r, source := fixture(t)
	scope := NewReadScope(context.Background())
	defer scope.Close()
	if _, err := scope.Resolve(context.Background(), r, source); err != nil {
		t.Fatal(err)
	}
	// Simulate two historical first-byte identities retained by the unchanged
	// incremental API. Required-set admission must not choose a map-order winner.
	other := source
	other.Digest = Digest([]byte("other"))
	other.ByteLength = 5
	scope.entries[sourceKey{r, other}] = []byte("other")
	before := scope.Stats()
	for _, selected := range []Source{source, other} {
		if err := scope.PreloadRequired(context.Background(), []Binding{{r, selected}}); err == nil {
			t.Fatal("conflicting retained binding accepted")
		}
		if scope.Stats() != before || len(scope.entries) != 2 {
			t.Fatal("conflict changed prior entries")
		}
	}
	t.Log("ASSERT P3 retained path conflicts refuse without a winner")
}

func TestRequiredCounts(t *testing.T) {
	r, ss := requiredFixture(t)
	calls := commitCounter(t)
	ctx := context.Background()
	scope := NewReadScope(ctx)
	defer scope.Close()
	started := time.Now()
	if err := scope.PreloadRequired(ctx, bindings(r, ss)); err != nil {
		t.Fatal(err)
	}
	if len(calls()) != 9 {
		t.Fatalf("batch calls=%d want=9", len(calls()))
	}
	t.Logf("MEASURE required bindings=%d native=%d duration=%s", len(ss), len(calls()), time.Since(started))
	before := scope.Stats()
	n := len(calls())
	vector := append(bindings(r, ss), Binding{r, ss[0]})
	if err := scope.PreloadRequired(ctx, vector); err != nil {
		t.Fatal(err)
	}
	if len(calls()) != n || scope.Stats() != before {
		t.Fatal("zero misses did work")
	}
	for _, s := range ss {
		if _, err := scope.Resolve(ctx, r, s); err != nil {
			t.Fatal(err)
		}
	}
	if len(calls()) != n {
		t.Fatal("preloaded hit did I/O")
	}
	fresh := NewReadScope(ctx)
	defer fresh.Close()
	for i, want := range []int{5, 4} {
		n := len(calls())
		if err := fresh.PreloadRequired(ctx, []Binding{{r, ss[i]}}); err != nil {
			t.Fatal(err)
		}
		if len(calls())-n != want {
			t.Fatalf("singleton %d count=%d", i, len(calls())-n)
		}
	}
	t.Log("ASSERT P4 exact batch and singleton native counts")
}

func TestRequiredFraming(t *testing.T) {
	r := Repository{ObjectFormat: "sha1"}
	s := Source{"a", "100644", strings.Repeat("a", 40), Digest([]byte("body")), 4}
	tree := []byte("100644 blob " + s.Blob + "\ta\x00")
	frame := []byte(s.Blob + " blob 4\nbody\n")
	if err := requiredMappings(tree, r, []Source{s}); err != nil {
		t.Fatal(err)
	}
	if _, err := decodeRequiredBlobs(frame, []Source{s}); err != nil {
		t.Fatal(err)
	}
	badTrees := [][]byte{nil, tree[:len(tree)-1], append(bytes.Clone(tree), tree...), bytes.Replace(tree, []byte("\ta"), []byte("\ta/child"), 1), bytes.Replace(tree, []byte("100644"), []byte("100755"), 1), append(bytes.Clone(tree), []byte("100644 blob "+s.Blob+"\textra\x00")...)}
	for i, raw := range badTrees {
		if err := requiredMappings(raw, r, []Source{s}); err == nil {
			t.Fatalf("tree negative %d accepted", i)
		}
	}
	badFrames := [][]byte{nil, frame[:len(frame)-1], append(bytes.Clone(frame), 'x'), append(bytes.Clone(frame), frame...), []byte(s.Blob + " missing\n"), bytes.Replace(frame, []byte(" blob "), []byte(" tree "), 1), bytes.Replace(frame, []byte(" 4\n"), []byte(" +4\n"), 1), bytes.Replace(frame, []byte(" 4\n"), []byte(" 18446744073709551616\n"), 1), bytes.Replace(frame, []byte(" 4\n"), []byte(" 18446744073709551615\n"), 1), bytes.Replace(frame, []byte("body"), []byte("bady"), 1), bytes.Replace(frame, []byte(s.Blob), []byte(strings.Repeat("b", 40)), 1)}
	for i, raw := range badFrames {
		if out, err := decodeRequiredBlobs(raw, []Source{s}); err == nil || out != nil {
			t.Fatalf("frame negative %d accepted", i)
		}
	}
	t.Log("ASSERT P4 strict mapping and frame rejection")
}

// A direct copied test child forwards ordinary phases, but can mutate disposable
// fixture metadata after a named native phase. No production hook is introduced.
func init() {
	if os.Getenv("CAPTUREGIT_REQUIRED_PEER") != "1" {
		return
	}
	args := os.Args[1:]
	phase := ""
	for _, a := range args {
		if a == "ls-tree" {
			phase = "tree"
		}
		if a == "-t" {
			phase = "commit"
		}
		if a == "--batch" {
			phase = "blob"
		}
	}
	mode := os.Getenv("CAPTUREGIT_REQUIRED_MODE")
	if phase == "blob" && (mode == "block" || mode == "malformed" || mode == "exit") {
		ready := os.Getenv("CAPTUREGIT_REQUIRED_READY")
		if os.WriteFile(ready, []byte(strconv.Itoa(os.Getpid())), 0600) != nil {
			os.Exit(101)
		}
		if mode == "block" {
			time.Sleep(30 * time.Second)
			os.Exit(102)
		}
		if mode == "malformed" {
			fmt.Print("not a frame\n")
			os.Exit(0)
		}
		os.Exit(103)
	}
	cmd := exec.Command(os.Getenv("CAPTUREGIT_REQUIRED_GIT"), args...)
	cmd.Stdin = os.Stdin
	cmd.Stderr = os.Stderr
	raw, err := cmd.Output()
	if err != nil {
		os.Exit(104)
	}
	if log := os.Getenv("CAPTUREGIT_REQUIRED_USAGE"); log != "" {
		f, e := os.OpenFile(log, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if e != nil {
			os.Exit(108)
		}
		e = json.NewEncoder(f).Encode(struct {
			Phase string
			Usage any
		}{phase, cmd.ProcessState.SysUsage()})
		if e != nil || f.Close() != nil {
			os.Exit(109)
		}
	}
	if phase == os.Getenv("CAPTUREGIT_REQUIRED_AFTER") {
		dir := os.Getenv("CAPTUREGIT_REQUIRED_DIR")
		switch mode {
		case "config":
			f, e := os.OpenFile(filepath.Join(dir, "config"), os.O_APPEND|os.O_WRONLY, 0600)
			if e != nil {
				os.Exit(105)
			}
			_, _ = f.WriteString("\n[filter \"required\"]\n clean = false\n")
			_ = f.Close()
		case "alternates":
			if os.WriteFile(filepath.Join(dir, "objects/info/alternates"), []byte("/not-allowed\n"), 0600) != nil {
				os.Exit(106)
			}
		case "locator":
			if os.WriteFile(filepath.Join(dir, "commondir"), []byte("/not-present\n"), 0600) != nil {
				os.Exit(107)
			}
		}
	}
	_, _ = os.Stdout.Write(raw)
	os.Exit(0)
}
func requiredPeer(t *testing.T, r Repository, mode, after string) string {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, name := range []string{"git", "git.exe"} {
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0700); err != nil {
			t.Fatal(err)
		}
	}
	ready := filepath.Join(dir, "ready")
	// Copied race-instrumented peers otherwise sleep at every normal exit;
	// eliminate that diagnostic delay, not race checks or readiness bounds.
	t.Setenv("GORACE", os.Getenv("GORACE")+" atexit_sleep_ms=0")
	t.Setenv("CAPTUREGIT_REQUIRED_GIT", real)
	t.Setenv("CAPTUREGIT_REQUIRED_PEER", "1")
	t.Setenv("CAPTUREGIT_REQUIRED_MODE", mode)
	t.Setenv("CAPTUREGIT_REQUIRED_AFTER", after)
	t.Setenv("CAPTUREGIT_REQUIRED_DIR", r.GitDir)
	t.Setenv("CAPTUREGIT_REQUIRED_READY", ready)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return ready
}
func TestRequiredFreshPhases(t *testing.T) {
	for _, after := range []string{"commit", "tree"} {
		for _, mode := range []string{"config", "alternates", "locator"} {
			t.Run(after+"/"+mode, func(t *testing.T) {
				r, ss := requiredFixture(t)
				requiredPeer(t, r, mode, after)
				scope := NewReadScope(context.Background())
				defer scope.Close()
				if err := scope.PreloadRequired(context.Background(), bindings(r, ss)); err == nil {
					t.Fatal("phase mutation accepted")
				}
				if scope.Stats() != (ReadStats{}) || len(scope.entries) != 0 || len(scope.commitFacts) != 0 {
					t.Fatal("phase failure published")
				}
			})
		}
	}
	t.Log("ASSERT P4 phase-fresh mutable safety")
}
func TestRequiredProcessOwnership(t *testing.T) {
	for _, mode := range []string{"malformed", "exit", "block"} {
		t.Run(mode, func(t *testing.T) {
			r, ss := requiredFixture(t)
			ready := requiredPeer(t, r, mode, "")
			scope := NewReadScope(context.Background())
			defer scope.Close()
			done := make(chan error, 1)
			go func() { done <- scope.PreloadRequired(context.Background(), bindings(r, ss)) }()
			pid := testgit.Ready(t, ready)
			if mode == "block" {
				scope.Close()
			}
			select {
			case err := <-done:
				if err == nil {
					t.Fatal("negative accepted")
				}
				if mode == "block" && !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("preload did not join")
			}
			testgit.AssertWaited(t, pid)
			if scope.Stats() != (ReadStats{}) || len(scope.entries) != 0 || len(scope.commitFacts) != 0 {
				t.Fatal("process failure published")
			}
			scope.Close()
		})
	}
	t.Log("ASSERT P3 canceled and malformed finite children joined")
}
func TestRequiredFullRepositoryIdentity(t *testing.T) {
	r, ss := requiredFixture(t)
	other := r
	other.RequestedWorkspace += "/alias"
	calls := commitCounter(t)
	scope := NewReadScope(context.Background())
	defer scope.Close()
	vector := append(bindings(r, ss[:2]), bindings(other, ss[:2])...)
	if err := scope.PreloadRequired(context.Background(), vector); err != nil {
		t.Fatal(err)
	}
	if len(calls()) != 18 || len(scope.commitFacts) != 2 || len(scope.entries) != 4 {
		t.Fatal("repository keys collapsed")
	}
	if reflect.ValueOf(scope.entries[sourceKey{r, ss[0]}]).Pointer() == reflect.ValueOf(scope.entries[sourceKey{other, ss[0]}]).Pointer() {
		t.Fatal("repository payload alias")
	}
	t.Log("ASSERT P3 full repository grouping")
}
