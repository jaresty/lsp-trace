package publication

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Only names are recognized. Retired accounting records are never decoded,
// measured, converted or updated.
const storageLedgerName = ".storage-accounting-v2"
const legacyStorageLedgerName = ".storage-quota-v1"
const storageGuardName = ".storage-accounting-v2.guard"
const StorageDirectoryName = "durable-quota-v1"

var ErrStoragePolicy = errors.New("unsupported storage policy")

type StoragePolicyError struct{ beforeEffects bool }

func (e *StoragePolicyError) Error() string {
	if e.beforeEffects {
		return "unsupported accounting-store marker; no files changed; choose fresh artifact directory"
	}
	return "unsupported accounting-store marker; choose fresh artifact directory"
}
func (e *StoragePolicyError) Is(target error) bool { return target == ErrStoragePolicy }

func storageContextError(ctx context.Context) error {
	if ctx == nil {
		return ErrBoundFilePolicy
	}
	return ctx.Err()
}

func StorageReservedSelector(selector string) bool {
	for _, part := range strings.Split(filepath.ToSlash(selector), "/") {
		part = canonicalFinalComponent(part)
		if part == ".lsp-trace-candidate-publication.lock" {
			return true
		}
		for _, name := range []string{storageLedgerName, legacyStorageLedgerName} {
			if part == name || strings.HasPrefix(part, name+".") {
				return true
			}
		}
	}
	return false
}

func retiredStorageNamespace(path string) (bool, error) {
	for {
		if canonicalFinalComponent(filepath.Base(path)) == StorageDirectoryName {
			return true, nil
		}
		for _, name := range []string{storageLedgerName, legacyStorageLedgerName, storageGuardName} {
			if _, err := os.Lstat(filepath.Join(path, name)); err == nil {
				return true, nil
			} else if !errors.Is(err, os.ErrNotExist) {
				return false, err
			}
		}
		parent := filepath.Dir(path)
		if parent == path {
			return false, nil
		}
		path = parent
	}
}

// RefuseUnaccountedStorage is a pre-effect boundary for path-owned writers.
func RefuseUnaccountedStorage(path string) error {
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	for _, p := range []string{path, canonical} {
		found, err := retiredStorageNamespace(p)
		if err != nil {
			return err
		}
		if found {
			return &StoragePolicyError{}
		}
	}
	return nil
}

func RefuseStrictStorage(root *Root) error {
	if err := root.ValidateDirectory(); err != nil {
		return err
	}
	if root.storageObserved.Load() {
		return &StoragePolicyError{}
	}
	// Inspect the pinned capability as well as named ancestry. A renamed alias
	// must not hide a marker in the actual directory used for selected I/O.
	for _, name := range []string{storageLedgerName, legacyStorageLedgerName, storageGuardName} {
		if _, err := root.handle.Lstat(name); err == nil {
			root.storageObserved.Store(true)
			return &StoragePolicyError{}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	err := RefuseUnaccountedStorage(root.path)
	if errors.Is(err, ErrStoragePolicy) {
		root.storageObserved.Store(true)
	}
	return err
}
