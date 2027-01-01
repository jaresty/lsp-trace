package capturegit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unsafe"
)

// This private compiled peer forwards to installed native Git. Argument and
// output-byte measurements belong to tests only, never the production runner.
type commitCall struct {
	Args  []string
	Bytes int
}

func init() {
	if os.Getenv("CAPTUREGIT_COMMIT_PEER") != "1" {
		return
	}
	cmd := exec.Command(os.Getenv("CAPTUREGIT_COMMIT_GIT"), os.Args[1:]...)
	cmd.Stdin, cmd.Stderr = os.Stdin, os.Stderr
	raw, err := cmd.Output()
	f, e := os.OpenFile(os.Getenv("CAPTUREGIT_COMMIT_LOG"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if e != nil {
		os.Exit(119)
	}
	if json.NewEncoder(f).Encode(commitCall{os.Args[1:], len(raw)}) != nil {
		os.Exit(118)
	}
	if f.Close() != nil {
		os.Exit(117)
	}
	_, _ = os.Stdout.Write(raw)
	if err != nil {
		os.Exit(116)
	}
	os.Exit(0)
}
func commitCounter(t *testing.T) func() []commitCall {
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
	log := filepath.Join(dir, "calls.jsonl")
	t.Setenv("CAPTUREGIT_COMMIT_GIT", real)
	t.Setenv("CAPTUREGIT_COMMIT_LOG", log)
	t.Setenv("CAPTUREGIT_COMMIT_PEER", "1")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func() []commitCall {
		raw, err := os.ReadFile(log)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			t.Fatal(err)
		}
		var calls []commitCall
		for _, line := range bytes.Split(bytes.TrimSpace(raw), []byte{'\n'}) {
			var c commitCall
			if err := json.Unmarshal(line, &c); err != nil {
				t.Fatal(err)
			}
			calls = append(calls, c)
		}
		return calls
	}
}
func commitFixture(t *testing.T) (string, Repository, Source, Source) {
	t.Helper()
	dir, _, first := fixture(t)
	body := []byte("second source\x00\n")
	if err := os.WriteFile(filepath.Join(dir, "second"), body, 0600); err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, dir, "add", "second")
	fixtureGit(t, dir, "commit", "-qm", "second")
	o, err := Observe(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	second := Source{"second", "100644", fixtureGit(t, dir, "rev-parse", "HEAD:second"), Digest(body), uint64(len(body))}
	return dir, *o.Repository, first, second
}
func commitBaseline() bool { return os.Getenv("CAPTUREGIT_COMMIT_BASELINE") == "1" }
func TestCommitScopeNativeCounts(t *testing.T) {
	_, r, first, second := commitFixture(t)
	calls := commitCounter(t)
	ctx := context.Background()
	scope := NewReadScope(ctx)
	defer scope.Close()
	check := func(label string, sc *ReadScope, repo Repository, src Source, want int) []commitCall {
		t.Helper()
		before := len(calls())
		got, err := sc.Resolve(ctx, repo, src)
		if err != nil || Digest(got) != src.Digest || uint64(len(got)) != src.ByteLength {
			t.Fatalf("%s body %q %v", label, got, err)
		}
		delta := calls()[before:]
		total := 0
		for _, c := range delta {
			total += c.Bytes
		}
		t.Logf("MEASURE %s calls=%d stdout_bytes=%d body_bytes=%d digest=%s", label, len(delta), total, len(got), Digest(got))
		if len(delta) != want {
			t.Fatalf("%s calls=%d want=%d", label, len(delta), want)
		}
		return delta
	}
	cold := check("first", scope, r, first, 5)
	check("warm", scope, r, first, 0)
	want := 4
	if commitBaseline() {
		want = 5
	}
	next := check("second", scope, r, second, want)
	if len(calls()) != 5+want {
		t.Fatal("cumulative count", len(calls()))
	}
	// Compare entire argv, not just the number of processes. The path changes,
	// but only the commit-type command may disappear.
	var filtered [][]string
	for _, c := range cold {
		a := append([]string(nil), c.Args...)
		if len(a) >= 3 && reflect.DeepEqual(a[len(a)-3:], []string{"cat-file", "-t", r.Commit}) && !commitBaseline() {
			continue
		}
		if a[len(a)-1] == first.Path {
			a[len(a)-1] = second.Path
		}
		filtered = append(filtered, a)
	}
	var actual [][]string
	for _, c := range next {
		actual = append(actual, c.Args)
	}
	if !reflect.DeepEqual(filtered, actual) {
		t.Fatalf("wrong omitted command: want=%q got=%q", filtered, actual)
	}
	changed := r
	changed.RequestedWorkspace += "/other-spelling"
	check("different-repository-key", scope, changed, second, 5)
	fresh := NewReadScope(ctx)
	defer fresh.Close()
	check("independent", fresh, r, second, 5)
	check("unscoped", nil, r, second, 5)
	t.Log("ASSERT P1 exact historical type reuse only")
}

func TestCommitScopeFreshRefusals(t *testing.T) {
	for _, kind := range []string{"commondir", "backpointer"} {
		t.Run("linked-"+kind, func(t *testing.T) {
			dir, _, first, second := commitFixture(t)
			linked := filepath.Join(t.TempDir(), "linked")
			fixtureGit(t, dir, "worktree", "add", "--detach", linked, "HEAD")
			ctx := context.Background()
			observed, err := Observe(ctx, linked)
			if err != nil || observed.Repository == nil {
				t.Fatalf("observe linked worktree: %v", err)
			}
			r := *observed.Repository
			if r.GitDir == r.CommonDir {
				t.Fatal("fixture is not a linked worktree")
			}
			// Both sources belong to this exact repository binding. Validate the
			// second outside the scope so that it remains unseen by the scope.
			if got, err := Resolve(ctx, r, second); err != nil || Digest(got) != second.Digest || uint64(len(got)) != second.ByteLength {
				t.Fatalf("unseen source is not valid: %q %v", got, err)
			}
			var path, replacement, want string
			if kind == "commondir" {
				other := filepath.Join(t.TempDir(), "other.git")
				clone := exec.Command("git", "-c", "core.hooksPath="+os.DevNull, "clone", "--bare", "--no-hardlinks", "--", dir, other)
				// Only this fixture setup permits local transport; no network protocol.
				clone.Env = append(Environment(), "GIT_ALLOW_PROTOCOL=file")
				if out, err := clone.CombinedOutput(); err != nil {
					t.Fatalf("local fixture clone: %v %s", err, out)
				}
				// Ask Git for portable absolute path output rather than interpreting
				// its default relative output or assuming a host-specific prefix.
				replacement = fixtureGit(t, other, "rev-parse", "--path-format=absolute", "--git-common-dir")
				path = filepath.Join(r.GitDir, "commondir")
				want = "capturegit: common directory binding"
				for _, object := range []struct{ oid, typ string }{{r.Commit, "commit"}, {second.Blob, "blob"}} {
					if got := fixtureGit(t, other, "cat-file", "-t", object.oid); got != object.typ {
						t.Fatalf("alternate object %s: %s", object.oid, got)
					}
				}
			} else {
				other := filepath.Join(t.TempDir(), "other-linked")
				fixtureGit(t, dir, "worktree", "add", "--detach", other, "HEAD")
				root := fixtureGit(t, other, "rev-parse", "--path-format=absolute", "--show-toplevel")
				replacement = filepath.Join(root, ".git")
				path = filepath.Join(r.GitDir, "gitdir")
				want = "capturegit: linked worktree root binding"
			}
			original, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			restore := func() {
				if err := os.WriteFile(path, original, info.Mode().Perm()); err != nil {
					t.Error("restore routing file:", err)
				}
			}
			defer restore()
			calls := commitCounter(t)
			scope := NewReadScope(ctx)
			defer scope.Close()
			if got, err := scope.Resolve(ctx, r, first); err != nil || Digest(got) != first.Digest || uint64(len(got)) != first.ByteLength {
				t.Fatalf("seed: %q %v", got, err)
			}
			checkFact := func() {
				t.Helper()
				if _, ok := scope.commitFacts[r]; !ok || len(scope.commitFacts) != 1 {
					t.Fatal("exact repository fact changed", scope.commitFacts)
				}
			}
			checkFact()
			before := scope.Stats()
			if before.Bindings != 1 || before.Misses != 1 || before.Hits != 0 || len(calls()) != 5 {
				t.Fatal("seed accounting", before, len(calls()))
			}
			if err := os.WriteFile(path, []byte(replacement+"\n"), info.Mode().Perm()); err != nil {
				t.Fatal(err)
			}
			got, err := scope.Resolve(ctx, r, second)
			if err == nil || err.Error() != want || got != nil {
				t.Fatalf("routing refusal: bytes=%q err=%v want=%q", got, err, want)
			}
			checkFact()
			expected := before
			expected.Requests++
			expected.Misses++
			if after := scope.Stats(); after != expected || len(scope.entries) != 1 || len(scope.payloads) != 1 {
				t.Fatal("refusal admitted cache state", before, after)
			}
			refusalCalls := len(calls()) - 5
			wantCalls := 0 // The back-pointer check precedes native discovery.
			if kind == "commondir" {
				wantCalls = 1
			}
			if refusalCalls != wantCalls {
				t.Fatal("wrong routing guard reached", refusalCalls, wantCalls)
			}
			restore()
			start := len(calls())
			got, err = scope.Resolve(ctx, r, second)
			if err != nil || Digest(got) != second.Digest || uint64(len(got)) != second.ByteLength {
				t.Fatalf("restored unseen source: %q %v", got, err)
			}
			checkFact()
			after := scope.Stats()
			if after.Requests != 3 || after.Misses != 3 || after.Hits != 0 || after.Bindings != 2 || len(scope.entries) != 2 || len(scope.payloads) != 2 || len(calls())-start != 4 {
				t.Fatal("restored binding was not freshly admitted", after, len(calls())-start)
			}
			t.Logf("ROUTING %s exact_refusal=%q refusal_calls=%d restored_calls=4 facts=1 bindings=2 misses=3 hits=0", kind, want, refusalCalls)
		})
	}
	for _, kind := range []string{"config", "include", "promisor", "alternates", "locator", "mode", "oid", "path", "digest", "length", "invalid-digest", "missing-commit", "missing-blob", "nonblob"} {
		t.Run(kind, func(t *testing.T) {
			dir, r, first, second := commitFixture(t)
			ctx := context.Background()
			scope := NewReadScope(ctx)
			defer scope.Close()
			if _, err := scope.Resolve(ctx, r, first); err != nil {
				t.Fatal(err)
			}
			want := ""
			switch kind {
			case "config":
				fixtureGit(t, dir, "config", "filter.inert.marker", "present")
				want = "configuration"
			case "include":
				path := filepath.Join(t.TempDir(), "included")
				if err := os.WriteFile(path, []byte("[filter \"inert\"]\n marker = present\n"), 0600); err != nil {
					t.Fatal(err)
				}
				fixtureGit(t, dir, "config", "include.path", path)
				want = "configuration"
			case "promisor":
				fixtureGit(t, dir, "config", "remote.inert.promisor", "true")
				want = "configuration"
			case "alternates":
				if err := os.WriteFile(filepath.Join(r.CommonDir, "objects", "info", "alternates"), []byte(filepath.Join(t.TempDir(), "objects")+"\n"), 0600); err != nil {
					t.Fatal(err)
				}
				want = "alternate"
			case "locator":
				if err := os.Rename(r.GitDir, r.GitDir+".moved"); err != nil {
					t.Fatal(err)
				}
			case "mode":
				second.Mode = "100755"
				want = "correspondence"
			case "oid":
				second.Blob = first.Blob
				want = "correspondence"
			case "path":
				second.Path = "absent"
				want = "path absent"
			case "digest":
				second.Digest = first.Digest
				want = "digest/length"
			case "length":
				second.ByteLength++
				want = "digest/length"
			case "invalid-digest":
				second.Digest = "sha256:" + strings.Repeat("z", 64)
				want = "invalid digest"
			case "missing-commit":
				if err := os.Remove(filepath.Join(r.CommonDir, "objects", r.Commit[:2], r.Commit[2:])); err != nil {
					t.Fatal(err)
				}
			case "missing-blob":
				if err := os.Remove(filepath.Join(r.CommonDir, "objects", second.Blob[:2], second.Blob[2:])); err != nil {
					t.Fatal(err)
				}
				want = "missing blob"
			case "nonblob":
				raw, err := os.ReadFile(filepath.Join(r.CommonDir, "objects", r.Commit[:2], r.Commit[2:]))
				if err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(r.CommonDir, "objects", second.Blob[:2], second.Blob[2:])
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, raw, 0600); err != nil {
					t.Fatal(err)
				}
				want = "expected blob object"
			}
			got, err := scope.Resolve(ctx, r, second)
			if err == nil || got != nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("refusal %q %v want=%q", got, err, want)
			}
			if scope.Stats().Bindings != 1 {
				t.Fatal("failure published", scope.Stats())
			}
			t.Logf("REFUSAL %s err=%v", kind, err)
			warm, err := scope.Resolve(ctx, r, first)
			if err != nil || Digest(warm) != first.Digest {
				t.Fatal("previous success poisoned", err)
			}
		})
	}
	t.Log("ASSERT P3 new bindings retain safety mapping and content checks")
}

func TestCommitScopeHistoricalType(t *testing.T) {
	dir, r, first, second := commitFixture(t)
	ctx := context.Background()
	scope := NewReadScope(ctx)
	defer scope.Close()
	calls := commitCounter(t)
	if _, err := scope.Resolve(ctx, r, first); err != nil {
		t.Fatal(err)
	}
	tree := fixtureGit(t, dir, "rev-parse", "HEAD^{tree}")
	// Controlled local object-file corruption, not a valid alternate history or
	// a hash attack: native Git reads a tree at the formerly observed commit path.
	raw, err := os.ReadFile(filepath.Join(r.CommonDir, "objects", tree[:2], tree[2:]))
	if err != nil {
		t.Fatal(err)
	}
	commitPath := filepath.Join(r.CommonDir, "objects", r.Commit[:2], r.Commit[2:])
	if err = os.Remove(commitPath); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(commitPath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if typ := fixtureGit(t, dir, "cat-file", "-t", r.Commit); typ != "tree" {
		t.Fatal("mutation did not change native type", typ)
	}
	before := len(calls())
	got, err := scope.Resolve(ctx, r, second)
	delta := calls()[before:]
	if len(delta) != 3 || err == nil || got != nil {
		t.Fatalf("corrupt object must fail native checks: calls=%d bytes=%q err=%v", len(delta), got, err)
	}
	last := delta[len(delta)-1].Args
	want := []string{"ls-tree", "-r", "-z", "--full-tree", r.Commit, "--", second.Path}
	if commitBaseline() {
		want = []string{"cat-file", "-t", r.Commit}
	}
	if !reflect.DeepEqual(last[len(last)-len(want):], want) {
		t.Fatalf("wrong historical/fresh check: %q want suffix %q", last, want)
	}
	t.Logf("HISTORY historical_type_reused=%t native_mapping_refused=%t current_type=tree", !commitBaseline(), !commitBaseline())
	for _, kind := range []string{"unscoped", "independent", "entries"} {
		var err error
		switch kind {
		case "unscoped":
			_, err = Resolve(ctx, r, second)
		case "independent":
			fresh := NewReadScope(ctx)
			_, err = fresh.Resolve(ctx, r, second)
			fresh.Close()
		case "entries":
			_, err = Entries(ctx, r)
		}
		if err == nil || !strings.Contains(err.Error(), "expected commit object") {
			t.Fatal(kind, err)
		}
	}
	// Even with the historical fact, a newly requested wrong mapping must fail.
	wrong := second
	wrong.Mode = "100755"
	_, err = scope.Resolve(ctx, r, wrong)
	if err == nil {
		t.Fatal("historical fact bypassed fresh mapping")
	}
	t.Log("HISTORY scoped_success=false fresh_type_refused=true wrong_mapping_refused=true")
	t.Log("ASSERT P1 historical fact is not current object immutability")
}

func TestCommitScopeSuccessPublication(t *testing.T) {
	for _, kind := range []string{"digest", "invalid-digest", "length", "blob", "cancel", "overflow"} {
		t.Run(kind, func(t *testing.T) {
			_, r, src, second := commitFixture(t)
			ctx := context.Background()
			scope := NewReadScope(ctx)
			defer scope.Close()
			bad := src
			lookup := ctx
			restore := func() {}
			switch kind {
			case "digest":
				bad.Digest = Digest([]byte("bad"))
			case "invalid-digest":
				bad.Digest = "sha256:" + strings.Repeat("z", 64)
			case "length":
				bad.ByteLength++
			case "blob":
				p := filepath.Join(r.CommonDir, "objects", src.Blob[:2], src.Blob[2:])
				raw, err := os.ReadFile(p)
				if err != nil {
					t.Fatal(err)
				}
				if err = os.Remove(p); err != nil {
					t.Fatal(err)
				}
				restore = func() {
					if err := os.WriteFile(p, raw, 0600); err != nil {
						t.Fatal(err)
					}
				}
			case "cancel":
				c, cancel := context.WithCancel(ctx)
				defer cancel()
				lookup = &cancelAtReadCheck{Context: c, cancel: cancel}
			case "overflow":
				scope.stats.Retained = math.MaxUint64
				restore = func() { scope.stats.Retained = 0 }
			}
			if _, err := scope.Resolve(lookup, r, bad); err == nil {
				t.Fatal("failure accepted")
			}
			if len(scope.entries) != 0 {
				t.Fatal("failure seeded bytes")
			}
			restore()
			calls := commitCounter(t)
			if _, err := scope.Resolve(ctx, r, src); err != nil {
				t.Fatal(err)
			}
			if len(calls()) != 5 {
				t.Fatal("failure seeded commit fact", len(calls()))
			}
			// A later failed binding under a NEW repository key must not publish that
			// key; an earlier successful fact must survive failure under its own key.
			other := r
			other.RequestedWorkspace += "/other"
			bad = src
			bad.ByteLength++
			if _, err := scope.Resolve(ctx, other, bad); err == nil {
				t.Fatal("later failure accepted")
			}
			before := len(calls())
			if _, err := scope.Resolve(ctx, other, src); err != nil {
				t.Fatal(err)
			}
			if len(calls())-before != 5 {
				t.Fatal("later failure seeded new key")
			}
			if _, err := scope.Resolve(ctx, r, bad); err == nil {
				t.Fatal("same key failure accepted")
			}
			before = len(calls())
			if _, err := scope.Resolve(ctx, r, second); err != nil {
				t.Fatal(err)
			}
			want := 4
			if commitBaseline() {
				want = 5
			}
			if len(calls())-before != want {
				t.Fatal("later failure poisoned previous fact", len(calls())-before)
			}
			scope.Close()
			if scope.Stats().Retained != 0 {
				t.Fatal("retained after close")
			}
			t.Logf("PUBLICATION %s repaired_calls=5 new_key_repaired_calls=5", kind)
		})
	}
	t.Log("ASSERT P2 successful publication follows failure cancellation and accounting gates")
}

func TestCommitScopeFactOwnership(t *testing.T) {
	_, r, first, second := commitFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	scope := NewReadScope(ctx)
	defer scope.Close()
	if _, err := scope.Resolve(ctx, r, first); err != nil {
		t.Fatal(err)
	}
	// Reflection deliberately keeps this guard compilable against the baseline;
	// absence of the private map is a behavioral RED, not a compiler failure.
	field := reflect.ValueOf(scope).Elem().FieldByName("commitFacts")
	if !field.IsValid() || field.Len() != 1 {
		t.Fatal("owned commit fact missing")
	}
	key := field.MapKeys()[0]
	original := reflect.ValueOf(r)
	for i := 0; i < original.NumField(); i++ {
		a, b := original.Field(i).String(), key.Field(i).String()
		if a != b {
			t.Fatal("repository key differs")
		}
		if len(a) > 1 && unsafe.StringData(a) == unsafe.StringData(b) {
			t.Fatal("unowned repository string", i)
		}
		changed := r
		v := reflect.ValueOf(&changed).Elem()
		v.Field(i).SetString(v.Field(i).String() + "x")
		if field.MapIndex(v).IsValid() {
			t.Fatal("repository key omits field", i)
		}
	}
	before := scope.Stats()
	if _, err := scope.Resolve(ctx, r, second); err != nil {
		t.Fatal(err)
	}
	if field.Len() != 1 {
		t.Fatal("same repository charged twice")
	}
	after := scope.Stats()
	if after.EntryBytes-before.EntryBytes != logicalBindingEntryBytes+logicalPayloadEntryBytes {
		t.Fatal("repeated fact charged", before, after)
	}
	cancel()
	if _, err := scope.Resolve(context.Background(), r, first); !errors.Is(err, context.Canceled) {
		t.Fatal("origin cancellation", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		scope.mu.Lock()
		closed := scope.closed
		empty := scope.entries == nil && scope.payloads == nil && reflect.ValueOf(scope).Elem().FieldByName("commitFacts").IsNil()
		scope.mu.Unlock()
		if closed {
			if !empty {
				t.Fatal("origin retained maps")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("origin cleanup did not run")
		}
		time.Sleep(time.Millisecond)
	}
	t.Log("ASSERT P2 exact cloned repository facts release with origin")
}
