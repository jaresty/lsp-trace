package publication

import (
	"errors"
	"os"
)

// SyncDirectory syncs this pinned publication root, not an ambient pathname.
// It is intended for publications directly beneath the root (artifact.json and
// receipt.json). It attempts the same operation on every filesystem. Unsupported
// operations and other IO failures are errors, never silently skipped. A true
// result records a successful syscall, not promised crash durability.
func (r *Root) SyncDirectory() (bool, error) {
	if r == nil || r.file == nil {
		return false, errors.New("publication root is closed")
	}
	return syncDirectory(r.file)
}

func syncDirectory(dir *os.File) (bool, error) {
	if dir == nil {
		return false, errors.New("publication directory is closed")
	}
	return syncDirectoryHandle(dir)
}

// The narrow IO interface permits operation-local failure tests.
func syncDirectoryHandle(dir interface {
	Stat() (os.FileInfo, error)
	Sync() error
}) (bool, error) {
	info, err := dir.Stat()
	if err != nil {
		return false, err
	}
	if !info.IsDir() {
		return false, errors.New("publication sync requires a directory")
	}
	if err := dir.Sync(); err != nil {
		return false, err
	}
	return true, nil
}
