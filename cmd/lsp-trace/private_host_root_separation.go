//go:build darwin || linux

package main

import (
	"context"
	"lsp-trace/internal/publication"
)

// hostProductRootsRelated observes filesystem identity and ancestry without
// following symlinks. Unavailable roots and close failures fail closed. This is
// a preflight observation for private host products, not an atomic namespace lease.
func hostProductRootsRelated(a, b string) (related bool) {
	ctx := context.Background()
	x, err := publication.OpenSourceProtectionRootPrivateV2(ctx, a)
	if err != nil {
		return true
	}
	defer func() { err := x.Close(); related = related || err != nil }()
	y, err := publication.OpenSourceProtectionRootPrivateV2(ctx, b)
	if err != nil {
		return true
	}
	defer func() { err := y.Close(); related = related || err != nil }()
	return publication.CheckSourceProtectionSeparationPrivateV2(ctx, x, y) != nil
}
