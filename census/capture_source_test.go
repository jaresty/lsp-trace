package census

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/sourceposition"
)

func sourceFixture(t *testing.T, body []byte, postChange bool) (Dependencies, string, string) {
	t.Helper()
	d := captureTestDeps(t)
	root := t.TempDir()
	if e := os.WriteFile(filepath.Join(root, "x.go"), body, 0600); e != nil {
		t.Fatal(e)
	}
	captureCommitFixture(t, root)
	manifest := filepath.Join(t.TempDir(), "capture.json")
	m, e := CaptureIndependent(context.Background(), manifest, d, func(ctx context.Context) (provider.CaptureResult, error) {
		s, e := provider.PrepareCapture(ctx, provider.Scope{Workspace: root, Roots: []string{"."}}, nil, d.Objects.Publish)
		if e != nil {
			t.Fatal("fixture prepare", e)
		}
		if postChange {
			os.WriteFile(filepath.Join(root, "x.go"), []byte("changed during capture"), 0600)
		}
		failure := errors.New("controlled provider unavailable")
		return s.Finish(failure), failure
	})
	if e == nil || m.Evidence == nil {
		t.Fatal("fixture failed carrier", m, e)
	}
	return d, manifest, root
}
func TestCaptureSource(t *testing.T) {
	for _, name := range []string{"utf8", "utf16", "utf32", "crlf", "empty", "mid-unit", "inverted", "outside", "invalid-utf8", "not-selected", "removed-workspace-source", "provider-failure", "postcheck-failure", "global-corruption", "v1"} {
		t.Run(name, func(t *testing.T) {
			body := []byte("A😀B\r\nsecond\n")
			if name == "invalid-utf8" {
				body = []byte{'A', '\n', 0xff}
			}
			d, manifest, root := sourceFixture(t, body, name == "postcheck-failure")
			req := CaptureSourceRequest{Path: "x.go", Encoding: "utf-16", Range: sourceposition.Range{Start: sourceposition.Position{Character: 1}, End: sourceposition.Position{Character: 3}}}
			want := "😀"
			valid := true
			switch name {
			case "utf8":
				req.Encoding = "utf-8"
				req.Range.End.Character = 5
			case "utf32":
				req.Encoding = "utf-32"
				req.Range.End.Character = 2
			case "crlf":
				req.Range.Start.Character = 4
				req.Range.End = sourceposition.Position{Line: 1}
				want = "\r\n"
			case "empty":
				req.Range.End = req.Range.Start
				want = ""
			case "mid-unit":
				req.Range.End.Character = 2
				valid = false
			case "inverted":
				req.Range.Start.Character = 4
				valid = false
			case "outside":
				req.Range.End.Line = 9
				valid = false
			case "invalid-utf8":
				req.Range = sourceposition.Range{}
				valid = false
			case "not-selected":
				req.Path = "not-selected.go"
				valid = false
			case "removed-workspace-source":
				os.Remove(filepath.Join(root, "x.go"))
			case "postcheck-failure":
				valid = false
			case "global-corruption":
				view, e := InspectCapture(context.Background(), manifest, d)
				if e != nil {
					t.Fatal(e)
				}
				raw, e := os.ReadFile(manifest)
				if e != nil {
					t.Fatal(e)
				}
				var m CaptureManifest
				json.Unmarshal(raw, &m)
				m.Evidence.Bytes++
				raw, _ = json.Marshal(m)
				os.WriteFile(manifest, raw, 0600)
				_ = view
				valid = false
			case "v1":
				raw, e := os.ReadFile(manifest)
				if e != nil {
					t.Fatal(e)
				}
				raw = []byte(strings.Replace(string(raw), CaptureVersion, "lsp-trace.census-capture.v1", 1))
				os.WriteFile(manifest, raw, 0600)
				valid = false
			}
			result, e := ReadCaptureSource(context.Background(), manifest, d, req)
			if valid {
				if e != nil || result.Text != want || result.ByteLength != uint64(len(want)) {
					t.Fatalf("P5.range %s: result=%+v err=%v want=%q", name, result, e, want)
				}
			} else if e == nil {
				t.Fatalf("P5.refusal %s: invalid request/admission accepted", name)
			}
		})
	}
}
func TestCaptureSourceIdentity(t *testing.T) {
	for _, field := range []string{"digest", "length", "commit", "blob", "status", "qualification", "extent"} {
		t.Run(field, func(t *testing.T) {
			d, m, _ := sourceFixture(t, []byte("package p\n"), false)
			view, e := InspectCapture(context.Background(), m, d)
			if e != nil {
				t.Fatal(e)
			}
			result, e := ReadCaptureSource(context.Background(), m, d, CaptureSourceRequest{Path: "x.go", Encoding: "utf-8", Range: sourceposition.Range{End: sourceposition.Position{Character: 7}}})
			if e != nil {
				t.Fatal("fixture read", e)
			}
			ok := false
			switch field {
			case "digest":
				ok = result.Source.Digest == view.Invocation.Sources[0].Object.Digest
			case "length":
				ok = result.Source.ByteLength == 10
			case "commit":
				ok = result.Repository.Commit == view.Invocation.GitBefore.Repository.Commit
			case "blob":
				ok = result.Source.Blob == view.Invocation.Sources[0].Git.Blob
			case "status":
				ok = result.CaptureStatus == "failed"
			case "qualification":
				ok = strings.Contains(result.Qualification, "authority=0") && strings.Contains(result.ConsumerReadiness, "NOT_ADMITTED")
			case "extent":
				ok = result.StartByte == 0 && result.EndByte == 7
			}
			if !ok {
				t.Fatalf("P5.identity %s: %+v", field, result)
			}
		})
	}
}
