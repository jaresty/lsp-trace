package capturegit

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"lsp-trace/internal/testgit"
)

// The copied test executable is the direct Git child, not a shell or a
// forwarding process. This exercises finite EOF and owned Wait portably.
func init() {
	if os.Getenv("CAPTUREGIT_BATCH_PEER") != "1" {
		return
	}
	args := os.Args[1:]
	if len(args) >= 4 && reflect.DeepEqual(args[len(args)-4:], []string{"config", "--includes", "--null", "--list"}) {
		os.Exit(0)
	}
	if os.Getenv("CAPTUREGIT_BATCH_FORWARD") == "1" && (len(args) < 2 || !reflect.DeepEqual(args[len(args)-2:], []string{"cat-file", "--batch"})) {
		cmd := exec.Command(os.Getenv("CAPTUREGIT_REAL_GIT"), args...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			os.Exit(120)
		}
		os.Exit(0)
	}
	i := 0
	for i < len(args) && !strings.HasPrefix(args[i], "--git-dir=") {
		i++
	}
	if i == len(args) {
		os.Exit(121)
	}
	args = args[i+1:]
	mode := os.Getenv("CAPTUREGIT_BATCH_MODE")
	if len(args) > 0 && args[0] == "rev-parse" {
		if !reflect.DeepEqual(args, []string{"rev-parse", "--show-object-format", "--path-format=absolute", "--git-common-dir"}) {
			os.Exit(122)
		}
		raw, err := hex.DecodeString(os.Getenv("CAPTUREGIT_LOCATOR_HEX"))
		if err != nil {
			os.Exit(123)
		}
		_, _ = os.Stdout.Write(raw)
		os.Exit(0)
	}
	if !reflect.DeepEqual(args, []string{"cat-file", "--batch"}) {
		os.Exit(124)
	}
	input, err := io.ReadAll(os.Stdin)
	if err != nil || string(input) != os.Getenv("CAPTUREGIT_BATCH_OID")+"\n" {
		os.Exit(125)
	}
	if ready := os.Getenv("CAPTUREGIT_BATCH_READY"); ready != "" {
		if os.WriteFile(ready+".tmp", []byte(strconv.Itoa(os.Getpid())), 0600) != nil || os.Rename(ready+".tmp", ready) != nil {
			os.Exit(126)
		}
	}
	if mode == "block" {
		time.Sleep(30 * time.Second) // bounded fail-safe, never a readiness delay
		os.Exit(127)
	}
	raw, err := hex.DecodeString(os.Getenv("CAPTUREGIT_BATCH_HEX"))
	if err != nil {
		os.Exit(128)
	}
	_, _ = os.Stdout.Write(raw)
	if mode == "exit" {
		os.Exit(1)
	}
	os.Exit(0)
}

func batchPeer(t *testing.T, oid string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CAPTUREGIT_REAL_GIT", real)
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
		if err = os.WriteFile(filepath.Join(dir, name), raw, 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("CAPTUREGIT_BATCH_PEER", "1")
	t.Setenv("CAPTUREGIT_BATCH_OID", oid)
}

func TestBlobBatchFraming(t *testing.T) {
	_, r, s := fixture(t)
	batchPeer(t, s.Blob)
	entry := Entry{Path: s.Path, Mode: s.Mode, OID: s.Blob, Kind: "blob"}
	frame := func(oid, kind, size, body string) string { return oid + " " + kind + " " + size + "\n" + body }
	binary := "\x00a\r\nmissing\n\xff\x00"
	valid := frame(s.Blob, "blob", strconv.Itoa(len(binary)), binary+"\n")
	cases := []struct {
		name, raw, want string
		good            bool
	}{
		{"binary", valid, binary, true},
		{"empty", frame(s.Blob, "blob", "0", "\n"), "", true},
		{"missing", s.Blob + " missing\n", "", false},
		{"wrong-type", frame(s.Blob, "tag", "0", "\n"), "", false},
		{"wrong-oid", frame(strings.Repeat("f", len(s.Blob)), "blob", "0", "\n"), "", false},
		{"short-oid", frame(s.Blob[:8], "blob", "0", "\n"), "", false},
		{"negative", frame(s.Blob, "blob", "-1", "\n"), "", false},
		{"plus", frame(s.Blob, "blob", "+0", "\n"), "", false},
		{"overflow", frame(s.Blob, "blob", "18446744073709551616", "\n"), "", false},
		{"max-uint", frame(s.Blob, "blob", "18446744073709551615", "\n"), "", false},
		{"max-int", frame(s.Blob, "blob", "9223372036854775807", "\n"), "", false},
		{"empty-size", frame(s.Blob, "blob", "", "\n"), "", false},
		{"nondigit", frame(s.Blob, "blob", "1x", "a\n"), "", false},
		{"extra-field", frame(s.Blob, "blob", "0 extra", "\n"), "", false},
		{"tab-fields", s.Blob + "\tblob\t0\n\n", "", false},
		{"double-space", s.Blob + "  blob 0\n\n", "", false},
		{"header-no-newline", s.Blob + " blob 0", "", false},
		{"truncated-body", frame(s.Blob, "blob", "3", "ab"), "", false},
		{"truncated-terminator", frame(s.Blob, "blob", "1", "a"), "", false},
		{"wrong-terminator", frame(s.Blob, "blob", "1", "ax"), "", false},
		{"understated", frame(s.Blob, "blob", "1", "ab\n"), "", false},
		{"overstated", frame(s.Blob, "blob", "3", "ab\n"), "", false},
		{"trailing", valid + "x", "", false},
		{"second-frame", valid + valid, "", false},
		{"empty-output", "", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CAPTUREGIT_BATCH_HEX", hex.EncodeToString([]byte(tc.raw)))
			got, err := Blob(context.Background(), r, entry)
			if tc.good {
				if err != nil || string(got) != tc.want {
					t.Fatalf("valid finite batch: bytes=%q err=%v", got, err)
				}
				if cap(got) != len(got) {
					t.Fatalf("payload retains frame backing: len=%d cap=%d", len(got), cap(got))
				}
			} else if err == nil || got != nil {
				t.Fatalf("malformed frame accepted: bytes=%q err=%v", got, err)
			}
		})
	}
	t.Run("process-failure", func(t *testing.T) {
		t.Setenv("CAPTUREGIT_BATCH_HEX", hex.EncodeToString([]byte(valid)))
		t.Setenv("CAPTUREGIT_BATCH_MODE", "exit")
		if got, err := Blob(context.Background(), r, entry); err == nil || got != nil {
			t.Fatal("exit failure accepted", err)
		}
	})
}

// Classification follows complete framing validation, never just the type token.
func TestBlobBatchClassification(t *testing.T) {
	oid := strings.Repeat("a", 40)
	check := func(t *testing.T, raw, want string) {
		t.Helper()
		got, err := decodeBlobBatch([]byte(raw), oid)
		if got != nil || err == nil || err.Error() != want {
			t.Fatalf("frame=%q bytes=%q err=%v want=%q", raw, got, err, want)
		}
	}
	check(t, oid+" missing\n", "capturegit: missing blob object")
	check(t, oid+" missing\nx", "capturegit: invalid blob batch header")
	check(t, oid+" unknown 0\n\n", "capturegit: invalid blob batch header")
	for _, kind := range []string{"commit", "tree", "tag"} {
		t.Run(kind, func(t *testing.T) {
			frame := func(size, body string) string { return oid + " " + kind + " " + size + "\n" + body }
			check(t, frame("0", "\n"), "capturegit: expected blob object")
			check(t, frame("3", "a\x00b\n"), "capturegit: expected blob object")
			for _, raw := range []string{
				strings.Repeat("b", 40) + " " + kind + " 0\n\n",
				oid[:8] + " " + kind + " 0\n\n",
				oid + " " + kind + " 0",
				oid + "  " + kind + " 0\n\n",
				oid + "\t" + kind + "\t0\n\n",
				frame("0 extra", "\n"),
			} {
				check(t, raw, "capturegit: invalid blob batch header")
			}
			for _, size := range []string{"-1", "+0", "1x"} {
				check(t, frame(size, "\n"), "capturegit: invalid blob batch size")
			}
			for _, raw := range []string{
				frame("", "\n"), frame("18446744073709551616", "\n"),
				frame("18446744073709551615", "\n"), frame("0", ""),
				frame("3", "ab"), frame("1", "a"), frame("1", "ax"),
				frame("1", "ab\n"), frame("3", "ab\n"),
				frame("0", "\nx"), frame("0", "\n") + frame("0", "\n"),
			} {
				check(t, raw, "capturegit: invalid blob batch framing")
			}
		})
	}
}

func TestBlobBatchCancellation(t *testing.T) {
	for _, mode := range []string{"lookup", "origin", "close"} {
		t.Run(mode, func(t *testing.T) {
			_, r, s := fixture(t)
			origin, stop := context.WithCancel(context.Background())
			defer stop()
			scope := NewReadScope(origin)
			defer scope.Close()
			if _, err := scope.Resolve(context.Background(), r, s); err != nil {
				t.Fatal(err)
			}
			batchPeer(t, s.Blob)
			t.Setenv("CAPTUREGIT_LOCATOR_HEX", hex.EncodeToString([]byte(r.ObjectFormat+"\n"+r.CommonDir+"\n")))
			t.Setenv("CAPTUREGIT_BATCH_FORWARD", "1")
			// A new full binding must reach the batch seam without using retained bytes.
			s.ByteLength++
			ready := filepath.Join(t.TempDir(), "ready")
			t.Setenv("CAPTUREGIT_BATCH_READY", ready)
			t.Setenv("CAPTUREGIT_BATCH_MODE", "block")
			ctx, cancel := context.WithCancel(origin)
			defer cancel()
			result := make(chan error, 1)
			go func() { _, err := scope.Resolve(ctx, r, s); result <- err }()
			// The copied peer may be race-instrumented: each preceding finite
			// process has the race runtime's default exit delay. Allow those
			// processes to finish without overriding GORACE. Readiness is still
			// atomic publication after batch stdin EOF, never a fixed sleep.
			pid := batchReady(t, ready, result)
			switch mode {
			case "lookup":
				cancel()
			case "origin":
				stop()
			case "close":
				scope.Close()
			}
			select {
			case err := <-result:
				if !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("batch cancellation did not return")
			}
			// Disable the peer environment for the independent waited control.
			t.Setenv("CAPTUREGIT_BATCH_PEER", "")
			testgit.AssertWaited(t, pid)
			scope.Close()
			if scope.Stats().Retained != 0 {
				t.Fatal("retention after close")
			}
		})
	}
}

func TestCombinedLocator(t *testing.T) {
	_, r, _ := fixture(t)
	batchPeer(t, strings.Repeat("0", 40))
	for _, tc := range []struct {
		name, raw string
		good      bool
	}{
		{"valid", r.ObjectFormat + "\n" + r.CommonDir + "\n", true},
		{"existing-trim-semantics", " " + r.ObjectFormat + " \n " + r.CommonDir + " \n", true},
		{"empty", "", false}, {"no-delimiter", r.ObjectFormat, false}, {"missing-path", r.ObjectFormat + "\n", false},
		{"wrong-format", "sha512\n" + r.CommonDir + "\n", false},
		{"wrong-common", r.ObjectFormat + "\n" + r.Root + "\n", false},
		{"extra-line", r.ObjectFormat + "\n" + r.CommonDir + "\nextra\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CAPTUREGIT_LOCATOR_HEX", hex.EncodeToString([]byte(tc.raw)))
			if err := verifyReadLocator(context.Background(), r); (err == nil) != tc.good {
				t.Fatalf("locator good=%t err=%v", tc.good, err)
			}
		})
	}
}

func TestBatchNativeCompatibility(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		t.Run(format, func(t *testing.T) {
			t.Run("portable", func(t *testing.T) {
				testBatchNativeCompatibility(t, format, "repo with spaces", "file with spaces")
			})
			t.Run("special-tree-paths", func(t *testing.T) {
				testBatchNativeSpecialTree(t, format)
			})
		})
	}
}

// These are real Git tree paths, not filesystem capability probes. Neither the
// special filenames nor a newline-containing repository directory is checked out.
func testBatchNativeSpecialTree(t *testing.T, format string) {
	t.Helper()
	dir := t.TempDir()
	fixtureGit(t, dir, "init", "-q", "--object-format="+format)
	fixtureGit(t, dir, "commit", "--allow-empty", "-qm", "portable initial commit")
	o, err := Observe(context.Background(), dir)
	if err != nil || o.Repository == nil {
		t.Fatal("initial portable repository", err)
	}
	r := *o.Repository
	initial := r.Commit
	// A finite bytes.Reader supplies binary-safe stdin directly to installed Git.
	gitInput := func(input []byte, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "core.hooksPath=" + os.DevNull, "-c", "commit.gpgsign=false", "-c", "user.name=Fixture", "-c", "user.email=fixture@invalid", "-C", dir}, args...)...)
		cmd.Env = Environment()
		cmd.Stdin = bytes.NewReader(input)
		raw, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %q: %v: %s", args, err, raw)
		}
		return strings.TrimSpace(string(raw))
	}
	files := []struct {
		path, mode string
		body       []byte
	}{
		{"space tab\tline\nname", "100644", []byte("\x00binary\r\nmissing\n\xff\x00")},
		{"empty\nwith\ttab", "100755", []byte{}},
	}
	want := make(map[string]Entry)
	var input bytes.Buffer
	for _, file := range files {
		oid := gitInput(file.body, "hash-object", "-w", "--stdin")
		if !OID(format, oid) {
			t.Fatalf("invalid %s blob oid %q", format, oid)
		}
		want[file.path] = Entry{file.path, file.mode, oid, "blob"}
		input.WriteString(file.mode + " blob " + oid + "\t" + file.path + "\x00")
	}
	tree := gitInput(input.Bytes(), "mktree", "-z")
	r.Commit = gitInput([]byte("special tree fixture\n"), "commit-tree", tree, "-p", initial)
	if err := ValidateRepository(r); err != nil {
		t.Fatal(err)
	}
	if fixtureGit(t, dir, "cat-file", "-t", r.Commit) != "commit" || fixtureGit(t, dir, "cat-file", "-t", tree) != "tree" || fixtureGit(t, dir, "rev-parse", r.Commit+"^{tree}") != tree {
		t.Fatal("constructed commit/tree binding")
	}
	entries, err := Entries(context.Background(), r)
	if err != nil || len(entries) != len(want) {
		t.Fatalf("special tree entries=%v err=%v", entries, err)
	}
	seen := make(map[string]bool)
	for _, entry := range entries {
		expected, ok := want[entry.Path]
		if !ok || entry != expected || seen[entry.Path] {
			t.Fatalf("special tree entry=%+v expected=%+v duplicate=%t", entry, expected, seen[entry.Path])
		}
		seen[entry.Path] = true
	}
	for _, file := range files {
		entry := want[file.path]
		got, err := Blob(context.Background(), r, entry)
		if err != nil || !bytes.Equal(got, file.body) {
			t.Fatalf("special blob %q: bytes=%q err=%v", file.path, got, err)
		}
		src := Source{file.path, file.mode, entry.OID, Digest(file.body), uint64(len(file.body))}
		resolved, err := Resolve(context.Background(), r, src)
		if err != nil || !bytes.Equal(resolved, file.body) {
			t.Fatalf("special resolve %q: bytes=%q err=%v", file.path, resolved, err)
		}
	}
	if fixtureGit(t, dir, "rev-parse", "HEAD") != initial || fixtureGit(t, dir, "status", "--porcelain=v1", "--untracked-files=all") != "" {
		t.Fatal("special tree changed portable HEAD/worktree")
	}
	t.Logf("NATIVE TREE format=%s exact tab/newline paths, modes, blob types, binary/empty Entries/Blob/Resolve passed without checkout", format)
	t.Run("locator-response", func(t *testing.T) {
		batchPeer(t, strings.Repeat("0", len(r.Commit)))
		for _, tc := range []struct{ name, response, want string }{
			{"valid", format + "\n" + r.CommonDir + "\n", ""},
			// This exercises the production first-LF parser and canonical binding
			// refusal, not successful physical newline-directory support.
			{"embedded-newline-suffix", format + "\n" + r.CommonDir + "\nunexpected-component\n", "capturegit: common directory binding"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Setenv("CAPTUREGIT_LOCATOR_HEX", hex.EncodeToString([]byte(tc.response)))
				err := verifyReadLocator(context.Background(), r)
				if tc.want == "" {
					if err != nil {
						t.Fatal(err)
					}
				} else if err == nil || err.Error() != tc.want {
					t.Fatalf("locator response err=%v want=%q", err, tc.want)
				}
			})
		}
	})
}

func testBatchNativeCompatibility(t *testing.T, format, dirname, filename string) {
	t.Helper()
	base := t.TempDir()
	dir := filepath.Join(base, dirname)
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, dir, "init", "-q", "--object-format="+format)
	body := []byte("\x00binary\r\nmissing\n\xff\x00")
	files := map[string][]byte{filename: body, "empty": {}}
	for name, raw := range files {
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	fixtureGit(t, dir, "add", ".")
	fixtureGit(t, dir, "commit", "-qm", "batch fixture")
	o, err := Observe(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	r := *o.Repository
	entries, err := Entries(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != len(files) {
		t.Fatalf("entries=%d want=%d", len(entries), len(files))
	}
	for _, entry := range entries {
		got, err := Blob(context.Background(), r, entry)
		if err != nil {
			t.Fatal(err)
		}
		want, ok := files[entry.Path]
		if !ok {
			t.Fatalf("unexpected entry path %q", entry.Path)
		}
		delete(files, entry.Path)
		src := Source{entry.Path, entry.Mode, entry.OID, Digest(want), uint64(len(want))}
		resolved, err := Resolve(context.Background(), r, src)
		if err != nil || !bytes.Equal(got, want) || !bytes.Equal(resolved, want) {
			t.Fatal("native bytes", err)
		}
	}
	for _, tc := range []struct{ name, oid, want string }{
		{"commit", r.Commit, "capturegit: expected blob object"},
		{"tree", fixtureGit(t, dir, "rev-parse", "HEAD^{tree}"), "capturegit: expected blob object"},
		{"missing", strings.Repeat("0", len(r.Commit)), "capturegit: missing blob object"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Blob(context.Background(), r, Entry{"empty", "100644", tc.oid, "blob"})
			if got != nil || err == nil || err.Error() != tc.want {
				t.Fatalf("bytes=%q err=%v want=%q", got, err, tc.want)
			}
		})
	}
	fixtureGit(t, dir, "-c", "tag.gpgsign=false", "tag", "-a", "blob-tag", entries[0].OID, "-m", "tag of blob")
	tag := fixtureGit(t, dir, "rev-parse", "blob-tag")
	if got, err := Blob(context.Background(), r, Entry{"empty", "100644", tag, "blob"}); got != nil || err == nil || err.Error() != "capturegit: expected blob object" {
		t.Fatalf("annotated tag: bytes=%q err=%v", got, err)
	}
	linked := filepath.Join(base, "linked")
	fixtureGit(t, dir, "worktree", "add", "-q", "--detach", linked, r.Commit)
	lo, err := Observe(context.Background(), linked)
	if err != nil {
		t.Fatal(err)
	}
	if err = verifyReadLocator(context.Background(), *lo.Repository); err != nil {
		t.Fatal("linked locator", err)
	}
	t.Logf("NATIVE format=%s directory=%q file=%q binary/empty/worktree/wrong-type/missing passed", format, dirname, filename)
}

func TestStatelessBindingCounts(t *testing.T) {
	dir, r, s := fixture(t)
	body := []byte("second source\x00\n")
	if err := os.WriteFile(filepath.Join(dir, "second"), body, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "third"), body, 0600); err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, dir, "add", "second", "third")
	fixtureGit(t, dir, "commit", "-qm", "two bindings")
	o, err := Observe(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	r = *o.Repository
	second := Source{"second", "100644", fixtureGit(t, dir, "rev-parse", "HEAD:second"), Digest(body), uint64(len(body))}
	calls := 5
	if expected := os.Getenv("CAPTUREGIT_EXPECT_CALLS"); expected != "" {
		calls, err = strconv.Atoi(expected)
		if err != nil {
			t.Fatal(err)
		}
	}
	counter := filepath.Join(t.TempDir(), "calls")
	testgit.Install(t, testgit.Config{Counter: counter})
	count := func() int {
		raw, err := os.ReadFile(counter)
		if errors.Is(err, os.ErrNotExist) {
			return 0
		}
		if err != nil {
			t.Fatal(err)
		}
		return bytes.Count(raw, []byte("git\n"))
	}
	ctx := context.Background()
	scope := NewReadScope(ctx)
	defer scope.Close()
	check := func(label string, sc *ReadScope, src Source, want int) {
		t.Helper()
		before := count()
		start := time.Now()
		got, err := sc.Resolve(ctx, r, src)
		if err != nil || Digest(got) != src.Digest || uint64(len(got)) != src.ByteLength {
			t.Fatal(label, err)
		}
		delta := count() - before
		t.Logf("MEASURE %s calls=%d bytes=%d digest=%s elapsed_ns=%d", label, delta, len(got), Digest(got), time.Since(start).Nanoseconds())
		if delta != want {
			t.Fatalf("%s calls=%d want=%d", label, delta, want)
		}
	}
	check("cold-one", scope, s, calls)
	check("warm", scope, s, 0)
	check("second-binding", scope, second, calls-1)
	if count() != 2*calls-1 {
		t.Fatal("two-binding total", count())
	}
	t.Logf("MEASURE cold-two-total calls=%d", count())
	fresh := NewReadScope(ctx)
	defer fresh.Close()
	check("independent-operation", fresh, s, calls)
	for _, kind := range []string{"digest", "length"} {
		wrong := s
		if kind == "digest" {
			wrong.Digest = Digest([]byte("wrong"))
		} else {
			wrong.ByteLength++
		}
		if _, err := scope.Resolve(ctx, r, wrong); err == nil {
			t.Fatal("integrity accepted", kind)
		}
		if scope.Stats().Bindings != 2 {
			t.Fatal("failed integrity cached")
		}
	}
	fixtureGit(t, dir, "config", "filter.unsafe.clean", "false")
	check("warm-after-unsafe-config", scope, s, 0)
	unverified := second
	unverified.Path = "third"
	if _, err := scope.Resolve(ctx, r, unverified); err == nil || !strings.Contains(err.Error(), "configuration") {
		t.Fatal("new binding skipped safety", err)
	}
	newOperation := NewReadScope(ctx)
	defer newOperation.Close()
	if _, err := newOperation.Resolve(ctx, r, s); err == nil {
		t.Fatal("fresh operation skipped safety")
	}
	fixtureGit(t, dir, "config", "--remove-section", "filter.unsafe")
	check("failure-repair", newOperation, s, calls)
}

func batchReady(t *testing.T, path string, result <-chan error) int {
	t.Helper()
	deadline := time.NewTimer(15 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case err := <-result:
			t.Fatalf("operation returned before batch readiness: %v", err)
		case <-deadline.C:
			t.Fatal("batch child did not publish readiness")
		case <-ticker.C:
			raw, err := os.ReadFile(path)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			pid, err := strconv.Atoi(string(raw))
			if err != nil || pid <= 0 {
				t.Fatal("invalid batch readiness", err)
			}
			return pid
		}
	}
}

func TestBlobBatchWaited(t *testing.T) {
	for _, mode := range []string{"success", "malformed", "exit"} {
		t.Run(mode, func(t *testing.T) {
			_, r, s := fixture(t)
			batchPeer(t, s.Blob)
			ready := filepath.Join(t.TempDir(), "ready")
			t.Setenv("CAPTUREGIT_BATCH_READY", ready)
			raw := s.Blob + " blob 0\n\n"
			if mode == "malformed" {
				raw += "extra"
			}
			t.Setenv("CAPTUREGIT_BATCH_HEX", hex.EncodeToString([]byte(raw)))
			t.Setenv("CAPTUREGIT_BATCH_MODE", mode)
			_, err := Blob(context.Background(), r, Entry{s.Path, s.Mode, s.Blob, "blob"})
			if (err == nil) != (mode == "success") {
				t.Fatal(mode, err)
			}
			pid := testgit.Ready(t, ready)
			t.Setenv("CAPTUREGIT_BATCH_PEER", "")
			testgit.AssertWaited(t, pid)
		})
	}
}

// Keep pre-cancellation independent of subprocess availability.
func TestBlobBatchPreCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := Repository{ObjectFormat: "sha1"}
	t.Setenv("PATH", t.TempDir())
	if _, err := Blob(ctx, r, Entry{"a", "100644", strings.Repeat("a", 40), "blob"}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := Blob(nil, r, Entry{"a", "100644", strings.Repeat("a", 40), "blob"}); err == nil {
		t.Fatal("nil context")
	}
}
