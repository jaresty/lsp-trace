package testgit

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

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

func TestWaitOwnershipObservation(t *testing.T) {
	// A killed child is not yet a waited child. Its owning Cmd remains alive
	// and retains its process ownership until the observer consumes the state.
	cmd := startControl(t)
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	got := boundedObservation(t, cmd.Process.Pid)
	if got.operation != "state" || got.err != nil {
		t.Fatalf("unwaited negative control was not distinguishable: %+v", got)
	}
	// Finish/release the owning Cmd even if the observer already reaped it.
	_ = cmd.Wait()

	waited := startControl(t)
	if err := waited.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := waited.Wait(); err == nil || waited.ProcessState == nil {
		t.Fatal("waited positive control", err)
	}
	AssertWaited(t, waited.Process.Pid)
}
