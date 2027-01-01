package capturegit

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// A copied test executable forwards native Git and mutates only its disposable
// fixture after one exact command, exposing both sides of the added type phase.
func init() {
	if os.Getenv("CAPTUREGIT_CHILD_TYPE_PEER") != "1" {
		return
	}
	args := os.Args[1:]
	cmd := exec.Command(os.Getenv("CAPTUREGIT_CHILD_TYPE_GIT"), args...)
	cmd.Stdin, cmd.Stderr = os.Stdin, os.Stderr
	raw, err := cmd.Output()
	f, e := os.OpenFile(os.Getenv("CAPTUREGIT_CHILD_TYPE_LOG"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if e != nil {
		os.Exit(111)
	}
	if json.NewEncoder(f).Encode(args) != nil || f.Close() != nil {
		os.Exit(112)
	}
	if err != nil {
		os.Exit(113)
	}
	target := os.Getenv("CAPTUREGIT_CHILD_TYPE_TARGET")
	after := os.Getenv("CAPTUREGIT_CHILD_TYPE_AFTER")
	if len(args) >= 3 && args[len(args)-1] == target && args[len(args)-3] == after {
		dir := os.Getenv("CAPTUREGIT_CHILD_TYPE_DIR")
		switch os.Getenv("CAPTUREGIT_CHILD_TYPE_MODE") {
		case "config":
			f, e := os.OpenFile(filepath.Join(dir, "config"), os.O_APPEND|os.O_WRONLY, 0600)
			if e != nil {
				os.Exit(114)
			}
			_, e = f.WriteString("\n[filter \"child\"]\n clean = false\n")
			if e != nil || f.Close() != nil {
				os.Exit(115)
			}
		case "alternates":
			if os.WriteFile(filepath.Join(dir, "objects/info/alternates"), []byte("/not-allowed\n"), 0600) != nil {
				os.Exit(116)
			}
		case "locator":
			if os.WriteFile(filepath.Join(dir, "commondir"), []byte("/not-present\n"), 0600) != nil {
				os.Exit(117)
			}
		}
	}
	_, _ = os.Stdout.Write(raw)
	os.Exit(0)
}

// These are correctly stored native objects with a deliberately wrong directory
// entry type. No physical special-name files or cryptographic assumptions are used.
func childTypeFixture(t *testing.T, format, kind string) (Repository, []Source, string) {
	t.Helper()
	body := []byte("body")
	oid := streamBlob(t, format, body)
	ss := []Source{{"x", "100644", oid, Digest(body), 4}, {"b", "100644", oid, Digest(body), 4}}
	r := streamRepository(t, format, ss, map[string][]byte{oid: body})
	child := r.Commit
	switch kind {
	case "tree":
		child = streamGit(t, r.Root, nil, "rev-parse", r.Commit+"^{tree}")
	case "tag":
		tag := "object " + child + "\ntype commit\ntag child\ntagger Fixture <fixture@invalid> 1 +0000\n\nchild tag\n"
		child = streamGit(t, r.Root, []byte(tag), "hash-object", "-w", "-t", "tag", "--stdin")
	}
	if actual := streamGit(t, r.Root, nil, "cat-file", "-t", child); actual != kind {
		t.Fatalf("fixture actual type=%s want=%s", actual, kind)
	}
	// Prove ls-tree's implicit peeling is actually available on this native Git.
	if got := streamGit(t, r.Root, nil, "ls-tree", "-z", child); !strings.Contains(got, "\tx\x00") {
		t.Fatalf("fixture child does not expose x: %q", got)
	}
	childID, _ := hex.DecodeString(child)
	blobID, _ := hex.DecodeString(oid)
	treeBody := append([]byte("40000 a\x00"), childID...)
	treeBody = append(treeBody, []byte("100644 b\x00")...)
	treeBody = append(treeBody, blobID...)
	tree := streamGit(t, r.Root, treeBody, "hash-object", "-w", "-t", "tree", "--literally", "--stdin")
	r.Commit = streamGit(t, r.Root, nil, "-c", "commit.gpgsign=false", "commit-tree", tree, "-m", "directory type fixture")
	ss[0].Path = "a/x"
	return r, ss, child
}

func TestSelectedChildActualType(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		for _, kind := range []string{"commit", "tag"} {
			t.Run(format+"/"+kind, func(t *testing.T) {
				r, ss, child := childTypeFixture(t, format, kind)
				ctx := context.Background()
				if _, err := Resolve(ctx, r, ss[0]); err == nil {
					t.Fatal("ordinary Resolve unexpectedly accepted directory child")
				}
				for _, reverse := range []bool{false, true} {
					for _, retained := range []bool{false, true} {
						scope := NewReadScope(ctx)
						defer scope.Close()
						// Stage another repository first, while preserving an independent old hit.
						other, more, _ := childTypeFixture(t, format, "tree")
						if retained {
							if _, err := scope.Resolve(ctx, other, more[1]); err != nil {
								t.Fatal(err)
							}
						}
						before := scope.Stats()
						oldEntries := make(map[sourceKey][]byte)
						for k, v := range scope.entries {
							oldEntries[k] = bytes.Clone(v)
						}
						oldFacts := make(map[Repository]struct{})
						for k, v := range scope.commitFacts {
							oldFacts[k] = v
						}
						oldPayloads := make(map[payloadKey]struct{})
						for k, v := range scope.payloads {
							oldPayloads[k] = v
						}
						selected := append([]Source(nil), ss...)
						if reverse {
							selected[0], selected[1] = selected[1], selected[0]
						}
						vector := bindings(r, selected)
						if retained {
							vector = append(bindings(other, more), vector...)
						}
						err := scope.PreloadRequired(ctx, vector)
						if err == nil {
							t.Errorf("ASSERT child actual type rejected: FAIL type=%s oid=%s reverse=%t retained=%t bindings=%d", kind, child, reverse, retained, scope.Stats().Bindings)
							continue
						}
						if !strings.Contains(err.Error(), "required child object is not a tree") {
							t.Fatalf("wrong rejection: %v", err)
						}
						if before != scope.Stats() || !reflect.DeepEqual(oldEntries, scope.entries) || !reflect.DeepEqual(oldFacts, scope.commitFacts) || !reflect.DeepEqual(oldPayloads, scope.payloads) {
							t.Fatal("failed child published new bytes/facts/accounting or changed preexisting hits")
						}
						if retained {
							got, err := scope.Resolve(ctx, other, more[1])
							if err != nil || !bytes.Equal(got, []byte("body")) {
								t.Fatal("preexisting hit changed", err)
							}
						}
					}
				}
				if !t.Failed() {
					t.Logf("ASSERT child actual type rejected: PASS type=%s; zero new bytes/facts/accounting; both orderings and retained hits", kind)
				}
			})
		}
	}
}

func TestSelectedChildTreePositive(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		t.Run(format, func(t *testing.T) {
			r, ss, _ := childTypeFixture(t, format, "tree")
			scope := NewReadScope(context.Background())
			defer scope.Close()
			if err := scope.PreloadRequired(context.Background(), bindings(r, ss)); err != nil {
				t.Fatal(err)
			}
			for _, s := range ss {
				if !bytes.Equal(scope.entries[sourceKey{r, s}], []byte("body")) {
					t.Fatal("valid child payload lost")
				}
			}
			t.Log("ASSERT valid tree child accepted")
		})
	}
}

// Keep this separate from type rejection: cat-file -t does not replace native
// ls-tree's verification that the loose object bytes belong to the selected OID.
func TestSelectedChildStorageIntegrity(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		t.Run(format, func(t *testing.T) {
			body := []byte("body")
			oid := streamBlob(t, format, body)
			ss := []Source{{"a/y", "100644", oid, Digest(body), 4}, {"b", "100644", oid, Digest(body), 4}}
			r := streamRepository(t, format, ss, map[string][]byte{oid: body})
			oldTree := streamGit(t, r.Root, nil, "rev-parse", r.Commit+":a")
			replacement := streamGit(t, r.Root, []byte("100644 blob "+oid+"\tx\x00"), "mktree", "-z")
			objectPath := func(id string) string { return filepath.Join(r.CommonDir, "objects", id[:2], id[2:]) }
			substitute, err := os.ReadFile(objectPath(replacement))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(objectPath(oldTree), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(objectPath(oldTree), substitute, 0600); err != nil {
				t.Fatal(err)
			}
			ss[0].Path = "a/x"
			scope := NewReadScope(context.Background())
			defer scope.Close()
			err = scope.PreloadRequired(context.Background(), bindings(r, ss))
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 128 {
				t.Fatalf("native storage rejection lost: %v", err)
			}
			if scope.Stats() != (ReadStats{}) || len(scope.entries) != 0 || len(scope.commitFacts) != 0 || len(scope.payloads) != 0 {
				t.Fatal("storage failure published")
			}
			t.Log("ASSERT substituted loose child rejected: exit 128, zero entries/facts/accounting")
		})
	}
}

func TestSelectedChildFreshPhases(t *testing.T) {
	for _, after := range []string{"ls-tree", "cat-file"} {
		for _, mode := range []string{"config", "alternates", "locator"} {
			t.Run(after+"/"+mode, func(t *testing.T) {
				r, ss, child := childTypeFixture(t, "sha1", "tree")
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
				target := child
				if after == "ls-tree" {
					target = r.Commit
				}
				t.Setenv("CAPTUREGIT_CHILD_TYPE_PEER", "1")
				t.Setenv("CAPTUREGIT_CHILD_TYPE_GIT", real)
				t.Setenv("CAPTUREGIT_CHILD_TYPE_LOG", log)
				t.Setenv("CAPTUREGIT_CHILD_TYPE_TARGET", target)
				t.Setenv("CAPTUREGIT_CHILD_TYPE_AFTER", after)
				t.Setenv("CAPTUREGIT_CHILD_TYPE_MODE", mode)
				t.Setenv("CAPTUREGIT_CHILD_TYPE_DIR", r.GitDir)
				t.Setenv("GORACE", os.Getenv("GORACE")+" atexit_sleep_ms=0")
				t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
				scope := NewReadScope(context.Background())
				defer scope.Close()
				if err := scope.PreloadRequired(context.Background(), bindings(r, ss)); err == nil {
					t.Fatal("phase mutation accepted")
				}
				if scope.Stats() != (ReadStats{}) || len(scope.entries) != 0 || len(scope.commitFacts) != 0 || len(scope.payloads) != 0 {
					t.Fatal("phase failure published")
				}
				calls, err := os.ReadFile(log)
				if err != nil {
					t.Fatal(err)
				}
				triggerSeen := false
				for _, line := range bytes.Split(bytes.TrimSpace(calls), []byte{'\n'}) {
					var args []string
					if err := json.Unmarshal(line, &args); err != nil {
						t.Fatal(err)
					}
					if len(args) < 3 {
						continue
					}
					tail := args[len(args)-3:]
					if tail[0] == after && tail[2] == target {
						triggerSeen = true
					}
					forbidden := "cat-file"
					if after == "cat-file" {
						forbidden = "ls-tree"
					}
					if tail[0] == forbidden && tail[2] == child {
						t.Fatalf("native child command ran after unsafe phase: %q", tail)
					}
				}
				if !triggerSeen {
					t.Fatal("phase mutation never triggered")
				}
				t.Log("ASSERT fresh checks before child type and child traversal")
			})
		}
	}
}

func TestSelectedChildNonUTF8Neighbor(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		t.Run(format, func(t *testing.T) {
			body := []byte("body")
			oid := streamBlob(t, format, body)
			ss := []Source{{"a/x", "100644", oid, Digest(body), 4}, {"b", "100644", oid, Digest(body), 4}}
			neighbor := Source{"a/bad\xffname", "100644", oid, Digest(body), 4}
			r := streamRepository(t, format, append(append([]Source{}, ss...), neighbor), map[string][]byte{oid: body})
			for _, s := range ss {
				if _, err := Resolve(context.Background(), r, s); err != nil {
					t.Fatal(err)
				}
			}
			scope := NewReadScope(context.Background())
			defer scope.Close()
			if err := scope.PreloadRequired(context.Background(), bindings(r, ss)); err != nil {
				t.Fatal(err)
			}
			t.Log("ASSERT non-UTF8 neighbor does not refuse valid selections")
		})
	}
}
