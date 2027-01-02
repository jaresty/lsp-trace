package census

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/sourceposition"
	"lsp-trace/internal/testgit"
)

func TestCaptureNoConfiguration(t *testing.T) {
	for _, field := range []string{"Launch", "AnalysisBefore", "AnalysisAfter", "AnalysisStatus"} {
		t.Run(field, func(t *testing.T) {
			d, m, _ := sourceFixture(t, []byte("package p\n"), false)
			v, e := InspectCapture(context.Background(), m, d)
			if e != nil {
				t.Fatal("fixture inspect", e)
			}
			for _, object := range []any{v.Invocation, v.State} {
				raw, _ := json.Marshal(object)
				var fields map[string]json.RawMessage
				json.Unmarshal(raw, &fields)
				if _, ok := fields[field]; ok {
					t.Fatalf("P3.no-config: added field %s remains", field)
				}
			}
		})
	}
}
func TestCaptureLanguageNeutral(t *testing.T) {
	for _, name := range []string{"go.work", "tsconfig.json", "arbitrary.settings", "ignored.settings"} {
		t.Run(name, func(t *testing.T) {
			d := captureTestDeps(t)
			root := t.TempDir()
			body := []byte("value = '😀'\r\n")
			if e := os.WriteFile(filepath.Join(root, "main.py"), body, 0600); e != nil {
				t.Fatal(e)
			}
			captureCommitFixture(t, root)
			git, e := exec.LookPath("git")
			if e != nil {
				t.Fatal(e)
			}
			git, e = filepath.Abs(git)
			if e != nil {
				t.Fatal(e)
			}
			// Build before restricting PATH and invalidating Go configuration.
			// Forward to Git in its original installation, not a relocated alias.
			bin := testgit.Build(t, testgit.Config{Git: git})
			t.Setenv("PATH", bin)
			if name == "ignored.settings" {
				if e := os.WriteFile(filepath.Join(root, ".git", "info", "exclude"), []byte(name+"\n"), 0600); e != nil {
					t.Fatal(e)
				}
			}
			input := filepath.Join(root, name)
			if e := os.WriteFile(input, []byte{0xff, 0, 0xfe}, 0600); e != nil {
				t.Fatal(e)
			}
			t.Setenv("GOENV", input)
			t.Setenv("GOWORK", input)
			m := filepath.Join(t.TempDir(), "capture.json")
			manifest, e := CaptureIndependent(context.Background(), m, d, func(ctx context.Context) (provider.CaptureResult, error) {
				s, e := provider.PrepareCapture(ctx, provider.Scope{Workspace: root, Roots: []string{"."}}, nil, d.Objects.Publish)
				if e != nil {
					t.Fatal("fixture prepare", e)
				}
				failure := errors.New("provider unavailable")
				return s.Finish(failure), failure
			})
			if e == nil || manifest.Evidence == nil {
				t.Fatal("fixture diagnostic carrier", e)
			}
			result, e := ReadCaptureSource(context.Background(), m, d, CaptureSourceRequest{Path: "main.py", Encoding: "utf-32", Range: sourceposition.Range{Start: sourceposition.Position{Character: 9}, End: sourceposition.Position{Character: 10}}})
			captureCheck(t, "P3-language-neutral", func() bool { return e == nil && result.Text == "😀" })
			v, e := InspectCapture(context.Background(), m, d)
			if e != nil {
				t.Fatal(e)
			}
			captureCheck(t, "P3-no-expansion", func() bool { return len(v.Invocation.Sources) == 1 && v.Invocation.Sources[0].File.Path == "main.py" })
		})
	}
}
