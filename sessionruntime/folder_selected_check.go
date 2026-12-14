package sessionruntime

// FolderSelectedCheck identifies an error return inside ordinary folder target
// acquisition. It is not evidence of the underlying provider error or permission to retry.
type FolderSelectedCheck string

const (
	FolderTargetCount       FolderSelectedCheck = "TARGET_COUNT"
	FolderRequestBuild      FolderSelectedCheck = "REQUEST_BUILD"
	FolderFrozenDeclaration FolderSelectedCheck = "FROZEN_DECLARATION"
	FolderFrozenBinding     FolderSelectedCheck = "FROZEN_BINDING"
	FolderSessionBinding    FolderSelectedCheck = "SESSION_BINDING"
	FolderMixedAcquisition  FolderSelectedCheck = "MIXED_ACQUISITION"
)

func (c FolderSelectedCheck) valid() bool {
	switch c {
	case FolderTargetCount, FolderRequestBuild, FolderFrozenDeclaration, FolderFrozenBinding, FolderSessionBinding, FolderMixedAcquisition:
		return true
	}
	return false
}

type folderSelectedError struct {
	check FolderSelectedCheck
	err   error
}

func (e folderSelectedError) Error() string { return e.err.Error() }
func (e folderSelectedError) Unwrap() error { return e.err }

// Wrap preserves success and the underlying error. Only a closed label can be exposed.
func (c FolderSelectedCheck) Wrap(err error) error {
	if err == nil || !c.valid() {
		return err
	}
	return folderSelectedError{c, err}
}
