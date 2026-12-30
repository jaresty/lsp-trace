package census

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceobject"
)

// A fresh reader process reopens only retained artifacts and pinned Git sources;
// it has no acquisition session, provider transport, or workspace-file fallback.
func TestCaptureRecursiveReadingProcess(t *testing.T) {
	raw := os.Getenv("CAPTURE_RECURSIVE_READING_REQUEST")
	if raw == "" {
		return
	}
	var request CaptureReadingRequest
	if err := json.Unmarshal([]byte(raw), &request); err != nil {
		t.Fatal(err)
	}
	root, err := publication.OpenRoot(os.Getenv("CAPTURE_RECURSIVE_READING_ARTIFACTS"))
	if err != nil {
		t.Fatal(err)
	}
	objects, err := sourceobject.NewUnbounded(root)
	if err != nil {
		t.Fatal(err)
	}
	page, err := ReadCaptureReading(context.Background(), os.Getenv("CAPTURE_RECURSIVE_READING_MANIFEST"), Dependencies{Artifacts: root, Objects: objects}, request)
	if err != nil {
		t.Fatal(err)
	}
	if err = root.Close(); err != nil {
		t.Fatal(err)
	}
	if err = json.NewEncoder(os.Stdout).Encode(page); err != nil {
		t.Fatal(err)
	}
	os.Exit(0)
}

func TestCaptureRecursiveReadingVerification(t *testing.T) {
	for _, kind := range []string{"selected", "support"} {
		t.Run(kind, func(t *testing.T) {
			body := strings.Repeat("package p // 😀\r\n", 1100)
			target, placeholder, label, resolution := "x.go", "$URI", "VERIFIED_SELECTED_SOURCE_ONLY", "verified-selected-source"
			var files map[string]string
			if kind == "support" {
				target, placeholder, label, resolution = "y.go", "$OTHER", "VERIFIED_SUPPORT_SOURCE_ONLY", "verified-support-source"
				files = map[string]string{"y.go": body}
			}
			extent := `{"start":{"line":0,"character":0},"end":{"line":1100,"character":0}}`
			item := fmt.Sprintf(`{"name":"F","kind":12,"uri":%s,"range":%s,"selectionRange":{"start":{"line":0,"character":0},"end":{"line":0,"character":7}},"data":{"exact":1}}`, placeholder, extent)
			responses := map[string]string{symbolPrepare: "[" + item + "]", symbolOutgoing: `[{"to":` + item + `,"fromRanges":[` + extent + `]}]`}
			d, m, workspace := captureSymbolFixtureConfigured(t, body, relationCaps, true, responses, files, func(scope *provider.Scope, plan *provider.CapturePlan) {
				scope.Roots = []string{"x.go"}
				plan.DownDepth, plan.UpDepth = 1, 0
				plan.ExplorationRoots = []string{"."}
				plan.Queries[0].Incoming = false
			})
			if err := os.Remove(filepath.Join(workspace, "x.go")); err != nil {
				t.Fatal(err)
			}
			if kind == "support" {
				if err := os.Remove(filepath.Join(workspace, "y.go")); err != nil {
					t.Fatal(err)
				}
			}
			rows := relationshipList(t, d, m, CaptureRelationshipsRequest{Method: "outgoing"}).Occurrences
			if len(rows) != 1 {
				t.Fatalf("P2 fixture calls=%d", len(rows))
			}
			c := relationshipComponent(t, rows[0], "callee", 0)
			if c.SourceResolution != resolution || c.Symbol == nil || c.Source == nil || c.Path != target {
				t.Fatalf("P2 fixture resolved correspondence: %+v", c)
			}
			sourceRequest := &CaptureSourceRequest{Path: target, Encoding: c.Encoding, Range: *c.Range}
			plain, err := ReadCaptureReading(context.Background(), m, d, CaptureReadingRequest{Selection: &CaptureReadingSelection{Mode: "source", Source: sourceRequest}})
			if kind == "support" {
				if err == nil || len(plain.Parts) != 0 {
					t.Fatal("P2 plain source selector admitted support")
				}
			} else if err != nil || plain.SourceVerification != label {
				t.Fatal("P2 selected source verification", err)
			}
			binary, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			process := func(t *testing.T, request CaptureReadingRequest) CaptureReadingPage {
				t.Helper()
				raw, err := json.Marshal(request)
				if err != nil {
					t.Fatal(err)
				}
				cmd := exec.Command(binary, "-test.run=^TestCaptureRecursiveReadingProcess$")
				cmd.Env = append(os.Environ(), "CAPTURE_RECURSIVE_READING_REQUEST="+string(raw), "CAPTURE_RECURSIVE_READING_ARTIFACTS="+d.Artifacts.Path(), "CAPTURE_RECURSIVE_READING_MANIFEST="+m)
				raw, err = cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("P2 fresh reader process: %v\n%s", err, raw)
				}
				var page CaptureReadingPage
				if err := json.Unmarshal(raw, &page); err != nil {
					t.Fatal(err)
				}
				return page
			}
			for _, selection := range []CaptureReadingSelection{{Mode: "relationship", Relationship: c.Token}, {Mode: "symbol", Symbol: c.Symbol.Occurrence}} {
				t.Run(selection.Mode, func(t *testing.T) {
					request := CaptureReadingRequest{Selection: &selection, Size: 1}
					first, err := ReadCaptureReading(context.Background(), m, d, request)
					if err != nil {
						t.Fatal(err)
					}
					if first.Next == "" {
						t.Fatal("P2 fixture has no continuation")
					}
					if fresh := process(t, request); !reflect.DeepEqual(first, fresh) {
						t.Fatal("P2 initial fresh process changed")
					}
					joined := ""
					page := first
					for {
						if page.SourceVerification != label {
							t.Errorf("P2 %s %s page %d: SourceVerification=%s want=%s", kind, selection.Mode, page.Position, page.SourceVerification, label)
						}
						if page.Source == nil || !reflect.DeepEqual(page.Source.Source, *c.Source) || page.Revision != first.Revision {
							t.Fatal("P2 resolved source identity or revision changed")
						}
						if selection.Mode == "relationship" && (page.Relationship == nil || page.Relationship.Component.SourceResolution != resolution) {
							t.Fatal("P2 relationship lost qualified correspondence")
						}
						if selection.Mode == "symbol" && (page.Symbol == nil || page.Symbol.SourceResolution != resolution) {
							t.Fatal("P2 symbol lost qualified correspondence")
						}
						replay := process(t, CaptureReadingRequest{After: page.Replay, Size: 1})
						if replay.SourceVerification != label {
							t.Errorf("P2 %s %s replay %d: SourceVerification=%s want=%s", kind, selection.Mode, page.Position, replay.SourceVerification, label)
						}
						if !reflect.DeepEqual(page, replay) {
							t.Fatal("P2 replay changed page")
						}
						for _, part := range page.Parts {
							joined += part.Text
						}
						if page.End {
							break
						}
						page = process(t, CaptureReadingRequest{After: page.Next, Size: 1})
					}
					if joined != body {
						t.Fatal("P2 exact retained source reconstruction failed")
					}
				})
			}
		})
	}
}
