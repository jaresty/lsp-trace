package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"runtime"
	"strings"
	"testing"

	"lsp-trace/internal/sourceobject"
	inv "lsp-trace/inventory"
)

type referenceContextLookup struct {
	store    *sourceobject.Store
	expected context.Context
	cancel   context.CancelFunc
	when     string
	calls    int
}

func (s *referenceContextLookup) Publish(b []byte) (sourceobject.Identity, error) {
	return s.store.Publish(b)
}
func (s *referenceContextLookup) Get(sourceobject.Identity) (sourceobject.Object, error) {
	return sourceobject.Object{}, errors.New("context lookup bypassed")
}
func (s *referenceContextLookup) GetContext(ctx context.Context, id sourceobject.Identity) (sourceobject.Object, error) {
	s.calls++
	if ctx != s.expected {
		return sourceobject.Object{}, errors.New("request context replaced")
	}
	if s.when == "during" {
		s.cancel()
	}
	got, e := s.store.GetContext(ctx, id)
	if s.when == "after" {
		s.cancel()
	}
	return got, e
}

type referenceLegacyLookup struct{ inner *referenceContextLookup }

func (s referenceLegacyLookup) Publish(b []byte) (sourceobject.Identity, error) {
	return s.inner.store.Publish(b)
}
func (s referenceLegacyLookup) Get(id sourceobject.Identity) (sourceobject.Object, error) {
	s.inner.calls++
	got, e := s.inner.store.Get(id)
	s.inner.cancel() // A non-preemptible legacy callback finishes, then cancellation is observed.
	return got, e
}
func TestInventoryReferenceContextBoundaries(t *testing.T) {
	for _, operation := range []string{"packet", "export", "submit"} {
		for _, when := range []string{"before", "during", "after", "legacy-after"} {
			t.Run(operation+"/"+when, func(t *testing.T) {
				f := newReferenceFixture(t)
				task := f.first(t)
				before, e := os.ReadFile(f.path)
				if e != nil {
					t.Fatal(e)
				}
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				lookup := &referenceContextLookup{store: f.store.store, expected: ctx, cancel: cancel, when: when}
				deps := f.deps
				deps.Objects = lookup
				if when == "legacy-after" {
					deps.Objects = referenceLegacyLookup{lookup}
				}
				owner, e := inv.ReopenReferenceContext(ctx, f.path, deps)
				if e != nil {
					t.Fatal(e)
				}
				// Reopen and metadata selection must not perform source lookups.
				if _, e = owner.ReadContext(ctx, f.run, inv.Selection{}); e != nil || lookup.calls != 0 {
					t.Fatal("metadata lookup", lookup.calls, e)
				}
				if when == "before" {
					cancel()
				}
				switch operation {
				case "packet", "export":
					selection := inv.Selection{Packet: &inv.PacketRequest{Task: task, Page: inv.PageRequest{Size: 100}}}
					if operation == "export" {
						selection = inv.Selection{Export: &inv.ReferenceExportRequest{}}
					}
					got, err := owner.ReadContext(ctx, f.run, selection)
					e = err
					if got.Run != "" || got.Packet != nil || got.References != nil {
						t.Fatal("canceled delivery escaped")
					}
				case "submit":
					_, e = owner.Submit(ctx, f.run, task.ID, task.Revision, inv.Answer{Actor: "author", Description: []byte(`{"verdict":"COMPLETE","target_role":"controlled function","consumer_need":{"status":"UNRESOLVED","value":""},"provided_behavior":{"value":"declares a function","consumer_relative":false},"boundary_contribution":"fixture","limitations":["not semantic acceptance"]}`)})
				}
				if !errors.Is(e, context.Canceled) {
					t.Fatalf("ASSERT_REFERENCE_CONTEXT: %v", e)
				}
				if when == "before" && lookup.calls != 0 {
					t.Fatal("lookup after cancellation")
				}
				if when != "before" && lookup.calls != 1 {
					t.Fatalf("lookup count %d", lookup.calls)
				}
				after, e := os.ReadFile(f.path)
				if e != nil || !bytes.Equal(before, after) {
					t.Fatal("refused operation changed snapshot", e)
				}
				view, e := owner.ReadContext(context.Background(), f.run, inv.Selection{})
				if e != nil || view.Next == nil || *view.Next != task {
					t.Fatal("refused operation changed task/revision", e)
				}
			})
		}
	}
}

// Cancel at the actual common file reader under the default concrete Store,
// not at the metadata reader or a replacement storage backend.
type inventoryFileReadCancel struct {
	context.Context
	cancel context.CancelFunc
	fired  bool
}

func (c *inventoryFileReadCancel) Err() error {
	if e := c.Context.Err(); e != nil {
		return e
	}
	pcs := make([]uintptr, 64)
	n := runtime.Callers(2, pcs)
	frames := runtime.CallersFrames(pcs[:n])
	source, file := false, false
	for {
		f, more := frames.Next()
		source = source || strings.Contains(f.Function, "sourceobject.(*Store).GetContext")
		file = file || strings.Contains(f.Function, "publication.ReadObjectFileContext")
		if !more {
			break
		}
	}
	if source && file {
		c.fired = true
		c.cancel()
	}
	return c.Context.Err()
}
func TestInventoryReferenceDefaultStoreReadCancellation(t *testing.T) {
	f := newReferenceFixture(t)
	task := f.first(t)
	deps := f.deps
	deps.Objects = f.store.store
	owner, e := inv.ReopenReferenceContext(context.Background(), f.path, deps)
	if e != nil {
		t.Fatal(e)
	}
	parent, cancel := context.WithCancel(context.Background())
	defer cancel()
	ctx := &inventoryFileReadCancel{Context: parent, cancel: cancel}
	got, e := owner.ReadContext(ctx, f.run, inv.Selection{Packet: &inv.PacketRequest{Task: task}})
	if !ctx.fired || !errors.Is(e, context.Canceled) || got.Packet != nil {
		t.Fatalf("default file reader: fired=%v result=%v error=%v", ctx.fired, got.Packet, e)
	}
	if _, e = inv.ReopenReferenceContext(ctx, f.path, deps); !errors.Is(e, context.Canceled) {
		t.Fatal("canceled reopen", e)
	}
}
