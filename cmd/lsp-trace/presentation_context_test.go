package main

import (
	"bytes"
	"context"
	pp "lsp-trace/internal/programcpresentation"
	"lsp-trace/internal/publication"
	fixture "lsp-trace/internal/retainedprojectiontestfixture"
	"os"
	"path/filepath"
	"testing"
)

type phaseCancelContext struct {
	context.Context
	phase  *string
	target string
	cancel context.CancelFunc
	fired  *bool
}

func (c phaseCancelContext) Err() error {
	if *c.phase == c.target && !*c.fired {
		*c.fired = true
		c.cancel()
	}
	return c.Context.Err()
}

type cancelPresentationWriter struct {
	bytes.Buffer
	cancel context.CancelFunc
	fired  *bool
}

func (w *cancelPresentationWriter) Write(p []byte) (int, error) {
	n, e := w.Buffer.Write(p)
	if w.cancel != nil {
		*w.fired = true
		w.cancel()
	}
	return n, e
}

func TestCLINativePresentationCancellation(t *testing.T) {
	for _, owner := range []string{"standalone-json", "standalone-text", "acquisition-group"} {
		for _, stage := range []string{"compute", "validate", "publication:STAGED", "delivery", "writer", "success"} {
			if owner == "acquisition-group" && (stage == "validate" || stage == "publication:STAGED") {
				continue
			}
			t.Run(owner+"/"+stage, func(t *testing.T) {
				path := t.TempDir()
				if e := os.Chmod(path, 0700); e != nil {
					t.Fatal(e)
				}
				root, e := publication.OpenRoot(path)
				if e != nil {
					t.Fatal(e)
				}
				raw, _ := fixture.MixedReferenceParent(t, true, root)
				base, cancel := context.WithCancel(t.Context())
				defer cancel()
				phase := ""
				fired := false
				closed := 0
				observed := context.WithValue(base, presentationObserverKey{}, func(s string) {
					phase = s
					if s == "root-closed" {
						closed++
					}
					if s == stage && stage != "compute" && stage != "validate" {
						fired = true
						cancel()
					}
				})
				ctx := phaseCancelContext{observed, &phase, stage, cancel, &fired}
				out := &cancelPresentationWriter{fired: &fired}
				if stage == "writer" {
					out.cancel = cancel
				}
				if owner != "acquisition-group" {
					root.Close()
					format := "json"
					if owner == "standalone-text" {
						format = "text"
					}
					args := []string{"--artifact-store", path, "--pagerank-top-k", "1", "--hub-top-k", "1", "--format", format}
					if stage == "validate" || stage == "publication:STAGED" {
						args = append(args, "--output", filepath.Join(t.TempDir(), "view.json"))
					}
					args = append(args, "-")
					var stderr bytes.Buffer
					code := runProgramCLeidenContext(ctx, args, bytes.NewReader(raw), out, &stderr)
					if code == 0 || !fired {
						t.Fatalf("ASSERT_CLI_CANCEL_%s: code=%d fired=%v stderr=%s", stage, code, fired, stderr.String())
					}
					if closed != 1 {
						t.Fatalf("ASSERT_CLI_ROOT_CLOSED_ONCE: %d", closed)
					}
				} else {
					defer root.Close()
					e := deliverAcquisitionGrouping(ctx, pp.Request{Input: raw, ArtifactStore: root, PageRankTopK: 1, HubTopK: 1}, out)
					if e == nil || !fired {
						t.Fatalf("ASSERT_GROUP_CANCEL_%s: err=%v fired=%v", stage, e, fired)
					}
					if err := root.ValidatePrivate(); err != nil {
						t.Fatal("group helper closed borrowed command root", err)
					}
				}
				if stage != "writer" && stage != "success" && out.Len() != 0 {
					t.Fatal("output before cancelled delivery decision")
				}
			})
		}
	}
}
