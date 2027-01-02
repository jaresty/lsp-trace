package testgit

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestForwardingRestrictedPATH(t *testing.T) {
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	realGit, err = filepath.Abs(realGit)
	if err != nil {
		t.Fatal(err)
	}
	// Both fixtures must be compiled while Go is still available on PATH.
	dir := Build(t, Config{Git: realGit})
	missingGit := filepath.Join(t.TempDir(), "missing-git")
	invalid := Build(t, Config{Git: missingGit})
	root := t.TempDir()
	cmd := exec.Command(realGit, "init", root)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("target %q init: %v; output: %s", realGit, err, output)
	}
	t.Setenv("PATH", dir)
	found, err := exec.LookPath("git")
	if err != nil || filepath.Dir(found) != dir {
		t.Fatalf("restricted PATH %q did not select compiled shim: %q, %v", dir, found, err)
	}
	t.Logf("original Git %q; selected shim %q; PATH %q", realGit, found, dir)
	run := func(target string) (string, string, error) {
		t.Helper()
		cmd := exec.Command(target, "rev-parse", "--is-inside-work-tree")
		cmd.Dir = root
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		return stdout.String(), stderr.String(), err
	}
	// This control distinguishes original-installation failure from forwarding
	// failure under the same restricted PATH; neither restores ambient PATH.
	want, stderr, err := run(realGit)
	if err != nil || want != "true\n" {
		t.Fatalf("target %q rev-parse: %v; stdout %q; stderr %q", realGit, err, want, stderr)
	}
	got, stderr, err := run(found)
	if err != nil || got != want {
		t.Fatalf("target %q forwarding to %q rev-parse: %v; stdout %q, want %q; stderr %q", found, realGit, err, got, want, stderr)
	}
	// A nonexistent absolute target must not accidentally resolve ambient Git.
	badTarget := filepath.Join(invalid, filepath.Base(found))
	got, stderr, err = run(badTarget)
	if err == nil || got != "" || stderr == "" {
		t.Fatalf("target %q forwarding to missing %q: %v; stdout %q; stderr %q", badTarget, missingGit, err, got, stderr)
	}
}

func TestForwarding(t *testing.T) {
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	realGit, err = filepath.Abs(realGit)
	if err != nil {
		t.Fatal(err)
	}
	counter := filepath.Join(t.TempDir(), "calls")
	dir := Install(t, Config{Git: realGit, Counter: counter})
	if err := os.WriteFile(filepath.Join(dir, "local-config"), []byte("[test]\n cwd = fixture-directory\n"), 0600); err != nil {
		t.Fatal(err)
	}
	found, err := exec.LookPath("git")
	if err != nil || filepath.Dir(found) != dir {
		t.Fatal("fixture PATH did not select the compiled shim", found, err)
	}
	// Non-shell metacharacters and empty arguments must reach real Git intact.
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "test.forwarded")
	t.Setenv("GIT_CONFIG_VALUE_0", "environment 'quoted' \\ value")
	cases := []struct {
		name  string
		args  []string
		input string
	}{
		{"arguments", []string{"-c", "test.quoted=space 'quote' \"double\" \\ 日本語", "config", "--get", "test.quoted"}, ""},
		{"empty-argument", []string{"-c", "test.empty=", "config", "--get", "test.empty"}, ""},
		{"environment", []string{"config", "--get", "test.forwarded"}, ""},
		{"working-directory", []string{"config", "--file", "local-config", "--get", "test.cwd"}, ""},
		{"stdin", []string{"hash-object", "--stdin"}, "exact stdin\x00with binary\n"},
		{"stderr-and-exit", []string{"--definitely-invalid-test-option"}, ""},
	}
	run := func(binary string, args []string, input string) (string, string, int) {
		t.Helper()
		cmd := exec.Command(binary, args...)
		cmd.Dir = dir
		cmd.Stdin = bytes.NewBufferString(input)
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		_ = cmd.Run()
		if cmd.ProcessState == nil {
			t.Fatal("command did not start", binary)
		}
		return stdout.String(), stderr.String(), cmd.ProcessState.ExitCode()
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wantOut, wantErr, wantCode := run(realGit, tc.args, tc.input)
			if (wantCode == 0) == (tc.name == "stderr-and-exit") {
				t.Fatalf("real Git control has unexpected exit %d: %s", wantCode, wantErr)
			}
			gotOut, gotErr, gotCode := run(found, tc.args, tc.input)
			if gotOut != wantOut || gotErr != wantErr || gotCode != wantCode {
				t.Fatalf("forwarding differs: stdout %q/%q stderr %q/%q exit %d/%d", gotOut, wantOut, gotErr, wantErr, gotCode, wantCode)
			}
		})
	}
	raw, err := os.ReadFile(counter)
	if err != nil || bytes.Count(raw, []byte("git\n")) != len(cases) {
		t.Fatal("counter must count real forwarded invocations exactly", string(raw), err)
	}
	// Both names are actual identical native executable files, not scripts.
	a, err := os.ReadFile(filepath.Join(dir, "git"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "git.exe"))
	if err != nil || !bytes.Equal(a, b) {
		t.Fatal("lookup executable names differ", err)
	}
	plain := Build(t, Config{Git: realGit})
	wantOut, wantErr, wantCode := run(realGit, []string{"--version"}, "")
	gotOut, gotErr, gotCode := run(filepath.Join(plain, "git.exe"), []string{"--version"}, "")
	if gotOut != wantOut || gotErr != wantErr || gotCode != wantCode {
		t.Fatal("uncounted forwarding differs")
	}
}
