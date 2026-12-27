package publication

import (
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
)

type Root struct {
	storageObserved atomic.Bool
	path            string
	file            *os.File
	handle          *os.Root
	info            os.FileInfo
}

// OpenRoot opens one cleaned absolute directory as a process-lifetime
// publication capability. Relative and symlink roots are rejected rather than
// converted into ambient filesystem authority.
func OpenRoot(path string) (*Root, error) {
	if path == "" || !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, errors.New("publication root must be a cleaned absolute path")
	}
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !before.IsDir() || before.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("publication root is not a no-follow directory")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil || !os.SameFile(before, info) {
		return nil, errors.Join(err, errors.New("publication root identity changed"), file.Close())
	}
	handle, err := os.OpenRoot(path)
	if err != nil {
		return nil, errors.Join(err, file.Close())
	}
	handleInfo, err := handle.Stat(".")
	if err != nil || !os.SameFile(info, handleInfo) {
		return nil, errors.Join(err, errors.New("publication root identity changed"), handle.Close(), file.Close())
	}
	// Classify canonical ancestry while the path is still bound to the admitted
	// directory identity. An ancestor alias must not hide a configured store;
	// retain that expectation even if its marker subsequently disappears.
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, errors.Join(ErrBoundFilePolicy, err, handle.Close(), file.Close())
	}
	canonicalInfo, err := os.Lstat(canonical)
	if err != nil || !os.SameFile(info, canonicalInfo) {
		return nil, errors.Join(ErrBoundFilePolicy, err, handle.Close(), file.Close())
	}
	r := &Root{path: path, file: file, handle: handle, info: info}
	if err := RefuseStrictStorage(r); err != nil {
		var policy *StoragePolicyError
		if errors.As(err, &policy) {
			policy.beforeEffects = true
		}
		return nil, errors.Join(err, r.Close())
	}
	return r, nil
}

func (r *Root) Close() error {
	if r == nil {
		return nil
	}
	var handleErr, fileErr error
	if r.handle != nil {
		handleErr = r.handle.Close()
		r.handle = nil
	}
	if r.file != nil {
		fileErr = r.file.Close()
		r.file = nil
	}
	return errors.Join(handleErr, fileErr)
}

func (r *Root) Path() string {
	if r == nil {
		return ""
	}
	return r.path
}
