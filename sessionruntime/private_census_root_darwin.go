package sessionruntime

import (
	"context"

	"lsp-trace/internal/publication"
)

// WithClaimedDocumentRoot binds document receipts to the claimed partition root.
func WithClaimedDocumentRoot(ctx context.Context, root *publication.Root) context.Context {
	return context.WithValue(ctx, claimedDocumentKey{}, root)
}
