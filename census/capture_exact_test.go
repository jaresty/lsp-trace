package census

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/capturegit"
	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/jsonrpc"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/publication"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type exactStopWriter struct {
	reply *io.PipeWriter
	stop  error
}

func (w exactStopWriter) Write(raw []byte) (int, error) {
	body := bytes.SplitN(raw, []byte("\r\n\r\n"), 2)[1]
	var req struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return 0, err
	}
	if req.Method == "textDocument/definition" {
		return 0, fmt.Errorf("write: %w", w.stop)
	}
	if len(req.ID) > 0 {
		result := "null"
		if req.Method == "initialize" {
			result = `{"capabilities":{"documentSymbolProvider":true,"definitionProvider":true}}`
		}
		response := fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":%s}`, req.ID, result)
		go func() { _, _ = fmt.Fprintf(w.reply, "Content-Length: %d\r\n\r\n%s", len(response), response) }()
	}
	return len(raw), nil
}
func TestCaptureExact(t *testing.T) {
	for _, cause := range []string{"canceled", "deadline"} {
		for _, cleanup := range []bool{false, true} {
			for _, terminal := range []string{"failed", "canceled"} {
				t.Run(fmt.Sprintf("%s/cleanup-%t/%s", cause, cleanup, terminal), func(t *testing.T) {
					d := captureTestDeps(t)
					scope, e := filepath.EvalSymlinks(t.TempDir())
					if e != nil {
						t.Fatal(e)
					}
					body := []byte("package p\n")
					if e := os.WriteFile(filepath.Join(scope, "x.go"), body, 0600); e != nil {
						t.Fatal(e)
					}
					captureCommitFixture(t, scope)
					sum := sha256.Sum256(body)
					digest := fmt.Sprintf("sha256:%x", sum)
					plan := &provider.CapturePlan{Version: provider.CapturePlanVersion, DownDepth: 1, UpDepth: 1, Queries: []provider.CaptureQuery{{Path: "x.go", Digest: digest, ByteLength: uint64(len(body)), Encoding: "utf-16", Definition: true}}}
					stop, other := error(context.Canceled), error(context.DeadlineExceeded)
					want := provider.CaptureCanceled
					if cause == "deadline" {
						stop, other = other, stop
						want = provider.CaptureDeadline
					}
					ctx, cancel := context.WithCancel(context.Background())
					defer cancel()
					path := filepath.Join(t.TempDir(), "capture.json")
					manifest, publishErr := CaptureIndependent(ctx, path, d, func(active context.Context) (provider.CaptureResult, error) {
						s, err := provider.PrepareCapture(active, provider.Scope{Workspace: scope, Roots: []string{"."}}, plan, d.Objects.Publish)
						if err != nil {
							return s.Finish(err), err
						}
						r, p := io.Pipe()
						conn := jsonrpc.New(r, exactStopWriter{p, stop})
						client := lsp.NewClient(conn)
						init, ie := client.InitializeObserved(active, fileuri.FromPath(scope))
						ee := s.Execute(active, client, init)
						_ = p.Close()
						_ = r.Close()
						<-conn.Done()
						var ce error
						if cleanup {
							ce = fmt.Errorf("cleanup: %w", other)
						}
						final := errors.Join(ie, ee, ce)
						if terminal == "canceled" {
							cancel()
						}
						return s.Finish(final), final
					})
					view, inspectErr := InspectCapture(context.Background(), path, d)
					if cause == "canceled" && !cleanup && terminal == "failed" {
						for _, role := range []string{"initialize-params", "initialize-result", "method-params", "method-result"} {
							t.Run("fresh-"+role, func(t *testing.T) {
								raw, err := publication.ReadObjectExactContext(context.Background(), d.Artifacts, CaptureArtifactPrefix, *manifest.Evidence)
								if err != nil {
									t.Fatal("fixture carrier:", err)
								}
								var carrier CaptureCarrier
								if err := json.Unmarshal(raw, &carrier); err != nil {
									t.Fatal(err)
								}
								id := carrier.Originals.Initialize.Params
								switch role {
								case "initialize-result":
									id = carrier.Originals.Initialize.Result
								case "method-params":
									id = carrier.Originals.Observations[1].Params
								case "method-result":
									id = carrier.Originals.Observations[1].Result
								}
								denied := &captureDenySource{Objects: d.Objects, denied: id}
								next := d
								next.Objects = denied
								_, e := InspectCapture(context.Background(), path, next)
								captureCheck(t, "P4-fresh-rejection", func() bool { return e != nil })
								captureCheck(t, "P4-fresh-read", func() bool { return denied.reads > 0 })
							})
						}
					}
					captureCheck(t, "P4-publish-error", func() bool { return publishErr != nil })
					captureCheck(t, "P4-publish-status", func() bool { return manifest.Status == terminal })
					captureCheck(t, "P2-publish-reference", func() bool { return manifest.Evidence != nil })
					captureCheck(t, "P2-inspect-success", func() bool { return inspectErr == nil })
					captureCheck(t, "P4-inspect-status", func() bool { return view.Manifest.Status == terminal })
					captureCheck(t, "P4-query-cause", func() bool { return view.State.ContextStop == want })
					captureCheck(t, "P4-query-diagnostic", func() bool { return view.State.Attempts[1].Error == "write: "+stop.Error() })
					captureCheck(t, "P4-final-diagnostic", func() bool {
						expected := "write: " + stop.Error()
						if cleanup {
							expected += "\ncleanup: " + other.Error()
						}
						if terminal == "canceled" {
							expected += "\ncontext canceled"
						}
						return view.State.Failure == expected
					})
					captureCheck(t, "P4-final-causes", func() bool {
						v := view.State.FinalContextStops
						if cleanup || terminal == "canceled" && cause == "deadline" {
							return reflect.DeepEqual(v, []provider.CaptureContextStop{provider.CaptureCanceled, provider.CaptureDeadline})
						}
						return reflect.DeepEqual(v, []provider.CaptureContextStop{want})
					})
					captureCheck(t, "P1-retained-source", func() bool { return view.Invocation.Sources[0].Object.Digest == digest })
					captureCheck(t, "P4-prior-attempt", func() bool { return view.State.Attempts[0].Method == "textDocument/documentSymbol" })
					captureCheck(t, "P4-prior-attempt-completed", func() bool { return view.State.Attempts[0].Outcome == "empty" })
					captureCheck(t, "P4-prior-attempt-entered", func() bool { return view.State.Attempts[0].Attempted })
					captureCheck(t, "P2-git-object-available", func() bool {
						_, err := capturegit.Resolve(context.Background(), *view.Invocation.GitBefore.Repository, *view.Invocation.Sources[0].Git)
						return err == nil
					})
					captureCheck(t, "P2-git-object-bytes", func() bool {
						v, _ := capturegit.Resolve(context.Background(), *view.Invocation.GitBefore.Repository, *view.Invocation.Sources[0].Git)
						return bytes.Equal(v, body)
					})
					captureCheck(t, "P5-not-admitted", func() bool { return strings.Contains(view.ConsumerReadiness, "NOT_ADMITTED") })
				})
			}
		}
	}
}
