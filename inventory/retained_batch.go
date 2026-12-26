package inventory

import (
	"context"
	"unicode/utf8"
)

// RetainedBatch admits a current provider.Record through the same strict decoder
// used by ReferenceBatch, then uses SourceBatch's existing offline projection.
// It has no provider, workspace, or artifact-store fallback. Old collections and
// absent intent are rejected; neither records nor policies are converted.
func RetainedBatch(ctx context.Context, raw []byte) (Scope, Batch, error) {
	if ctx == nil || !utf8.Valid(raw) {
		return Scope{}, Batch{}, ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return Scope{}, Batch{}, err
	}
	record, err := decodeProvider(raw)
	if err != nil {
		return Scope{}, Batch{}, err
	}
	if err := ctx.Err(); err != nil {
		return Scope{}, Batch{}, err
	}
	batch, err := SourceBatch(ctx, record)
	if err != nil {
		return Scope{}, Batch{}, err
	}
	if err := ctx.Err(); err != nil {
		return Scope{}, Batch{}, err
	}
	return Scope{Roots: append([]string(nil), record.Scope.Roots...)}, batch, nil
}
