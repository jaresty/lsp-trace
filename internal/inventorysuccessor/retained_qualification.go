//go:build darwin || linux

package inventorysuccessor

// These are return boundaries, not lifecycle or publication observations.
const (
	RetainedBatchInput        byte = iota + 1
	RetainedBatchExecute           // Execute did not reach the synchronous query callback.
	RetainedBatchQueries           // callback entered, queries did not return nil
	RetainedBatchAfterQueries      // queries returned nil, Execute still failed
	RetainedBatchComplete
	RetainedBatchMaterialize
	RetainedBatchResult
)
