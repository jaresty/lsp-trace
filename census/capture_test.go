package census

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceobject"
)

func captureTestDeps(t *testing.T) Dependencies {
	t.Helper()
	root, err := publication.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	})
	objects, err := sourceobject.NewUnbounded(root)
	if err != nil {
		t.Fatal(err)
	}
	return Dependencies{Artifacts: root, Objects: objects}
}
func capturePartial(t *testing.T, d Dependencies) provider.CaptureResult {
	t.Helper()
	scope, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scope, "x.go"), []byte("package p\n"), 0600); err != nil {
		t.Fatal(err)
	}
	captureCommitFixture(t, scope)
	session, err := provider.PrepareCapture(context.Background(), provider.Scope{Workspace: scope, Roots: []string{"."}}, nil, d.Objects.Publish)
	if err != nil {
		t.Fatal(err)
	}
	return session.Finish(errors.New("controlled initialization transport failure"))
}
func capturePublished(t *testing.T) (Dependencies, string, CaptureManifest) {
	t.Helper()
	d := captureTestDeps(t)
	r := capturePartial(t, d)
	path := filepath.Join(t.TempDir(), "capture.json")
	m, err := CaptureIndependent(context.Background(), path, d, func(context.Context) (provider.CaptureResult, error) {
		return r, errors.New("controlled initialization transport failure")
	})
	captureCheck(t, "P4-partial-error", func() bool { return err != nil })
	captureCheck(t, "P4-partial-status", func() bool { return m.Status == "failed" })
	captureCheck(t, "P2-partial-evidence", func() bool { return m.Evidence != nil })
	if m.Evidence == nil {
		t.Skip("dependent checks require a retained capture reference")
	}
	return d, path, m
}
func TestCaptureLifecycle(t *testing.T) {
	t.Run("typed-early-cancel", func(t *testing.T) {
		d := captureTestDeps(t)
		scope, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(scope, "x.go"), []byte("package p\n"), 0600); err != nil {
			t.Fatal(err)
		}
		captureCommitFixture(t, scope)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		path := filepath.Join(t.TempDir(), "capture.json")
		m, err := CaptureIndependent(ctx, path, d, func(active context.Context) (provider.CaptureResult, error) {
			s, e := provider.PrepareCapture(active, provider.Scope{Workspace: scope, Roots: []string{"."}}, nil, d.Objects.Publish)
			if e != nil {
				return s.Finish(e), e
			}
			cancel()
			return s.Finish(active.Err()), active.Err()
		})
		captureCheck(t, "P4-cancel-error", func() bool { return errors.Is(err, context.Canceled) })
		captureCheck(t, "P4-cancel-status", func() bool { return m.Status == "canceled" })
		captureCheck(t, "P2-cancel-evidence", func() bool { return m.Evidence != nil })
		view, err := InspectCapture(context.Background(), path, d)
		captureCheck(t, "P2-cancel-inspect-error", func() bool { return err == nil })
		captureCheck(t, "P2-cancel-inspect-state", func() bool { return view.State != nil })
		captureCheck(t, "P4-cancel-inspect-cause", func() bool { return view.State.ContextStop == provider.CaptureCanceled })
		captureCheck(t, "P1-cancel-inspect-source", func() bool { return view.Invocation.Sources[0].Object != nil })
	})
	t.Run("interrupted-read-only", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "capture.json")
		raw, _ := json.Marshal(CaptureManifest{Version: CaptureVersion, Status: "acquiring", Qualification: CaptureQualification})
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		view, err := InspectCapture(context.Background(), path, Dependencies{})
		captureCheck(t, "P4-interrupted-error", func() bool { return err == nil })
		captureCheck(t, "P4-interrupted-status", func() bool { return view.Manifest.Status == "interrupted" })
		after, _ := os.ReadFile(path)
		captureCheck(t, "P4-interrupted-readonly", func() bool { return bytes.Equal(raw, after) })
	})
	t.Run("exclusive-manifest", func(t *testing.T) {
		d, path, _ := capturePublished(t)
		before, _ := os.ReadFile(path)
		called := false
		_, err := CaptureIndependent(context.Background(), path, d, func(context.Context) (provider.CaptureResult, error) {
			called = true
			return provider.CaptureResult{}, nil
		})
		captureCheck(t, "P4-exclusive-callback", func() bool { return !called })
		captureCheck(t, "P4-exclusive-error", func() bool { return err != nil })
		after, _ := os.ReadFile(path)
		captureCheck(t, "P4-exclusive-bytes", func() bool { return bytes.Equal(before, after) })
	})
	t.Run("partial-roundtrip", func(t *testing.T) {
		d, path, _ := capturePublished(t)
		view, err := InspectCapture(context.Background(), path, d)
		captureCheck(t, "P2-partial-inspect-error", func() bool { return err == nil })
		captureCheck(t, "P4-partial-inspect-status", func() bool { return view.Manifest.Status == "failed" })
		captureCheck(t, "P2-partial-inspect-invocation", func() bool { return view.Invocation != nil })
		captureCheck(t, "P1-partial-inspect-source", func() bool { return view.Invocation.Sources[0].Object != nil })
	})
	t.Run("terminal-publication-failure", func(t *testing.T) {
		d := captureTestDeps(t)
		r := capturePartial(t, d)
		parent := t.TempDir()
		path := filepath.Join(parent, "capture.json")
		m, err := CaptureIndependent(context.Background(), path, d, func(context.Context) (provider.CaptureResult, error) {
			if err := os.Rename(parent, parent+"-moved"); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(parent + "-moved") })
			return r, errors.New("controlled")
		})
		captureCheck(t, "P4-terminal-error", func() bool { return err != nil })
		captureCheck(t, "P4-terminal-no-reference", func() bool { return m.Evidence == nil })
		captureCheck(t, "P4-terminal-failed", func() bool { return m.Status == "failed" })
	})
}

type captureDenySource struct {
	Objects
	denied sourceobject.Identity
	reads  int
}

func (s *captureDenySource) Get(id sourceobject.Identity) (sourceobject.Object, error) {
	if id == s.denied {
		s.reads++
		return sourceobject.Object{}, errors.New("source access forbidden")
	}
	return s.Objects.Get(id)
}
func TestCaptureStrictReplay(t *testing.T) {
	t.Run("deferred-source-fresh-global", func(t *testing.T) {
		d, path, _ := capturePublished(t)
		view, err := InspectCapture(context.Background(), path, d)
		if err != nil {
			t.Fatal(err)
		}
		deny := &captureDenySource{Objects: d.Objects, denied: *view.Invocation.Sources[0].Object}
		d.Objects = deny
		_, inspectErr := InspectCapture(context.Background(), path, d)
		captureCheck(t, "P2-deferred-inspect-success", func() bool { return inspectErr == nil })
		captureCheck(t, "P2-deferred-source-not-read", func() bool { return deny.reads == 0 })
	})
	for _, name := range []string{"terminal", "rehashed-terminal", "reference-length", "invocation-length", "state-length", "original-params-length", "rehashed-encoding", "unknown", "duplicate", "trailing"} {
		t.Run(name, func(t *testing.T) {
			d, path, m := capturePublished(t)
			raw, err := publication.ReadObjectExactContext(context.Background(), d.Artifacts, CaptureArtifactPrefix, *m.Evidence)
			if err != nil {
				t.Fatal(err)
			}
			var carrier CaptureCarrier
			if err := decode(raw, &carrier); err != nil {
				t.Fatal(err)
			}
			switch name {
			case "terminal":
				m.Status = "completed"
				m.Failure = ""
			case "rehashed-terminal":
				m.Status, m.Failure = "completed", ""
				carrier.Status, carrier.Failure = "completed", ""
			case "reference-length":
				m.Evidence.Bytes++
			case "invocation-length":
				carrier.Invocation.ByteLength++
			case "state-length":
				carrier.State.ByteLength++
			case "original-params-length":
				carrier.Originals.Initialize.Params.ByteLength++
			case "rehashed-encoding":
				obj, err := d.Objects.Get(carrier.State)
				if err != nil {
					t.Fatal(err)
				}
				var state provider.CaptureState
				if err := decode(obj.Bytes, &state); err != nil {
					t.Fatal(err)
				}
				state.Initialization.Params = []byte(`{"processId":1,"clientInfo":{"name":"lsp-trace"},"rootUri":"file:///different","capabilities":{"general":{"positionEncodings":["utf-8"]}}}`)
				state.Encoding = "utf-8"
				b, _ := json.Marshal(state)
				carrier.State, err = d.Objects.Publish(b)
				if err != nil {
					t.Fatal(err)
				}
			}
			if name != "terminal" && name != "reference-length" {
				raw, _ = json.Marshal(carrier)
				ref, err := publication.StoreObjectContext(context.Background(), d.Artifacts, CaptureArtifactPrefix, raw)
				if err != nil {
					t.Fatal(err)
				}
				m.Evidence = &ref
			}
			raw, _ = json.Marshal(m)
			switch name {
			case "unknown":
				raw = append(raw[:len(raw)-1], []byte(`,"Unknown":1}`)...)
			case "duplicate":
				raw = append(raw[:len(raw)-1], []byte(`,"Status":"failed"}`)...)
			case "trailing":
				raw = append(raw, []byte(` {}`)...)
			}
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			captureCheck(t, "P2-reject-"+name, func() bool { _, err := InspectCapture(context.Background(), path, d); return err != nil })
		})
	}
}
