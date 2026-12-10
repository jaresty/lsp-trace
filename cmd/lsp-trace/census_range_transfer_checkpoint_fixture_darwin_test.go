//go:build lsp_trace_transfer_checkpoint_fixture

package main

import "lsp-trace/internal/inventorysuccessor"

func init() {
	newTransferCheckpointForTest = func(cause error) error {
		return inventorysuccessor.TransferCheckpointForStreamTest(cause)
	}
}
