package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

var errInventoryBusy = errors.New("inventory: snapshot busy (writer guard exists; no automatic recovery)")

// inventoryAdmit uses ordinary portable exclusive creation, not a Go mutex,
// lease or stale-owner heuristic. Resolve normal relative/symlink aliases before
// choosing the sidecar and before opening state. Hard-link aliases and hostile
// replacement/removal of paths are outside this cooperating-CLI contract.
func inventoryAdmit(path string) (string, func() error, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", nil, err
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil {
		path = resolved
	} else if errors.Is(err, os.ErrNotExist) {
		parent, e := filepath.EvalSymlinks(filepath.Dir(path))
		if e != nil {
			return "", nil, e
		}
		path = filepath.Join(parent, filepath.Base(path))
	} else {
		return "", nil, err
	}
	guard := path + ".inventory-writer"
	f, err := os.OpenFile(guard, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		return "", nil, fmt.Errorf("%w: %s", errInventoryBusy, guard)
	}
	if err != nil {
		return "", nil, err
	}
	// Only the invocation that created this guard removes it. A pre-existing guard
	// is never erased, irrespective of age or alleged process identity. A crash can
	// leave it behind; the operator must establish quiescence before manual removal.
	release := func() error { return errors.Join(f.Close(), os.Remove(guard)) }
	return path, release, nil
}
