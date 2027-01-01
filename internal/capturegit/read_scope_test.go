package capturegit

import (
	"bytes"
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

func TestReadScopeLifetime(t *testing.T) {
	dir, r, src := fixture(t)
	ctx := context.Background()
	s := NewReadScope(ctx)
	defer s.Close()
	first, e := s.Resolve(ctx, r, src)
	if e != nil {
		t.Fatal(e)
	}
	first[0] = 'X'
	fixtureGit(t, dir, "config", "filter.unsafe.clean", "false")
	got, e := s.Resolve(ctx, r, src)
	if e != nil || got[0] == 'X' {
		t.Fatalf("P1 clone and first-byte lifetime: %q %v", got, e)
	}
	if s.Stats().Misses != 1 || s.Stats().Hits != 1 {
		t.Fatal(s.Stats())
	}
	if _, e = Resolve(ctx, r, src); e == nil {
		t.Fatal("P2 ordinary resolve reused scope")
	}
	fresh := NewReadScope(ctx)
	defer fresh.Close()
	if _, e = fresh.Resolve(ctx, r, src); e == nil {
		t.Fatal("P1 between-operation freshness")
	}
	other := src
	other.ByteLength++
	if _, e = s.Resolve(ctx, r, other); e == nil {
		t.Fatal("P1 unverified binding bypassed config")
	}
	s.Close()
	s.Close()
	if s.Stats().Retained != 0 {
		t.Fatal("P4 retained after close")
	}
	if _, e = s.Resolve(ctx, r, src); e == nil {
		t.Fatal("P4 closed hit")
	}
}

func TestReadScopeMutationBoundary(t *testing.T) {
	for _, mutation := range []string{"config", "blob", "locator"} {
		t.Run(mutation, func(t *testing.T) {
			dir, r, src := fixture(t)
			ctx := context.Background()
			s := NewReadScope(ctx)
			defer s.Close()
			want, err := s.Resolve(ctx, r, src)
			if err != nil {
				t.Fatal(err)
			}
			var restore func()
			switch mutation {
			case "config":
				fixtureGit(t, dir, "config", "filter.unsafe.clean", "false")
				restore = func() { fixtureGit(t, dir, "config", "--remove-section", "filter.unsafe") }
			case "blob":
				path := filepath.Join(r.CommonDir, "objects", src.Blob[:2], src.Blob[2:])
				raw, e := os.ReadFile(path)
				if e != nil {
					t.Fatal(e)
				}
				if e = os.Remove(path); e != nil {
					t.Fatal(e)
				}
				restore = func() {
					if e := os.WriteFile(path, raw, 0600); e != nil {
						t.Fatal(e)
					}
				}
			case "locator":
				if e := os.Rename(r.GitDir, r.GitDir+".moved"); e != nil {
					t.Fatal(e)
				}
				restore = func() {
					if e := os.Rename(r.GitDir+".moved", r.GitDir); e != nil {
						t.Fatal(e)
					}
				}
			}
			defer func() {
				if restore != nil {
					restore()
				}
			}()
			got, err := s.Resolve(ctx, r, src)
			if err != nil || !bytes.Equal(want, got) {
				t.Fatal("P1 within-operation binding", mutation, err)
			}
			changed := r
			changed.RequestedWorkspace += "/unverified"
			if _, err := s.Resolve(ctx, changed, src); err == nil {
				t.Fatal("P1 distinct unverified binding", mutation)
			}
			if _, err := Resolve(ctx, r, src); err == nil {
				t.Fatal("P2 ordinary read", mutation)
			}
			fresh := NewReadScope(ctx)
			defer fresh.Close()
			if _, err := fresh.Resolve(ctx, r, src); err == nil {
				t.Fatal("P1 between-operation freshness", mutation)
			}
			restore()
			restore = nil
			if got, err := fresh.Resolve(ctx, r, src); err != nil || !bytes.Equal(want, got) {
				t.Fatal("P1 failure then repair", mutation, err)
			}
		})
	}
}

func TestReadScopeCompleteKey(t *testing.T) {
	_, r, src := fixture(t)
	ctx := context.Background()
	s := NewReadScope(ctx)
	defer s.Close()
	if _, e := s.Resolve(ctx, r, src); e != nil {
		t.Fatal(e)
	}
	for _, part := range []string{"repository", "source"} {
		n := reflect.TypeOf(r).NumField()
		if part == "source" {
			n = reflect.TypeOf(src).NumField()
		}
		for i := 0; i < n; i++ {
			rr, ss := r, src
			v := reflect.ValueOf(&rr).Elem()
			if part == "source" {
				v = reflect.ValueOf(&ss).Elem()
			}
			f := v.Field(i)
			if f.Kind() == reflect.String {
				f.SetString(f.String() + "x")
			} else {
				f.SetUint(f.Uint() + 1)
			}
			before := s.Stats()
			_, _ = s.Resolve(ctx, rr, ss)
			after := s.Stats()
			if after.Misses != before.Misses+1 || after.Hits != before.Hits {
				t.Fatalf("P1 missing key field %s.%s", part, v.Type().Field(i).Name)
			}
		}
	}
}

// Cancel at the final application-owned check, not an exec implementation's
// incidental Err call. This keeps the after-clone cancellation race repeatable
// without adding a production test hook or relying on scheduling delays.
type cancelAtReadCheck struct {
	context.Context
	cancel context.CancelFunc
	checks atomic.Int32
}

func (c *cancelAtReadCheck) Err() error {
	if pc, _, _, ok := runtime.Caller(1); ok {
		if f := runtime.FuncForPC(pc); f != nil && strings.HasSuffix(f.Name(), "(*ReadScope).check") && c.checks.Add(1) == 3 {
			c.cancel()
		}
	}
	return c.Context.Err()
}
func TestReadScopeCanceledInsert(t *testing.T) {
	_, r, src := fixture(t)
	ctx := context.Background()
	scope := NewReadScope(ctx)
	defer scope.Close()
	origin, cancel := context.WithCancel(ctx)
	defer cancel()
	lookup := &cancelAtReadCheck{Context: origin, cancel: cancel}
	if _, err := scope.Resolve(lookup, r, src); !errors.Is(err, context.Canceled) {
		t.Fatal("P4 final cancellation seam", err, lookup.checks.Load())
	}
	if scope.Stats().Retained != 0 || len(scope.entries) != 0 || len(scope.commitFacts) != 0 {
		t.Fatal("P1 canceled lookup cached a success")
	}
	if _, err := scope.Resolve(ctx, r, src); err != nil || scope.Stats().Misses != 2 {
		t.Fatal("P1 cancellation repair", err)
	}
}

func TestReadScopeFailureRepairCancel(t *testing.T) {
	_, r, src := fixture(t)
	ctx := context.Background()
	s := NewReadScope(ctx)
	defer s.Close()
	p := filepath.Join(r.CommonDir, "objects", src.Blob[:2], src.Blob[2:])
	raw, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.Remove(p); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Resolve(ctx, r, src); e == nil {
		t.Fatal("missing blob accepted")
	}
	if e = os.WriteFile(p, raw, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Resolve(ctx, r, src); e != nil {
		t.Fatal("P1 failure cached", e)
	}
	c, cancel := context.WithCancel(ctx)
	cancel()
	if _, e = s.Resolve(c, r, src); !errors.Is(e, context.Canceled) {
		t.Fatal("P4 canceled hit", e)
	}
	origin, stop := context.WithCancel(ctx)
	owned := NewReadScope(origin)
	if _, e = owned.Resolve(ctx, r, src); e != nil {
		t.Fatal(e)
	}
	stop()
	if _, e = owned.Resolve(ctx, r, src); !errors.Is(e, context.Canceled) {
		t.Fatal("P4 canceled origin", e)
	}
	owned.Close()
}

func TestReadScopeAccounting(t *testing.T) {
	_, r, src := fixture(t)
	ctx := context.Background()
	s := NewReadScope(ctx)
	defer s.Close()
	if _, ok := checkedAdd(math.MaxUint64, 1); ok {
		t.Fatal("real overflow wrapped")
	}
	s.stats.Retained = math.MaxUint64
	if _, err := s.Resolve(ctx, r, src); !errors.Is(err, errReadAccountingOverflow) || len(s.entries) != 0 || len(s.commitFacts) != 0 {
		t.Fatal("accounting overflow", err)
	}
	s.stats.Retained = 0
	if _, err := s.Resolve(ctx, r, src); err != nil {
		t.Fatal("overflow became a policy latch", err)
	}
	first := s.Stats()
	other := r
	other.RequestedWorkspace += "/other-spelling"
	if _, err := s.Resolve(ctx, other, src); err != nil {
		t.Fatal(err)
	}
	got := s.Stats()
	if got.Bindings != 2 || got.UniquePayloads != 1 || got.PayloadBytes != 2*src.ByteLength || got.UniquePayloadBytes != src.ByteLength || got.KeyBytes <= first.KeyBytes || got.EntryBytes != 2*logicalBindingEntryBytes+logicalPayloadEntryBytes+2*logicalCommitFactEntryBytes || got.PayloadCapacityBytes < got.PayloadBytes || got.Retained != got.PayloadCapacityBytes+got.KeyBytes+got.EntryBytes {
		t.Fatalf("logical accounting: %+v", got)
	}
	t.Logf("RETENTION bindings=%d unique_payloads=%d payload_bytes=%d payload_capacity=%d unique_payload_bytes=%d key_bytes=%d inline_entry_bytes=%d peak_logical_bytes=%d", got.Bindings, got.UniquePayloads, got.PayloadBytes, got.PayloadCapacityBytes, got.UniquePayloadBytes, got.KeyBytes, got.EntryBytes, got.PeakRetained)
	s.Close()
	if s.Stats().Retained != 0 || s.entries != nil || s.payloads != nil || s.commitFacts != nil {
		t.Fatal("close retained owned allocations")
	}
}
