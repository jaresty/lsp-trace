//go:build darwin || linux

package publication

import (
	"context"
	"fmt"
)

// Mutable bound-file publication, CAS and removal share the existing pinned
// parent CAS lock. Immutable ObjectFile operations do not acquire this lock.
// CAS stages via publishBoundFileInNamespace to avoid recursive acquisition.
func mutableNamespaceLock(ctx context.Context, root *Root, selector string) (func(), error) {
	if err := storageContextError(ctx); err != nil {
		return nil, err
	}
	if err := RefuseStrictStorage(root); err != nil {
		return nil, err
	}
	if err := root.ValidatePrivate(); err != nil {
		return nil, err
	}
	if StorageReservedSelector(selector) {
		return nil, ErrBoundFilePolicy
	}
	t, err := capabilityTarget(root, selector)
	if err != nil {
		return nil, fmt.Errorf("mutable namespace target: %w", err)
	}
	t.close()
	unlock, err := root.casLock(ctx, selector)
	if err != nil {
		return nil, fmt.Errorf("mutable namespace lock: %w", err)
	}
	return unlock, nil
}
