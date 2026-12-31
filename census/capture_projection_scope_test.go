package census

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"lsp-trace/internal/capturegit"
	"lsp-trace/internal/sourceobject"
)

// Trigger at an application-owned boundary, not at an incidental number of
// context checks. There is no production hook, sleep, or process-wide state.
type projectionBoundaryContext struct {
	context.Context
	once            sync.Once
	atRelationships func()
}

func (c *projectionBoundaryContext) Err() error {
	if pc, _, _, ok := runtime.Caller(1); ok {
		if f := runtime.FuncForPC(pc); f != nil && strings.HasSuffix(f.Name(), ".listCaptureRelationshipsView") {
			c.once.Do(c.atRelationships)
		}
	}
	return c.Context.Err()
}

// Observe cancellation registrations through the public context contract. Hide
// the parent's private cancelCtx key so WithCancel must use AfterFunc instead
// of its internal child map. This context is test-only and carries no scope.
type projectionLifetimeContext struct {
	context.Context
	active atomic.Int32
}

func (c *projectionLifetimeContext) Value(any) any { return nil }
func (c *projectionLifetimeContext) AfterFunc(f func()) func() bool {
	c.active.Add(1)
	var once sync.Once
	release := func() { once.Do(func() { c.active.Add(-1) }) }
	stop := context.AfterFunc(c.Context, func() { release(); f() })
	return func() bool {
		stopped := stop()
		if stopped {
			release()
		}
		return stopped
	}
}

func projectionFixtureReference(t *testing.T, responses map[string]string) (Dependencies, Reference, CaptureInspection) {
	t.Helper()
	d, manifest, _ := captureSymbolFixture(t, symbolBody, relationCaps, true, responses)
	v, err := InspectCapture(context.Background(), manifest, d)
	if err != nil {
		t.Fatal(err)
	}
	return d, *v.Manifest.Evidence, v
}
func projectionBlob(t *testing.T, v CaptureInspection) (string, []byte) {
	t.Helper()
	src := v.Invocation.Sources[0].Git
	path := filepath.Join(v.Invocation.GitBefore.Repository.CommonDir, "objects", src.Blob[:2], src.Blob[2:])
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return path, raw
}
func projectionUnavailable(t *testing.T, p CaptureProjection) {
	t.Helper()
	if len(p.Symbols.Occurrences) == 0 {
		t.Fatal("missing symbol observations")
	}
	for _, s := range p.Symbols.Occurrences {
		if s.Readable || s.Subject != "" {
			t.Fatal("fresh operation reused unavailable source", s)
		}
	}
	for _, r := range p.Relationships.Occurrences {
		for _, c := range r.Components {
			if c.Readable {
				t.Fatal("fresh component reused unavailable source")
			}
		}
	}
}

func TestCaptureProjectionScopeReuse(t *testing.T) {
	d, ref, v := projectionFixtureReference(t, symbolResponses())
	want, err := ProjectCaptureReference(context.Background(), ref, d)
	if err != nil {
		t.Fatal(err)
	}
	path, raw := projectionBlob(t, v)
	defer func() {
		if e := os.WriteFile(path, raw, 0600); e != nil {
			t.Error(e)
		}
	}()
	fired := false
	ctx := &projectionBoundaryContext{Context: context.Background(), atRelationships: func() {
		fired = true
		if e := os.Remove(path); e != nil {
			t.Fatal(e)
		}
	}}
	got, err := ProjectCaptureReference(ctx, ref, d)
	if !fired {
		t.Fatal("relationship boundary not reached")
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal("P1 verified bytes not reused through combined projection", err)
	}
	fresh, err := ProjectCaptureReference(context.Background(), ref, d)
	if err != nil {
		t.Fatal(err)
	}
	projectionUnavailable(t, fresh)
	if e := os.WriteFile(path, raw, 0600); e != nil {
		t.Fatal(e)
	}
	repaired, err := ProjectCaptureReference(context.Background(), ref, d)
	if err != nil || !reflect.DeepEqual(repaired, want) {
		t.Fatal("failure survived into repaired independent operation", err)
	}
}

func TestCaptureProjectionScopeFailureRepair(t *testing.T) {
	d, ref, v := projectionFixtureReference(t, symbolResponses())
	want, err := ProjectCaptureReference(context.Background(), ref, d)
	if err != nil {
		t.Fatal(err)
	}
	path, raw := projectionBlob(t, v)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	restore := func() {
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	defer restore()
	ctx := &projectionBoundaryContext{Context: context.Background(), atRelationships: restore}
	got, err := ProjectCaptureReference(ctx, ref, d)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range got.Symbols.Occurrences {
		if s.Readable || s.Subject != "" {
			t.Fatal("first pass did not observe missing source")
		}
	}
	if !reflect.DeepEqual(got.Relationships, want.Relationships) {
		t.Fatal("failed first qualification cached across repair inside projection")
	}
}

func TestCaptureProjectionScopeQualification(t *testing.T) {
	for _, mode := range []string{"healthy", "invalid-symbol-range", "invalid-site", "empty"} {
		t.Run(mode, func(t *testing.T) {
			responses := symbolResponses()
			switch mode {
			case "invalid-symbol-range":
				responses[symbolDoc] = "[" + symbolWire("main", 1, 5, 9, false) + "," + symbolWire("run", 999, 5, 8, false) + "]"
			case "invalid-site":
				responses[symbolOutgoing] = `[{"to":` + symbolWire("run", 2, 5, 8, true) + `,"fromRanges":[{"start":{"line":1,"character":14},"end":{"line":1,"character":17}},{"start":{"line":999,"character":0},"end":{"line":999,"character":1}}]}]`
			case "empty":
				responses[symbolIncoming] = "[]"
				responses[symbolOutgoing] = "[]"
			}
			d, ref, v := projectionFixtureReference(t, responses)
			// The old full two-pass procedure remains an executable, unscoped oracle.
			symbols, err := listCaptureSymbolsView(context.Background(), v, CaptureSymbolsRequest{})
			if err != nil {
				t.Fatal(err)
			}
			relationships, err := listCaptureRelationshipsView(context.Background(), v, CaptureRelationshipsRequest{})
			if err != nil {
				t.Fatal(err)
			}
			got, err := ProjectCaptureReference(context.Background(), ref, d)
			if err != nil || !reflect.DeepEqual(got.Symbols, symbols) || !reflect.DeepEqual(got.Relationships, relationships) {
				t.Fatal("per-observation qualification differs from full two-pass oracle", err)
			}
			if mode == "invalid-symbol-range" && got.Symbols.Occurrences[1].Readable {
				t.Fatal("bad range accepted on verified binding")
			}
			if mode == "invalid-site" {
				row := got.Relationships.Occurrences[len(got.Relationships.Occurrences)-1]
				if !relationshipComponent(t, row, "call-site", 0).Readable || relationshipComponent(t, row, "call-site", 1).Readable {
					t.Fatal("site qualifications collapsed")
				}
			}
			before, err := json.Marshal(got.Relationships)
			if err != nil {
				t.Fatal(err)
			}
			for i := range got.Symbols.Occurrences {
				if got.Symbols.Occurrences[i].Range != nil {
					got.Symbols.Occurrences[i].Range.End.Line = 12345
				}
			}
			after, err := json.Marshal(got.Relationships)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatal("new Symbols-to-Relationships alias", err)
			}
		})
	}
}

func TestCaptureProjectionScopeFirstUse(t *testing.T) {
	for _, mode := range []string{"missing", "corrupt"} {
		t.Run(mode, func(t *testing.T) {
			d, ref, v := projectionFixtureReference(t, symbolResponses())
			path, raw := projectionBlob(t, v)
			if err := os.Chmod(path, 0600); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if e := os.WriteFile(path, raw, 0600); e != nil {
					t.Error(e)
				}
			}()
			if mode == "missing" {
				if e := os.Remove(path); e != nil {
					t.Fatal(e)
				}
			} else {
				bad := bytes.Clone(raw)
				bad[len(bad)/2] ^= 0xff
				if e := os.WriteFile(path, bad, 0600); e != nil {
					t.Fatal(e)
				}
			}
			got, err := ProjectCaptureReference(context.Background(), ref, d)
			if err != nil {
				t.Fatal(err)
			}
			projectionUnavailable(t, got)
		})
	}
}

func TestCaptureProjectionScopeOwnership(t *testing.T) {
	d, ref, v := projectionFixtureReference(t, symbolResponses())
	for _, mode := range []string{"success", "cancel-at-relationships", "pre-cancel", "invalid-reference"} {
		t.Run(mode, func(t *testing.T) {
			base, cancel := context.WithCancel(context.Background())
			defer cancel()
			owner := &projectionLifetimeContext{Context: base}
			var ctx context.Context = owner
			r := ref
			if mode == "cancel-at-relationships" {
				ctx = &projectionBoundaryContext{Context: owner, atRelationships: cancel}
			}
			if mode == "pre-cancel" {
				cancel()
			}
			if mode == "invalid-reference" {
				r.Bytes++
			}
			_, err := ProjectCaptureReference(ctx, r, d)
			if mode == "success" && err != nil {
				t.Fatal(err)
			}
			if strings.Contains(mode, "cancel") && !errors.Is(err, context.Canceled) {
				t.Fatal("cancellation became successful projection", err)
			}
			if mode == "invalid-reference" && err == nil {
				t.Fatal("bad global reference accepted")
			}
			if owner.active.Load() != 0 {
				t.Fatalf("P2 owned scope retained %d cancellation registrations after return", owner.active.Load())
			}
		})
	}
	scope := capturegit.NewReadScope(context.Background())
	defer scope.Close()
	for i := 0; i < 2; i++ {
		if _, err := ProjectCaptureReferenceForInventoryRead(context.Background(), ref, d, scope); err != nil {
			t.Fatal("caller-owned scope closed", err)
		}
	}
	if scope.Stats().Hits == 0 || scope.Stats().Bindings != 1 || scope.Err() != nil {
		t.Fatal("caller scope not retained", scope.Stats(), scope.Err())
	}
	bad := ref
	bad.Bytes++
	if _, err := ProjectCaptureReferenceForInventoryRead(context.Background(), bad, d, scope); err == nil {
		t.Fatal("cached Git bytes bypassed global replay")
	}
	if scope.Err() != nil {
		t.Fatal("callee closed external scope on error")
	}
	path, raw := projectionBlob(t, v)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if e := os.WriteFile(path, raw, 0600); e != nil {
			t.Error(e)
		}
	}()
	inherited := context.WithValue(context.Background(), struct{ label string }{"scope"}, scope)
	got, err := ProjectCaptureReference(inherited, ref, d)
	if err != nil {
		t.Fatal(err)
	}
	projectionUnavailable(t, got)
	scope.Close()
	if scope.Stats().Retained != 0 {
		t.Fatal("close retained bytes")
	}
	if _, err := ProjectCaptureReferenceForInventoryRead(context.Background(), ref, d, scope); err == nil {
		t.Fatal("closed scope accepted")
	}
}

type projectionContextObjects struct {
	Objects
	t      *testing.T
	want   context.Context
	mode   string
	cancel context.CancelFunc
	gets   int
}

func (o *projectionContextObjects) GetContext(ctx context.Context, id sourceobject.Identity) (sourceobject.Object, error) {
	o.gets++
	if ctx != o.want {
		o.t.Fatal("private carrier escaped into object dependency")
	}
	obj, err := o.Objects.Get(id)
	if err != nil {
		return obj, err
	}
	switch o.mode {
	case "corrupt":
		obj.Bytes = bytes.Clone(obj.Bytes)
		obj.Bytes[len(obj.Bytes)/2] ^= 1
	case "identity":
		obj.Identity.Digest = strings.Repeat("0", 64)
	case "length":
		obj.Identity.ByteLength++
	case "cancel":
		o.cancel()
	}
	return obj, nil
}
func TestCaptureProjectionScopeDependencies(t *testing.T) {
	d, ref, _ := projectionFixtureReference(t, symbolResponses())
	for _, mode := range []string{"healthy", "corrupt", "identity", "length", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			objects := &projectionContextObjects{Objects: d.Objects, t: t, want: ctx, mode: mode, cancel: cancel}
			dd := d
			dd.Objects = objects
			_, err := ProjectCaptureReference(ctx, ref, dd)
			if objects.gets == 0 {
				t.Fatal("global object dependency not read")
			}
			if mode == "healthy" && err != nil {
				t.Fatal(err)
			}
			if mode != "healthy" && err == nil {
				t.Fatal("fresh global original failure accepted", mode)
			}
			if mode == "cancel" && !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
		})
	}
}
