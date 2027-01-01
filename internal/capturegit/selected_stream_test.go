package capturegit

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"lsp-trace/internal/testgit"
)

// Native objects only: special names never become worktree filenames.
func streamGit(t *testing.T, dir string, input []byte, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(Environment(), "GIT_AUTHOR_NAME=Fixture", "GIT_AUTHOR_EMAIL=fixture@invalid", "GIT_COMMITTER_NAME=Fixture", "GIT_COMMITTER_EMAIL=fixture@invalid")
	cmd.Stdin = bytes.NewReader(input)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(out))
}
func streamRepository(t *testing.T, format string, sources []Source, payloads map[string][]byte) Repository {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	streamGit(t, dir, nil, "init", "-q", "--object-format="+format)
	for oid, raw := range payloads {
		if got := streamGit(t, dir, raw, "hash-object", "-w", "--stdin"); got != oid {
			t.Fatal("fixture identity", got, oid)
		}
	}
	type node struct {
		dirs   map[string]*node
		leaves map[string]Source
	}
	root := &node{map[string]*node{}, map[string]Source{}}
	for _, s := range sources {
		parts := strings.Split(s.Path, "/")
		n := root
		for _, p := range parts[:len(parts)-1] {
			if n.dirs[p] == nil {
				n.dirs[p] = &node{map[string]*node{}, map[string]Source{}}
			}
			n = n.dirs[p]
		}
		n.leaves[parts[len(parts)-1]] = s
	}
	var build func(*node) string
	build = func(n *node) string {
		var rows []string
		for name, s := range n.leaves {
			rows = append(rows, s.Mode+" blob "+s.Blob+"\t"+name+"\x00")
		}
		for name, child := range n.dirs {
			rows = append(rows, "040000 tree "+build(child)+"\t"+name+"\x00")
		}
		sort.Strings(rows)
		return streamGit(t, dir, []byte(strings.Join(rows, "")), "mktree", "-z", "--missing")
	}
	tree := build(root)
	commit := streamGit(t, dir, nil, "-c", "commit.gpgsign=false", "commit-tree", tree, "-m", "selected native fixture")
	streamGit(t, dir, nil, "update-ref", "HEAD", commit)
	r, err := locate(context.Background(), dir, true)
	if err != nil {
		t.Fatal(err)
	}
	return r
}
func streamBlob(t *testing.T, format string, raw []byte) string {
	t.Helper()
	dir := t.TempDir()
	streamGit(t, dir, nil, "init", "-q", "--object-format="+format)
	return streamGit(t, dir, raw, "hash-object", "--stdin")
}
func TestSelectedNative(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		t.Run(format, func(t *testing.T) {
			raw := []byte("shared λ\n")
			oid := streamBlob(t, format, raw)
			var ss []Source
			for _, p := range []string{"a/deep/tab\tline\nλ.go", "a/deep/star*literal", "a/other.go", "wide.go"} {
				ss = append(ss, Source{p, "100644", oid, Digest(raw), uint64(len(raw))})
			}
			// This neighboring body intentionally does not exist. Traversal may inspect
			// its directory entry but must never ask for its body.
			neighbor := Source{"unselected", "100644", strings.Repeat("e", len(oid)), Digest(nil), 0}
			r := streamRepository(t, format, append(append([]Source{}, ss...), neighbor), map[string][]byte{oid: raw})
			scope := NewReadScope(context.Background())
			defer scope.Close()
			calls := commitCounter(t)
			if err := scope.PreloadRequired(context.Background(), bindings(r, ss)); err != nil {
				t.Fatal(err)
			}
			treeCalls, childTypes := 0, 0
			for _, call := range calls() {
				args := call.Args
				for i, a := range args {
					if a == "cat-file" && i+1 < len(args) && args[i+1] == "-t" {
						if len(args[i:]) != 3 {
							t.Fatalf("not constant type argv: %v", args)
						}
						if args[i+2] != r.Commit {
							childTypes++
						}
					}
					if a == "ls-tree" {
						treeCalls++
						if len(args[i:]) != 3 || args[i+1] != "-z" {
							t.Fatalf("not constant argv: %v", args)
						}
					}
				}
			}
			// Three selected directories: original 15 calls plus two child
			// type checks, each preceded by two native locator/safety calls.
			if treeCalls != 3 || childTypes != 2 || len(calls()) != 21 {
				t.Fatalf("trees=%d child types=%d native=%d want 3/2/21; argv=%v", treeCalls, childTypes, len(calls()), calls())
			}
			for _, call := range calls() {
				t.Logf("ARGV %q", call.Args)
			}
			for _, s := range ss {
				if !bytes.Equal(scope.entries[sourceKey{r, s}], raw) {
					t.Fatal("wrong payload")
				}
			}
			if reflect.ValueOf(scope.entries[sourceKey{r, ss[0]}]).Pointer() == reflect.ValueOf(scope.entries[sourceKey{r, ss[1]}]).Pointer() {
				t.Fatal("mutable alias")
			}
			t.Logf("ASSERT P1 selected-only %s nested literal mapping; trees=%d native=%d", format, treeCalls, len(calls()))
		})
	}
}
func TestSelectedDirectoryGuards(t *testing.T) {
	oid := strings.Repeat("a", 40)
	good := []byte("100644 blob " + oid + "\ta\tλ\n\x00")
	if _, err := requiredDirectory(good, "sha1"); err != nil {
		t.Fatal(err)
	}
	bad := [][]byte{good[:len(good)-1], append(bytes.Clone(good), good...), []byte("100644 tree " + oid + "\ta\x00"), []byte("040000 blob " + oid + "\ta\x00"), []byte("100644 blob " + oid + "\ta/b\x00"), []byte("100644 blob " + oid + "\t..\x00"), []byte("100644 blob short\ta\x00"), []byte("100600 blob " + oid + "\ta\x00"), []byte{0}}
	for i, b := range bad {
		if _, err := requiredDirectory(b, "sha1"); err == nil {
			t.Fatalf("malformed directory %d accepted", i)
		}
	}
	raw := []byte("ok")
	blob := streamBlob(t, "sha1", raw)
	ss := []Source{{"a", "100644", blob, Digest(raw), 2}, {"b", "100644", blob, Digest(raw), 2}}
	r := streamRepository(t, "sha1", ss, map[string][]byte{blob: raw})
	for _, mode := range []string{"missing", "mode", "oid", "prefix", "duplicate", "symlink", "gitlink"} {
		t.Run(mode, func(t *testing.T) {
			vector := append([]Source{}, ss...)
			switch mode {
			case "missing":
				vector[1].Path = "absent"
			case "mode":
				vector[1].Mode = "100755"
			case "oid":
				vector[1].Blob = strings.Repeat("f", 40)
			case "prefix":
				vector[1].Path = "a/child"
			case "duplicate":
				vector[1] = vector[0]
			case "symlink":
				vector[1].Mode = "120000"
			case "gitlink":
				vector[1].Mode = "160000"
			}
			if mode == "symlink" || mode == "gitlink" {
				if ValidateSource(r, vector[1]) == nil {
					t.Fatal("unsupported source mode accepted")
				}
				return
			}
			if err := selectedMappings(context.Background(), r, vector); err == nil {
				t.Fatal("mapping negative accepted")
			}
		})
	}
	t.Log("ASSERT P1 malformed and mismapped directory rejection")
}
func TestSelectedCapacity(t *testing.T) {
	oid := streamBlob(t, "sha1", nil)
	ss := make([]Source, 5989)
	pathBytes := 0
	for i := range ss {
		name := fmt.Sprintf("%06d-", i) + strings.Repeat("x", 183)
		ss[i] = Source{name, "100644", oid, Digest(nil), 0}
		pathBytes += len(name) + 1
	}
	r := streamRepository(t, "sha1", ss, map[string][]byte{oid: nil})
	args := []string{"-C", r.Root, "ls-tree", "-r", "-z", "--full-tree", r.Commit, "--"}
	for _, s := range ss {
		args = append(args, s.Path)
	}
	diagnosticContext, cancelDiagnostic := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelDiagnostic()
	old := exec.CommandContext(diagnosticContext, "git", args...)
	old.Env = Environment()
	old.Stdout = io.Discard
	old.Stderr = io.Discard
	startErr := old.Start()
	var waitErr error
	if startErr == nil {
		waitErr = old.Wait()
	}
	t.Logf("historical aggregate diagnostic: path_arg_bytes=%d start=%v wait=%v; host-dependent, not a correctness requirement", pathBytes, startErr, waitErr)
	start := time.Now()
	scope := NewReadScope(context.Background())
	defer scope.Close()
	if err := scope.PreloadRequired(context.Background(), bindings(r, ss)); err != nil {
		t.Fatal(err)
	}
	if len(scope.entries) != len(ss) {
		t.Fatal("incomplete capacity publication")
	}
	for _, s := range ss {
		raw, ok := scope.entries[sourceKey{r, s}]
		if !ok || !bytes.Equal(raw, nil) {
			t.Fatalf("capacity key/payload mismatch: %q present=%v raw=%q", s.Path, ok, raw)
		}
	}
	t.Logf("ASSERT P1 capacity exact bindings=%d path_arg_bytes=%d duration=%s", len(ss), pathBytes, time.Since(start))
}

// publishStreamReady exposes the PID only after the staging file is fully
// written and closed. Each fixture has its own directory and absent ready path.
// beforePublish is a test-only checkpoint; the child fixture passes nil.
func publishStreamReady(path string, pid int, beforePublish func()) error {
	staging := path + ".tmp"
	if err := os.WriteFile(staging, []byte(fmt.Sprint(pid)), 0600); err != nil {
		return err
	}
	if beforePublish != nil {
		beforePublish()
	}
	return os.Rename(staging, path)
}

// registerStreamCleanup runs even when Ready calls Fatal/Goexit. Completion is
// separate from the result channel, so cleanup never consumes a diagnostic.
func registerStreamCleanup(t *testing.T, cancel context.CancelFunc, finished <-chan struct{}) {
	t.Helper()
	t.Cleanup(func() {
		cancel()
		select {
		case <-finished:
		case <-time.After(5 * time.Second):
			t.Error("stream cleanup did not join")
		}
	})
}

func init() {
	mode := os.Getenv("CAPTUREGIT_STREAM_CHILD")
	if mode == "" {
		return
	}
	if err := publishStreamReady(os.Getenv("CAPTUREGIT_STREAM_READY"), os.Getpid(), nil); err != nil {
		os.Exit(101)
	}
	switch mode {
	case "malformed-live":
		fmt.Print("bad\n")
		time.Sleep(30 * time.Second)
	case "early":
		os.Exit(7)
	case "cancel":
		time.Sleep(30 * time.Second)
	case "backpressure":
		// Output and stderr exceed pipe capacity before reading any input. A parent
		// writing stdin synchronously before consuming stdout would deadlock here.
		_, _ = os.Stdout.Write(bytes.Repeat([]byte("x"), 2<<20))
		_, _ = os.Stderr.Write(bytes.Repeat([]byte("e"), 2<<20))
		_, _ = io.Copy(io.Discard, os.Stdin)
	}
	os.Exit(0)
}
func TestSelectedStreamProcess(t *testing.T) {
	for _, mode := range []string{"malformed-live", "early", "cancel", "backpressure"} {
		t.Run(mode, func(t *testing.T) {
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
			t.Setenv("CAPTUREGIT_STREAM_CHILD", mode)
			t.Setenv("CAPTUREGIT_STREAM_READY", ready)
			t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
			t.Setenv("GORACE", os.Getenv("GORACE")+" atexit_sleep_ms=0")
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan error, 1)
			finished := make(chan struct{})
			registerStreamCleanup(t, cancel, finished)
			go func() {
				defer close(finished)
				done <- requiredStream(ctx, Repository{GitDir: dir}, strings.NewReader(strings.Repeat("a\n", 1<<20)), func(r io.Reader) error {
					if mode == "backpressure" {
						n, err := io.Copy(io.Discard, r)
						if err != nil {
							return err
						}
						if n != 2<<20 {
							return fmt.Errorf("output length %d", n)
						}
						return nil
					}
					_, err := readRequiredBlobs(r, []Source{{Blob: strings.Repeat("a", 40), Digest: Digest(nil)}})
					return err
				})
			}()
			pid := testgit.Ready(t, ready)
			if mode == "cancel" {
				cancel()
			}
			select {
			case err := <-done:
				if (err == nil) != (mode == "backpressure") {
					t.Fatalf("mode=%s err=%v", mode, err)
				}
				if mode == "early" {
					var exit *exec.ExitError
					if !errors.As(err, &exit) || exit.ExitCode() != 7 {
						t.Fatalf("native exit diagnostic lost: %v", err)
					}
				}
				if mode == "cancel" && !errors.Is(err, context.Canceled) {
					t.Fatalf("cancellation diagnostic lost: %v", err)
				}
			case <-time.After(5 * time.Second):
				cancel()
				t.Fatal("stream did not join")
			}
			testgit.AssertWaited(t, pid)
		})
	}
	t.Log("ASSERT P2 finite concurrent I/O early failure cancellation and reap")
}
