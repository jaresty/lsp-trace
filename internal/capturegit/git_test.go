package capturegit

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func fixtureGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "core.hooksPath=" + os.DevNull, "-c", "commit.gpgsign=false", "-c", "user.name=Fixture", "-c", "user.email=fixture@invalid", "-C", dir}, args...)...)
	cmd.Env = Environment()
	b, e := cmd.CombinedOutput()
	if e != nil {
		t.Fatalf("fixture git %v: %v %s", args, e, b)
	}
	return strings.TrimSpace(string(b))
}
func fixture(t *testing.T) (string, Repository, Source) {
	t.Helper()
	dir := t.TempDir()
	fixtureGit(t, dir, "init", "-q")
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\n// 😀\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, dir, "add", "a.go")
	fixtureGit(t, dir, "commit", "-qm", "fixture")
	o, e := Observe(context.Background(), dir)
	if e != nil {
		t.Fatal("fixture admission", e)
	}
	entries, e := Entries(context.Background(), *o.Repository)
	if e != nil || len(entries) != 1 {
		t.Fatal("fixture tree", e)
	}
	raw, e := Blob(context.Background(), *o.Repository, entries[0])
	if e != nil {
		t.Fatal(e)
	}
	return dir, *o.Repository, Source{"a.go", entries[0].Mode, entries[0].OID, Digest(raw), uint64(len(raw))}
}
func TestCaptureGitAdmission(t *testing.T) {
	t.Run("closure", captureGitClosure)
	for _, kind := range []string{"clean", "untracked", "ignored", "unstaged", "staged", "deleted", "assume", "skip", "head", "canceled", "routing", "filter"} {
		t.Run(kind, func(t *testing.T) {
			dir, r, _ := fixture(t)
			want := true
			ctx := context.Background()
			switch kind {
			case "untracked":
				os.WriteFile(filepath.Join(dir, "other.go"), []byte("untracked"), 0600)
			case "ignored":
				os.WriteFile(filepath.Join(dir, ".git", "info", "exclude"), []byte("cache/\n"), 0600)
				os.Mkdir(filepath.Join(dir, "cache"), 0700)
				os.WriteFile(filepath.Join(dir, "cache", "x.go"), []byte("ignored"), 0600)
			case "unstaged", "staged":
				os.WriteFile(filepath.Join(dir, "a.go"), []byte("changed"), 0600)
				if kind == "staged" {
					fixtureGit(t, dir, "add", "a.go")
				}
				want = false
			case "deleted":
				os.Remove(filepath.Join(dir, "a.go"))
				want = false
			case "assume":
				fixtureGit(t, dir, "update-index", "--assume-unchanged", "a.go")
				want = false
			case "skip":
				fixtureGit(t, dir, "update-index", "--skip-worktree", "a.go")
				want = false
			case "head":
				fixtureGit(t, dir, "commit", "--allow-empty", "-qm", "moved")
				want = false
			case "canceled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
				want = false
			case "routing":
				t.Setenv("GIT_DIR", t.TempDir())
				t.Setenv("GIT_CONFIG_COUNT", "1")
				t.Setenv("GIT_CONFIG_KEY_0", "core.worktree")
				t.Setenv("GIT_CONFIG_VALUE_0", t.TempDir())
			case "filter":
				fixtureGit(t, dir, "config", "filter.unsafe.clean", "false")
				want = false
			}
			o, e := Check(ctx, r)
			if (e == nil && o.Status == "clean") != want {
				t.Fatalf("P1.admission %s: status=%s err=%v wantClean=%t", kind, o.Status, e, want)
			}
		})
	}
	t.Run("index-read-only", func(t *testing.T) {
		_, r, _ := fixture(t)
		p := filepath.Join(r.GitDir, "index")
		before, e := os.ReadFile(p)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = Check(context.Background(), r); e != nil {
			t.Fatal("fixture check", e)
		}
		after, e := os.ReadFile(p)
		if e != nil {
			t.Fatal(e)
		}
		if string(before) != string(after) {
			t.Fatal("P1.index: read-only check changed index")
		}
	})
}
func TestCaptureGitResolve(t *testing.T) {
	for _, kind := range []string{"exact", "dirty", "removed-source", "digest", "length", "path", "blob", "type", "missing", "missing-tree", "missing-commit", "unrelated-tree", "missing-repository", "unavailable-git", "rehashed-blob", "locator", "replacement", "canceled"} {
		t.Run(kind, func(t *testing.T) {
			dir, r, s := fixture(t)
			want := true
			ctx := context.Background()
			expected := "package a\n// 😀\r\n"
			switch kind {
			case "dirty":
				os.WriteFile(filepath.Join(dir, "a.go"), []byte("changed"), 0600)
			case "removed-source":
				os.Remove(filepath.Join(dir, "a.go"))
			case "digest":
				s.Digest = Digest([]byte("wrong"))
				want = false
			case "length":
				s.ByteLength++
				want = false
			case "path":
				s.Path = "other.go"
				want = false
			case "blob":
				s.Blob = strings.Repeat("0", len(s.Blob))
				want = false
			case "type":
				r.Commit = s.Blob
				want = false
			case "missing":
				os.Remove(filepath.Join(r.CommonDir, "objects", s.Blob[:2], s.Blob[2:]))
				want = false
			case "missing-commit":
				os.Remove(filepath.Join(r.CommonDir, "objects", r.Commit[:2], r.Commit[2:]))
				want = false
			case "unrelated-tree":
				os.Mkdir(filepath.Join(dir, "other"), 0700)
				os.WriteFile(filepath.Join(dir, "other", "unrelated.txt"), []byte("other"), 0600)
				fixtureGit(t, dir, "add", "other")
				fixtureGit(t, dir, "commit", "-qm", "unrelated subtree")
				o, e := Observe(ctx, dir)
				if e != nil {
					t.Fatal("fixture admission", e)
				}
				r = *o.Repository
				tree := fixtureGit(t, dir, "rev-parse", "HEAD:other")
				os.Remove(filepath.Join(r.CommonDir, "objects", tree[:2], tree[2:]))
			case "missing-tree":
				tree := fixtureGit(t, dir, "rev-parse", "HEAD^{tree}")
				os.Remove(filepath.Join(r.CommonDir, "objects", tree[:2], tree[2:]))
				want = false
			case "missing-repository":
				os.Rename(filepath.Join(dir, ".git"), filepath.Join(dir, "removed-git"))
				want = false
			case "unavailable-git":
				t.Setenv("PATH", t.TempDir())
				want = false
			case "rehashed-blob":
				other := []byte("other committed-shape content")
				os.WriteFile(filepath.Join(dir, "other"), other, 0600)
				s.Blob = fixtureGit(t, dir, "hash-object", "-w", "other")
				s.Digest = Digest(other)
				s.ByteLength = uint64(len(other))
				want = false
			case "locator":
				r.GitDir = filepath.Join(dir, "missing")
				want = false
			case "replacement":
				os.WriteFile(filepath.Join(dir, "replacement"), []byte("replacement"), 0600)
				oid := fixtureGit(t, dir, "hash-object", "-w", "replacement")
				fixtureGit(t, dir, "replace", s.Blob, oid)
			case "canceled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
				want = false
			}
			raw, e := Resolve(ctx, r, s)
			good := e == nil && string(raw) == expected
			if good != want || !want && e == nil {
				t.Fatalf("P2.resolve %s: raw=%q err=%v want=%t", kind, raw, e, want)
			}
		})
	}
}
