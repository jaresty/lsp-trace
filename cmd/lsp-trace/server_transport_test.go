package main

import (
	"io"
	"lsp-trace/internal/jsonrpc"
	"testing"
	"testing/synctest"
	"time"
)

type retirementBarrier struct{ closed, release chan struct{} }

func (b *retirementBarrier) Read([]byte) (int, error) { <-b.closed; <-b.release; return 0, io.EOF }
func (b *retirementBarrier) Stop(time.Duration) error { close(b.closed); return nil }
func TestServerTransportJoinsExactReader(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := &retirementBarrier{make(chan struct{}), make(chan struct{})}
		defer func() {
			select {
			case <-b.release:
			default:
				close(b.release)
			}
		}()
		conn := jsonrpc.New(b, io.Discard)
		returned := make(chan struct{})
		go func() { _ = stopServerTransport(b, conn, 0); close(returned) }()
		synctest.Wait()
		select {
		case <-b.closed:
		default:
			t.Fatal("waited before close")
		}
		select {
		case <-returned:
			t.Fatal("returned before reader completion")
		default:
		}
		close(b.release)
		synctest.Wait()
		select {
		case <-conn.Done():
		default:
			t.Fatal("reader not done")
		}
		select {
		case <-returned:
		default:
			t.Fatal("retirement did not finish")
		}
	})
}
