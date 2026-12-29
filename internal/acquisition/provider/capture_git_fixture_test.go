package provider

import (
	"lsp-trace/internal/capturegit"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func captureFixtureGit(t *testing.T, root string, args ...string) []byte {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "core.hooksPath=" + os.DevNull, "-c", "commit.gpgsign=false", "-c", "user.name=CaptureFixture", "-c", "user.email=capture@invalid", "-C", root}, args...)...)
	cmd.Env = capturegit.Environment()
	raw, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("fixture git %v: %v %s", args, err, raw)
	}
	return raw
}
func captureCommitFixture(t *testing.T, root string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(root, ".git")); os.IsNotExist(err) {
		captureFixtureGit(t, root, "init", "-q")
	}
	captureFixtureGit(t, root, "add", "-A")
	captureFixtureGit(t, root, "commit", "--allow-empty", "-qm", "controlled capture fixture")
}
