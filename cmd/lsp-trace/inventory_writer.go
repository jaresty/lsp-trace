package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

var errInventoryBusy = errors.New("inventory: snapshot busy (writer guard exists; no automatic recovery)")

// inventorySnapshotPath resolves ordinary relative/symlink aliases for readers
// and writers. Hard-link aliases and hostile path replacement/removal remain
// outside this cooperating-CLI contract.
func inventorySnapshotPath(path string) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil {
		path = resolved
	} else if errors.Is(err, os.ErrNotExist) {
		parent, e := filepath.EvalSymlinks(filepath.Dir(path))
		if e != nil {
			return "", e
		}
		path = filepath.Join(parent, filepath.Base(path))
	} else {
		return "", err
	}
	return path, nil
}

// inventoryAdmit uses portable exclusive creation, not a lease or stale-owner
// heuristic. Mutating callers must hold admission before reopening state.
func inventoryAdmit(path string) (string, func() error, error) {
	path, err := inventorySnapshotPath(path)
	if err != nil {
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
