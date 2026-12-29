package capturegit

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Git invokes this controlled pass-through filter only if observation crosses the
// nested-worktree boundary. No shell utilities or platform-specific executable are
// required; the Git helper command reexecutes this test binary.
func TestCaptureGitFilterHelper(t *testing.T) {
	marker := os.Getenv("CAPTURE_GIT_FILTER_MARKER")
	if marker == "" {
		return
	}
	if err := os.WriteFile(marker, []byte("invoked"), 0600); err != nil {
		os.Exit(2)
	}
	if _, err := io.Copy(os.Stdout, os.Stdin); err != nil {
		os.Exit(3)
	}
	os.Exit(0)
}

func captureGitClosure(t *testing.T) {
	t.Run("gitlinks", func(t *testing.T) {
		for _, phase := range []string{"pre", "post"} {
			t.Run(phase, func(t *testing.T) {
				for _, kind := range []string{"clean", "untracked", "ignored", "nested-tracked-edit", "helper", "moved-head", "staged-gitlink", "outer-tracked-edit"} {
					t.Run(kind, func(t *testing.T) {
						root := t.TempDir()
						fixtureGit(t, root, "init", "-q")
						sub := filepath.Join(root, "sub")
						if err := os.Mkdir(sub, 0700); err != nil {
							t.Fatal(err)
						}
						fixtureGit(t, sub, "init", "-q")
						put := func(path, body string) {
							t.Helper()
							if err := os.WriteFile(path, []byte(body), 0600); err != nil {
								t.Fatal(err)
							}
						}
						put(filepath.Join(sub, "a.txt"), "base\n")
						put(filepath.Join(sub, ".gitattributes"), "*.txt filter=closure\n")
						fixtureGit(t, sub, "add", ".")
						fixtureGit(t, sub, "commit", "-qm", "nested fixture")
						oid := fixtureGit(t, sub, "rev-parse", "HEAD")
						put(filepath.Join(root, "outer.txt"), "base\n")
						put(filepath.Join(root, ".gitmodules"), "[submodule \"sub\"]\n\tpath = sub\n\turl = /nonexistent-local-closure-source\n")
						fixtureGit(t, root, "add", "outer.txt", ".gitmodules")
						fixtureGit(t, root, "update-index", "--add", "--cacheinfo", "160000,"+oid+",sub")
						fixtureGit(t, root, "commit", "-qm", "outer fixture")
						before, e := locate(context.Background(), root, true)
						if e != nil {
							t.Fatal("fixture locator", e)
						}
						if status := fixtureGit(t, root, "status", "--porcelain=v1", "--untracked-files=no", "--ignore-submodules=dirty"); status != "" {
							t.Fatal("fixture not clean", status)
						}
						marker := filepath.Join(t.TempDir(), "filter-marker")
						wantClean := true
						switch kind {
						case "untracked":
							put(filepath.Join(sub, "untracked.txt"), "untracked\n")
						case "ignored":
							put(filepath.Join(sub, ".git", "info", "exclude"), "ignored.txt\n")
							put(filepath.Join(sub, "ignored.txt"), "ignored\n")
						case "nested-tracked-edit", "helper":
							if kind == "helper" {
								exe, e := os.Executable()
								if e != nil {
									t.Fatal(e)
								}
								quoted := "'" + strings.ReplaceAll(filepath.ToSlash(exe), "'", "'\\''") + "'"
								fixtureGit(t, sub, "config", "filter.closure.clean", quoted+" -test.run=^TestCaptureGitFilterHelper$")
								t.Setenv("CAPTURE_GIT_FILTER_MARKER", marker)
							}
							put(filepath.Join(sub, "a.txt"), "edit\n")
							stamp := time.Now().Add(2 * time.Second)
							if e := os.Chtimes(filepath.Join(sub, "a.txt"), stamp, stamp); e != nil {
								t.Fatal(e)
							}
						case "moved-head", "staged-gitlink":
							fixtureGit(t, sub, "commit", "--allow-empty", "-qm", "moved nested HEAD")
							if kind == "staged-gitlink" {
								fixtureGit(t, root, "add", "sub")
							}
							wantClean = false
						case "outer-tracked-edit":
							put(filepath.Join(root, "outer.txt"), "edit\n")
							wantClean = false
						}
						var observed Observation
						if phase == "pre" {
							observed, e = Observe(context.Background(), root)
						} else {
							observed, e = Check(context.Background(), before)
						}
						if kind == "helper" {
							t.Run("helper-not-run", func(t *testing.T) {
								if data, e := os.ReadFile(marker); e == nil {
									t.Fatalf("G1 helper executed: marker=%q", data)
								} else if !os.IsNotExist(e) {
									t.Fatal("fixture marker read", e)
								}
							})
						}
						t.Run("admission", func(t *testing.T) {
							if (e == nil && observed.Status == "clean") != wantClean {
								t.Fatalf("G1/G2 %s %s: status=%s error=%v wantClean=%t", phase, kind, observed.Status, e, wantClean)
							}
						})
						if !wantClean {
							t.Run("diagnostic", func(t *testing.T) {
								if observed.Diagnostic == "" || len(observed.TrackedStatus) == 0 {
									t.Fatal("G2 refusal lost tracked diagnostic")
								}
							})
						}
					})
				}
			})
		}
	})
	t.Run("environment", func(t *testing.T) {
		for _, name := range []string{"git_object_directory", "Git_Dir", "gIt_wOrK_tReE", "git_config_count", "Git_Config_Parameters"} {
			t.Run(name, func(t *testing.T) {
				t.Setenv(name, "controlled inherited override")
				for _, entry := range Environment() {
					key, _, _ := strings.Cut(entry, "=")
					if strings.EqualFold(key, name) {
						t.Fatalf("G3 mixed-case routing survived: %s", key)
					}
				}
			})
		}
		guards := map[string]string{"GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": os.DevNull, "GIT_ATTR_NOSYSTEM": "1", "GIT_OPTIONAL_LOCKS": "0", "GIT_NO_LAZY_FETCH": "1", "GIT_NO_REPLACE_OBJECTS": "1", "GIT_TERMINAL_PROMPT": "0", "GIT_PROTOCOL_FROM_USER": "0", "GIT_ALLOW_PROTOCOL": "", "GIT_LITERAL_PATHSPECS": "1"}
		for key, want := range guards {
			t.Run(key, func(t *testing.T) {
				t.Setenv(strings.ToLower(key), "hostile inherited guard")
				count := 0
				for _, entry := range Environment() {
					k, v, _ := strings.Cut(entry, "=")
					if strings.EqualFold(k, key) {
						count++
						if k != key || v != want {
							t.Fatalf("G3 nonauthoritative guard %s=%q", k, v)
						}
					}
				}
				if count != 1 {
					t.Fatalf("G3 guard cardinality %s: %d", key, count)
				}
			})
		}
	})
}
