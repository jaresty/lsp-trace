package main

import (
	"context"
	"errors"
	"io"
	"os"
	"testing"
	"time"

	"lsp-trace/internal/jsonrpc"
)

type stopSentinel struct {
	writer   *io.PipeWriter
	err      error
	called   bool
	canceled *bool
}

func (s *stopSentinel) Stop(grace time.Duration) error {
	if grace != 0 || !*s.canceled {
		panic("cleanup ordering changed")
	}
	s.called = true
	return errors.Join(s.writer.Close(), s.err)
}

func TestCleanupRetainsOperationAndStopErrors(t *testing.T) {
	r, w := io.Pipe()
	defer r.Close()
	conn := jsonrpc.NewWithTrace(r, io.Discard, nil)
	canceled := false
	primary, cleanup := errors.New("operation"), errors.New("cleanup")
	stop := &stopSentinel{writer: w, err: cleanup, canceled: &canceled}
	got := finishServerTransport(func() { canceled = true }, stop, conn, primary)
	if !errors.Is(got, primary) || !errors.Is(got, cleanup) {
		t.Fatalf("lost operation or cleanup failure: %v", got)
	}
	if !stop.called {
		t.Fatal("Stop not called")
	}
	select {
	case <-conn.Done():
	default:
		t.Fatal("connection not joined")
	}
}

func TestOwnedTransportHelper(t *testing.T) {
	if os.Getenv("MINIMAL_TRANSPORT_HELPER") != "1" {
		return
	}
	os.Exit(0)
}

func TestOwnedTransportNaturalExit(t *testing.T) {
	err := withServerTransport(context.Background(), os.Args[0],
		[]string{"-test.run=^TestOwnedTransportHelper$"},
		append(os.Environ(), "MINIMAL_TRANSPORT_HELPER=1"),
		func(_ context.Context, conn *jsonrpc.Conn) error {
			<-conn.Done()
			return nil
		})
	if err != nil {
		t.Fatal(err)
	}
}

func TestOwnedTransportCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	primary := errors.New("operation failed")
	var connection *jsonrpc.Conn
	err := withServerTransport(ctx, os.Args[0],
		[]string{"-test.run=^TestOwnedTransportHelper$"},
		append(os.Environ(), "MINIMAL_TRANSPORT_HELPER=1"),
		func(_ context.Context, conn *jsonrpc.Conn) error {
			connection = conn
			cancel()
			return primary
		})
	if !errors.Is(err, primary) || !errors.Is(err, context.Canceled) {
		t.Fatalf("operation/cancel lost: %v", err)
	}
	if connection == nil {
		t.Fatal("operation not entered")
	}
	select {
	case <-connection.Done():
	default:
		t.Fatal("connection not joined")
	}
}
