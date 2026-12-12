//go:build lsp_trace_document_receipt_fixture && lsp_trace_controlled_describe_fixture

package inventorysuccessor

import (
	"context"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
)

func claimedDocumentContext(ctx context.Context, root *publication.Root, frozen bool) context.Context {
	if frozen {
		return sessionruntime.WithClaimedDocumentFixture(ctx, root)
	}
	return ctx
}
