package sessionruntime

// FolderStopCondition describes where an ordinary folder callback refused.
// It is diagnostic only; it cannot grant continuation or override an error.
type FolderStopCondition string

const (
	FolderDiscoveryIncomplete       FolderStopCondition = "DISCOVERY_INCOMPLETE"
	FolderNoItemInFailureCheck      FolderStopCondition = "NO_ITEM_IN_FAILED_PREPARE_CHECK"
	FolderServerCategoryNotAdmitted FolderStopCondition = "SERVER_CATEGORY_NOT_ADMITTED"
	FolderSelectedAcquisitionFailed FolderStopCondition = "SELECTED_ACQUISITION_FAILED"
)

func (c FolderStopCondition) valid() bool {
	switch c {
	case FolderDiscoveryIncomplete, FolderNoItemInFailureCheck, FolderServerCategoryNotAdmitted, FolderSelectedAcquisitionFailed:
		return true
	}
	return false
}

type folderStopError struct {
	condition FolderStopCondition
	err       error
}

func (e folderStopError) Error() string { return e.err.Error() }
func (e folderStopError) Unwrap() error { return e.err }

// Wrap preserves nil and the original error chain; unknown labels are never emitted.
func (c FolderStopCondition) Wrap(err error) error {
	if err == nil || !c.valid() {
		return err
	}
	return folderStopError{c, err}
}
