//go:build !darwin && !linux

package publication

import (
	"context"
	"errors"
)

func mutableNamespaceLock(ctx context.Context, root *Root, selector string) (func(), error) {
	if err := storageContextError(ctx); err != nil {
		return nil, err
	}
	if err := RefuseStrictStorage(root); err != nil {
		return nil, err
	}
	return nil, errors.New("mutable bound-file namespace unsupported platform")
}
