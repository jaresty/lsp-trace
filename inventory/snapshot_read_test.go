package inventory

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"testing"
)

// Pause at the existing closed-stage boundary, never by sleeping. The readers
// are separate owners; only the writer may publish. Both snapshots get full
// admission and no reader may write its older state back to disk.
func TestSnapshotConcurrentReadPublication(t *testing.T) {
	b, deps, _ := sourceBatch(t)
	o, run, _ := startGroupFixture(t, b, deps, nil)
	ctx := context.Background()
	old, err := os.ReadFile(o.path)
	if err != nil {
		t.Fatal(err)
	}
	entered, publish := make(chan struct{}), make(chan struct{})
	testHookSnapshotClosed = func() error { close(entered); <-publish; return nil }
	defer func() { testHookSnapshotClosed = nil }()
	done := make(chan error, 1)
	go func() { _, err := o.AcquireWork(ctx, run, "first", "first"); done <- err }()
	select {
	case <-entered:
	case err := <-done:
		t.Fatal("writer ended before staging", err)
	}
	var once sync.Once
	release := func() { once.Do(func() { close(publish) }) }
	defer release()
	retained, err := ReopenReferenceContext(ctx, o.path, deps)
	if err != nil {
		release()
		<-done
		t.Fatal(err)
	}
	if len(retained.state.Assignments) != 0 {
		release()
		<-done
		t.Fatal("staged snapshot became visible")
	}
	same, err := os.ReadFile(o.path)
	if err != nil || !bytes.Equal(old, same) {
		release()
		<-done
		t.Fatal("read changed old snapshot", err)
	}
	start := make(chan struct{})
	results := make(chan error, 8)
	for i := 0; i < cap(results); i++ {
		go func() {
			<-start
			reader, err := ReopenReferenceContext(ctx, o.path, deps)
			if err == nil {
				n := len(reader.state.Assignments)
				if n != 0 && n != 1 {
					err = fmt.Errorf("partial assignment snapshot: %d", n)
				}
				if n == 1 && reader.state.Assignments[0].Request != "first" {
					err = fmt.Errorf("wrong new snapshot")
				}
				if err == nil {
					_, err = reader.ReadContext(ctx, run, Selection{Packet: &PacketRequest{Task: initial(reader.state)[0].Task, Page: PageRequest{Size: 1}}})
				}
			}
			results <- err
		}()
	}
	close(start)
	release()
	writeErr := <-done
	for i := 0; i < cap(results); i++ {
		if err := <-results; err != nil {
			t.Error("incoherent concurrent read", err)
		}
	}
	testHookSnapshotClosed = nil
	if writeErr != nil {
		var linkErr *os.LinkError
		// Test the publication contract, not an OS name: a filesystem may
		// refuse rename over an open reader. Other failures remain fatal.
		if !errors.As(writeErr, &linkErr) || linkErr.Op != "rename" {
			t.Fatal(writeErr)
		}
		t.Logf("Replacement refused concurrent open reader; retry after readers close: %v", writeErr)
		after, err := os.ReadFile(o.path)
		if err != nil || !bytes.Equal(old, after) || len(o.state.Assignments) != 0 {
			t.Fatal("failed publication changed state", err)
		}
		if _, err := o.AcquireWork(ctx, run, "first", "first"); err != nil {
			t.Fatal(err)
		}
	}
	// The old owner remains a coherent old read, not a mutable continuation.
	if len(retained.state.Assignments) != 0 {
		t.Fatal("retained reader changed")
	}
	if _, err := retained.ReadContext(ctx, run, Selection{}); err != nil {
		t.Fatal(err)
	}
	// Next writer reopens after its predecessor, preserving the first claim.
	next, err := ReopenReferenceContext(ctx, o.path, deps)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := next.AcquireWork(ctx, run, "second", "second"); err != nil {
		t.Fatal(err)
	}
	final, err := ReopenReferenceContext(ctx, o.path, deps)
	if err != nil {
		t.Fatal(err)
	}
	if len(final.state.Assignments) != 2 || final.state.Assignments[0].Request != "first" || final.state.Assignments[1].Request != "second" || final.state.Assignments[0].Task == final.state.Assignments[1].Task {
		t.Fatal("lost update", final.state.Assignments)
	}
}

// A bounded platform probe for os.ReadFile's underlying open/rename behavior.
// Windows may reject replacement while the old descriptor is open; this must
// remain an uncommitted save, not a lost update or partially published file.
func TestSnapshotPublicationWithOpenReader(t *testing.T) {
	b, deps, _ := sourceBatch(t)
	o, run, _ := startGroupFixture(t, b, deps, nil)
	old, err := os.ReadFile(o.path)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(o.path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	_, writeErr := o.AcquireWork(context.Background(), run, "reader-overlap", "reader-overlap")
	fromOpen, err := io.ReadAll(f)
	if err != nil || !bytes.Equal(old, fromOpen) {
		t.Fatal("open reader did not retain old snapshot", err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if writeErr != nil {
		var linkErr *os.LinkError
		// Both outcomes are portable: successful replacement retains the
		// old descriptor; refused replacement must leave all state unchanged.
		if !errors.As(writeErr, &linkErr) || linkErr.Op != "rename" {
			t.Fatal(writeErr)
		}
		t.Logf("Open reader refused replacement: %v", writeErr)
		current, err := os.ReadFile(o.path)
		if err != nil || !bytes.Equal(old, current) || len(o.state.Assignments) != 0 {
			t.Fatal("failed replacement changed snapshot", err)
		}
		if _, err := o.AcquireWork(context.Background(), run, "reader-overlap", "reader-overlap"); err != nil {
			t.Fatal(err)
		}
	}
	reopened, err := ReopenReferenceContext(context.Background(), o.path, deps)
	if err != nil || len(reopened.state.Assignments) != 1 {
		t.Fatal("publication not admitted", err)
	}
}
