package census

import (
	"context"
	"errors"
	"os"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"lsp-trace/internal/capturegit"
)

// Literal committed 33485d0 readCaptureOccurrenceReference, renamed only.
// Keep the unscoped oracle independent of the candidate's ownership decision.
func exactReadHEADOracle(ctx context.Context, ref Reference, d Dependencies, token string, support bool, scope *capturegit.ReadScope) (CaptureSymbol, CaptureSourceRange, error) {
	if err := scope.Err(); err != nil {
		return CaptureSymbol{}, CaptureSourceRange{}, err
	}
	var source CaptureSourceRange
	view, err := InspectCaptureReference(ctx, ref, d)
	if err != nil {
		return CaptureSymbol{}, source, err
	}
	symbol, err := inspectCaptureSymbolView(ctx, view, token, scope)
	if err != nil {
		return symbol, source, err
	}
	if !symbol.Readable || symbol.Range == nil {
		return symbol, source, errors.New("capture source: occurrence extent unavailable")
	}
	request := CaptureSourceRequest{Path: symbol.Path, Encoding: symbol.Encoding, Range: *symbol.Range}
	source, err = readCaptureSourceScopeView(ctx, view, request, support, scope)
	return symbol, source, err
}

// Trigger after the first successful source resolution, at the application's
// source-read boundary. No global hook, sleep, context-carried scope or provider.
type exactReadBoundaryContext struct {
	context.Context
	once        sync.Once
	afterSource func()
}

// Forward the optional contract too: embedding context.Context alone does not
// expose AfterFunc and would hide the lifetime observer behind a goroutine.
func (c *exactReadBoundaryContext) AfterFunc(f func()) func() bool {
	return context.AfterFunc(c.Context, f)
}

func (c *exactReadBoundaryContext) Err() error {
	if pc, _, _, ok := runtime.Caller(1); ok {
		if f := runtime.FuncForPC(pc); f != nil && strings.HasSuffix(f.Name(), ".readCaptureSourceScopeView") {
			c.once.Do(c.afterSource)
		}
	}
	return c.Context.Err()
}

func exactReadFixture(t *testing.T, responses map[string]string) (Dependencies, Reference, CaptureInspection, CaptureSymbol, CaptureSourceRange) {
	t.Helper()
	d, ref, view := projectionFixtureReference(t, responses)
	all, err := listCaptureSymbolsView(context.Background(), view, CaptureSymbolsRequest{})
	if err != nil || len(all.Occurrences) == 0 {
		t.Fatal("fixture", err)
	}
	row, body, err := exactReadHEADOracle(context.Background(), ref, d, all.Occurrences[0].Occurrence, false, nil)
	if err != nil {
		t.Fatal("HEAD oracle", err)
	}
	return d, ref, view, row, body
}

func TestCaptureExactReadScopeReuse(t *testing.T) {
	d, ref, view, want, body := exactReadFixture(t, symbolResponses())
	path, raw := projectionBlob(t, view)
	defer func() {
		if e := os.WriteFile(path, raw, 0600); e != nil {
			t.Error(e)
		}
	}()
	fired := false
	ctx := &exactReadBoundaryContext{Context: context.Background(), afterSource: func() {
		fired = true
		if e := os.Remove(path); e != nil {
			t.Fatal(e)
		}
	}}
	row, src, err := ReadCaptureOccurrenceReference(ctx, ref, d, want.Occurrence, false)
	if !fired {
		t.Fatal("source boundary not reached")
	}
	if err != nil || !reflect.DeepEqual(row, want) || !reflect.DeepEqual(src, body) {
		t.Fatal("owned scope must reuse verified bytes through same-binding qualification and exact body", err)
	}
	if _, _, err = ReadCaptureOccurrenceReference(context.Background(), ref, d, want.Occurrence, false); err == nil {
		t.Fatal("independent public call reused previous operation bytes")
	}
	if e := os.WriteFile(path, raw, 0600); e != nil {
		t.Fatal(e)
	}
	row, src, err = ReadCaptureOccurrenceReference(context.Background(), ref, d, want.Occurrence, false)
	if err != nil || !reflect.DeepEqual(row, want) || !reflect.DeepEqual(src, body) {
		t.Fatal("fresh repaired call differs from HEAD", err)
	}
}

// Count ownership disposal, not completion of asynchronously launched callbacks.
// A stop call releases this registration even if its callback already started.
type exactReadLifetimeContext struct {
	context.Context
	active atomic.Int32
	stops  atomic.Int32
}

func (c *exactReadLifetimeContext) Value(any) any { return nil }
func (c *exactReadLifetimeContext) AfterFunc(f func()) func() bool {
	c.active.Add(1)
	var once sync.Once
	release := func() { once.Do(func() { c.active.Add(-1) }) }
	stop := context.AfterFunc(c.Context, func() { release(); f() })
	return func() bool {
		c.stops.Add(1)
		stopped := stop()
		release()
		return stopped
	}
}

func TestCaptureExactReadScopeOwnership(t *testing.T) {
	d, ref, view, want, body := exactReadFixture(t, symbolResponses())
	for _, mode := range []string{"success", "absent-occurrence", "invalid-token", "cancel-after-source", "pre-cancel", "invalid-reference"} {
		t.Run(mode, func(t *testing.T) {
			base, cancel := context.WithCancel(context.Background())
			defer cancel()
			owner := &exactReadLifetimeContext{Context: base}
			observed := false
			ctx := &exactReadBoundaryContext{Context: owner, afterSource: func() {
				observed = true
				if owner.active.Load() == 0 {
					t.Error("owned scope absent during qualification")
				}
				if mode == "cancel-after-source" {
					cancel()
				}
			}}
			r, token := ref, want.Occurrence
			switch mode {
			case "absent-occurrence":
				// Lazy selection rejects canonical absent occurrences after full decode,
				// before any source qualification; the owned scope must still close.
				c, e := decodeCaptureOccurrence(token)
				if e != nil {
					t.Fatal(e)
				}
				c.ResultPath = append([]CaptureSymbolStep(nil), c.ResultPath...)
				c.ResultPath[0].Index = 999
				token = encodeCaptureOccurrence(c)
			case "invalid-token":
				token = "not-a-canonical-token"
			case "pre-cancel":
				cancel()
			case "invalid-reference":
				r.Bytes++
			}
			row, src, err := ReadCaptureOccurrenceReference(ctx, r, d, token, false)
			if mode == "success" {
				if err != nil || !reflect.DeepEqual(row, want) || !reflect.DeepEqual(src, body) {
					t.Fatal("HEAD equality", err)
				}
			} else if err == nil {
				t.Fatal("expected refusal", mode)
			}
			if strings.Contains(mode, "cancel") && !errors.Is(err, context.Canceled) {
				t.Fatal("cancel cause", err)
			}
			if (mode == "success" || mode == "cancel-after-source") && !observed {
				t.Fatal("qualification boundary absent")
			}
			if (mode == "absent-occurrence" || mode == "invalid-token") && observed {
				t.Fatal("invalid occurrence reached source qualification")
			}
			if owner.active.Load() != 0 {
				t.Fatalf("owned scope retained %d registrations", owner.active.Load())
			}
			if (observed || mode == "absent-occurrence" || mode == "invalid-token") && owner.stops.Load() == 0 {
				t.Fatal("owned scope did not explicitly stop its registration")
			}
		})
	}
	t.Run("qualification-error", func(t *testing.T) {
		responses := symbolResponses()
		responses[symbolDoc] = "[" + symbolWire("main", 1, 5, 9, false) + "," + symbolWire("run", 999, 5, 8, false) + "]"
		dd, rr, vv, _, _ := exactReadFixture(t, responses)
		all, err := listCaptureSymbolsView(context.Background(), vv, CaptureSymbolsRequest{})
		if err != nil || len(all.Occurrences) < 2 || all.Occurrences[1].Readable {
			t.Fatal("invalid-extent fixture", err)
		}
		base, cancel := context.WithCancel(context.Background())
		defer cancel()
		owner := &exactReadLifetimeContext{Context: base}
		observed := false
		ctx := &exactReadBoundaryContext{Context: owner, afterSource: func() {
			observed = true
			if owner.active.Load() == 0 {
				t.Error("owned scope absent during failing qualification")
			}
		}}
		row, body, err := ReadCaptureOccurrenceReference(ctx, rr, dd, all.Occurrences[1].Occurrence, false)
		if err == nil || row.Readable || body.Text != "" || !reflect.DeepEqual(row, all.Occurrences[1]) {
			t.Fatal("invalid extent qualification changed", err)
		}
		if !observed || owner.active.Load() != 0 || owner.stops.Load() == 0 {
			t.Fatal("qualification failure did not dispose owned scope", observed, owner.active.Load(), owner.stops.Load())
		}
	})
	scope := capturegit.NewReadScope(context.Background())
	defer scope.Close()
	for _, token := range []string{want.Occurrence, "invalid", want.Occurrence} {
		_, _, err := ReadCaptureOccurrenceReferenceForInventoryRead(context.Background(), ref, d, token, false, scope)
		if token == want.Occurrence && err != nil {
			t.Fatal(err)
		}
		if token == "invalid" && err == nil {
			t.Fatal("invalid token accepted")
		}
		if scope.Err() != nil {
			t.Fatal("borrowed scope closed")
		}
	}
	if scope.Stats().Hits == 0 || scope.Stats().Bindings != 1 {
		t.Fatal("borrowed scope lifetime changed", scope.Stats())
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := ReadCaptureOccurrenceReferenceForInventoryRead(canceled, ref, d, want.Occurrence, false, scope); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if scope.Err() != nil {
		t.Fatal("borrowed scope closed on cancellation")
	}
	path, raw := projectionBlob(t, view)
	if e := os.Remove(path); e != nil {
		t.Fatal(e)
	}
	defer func() {
		if e := os.WriteFile(path, raw, 0600); e != nil {
			t.Error(e)
		}
	}()
	inherited := context.WithValue(context.Background(), struct{}{}, scope)
	if _, _, err := ReadCaptureOccurrenceReference(inherited, ref, d, want.Occurrence, false); err == nil {
		t.Fatal("context value lent scope to independent call")
	}
	scope.Close()
	if scope.Stats().Retained != 0 {
		t.Fatal("closed borrowed scope retained bytes")
	}
	if _, _, err := ReadCaptureOccurrenceReferenceForInventoryRead(context.Background(), ref, d, want.Occurrence, false, scope); err == nil {
		t.Fatal("closed scope accepted")
	}
}

func TestCaptureExactReadScopeFirstUse(t *testing.T) {
	for _, mode := range []string{"missing", "corrupt"} {
		t.Run(mode, func(t *testing.T) {
			d, ref, view, want, body := exactReadFixture(t, symbolResponses())
			path, raw := projectionBlob(t, view)
			if e := os.Chmod(path, 0600); e != nil {
				t.Fatal(e)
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
				bad := append([]byte(nil), raw...)
				bad[len(bad)/2] ^= 0xff
				if e := os.WriteFile(path, bad, 0600); e != nil {
					t.Fatal(e)
				}
			}
			row, _, err := ReadCaptureOccurrenceReference(context.Background(), ref, d, want.Occurrence, false)
			if err == nil || row.Readable || row.Subject != "" {
				t.Fatal("first-use source fault accepted", err)
			}
			if e := os.WriteFile(path, raw, 0600); e != nil {
				t.Fatal(e)
			}
			row, src, err := ReadCaptureOccurrenceReference(context.Background(), ref, d, want.Occurrence, false)
			if err != nil || !reflect.DeepEqual(row, want) || !reflect.DeepEqual(src, body) {
				t.Fatal("failed resolution leaked into fresh operation", err)
			}
		})
	}
}

func TestCaptureExactReadScopeQualification(t *testing.T) {
	responses := symbolResponses()
	responses[symbolDoc] = "[" + symbolWire("main", 1, 5, 9, false) + "," + symbolWire("run", 999, 5, 8, false) + "]"
	d, ref, view, want, body := exactReadFixture(t, responses)
	all, err := listCaptureSymbolsView(context.Background(), view, CaptureSymbolsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	scope := capturegit.NewReadScope(context.Background())
	defer scope.Close()
	for _, candidate := range all.Occurrences {
		a, b, e := exactReadHEADOracle(context.Background(), ref, d, candidate.Occurrence, false, nil)
		x, y, f := ReadCaptureOccurrenceReference(context.Background(), ref, d, candidate.Occurrence, false)
		if !reflect.DeepEqual(x, a) || !reflect.DeepEqual(y, b) || (e == nil) != (f == nil) || e != nil && e.Error() != f.Error() {
			t.Fatal("per-observation HEAD oracle mismatch", e, f)
		}
		x, y, f = ReadCaptureOccurrenceReferenceForInventoryRead(context.Background(), ref, d, candidate.Occurrence, false, scope)
		if !reflect.DeepEqual(x, a) || !reflect.DeepEqual(y, b) || (e == nil) != (f == nil) || e != nil && e.Error() != f.Error() {
			t.Fatal("warm scope cached qualification instead of bytes", e, f)
		}
	}
	if all.Occurrences[1].Readable {
		t.Fatal("invalid extent fixture was readable")
	}
	for _, mode := range []string{"healthy", "corrupt", "identity", "length", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			objects := &projectionContextObjects{Objects: d.Objects, t: t, want: ctx, mode: mode, cancel: cancel}
			dd := d
			dd.Objects = objects
			row, src, e := ReadCaptureOccurrenceReferenceForInventoryRead(ctx, ref, dd, want.Occurrence, false, scope)
			if objects.gets == 0 {
				t.Fatal("global objects bypassed by warm scope")
			}
			if mode == "healthy" {
				if e != nil || !reflect.DeepEqual(row, want) || !reflect.DeepEqual(src, body) {
					t.Fatal("healthy replay", e)
				}
			} else if e == nil {
				t.Fatal("global integrity fault accepted", mode)
			}
			if scope.Err() != nil {
				t.Fatal("global refusal closed borrowed scope")
			}
		})
	}
}
