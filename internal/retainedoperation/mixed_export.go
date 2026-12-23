package retainedoperation

import (
	"context"
	"errors"
	"lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/retainedmanifest"
)

type MixedRetentionLimits struct{ MaxCarrierBytes, MaxObjectBytes *uint64 }

// ExportNativeReference consumes the capture owner's exact reference directly.
// CaptureNativeRecord owns source/protocol/parent publication; export only reads.
func ExportNativeReference(ctx context.Context, root *publication.Root, ref publication.StoredObject, limits MixedRetentionLimits) ([]byte, error) {
	raw, err := retainedmanifest.BuildNativeReference(ctx, root, ref, graphprovenance.NativeRetentionLimits{MaxParentBytes: limits.MaxCarrierBytes, MaxProtocolBytes: limits.MaxObjectBytes, MaxSourceBytes: limits.MaxObjectBytes}, nil)
	if err != nil {
		return nil, err
	}
	if limits.MaxCarrierBytes != nil && uint64(len(raw)) > *limits.MaxCarrierBytes {
		return nil, errors.New("manifest exceeds caller carrier limit")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return raw, nil
}
