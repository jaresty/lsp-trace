package main

import (
	"lsp-trace/internal/jsonrpc"
	"time"
)

// Close the process-owned pipes before joining the exact connection. Its trace
// output remains owned by the enclosing caller until this function returns.
func stopServerTransport(process interface{ Stop(time.Duration) error }, conn *jsonrpc.Conn, grace time.Duration) error {
	err := process.Stop(grace)
	<-conn.Done()
	return err
}
