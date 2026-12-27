package main

import (
	"context"
	"errors"

	"lsp-trace/internal/jsonrpc"
	"lsp-trace/internal/server"
	"time"
)

// withServerTransport extracts the lifetime boundary from inventorySourceAcquire.
// The callback owns initialize/acquire/shutdown; this owner always cancels, reaps
// the exact child and joins the connection before returning. It deliberately
// reports Stop errors formerly discarded by inventory_source.go:69.
// Successful protocol shutdown receives a one-second foreground-exit grace;
// failures/cancellation immediately interrupt pipes. This is cleanup grace, not
// an acquisition deadline, retry, or process-tree claim.
const providerShutdownGrace = time.Second

// Synchronous test-only boundary after Stop/reader join, before owner callback
// return. Production is nil; tests must not run concurrently with this hook.
var testHookOwnedTransportClosed func(*server.Process, *jsonrpc.Conn) error

func withServerTransport(ctx context.Context, command string, args, env []string, operation func(context.Context, *jsonrpc.Conn) error) (err error) {
	if ctx == nil || operation == nil {
		return errors.New("context and operation required")
	}
	active, cancel := context.WithCancel(ctx)
	defer cancel()
	proc, err := server.Start(active, command, args, env)
	if err != nil {
		return err
	}
	conn := jsonrpc.NewWithTrace(proc.Stdout, proc.Stdin, nil)
	defer func() {
		if err == nil && ctx.Err() == nil {
			err = stopServerTransport(proc, conn, providerShutdownGrace)
			cancel()
		} else {
			err = finishServerTransport(cancel, proc, conn, errors.Join(err, ctx.Err()))
		}
		err = errors.Join(err, ctx.Err())
		if testHookOwnedTransportClosed != nil {
			err = errors.Join(err, testHookOwnedTransportClosed(proc, conn))
		}
	}()
	return operation(active, conn)
}

func finishServerTransport(cancel context.CancelFunc, process interface{ Stop(time.Duration) error }, conn *jsonrpc.Conn, prior error) error {
	cancel()
	return errors.Join(prior, stopServerTransport(process, conn, 0))
}
