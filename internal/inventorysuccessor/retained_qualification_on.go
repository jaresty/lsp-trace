//go:build (darwin || linux) && lsp_trace_retained_stage

package inventorysuccessor

import (
	"os"
	"syscall"
)

var retainedQualificationEnabled = func() bool {
	if os.Getenv("LSP_TRACE_QUALIFICATION_STAGE_FD") != "3" {
		return false
	}
	// ExtraFiles descriptors survive this exec. Do not pass the capability
	// or its enable switch on to a provider or any descendant.
	syscall.CloseOnExec(3)
	_ = os.Unsetenv("LSP_TRACE_QUALIFICATION_STAGE_FD")
	return true
}()

// Only the qualification child has both the build tag and the explicitly
// inherited descriptor. This is a best-effort, two-byte observation: never
// retain the cause, retry an operation, or change its result on write failure.
func recordRetainedQualification(boundary byte, err error) {
	if !retainedQualificationEnabled {
		return
	}
	var record = [2]byte{boundary, 0}
	if boundary >= RetainedBatchExecute && boundary <= RetainedBatchAfterQueries {
		if d, ok := PrivateDiscoveryOperationRefusalV2(err); ok {
			record[1] = byte(d.Stage)
		}
	}
	_, _ = syscall.Write(3, record[:])
}
