package provider

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lsp-trace/internal/capturegit"
)

func TestCaptureGitSelection(t *testing.T) {
	for _, name := range []string{"untracked", "ignored", "nested-workspace", "symlink", "gitlink", "cross-repository", "v1", "postcheck", "forged-postcheck"} {
		t.Run(name, func(t *testing.T) {
			scope, _, body := captureFixture(t)
			wantError := false
			switch name {
			case "untracked":
				os.WriteFile(filepath.Join(scope.Workspace, "extra.go"), body, 0600)
			case "ignored":
				os.WriteFile(filepath.Join(scope.Workspace, ".git", "info", "exclude"), []byte("extra.go\n"), 0600)
				os.WriteFile(filepath.Join(scope.Workspace, "extra.go"), body, 0600)
			case "nested-workspace", "cross-repository":
				os.Mkdir(filepath.Join(scope.Workspace, "sub"), 0700)
				os.WriteFile(filepath.Join(scope.Workspace, "sub", "x.go"), body, 0600)
				captureCommitFixture(t, scope.Workspace)
				if name == "nested-workspace" {
					scope.Workspace = filepath.Join(scope.Workspace, "sub")
				} else {
					captureFixtureGit(t, filepath.Join(scope.Workspace, "sub"), "init", "-q")
					scope.Roots = []string{"sub"}
					wantError = true
				}
			case "symlink":
				os.Symlink("x.go", filepath.Join(scope.Workspace, "link.go"))
				captureCommitFixture(t, scope.Workspace)
				scope.Roots = []string{"link.go"}
				wantError = true
			case "gitlink":
				head := strings.TrimSpace(string(captureFixtureGit(t, scope.Workspace, "rev-parse", "HEAD")))
				captureFixtureGit(t, scope.Workspace, "update-index", "--add", "--cacheinfo", "160000,"+head+",nested")
				captureFixtureGit(t, scope.Workspace, "commit", "-qm", "gitlink fixture")
				if e := os.Mkdir(filepath.Join(scope.Workspace, "nested"), 0700); e != nil {
					t.Fatal(e)
				}
				scope.Roots = []string{"nested"}
				wantError = true
			}
			if _, e := capturegit.Observe(context.Background(), scope.Workspace); e != nil {
				t.Fatal("fixture clean admission", e)
			}
			s, e := PrepareCapture(context.Background(), scope, nil, repairPublisher)
			if wantError {
				if e == nil {
					t.Fatal("P2.selection: unsupported traversal admitted")
				}
				return
			}
			if e != nil {
				t.Fatal("fixture prepare", e)
			}
			if name == "postcheck" || name == "forged-postcheck" {
				os.WriteFile(filepath.Join(scope.Workspace, "x.go"), []byte("changed"), 0600)
			}
			ir, sr := s.Finish(errors.New("controlled provider failure")).Bytes()
			inv, st, e := ReplayCapture(ir, sr)
			if e != nil {
				t.Fatal("fixture replay", e)
			}
			switch name {
			case "v1":
				inv.Version = "lsp-trace.provider-capture.v1"
				a, _ := json.Marshal(inv)
				_, _, e = ReplayCapture(a, sr)
				if e == nil || !strings.Contains(e.Error(), "unsupported capture version") {
					t.Fatal("P6.v1: unsupported version not recognizable", e)
				}
			case "postcheck":
				if st.GitAfter.Status != "failed" || st.Failure == "" {
					t.Fatal("P1.postcheck: dirty postcheck reported success")
				}
			case "forged-postcheck":
				st.GitAfter.Status = "clean"
				st.GitAfter.Diagnostic = ""
				if repairReplay(inv, st) == nil {
					t.Fatal("P4.postcheck: contradictory clean receipt accepted")
				}
			default:
				if len(inv.Sources) != 1 || inv.Sources[0].File.Path != "x.go" || inv.Sources[0].Git == nil {
					t.Fatalf("P2.selection: wrong committed selection %+v", inv.Sources)
				}
			}
		})
	}
}
