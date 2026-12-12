//go:build !lsp_trace_document_receipt_fixture || !lsp_trace_controlled_describe_fixture

package inventorysuccessor

import (
	"context"
	"lsp-trace/internal/publication"
)

func claimedDocumentContext(ctx context.Context, _ *publication.Root, _ bool) context.Context {
	return ctx
}
