//go:build lsp_trace_transfer_checkpoint_fixture

package inventorysuccessor

// TransferCheckpointForStreamTest builds the actual checkpoint error for the
// CLI renderer tests. This seam is not included in ordinary builds.
func TransferCheckpointForStreamTest(cause error) *CommittedCursorTransferError {
	return &CommittedCursorTransferError{cause: cause, phase: "READY", next: 1, spent: 1}
}
