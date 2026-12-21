package main

import (
	"context"
	"io"
	"lsp-trace/internal/managedprocess"
	"lsp-trace/sessionruntime"
	"sync"
	"sync/atomic"
)

// Minimal in-memory child shared by ordinary-owner paid-acquisition tests.
// The individual test owns its protocol responses; no private inventory fixture.
type inventoryPipePrivate struct {
	in, out       *io.PipeReader
	input, output *io.PipeWriter
	once          sync.Once
	done          chan struct{}
	queries       atomic.Int32
}

func (c *inventoryPipePrivate) Stdin() io.WriteCloser { return c.input }
func (c *inventoryPipePrivate) Stdout() io.ReadCloser { return c.out }
func (c *inventoryPipePrivate) Close() managedprocess.ResourceObservation {
	c.once.Do(func() { c.in.Close(); c.out.Close(); c.input.Close(); c.output.Close() })
	return managedprocess.ResourceObservation{Kind: managedprocess.ResourcesClosed}
}
func (c *inventoryPipePrivate) Teardown(context.Context) managedprocess.TeardownObservation {
	c.Close()
	return managedprocess.TeardownObservation{Death: managedprocess.DeathObservation{Kind: managedprocess.DeathExited, Reap: managedprocess.ReapObservation{Kind: managedprocess.ReapComplete}}}
}

type inventoryStartFuncPrivate func(context.Context, managedprocess.Spec) (sessionruntime.Child, managedprocess.StartObservation)

func (f inventoryStartFuncPrivate) Start(ctx context.Context, s managedprocess.Spec) (sessionruntime.Child, managedprocess.StartObservation) {
	return f(ctx, s)
}
